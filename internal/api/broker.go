// SPDX-License-Identifier: Apache-2.0

// Message brokers on the Database screen: a broker connection (Kafka, NATS,
// RabbitMQ) is browsed like a database server — its topics, streams and
// queues, the messages in them, publishing and live tails.
//
// One endpoint carries every operation (API-BROKER-OP), named after the
// client method it serves; each names the authz function it needs, and the
// connection's grant picks the profile it opens with.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/broker"
	"github.com/melaio/melaio-web-db/internal/conn"
	"github.com/melaio/melaio-web-db/pkgs/brokerc"
)

// brokerOps maps each operation to the function a grant must carry.
var brokerOps = map[string]authz.Function{
	"BrokerOpen":  authz.Browse,
	"BrokerClose": authz.Browse,

	"KafkaTopics":         authz.Browse,
	"KafkaTopic":          authz.Browse,
	"KafkaGroups":         authz.Browse,
	"KafkaGroup":          authz.Browse,
	"KafkaRead":           authz.Browse,
	"KafkaCreateTopic":    authz.Write,
	"KafkaDeleteTopic":    authz.Write,
	"KafkaAddPartitions":  authz.Write,
	"KafkaSetTopicConfig": authz.Write,
	"KafkaPurgeTopic":     authz.Write,
	"KafkaDeleteGroup":    authz.Write,
	"KafkaResetOffsets":   authz.Write,
	"KafkaPublish":        authz.Write,
	// US-P111.4.1: per-partition offsets (their preview too) and a topic's Consumers tab.
	"KafkaEditOffsets":   authz.Write,
	"KafkaDeleteOffsets": authz.Write,
	"KafkaTopicGroups":   authz.Browse,
	// US-P111.5.1: cluster and topic admin. Reading needs Browse; changing
	// configs, moving partitions, electing leaders, cloning, recreating and
	// notes need DDL; the throughput charts need Monitor (AC8).
	"KafkaCluster":         authz.Browse,
	"KafkaBroker":          authz.Browse,
	"KafkaReassignments":   authz.Browse,
	"KafkaTopicNote":       authz.Browse,
	"KafkaSetBrokerConfig": authz.DDL,
	"KafkaSetTopicConfigs": authz.DDL,
	"KafkaReassign":        authz.DDL,
	"KafkaCancelReassign":  authz.DDL,
	"KafkaElectLeaders":    authz.DDL,
	"KafkaCloneTopic":      authz.DDL,
	"KafkaRecreateTopic":   authz.DDL,
	"KafkaSaveTopicNote":   authz.DDL,
	"KafkaMetrics":         authz.Monitor,

	// US-P111.6.1/AC5: the Security page — ACLs (a topic's ACLs tab too),
	// SCRAM users and client quotas — needs Security, to read as well.
	"KafkaACLs":        authz.Security,
	"KafkaTopicACLs":   authz.Security,
	"KafkaCreateACL":   authz.Security,
	"KafkaDeleteACL":   authz.Security,
	"KafkaScramUsers":  authz.Security,
	"KafkaScramSave":   authz.Security,
	"KafkaScramDelete": authz.Security,
	"KafkaQuotas":      authz.Security,
	"KafkaSetQuota":    authz.Security,
	"KafkaDeleteQuota": authz.Security,

	"KafkaSchemas":         authz.Browse,
	"KafkaSchemaSubject":   authz.Browse,
	"KafkaSchemaCreate":    authz.DDL,
	"KafkaSchemaDelete":    authz.DDL,
	"KafkaSchemaSetCompat": authz.DDL,
	"KafkaSerdeConfig":     authz.Browse,
	"KafkaSerdeConfigSave": authz.DDL, // masking rules and .proto files (US-P111.2.2): only DDL on the connection changes them

	"KafkaScan":          authz.Browse, // US-P111.3.1: a filtered scan, polled with BrokerTailMessages
	"KafkaExport":        authz.Export,
	"KafkaDeleteRecords": authz.Write,

	// US-P111.7.1/AC6: Kafka Connect, ksqlDB and the Redpanda Admin API.
	// Seeing them needs Browse; a ksqlDB statement that only reads (SELECT,
	// SHOW, DESCRIBE, LIST, PRINT) Query, any other DDL (ksqlFunction);
	// changing connectors and every Redpanda action DDL.
	"KafkaConnectClusters":     authz.Browse,
	"KafkaConnector":           authz.Browse,
	"KafkaConnectPlugins":      authz.Browse,
	"KafkaConnectorValidate":   authz.DDL,
	"KafkaConnectorSave":       authz.DDL,
	"KafkaConnectorAction":     authz.DDL,
	"KafkaKsqlInfo":            authz.Browse,
	"KafkaKsql":                authz.Query, // DDL unless every statement only reads: ksqlFunction
	"KafkaKsqlStream":          authz.Query,
	"KafkaKsqlTerminate":       authz.DDL,
	"KafkaRedpanda":            authz.Browse,
	"KafkaTransformDelete":     authz.DDL,
	"KafkaDebugBundleStart":    authz.DDL,
	"KafkaDebugBundleDownload": authz.DDL,

	"BrokerTail":         authz.Browse,
	"BrokerTailMessages": authz.Browse,
	"BrokerUntail":       authz.Browse,

	"NATSAccount":        authz.Browse,
	"NATSStreams":        authz.Browse,
	"NATSStream":         authz.Browse,
	"NATSRead":           authz.Browse,
	"NATSConsumers":      authz.Browse,
	"NATSBuckets":        authz.Browse,
	"NATSKeys":           authz.Browse,
	"NATSEntry":          authz.Browse,
	"NATSSaveStream":     authz.Write,
	"NATSDeleteStream":   authz.Write,
	"NATSPurgeStream":    authz.Write,
	"NATSDeleteMsg":      authz.Write,
	"NATSSaveConsumer":   authz.Write,
	"NATSDeleteConsumer": authz.Write,
	"NATSSaveBucket":     authz.Write,
	"NATSDeleteBucket":   authz.Write,
	"NATSPut":            authz.Write,
	"NATSDeleteKey":      authz.Write,
	"NATSPublish":        authz.Write,
	"NATSRequest":        authz.Write,

	"RabbitOverview":        authz.Browse,
	"RabbitQueues":          authz.Browse,
	"RabbitQueue":           authz.Browse,
	"RabbitGet":             authz.Browse,
	"RabbitExchanges":       authz.Browse,
	"RabbitExchange":        authz.Browse,
	"RabbitConnections":     authz.Browse,
	"RabbitSaveQueue":       authz.Write,
	"RabbitDeleteQueue":     authz.Write,
	"RabbitPurgeQueue":      authz.Write,
	"RabbitSaveExchange":    authz.Write,
	"RabbitDeleteExchange":  authz.Write,
	"RabbitBind":            authz.Write,
	"RabbitUnbind":          authz.Write,
	"RabbitCloseConnection": authz.Write,
	"RabbitPublish":         authz.Write,
}

// API-BROKER-OP: POST /api/broker/{op}
func (a *API) brokerOp(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	op := r.PathValue("op")
	fn, known := brokerOps[op]
	if !known {
		writeError(w, http.StatusNotFound, "unknown broker operation "+op)
		return
	}
	var raw map[string]json.RawMessage
	if !readJSON(w, r, &raw) {
		return
	}
	if op == "KafkaKsql" {
		fn = ksqlFunction(raw) // US-P111.7.1/AC6: what the statements need
	}
	var base struct {
		Connection string `json:"connection"`
	}
	if err := remarshal(raw, &base); err != nil || base.Connection == "" {
		writeError(w, http.StatusBadRequest, "a request needs the connection")
		return
	}
	d, ok := a.authorizeConnection(w, r, s, base.Connection, "", fn, "")
	if !ok {
		return
	}
	id, prof := base.Connection, d.Profile
	ctx := r.Context()
	switch op {
	case "BrokerOpen":
		brokerCall(w, func() (broker.Info, error) { return a.brokers.Open(ctx, id, prof) })
	case "BrokerClose":
		a.brokers.Close(id)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	case "KafkaTopics":
		brokerCall(w, func() ([]broker.Topic, error) { return a.brokers.KafkaTopics(ctx, id, prof) })
	case "KafkaTopic":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecode(w, raw, &in, func() (broker.TopicInfo, error) { return a.brokers.KafkaTopic(ctx, id, prof, in.Name) })
	case "KafkaCreateTopic":
		var in struct {
			Req broker.CreateTopicReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaCreateTopic(ctx, id, prof, in.Req) })
	case "KafkaDeleteTopic":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaDeleteTopic(ctx, id, prof, in.Name) })
	case "KafkaAddPartitions":
		var in struct {
			Name string `json:"name"`
			Add  int    `json:"add"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaAddPartitions(ctx, id, prof, in.Name, in.Add) })
	case "KafkaSetTopicConfig":
		var in struct {
			Topic string  `json:"topic"`
			Key   string  `json:"key"`
			Value *string `json:"value"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaSetTopicConfig(ctx, id, prof, in.Topic, in.Key, in.Value) })
	case "KafkaPurgeTopic":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaPurgeTopic(ctx, id, prof, in.Name) })
	case "KafkaGroups":
		brokerCall(w, func() ([]broker.Group, error) { return a.brokers.KafkaGroups(ctx, id, prof) })
	case "KafkaGroup":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecode(w, raw, &in, func() (broker.GroupInfo, error) { return a.brokers.KafkaGroup(ctx, id, prof, in.Name) })
	case "KafkaDeleteGroup":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaDeleteGroup(ctx, id, prof, in.Name) })
	case "KafkaResetOffsets":
		var in struct {
			Req broker.ResetReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaResetOffsets(ctx, id, prof, in.Req) })
	case "KafkaEditOffsets":
		var in struct {
			Req broker.EditOffsetsReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.OffsetPlan, error) { return a.brokers.KafkaEditOffsets(ctx, id, prof, in.Req) })
	case "KafkaDeleteOffsets":
		var in struct {
			Req broker.DeleteOffsetsReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaDeleteOffsets(ctx, id, prof, in.Req) })
	case "KafkaTopicGroups":
		var in struct {
			Topic string `json:"topic"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.TopicGroup, error) { return a.brokers.KafkaTopicGroups(ctx, id, prof, in.Topic) })

	case "KafkaCluster":
		brokerCall(w, func() (broker.ClusterInfo, error) { return a.brokers.KafkaCluster(ctx, id, prof) })
	case "KafkaBroker":
		var in struct {
			Broker int32 `json:"broker"`
		}
		brokerDecode(w, raw, &in, func() (broker.KafkaBroker, error) { return a.brokers.KafkaBroker(ctx, id, prof, in.Broker) })
	case "KafkaSetBrokerConfig":
		var in struct {
			Broker int32   `json:"broker"`
			Key    string  `json:"key"`
			Value  *string `json:"value"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaSetBrokerConfig(ctx, id, prof, in.Broker, in.Key, in.Value) })
	case "KafkaSetTopicConfigs":
		var in struct {
			Topic string             `json:"topic"`
			Set   map[string]*string `json:"set"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaSetTopicConfigs(ctx, id, prof, in.Topic, in.Set) })
	case "KafkaReassign":
		var in struct {
			Req broker.ReassignReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.PartitionMove, error) { return a.brokers.KafkaReassign(ctx, id, prof, in.Req) })
	case "KafkaReassignments":
		var in struct {
			Topic string `json:"topic"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.Reassignment, error) { return a.brokers.KafkaReassignments(ctx, id, prof, in.Topic) })
	case "KafkaCancelReassign":
		var in struct {
			Topic      string  `json:"topic"`
			Partitions []int32 `json:"partitions"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaCancelReassign(ctx, id, prof, in.Topic, in.Partitions) })
	case "KafkaElectLeaders":
		var in struct {
			Topic string `json:"topic"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.Election, error) { return a.brokers.KafkaElectLeaders(ctx, id, prof, in.Topic) })
	case "KafkaCloneTopic":
		var in struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaCloneTopic(ctx, id, prof, in.From, in.To) })
	case "KafkaRecreateTopic":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaRecreateTopic(ctx, id, prof, in.Name) })
	case "KafkaTopicNote":
		var in struct {
			Topic string `json:"topic"`
		}
		brokerDecode(w, raw, &in, func() (map[string]string, error) {
			note, _, err := a.st.Setting(ctx, topicNoteKey(id, in.Topic))
			return map[string]string{"note": note}, err
		})
	case "KafkaSaveTopicNote":
		var in struct {
			Topic string `json:"topic"`
			Note  string `json:"note"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.saveTopicNote(ctx, id, in.Topic, in.Note) })
	case "KafkaMetrics":
		var in struct {
			Req broker.MetricsReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.MetricsRes, error) { return a.brokers.KafkaMetrics(ctx, id, prof, in.Req) })

	case "KafkaACLs":
		var in struct {
			Filter broker.ACLFilter `json:"filter"`
		}
		brokerDecode(w, raw, &in, func() (broker.ACLList, error) { return a.brokers.KafkaACLs(ctx, id, prof, in.Filter) })
	case "KafkaTopicACLs":
		var in struct {
			Topic string `json:"topic"`
		}
		brokerDecode(w, raw, &in, func() (broker.ACLList, error) { return a.brokers.KafkaTopicACLs(ctx, id, prof, in.Topic) })
	case "KafkaCreateACL":
		var in struct {
			ACL broker.ACL `json:"acl"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaCreateACL(ctx, id, prof, in.ACL) })
	case "KafkaDeleteACL":
		var in struct {
			ACL broker.ACL `json:"acl"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaDeleteACL(ctx, id, prof, in.ACL) })
	case "KafkaScramUsers":
		brokerCall(w, func() ([]broker.ScramUser, error) { return a.brokers.KafkaScramUsers(ctx, id, prof) })
	case "KafkaScramSave": // the password goes to the broker only: the audit row has no statement (AC2)
		var in struct {
			Req broker.ScramReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaScramSave(ctx, id, prof, in.Req) })
	case "KafkaScramDelete":
		var in struct {
			User      string `json:"user"`
			Mechanism string `json:"mechanism"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaScramDelete(ctx, id, prof, in.User, in.Mechanism) })
	case "KafkaQuotas":
		brokerCall(w, func() ([]broker.Quota, error) { return a.brokers.KafkaQuotas(ctx, id, prof) })
	case "KafkaSetQuota":
		var in struct {
			Req broker.QuotaReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaSetQuota(ctx, id, prof, in.Req) })
	case "KafkaDeleteQuota":
		var in struct {
			Entity []broker.QuotaEntity `json:"entity"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaDeleteQuota(ctx, id, prof, in.Entity) })

	case "KafkaPublish":
		var in struct {
			Req broker.PublishReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.Message, error) { return a.brokers.KafkaPublish(ctx, id, prof, in.Req) })
	case "KafkaRead":
		var in struct {
			Req broker.ReadReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.ReadRes, error) { return a.brokers.KafkaRead(ctx, id, prof, in.Req) })

	case "KafkaSchemas":
		brokerCall(w, func() (broker.SchemaList, error) { return a.brokers.KafkaSchemas(ctx, id, prof) })
	case "KafkaSchemaSubject":
		var in struct {
			Subject string `json:"subject"`
		}
		brokerDecode(w, raw, &in, func() (broker.SchemaSubjectInfo, error) {
			return a.brokers.KafkaSchemaSubject(ctx, id, prof, in.Subject)
		})
	case "KafkaSchemaCreate":
		var in struct {
			Req broker.SchemaCreateReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.SchemaVersion, error) { return a.brokers.KafkaSchemaCreate(ctx, id, prof, in.Req) })
	case "KafkaSchemaDelete":
		var in struct {
			Req broker.SchemaDeleteReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.KafkaSchemaDelete(ctx, id, prof, in.Req) })
	case "KafkaSchemaSetCompat":
		var in struct {
			Subject string `json:"subject"`
			Level   string `json:"level"`
		}
		brokerDecode(w, raw, &in, func() (map[string]string, error) {
			level, err := a.brokers.KafkaSchemaSetCompat(ctx, id, prof, in.Subject, in.Level)
			return map[string]string{"level": level}, err
		})
	case "KafkaSerdeConfig":
		brokerCall(w, func() (broker.SerdeConfig, error) { return a.brokers.KafkaSerdeConfig(ctx, id) })
	case "KafkaSerdeConfigSave":
		var in struct {
			Cfg broker.SerdeConfig `json:"cfg"`
		}
		brokerDecode(w, raw, &in, func() (broker.SerdeConfig, error) { return a.brokers.KafkaSaveSerdeConfig(ctx, id, in.Cfg) })

	case "KafkaScan":
		var in struct {
			Req broker.ScanReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (map[string]string, error) {
			t, err := a.brokers.KafkaScan(ctx, id, prof, in.Req)
			return map[string]string{"tail": t}, err
		})
	case "KafkaExport":
		a.kafkaExport(w, r, s, raw, id, prof)
	case "KafkaDeleteRecords":
		var in struct {
			Req broker.DeleteRecordsReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (map[string]int64, error) {
			start, err := a.brokers.KafkaDeleteRecords(ctx, id, prof, in.Req)
			return map[string]int64{"start": start}, err
		})

	case "KafkaConnectClusters", "KafkaConnector", "KafkaConnectPlugins", "KafkaConnectorValidate", "KafkaConnectorSave", "KafkaConnectorAction",
		"KafkaKsqlInfo", "KafkaKsql", "KafkaKsqlStream", "KafkaKsqlTerminate",
		"KafkaRedpanda", "KafkaTransformDelete", "KafkaDebugBundleStart", "KafkaDebugBundleDownload":
		a.kafkaServiceOp(w, r, s, op, raw, id, prof) // US-P111.7.1: broker_services.go

	case "BrokerTail":
		var in struct {
			Req broker.TailReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (map[string]string, error) {
			t, err := a.brokers.Tail(ctx, id, prof, in.Req)
			return map[string]string{"tail": t}, err
		})
	case "BrokerTailMessages":
		var in struct {
			Tail  string `json:"tail"`
			After int64  `json:"after"`
		}
		brokerDecode(w, raw, &in, func() (broker.TailState, error) { return a.brokers.TailMessages(id, in.Tail, in.After), nil })
	case "BrokerUntail":
		var in struct {
			Tail string `json:"tail"`
		}
		brokerDecodeOk(w, raw, &in, func() error { a.brokers.Untail(id, in.Tail); return nil })

	case "NATSAccount":
		brokerCall(w, func() (broker.NATSAccount, error) { return a.brokers.NATSAccount(ctx, id, prof) })
	case "NATSStreams":
		brokerCall(w, func() ([]broker.NATSStream, error) { return a.brokers.NATSStreams(ctx, id, prof) })
	case "NATSStream":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecode(w, raw, &in, func() (broker.NATSStream, error) { return a.brokers.NATSStream(ctx, id, prof, in.Name) })
	case "NATSSaveStream":
		var in struct {
			Stream broker.NATSStream `json:"stream"`
			Create bool              `json:"create"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSSaveStream(ctx, id, prof, in.Stream, in.Create) })
	case "NATSDeleteStream":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSDeleteStream(ctx, id, prof, in.Name) })
	case "NATSPurgeStream":
		var in struct {
			Name    string `json:"name"`
			Subject string `json:"subject"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSPurgeStream(ctx, id, prof, in.Name, in.Subject) })
	case "NATSRead":
		var in struct {
			Req broker.NATSReadReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.ReadRes, error) { return a.brokers.NATSRead(ctx, id, prof, in.Req) })
	case "NATSDeleteMsg":
		var in struct {
			Stream string `json:"stream"`
			Seq    uint64 `json:"seq"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSDeleteMsg(ctx, id, prof, in.Stream, in.Seq) })
	case "NATSConsumers":
		var in struct {
			Stream string `json:"stream"`
		}
		brokerDecode(w, raw, &in, func() ([]broker.NATSConsumer, error) { return a.brokers.NATSConsumers(ctx, id, prof, in.Stream) })
	case "NATSSaveConsumer":
		var in struct {
			Stream   string              `json:"stream"`
			Consumer broker.NATSConsumer `json:"consumer"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSSaveConsumer(ctx, id, prof, in.Stream, in.Consumer) })
	case "NATSDeleteConsumer":
		var in struct {
			Stream string `json:"stream"`
			Name   string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSDeleteConsumer(ctx, id, prof, in.Stream, in.Name) })
	case "NATSBuckets":
		brokerCall(w, func() ([]broker.NATSBucket, error) { return a.brokers.NATSBuckets(ctx, id, prof) })
	case "NATSSaveBucket":
		var in struct {
			Bucket broker.NATSBucket `json:"bucket"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSSaveBucket(ctx, id, prof, in.Bucket) })
	case "NATSDeleteBucket":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSDeleteBucket(ctx, id, prof, in.Name) })
	case "NATSKeys":
		var in struct {
			Bucket string `json:"bucket"`
		}
		brokerDecode(w, raw, &in, func() (broker.NATSKeys, error) { return a.brokers.NATSKeys(ctx, id, prof, in.Bucket) })
	case "NATSEntry":
		var in struct {
			Bucket string `json:"bucket"`
			Key    string `json:"key"`
		}
		brokerDecode(w, raw, &in, func() (broker.NATSEntryRes, error) { return a.brokers.NATSEntry(ctx, id, prof, in.Bucket, in.Key) })
	case "NATSPut":
		var in struct {
			Bucket string `json:"bucket"`
			Key    string `json:"key"`
			Value  string `json:"value"`
			Bin    bool   `json:"bin"`
		}
		brokerDecode(w, raw, &in, func() (map[string]uint64, error) {
			rev, err := a.brokers.NATSPut(ctx, id, prof, in.Bucket, in.Key, in.Value, in.Bin)
			return map[string]uint64{"revision": rev}, err
		})
	case "NATSDeleteKey":
		var in struct {
			Bucket string `json:"bucket"`
			Key    string `json:"key"`
			Purge  bool   `json:"purge"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.NATSDeleteKey(ctx, id, prof, in.Bucket, in.Key, in.Purge) })
	case "NATSPublish":
		var in struct {
			Req broker.NATSPublishReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.Message, error) { return a.brokers.NATSPublish(ctx, id, prof, in.Req) })
	case "NATSRequest":
		var in struct {
			Req broker.NATSPublishReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.NATSReply, error) { return a.brokers.NATSRequest(ctx, id, prof, in.Req) })

	case "RabbitOverview":
		brokerCall(w, func() (broker.RabbitOverview, error) { return a.brokers.RabbitOverview(ctx, id, prof) })
	case "RabbitQueues":
		brokerCall(w, func() ([]broker.RabbitQueue, error) { return a.brokers.RabbitQueues(ctx, id, prof) })
	case "RabbitQueue":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecode(w, raw, &in, func() (broker.RabbitQueueInfo, error) { return a.brokers.RabbitQueue(ctx, id, prof, in.Name) })
	case "RabbitSaveQueue":
		var in struct {
			Req broker.RabbitQueueReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitSaveQueue(ctx, id, prof, in.Req) })
	case "RabbitDeleteQueue":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitDeleteQueue(ctx, id, prof, in.Name) })
	case "RabbitPurgeQueue":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitPurgeQueue(ctx, id, prof, in.Name) })
	case "RabbitGet":
		var in struct {
			Req broker.RabbitGetReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.ReadRes, error) { return a.brokers.RabbitGet(ctx, id, prof, in.Req) })
	case "RabbitExchanges":
		brokerCall(w, func() ([]broker.RabbitExchange, error) { return a.brokers.RabbitExchanges(ctx, id, prof) })
	case "RabbitExchange":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecode(w, raw, &in, func() (broker.RabbitExchangeInfo, error) { return a.brokers.RabbitExchange(ctx, id, prof, in.Name) })
	case "RabbitSaveExchange":
		var in struct {
			Req broker.RabbitExchangeReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitSaveExchange(ctx, id, prof, in.Req) })
	case "RabbitDeleteExchange":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitDeleteExchange(ctx, id, prof, in.Name) })
	case "RabbitBind":
		var in struct {
			Binding broker.RabbitBinding `json:"binding"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitBind(ctx, id, prof, in.Binding) })
	case "RabbitUnbind":
		var in struct {
			Binding broker.RabbitBinding `json:"binding"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitUnbind(ctx, id, prof, in.Binding) })
	case "RabbitConnections":
		brokerCall(w, func() ([]broker.RabbitConnection, error) { return a.brokers.RabbitConnections(ctx, id, prof) })
	case "RabbitCloseConnection":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, func() error { return a.brokers.RabbitCloseConnection(ctx, id, prof, in.Name) })
	case "RabbitPublish":
		var in struct {
			Req broker.RabbitPublishReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (broker.Message, error) { return a.brokers.RabbitPublish(ctx, id, prof, in.Req) })
	}
}

// API-BROKER-TEST: POST /api/broker/test — an admin tries a connection being
// edited (a saved one without a new password uses the stored secret).
func (a *API) brokerTest(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in struct {
		Connection string  `json:"connection"`
		Driver     string  `json:"driver"`
		Host       string  `json:"host"`
		Port       int     `json:"port"`
		Database   string  `json:"database"`
		Params     string  `json:"params"`
		User       string  `json:"user"`
		Password   *string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var c conn.Connection
	if in.Connection != "" {
		saved, err := a.connections.Get(r.Context(), in.Connection)
		if err != nil {
			a.connectionError(w, err)
			return
		}
		c = saved
	}
	if in.Driver != "" {
		c.Driver = in.Driver
	}
	if in.Host != "" || c.Driver == "" {
		c.Host = in.Host
	}
	if in.Port != 0 {
		c.Port = in.Port
	}
	if in.Database != "" {
		c.Database = in.Database
	}
	if in.Params != "" {
		if c.Driver == conn.BrokerKafka && in.Connection != "" {
			in.Params = brokerc.KeepSecrets(in.Params, c.Params) // the form has them without their secrets
		}
		c.Params = in.Params
	}
	if len(c.Profiles) == 0 {
		c.Profiles = []conn.Profile{{Name: "test"}}
	}
	p := c.Profiles[0]
	if in.User != "" {
		p.User = in.User
	}
	if in.Password != nil {
		p.Secret = *in.Password
	}
	brokerCall(w, func() (broker.Info, error) { return a.brokers.Test(r.Context(), c, p) })
}

// kafkaExport (US-P111.3.1 AC5): the messages go into a result file of the
// user, downloaded through API-FILE-DOWNLOAD within the hour — the only
// messages the server keeps on disk (NFR-P111.5).
func (a *API) kafkaExport(w http.ResponseWriter, r *http.Request, s sessionCtx, raw map[string]json.RawMessage, id, prof string) {
	var in struct {
		Req broker.ExportReq `json:"req"`
	}
	if err := remarshal(raw, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	ext := ".json"
	if in.Req.Format == brokerc.ExportCSV {
		ext = ".csv"
	}
	pending, err := a.files.Result(s.user.ID, "kafka-"+stamp()+ext)
	if err != nil {
		a.internal(w, "create export file", err)
		return
	}
	kept := false
	defer func() {
		if !kept {
			a.files.Discard(pending)
		}
	}()
	f, err := os.OpenFile(pending.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		a.internal(w, "create export file", err)
		return
	}
	res, err := a.brokers.KafkaExport(r.Context(), id, prof, in.Req, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error()) // not 502: see brokerCall
		return
	}
	file, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store export file", err)
		return
	}
	kept = true
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(res.Messages)
		rec.SetDB(id, "", string(authz.Export), prof, fileNote("kafka export", file, res.Messages))
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": res.Messages, "scan": res.Scan, "fileId": file.ID, "file": file})
}

// remarshal turns the decoded body back into v (each operation decodes the
// fields it takes).
// A topic's markdown note (US-P111.5.1/AC6) is a server setting, by
// connection and topic.
const maxTopicNote = 64 << 10

func topicNoteKey(connection, topic string) string {
	return "kafka.topic-note:" + connection + ":" + topic
}

func (a *API) saveTopicNote(ctx context.Context, connection, topic, note string) error {
	if strings.TrimSpace(topic) == "" {
		return errors.New("name the topic")
	}
	if len(note) > maxTopicNote {
		return fmt.Errorf("the note is %d KB, at most %d KB", len(note)>>10, maxTopicNote>>10)
	}
	return a.st.SetSetting(ctx, topicNoteKey(connection, topic), note)
}

func remarshal(raw map[string]json.RawMessage, v any) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// brokerCall answers a result, or why it failed. A failure is a 400 like a
// database error (dbError), never a 502: a proxy in front (Cloudflare) answers
// an origin's 502 with its own page and the reason never reaches the screen.
func brokerCall[T any](w http.ResponseWriter, run func() (T, error)) {
	v, err := run()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// brokerDecode decodes the operation's fields, then answers a result.
func brokerDecode[T any](w http.ResponseWriter, raw map[string]json.RawMessage, in any, run func() (T, error)) {
	if err := remarshal(raw, in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	brokerCall(w, run)
}

// brokerDecodeOk decodes the operation's fields, then runs it.
func brokerDecodeOk(w http.ResponseWriter, raw map[string]json.RawMessage, in any, run func() error) {
	if err := remarshal(raw, in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := run(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error()) // not 502: see brokerCall
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
