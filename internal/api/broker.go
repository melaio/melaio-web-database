// SPDX-License-Identifier: AGPL-3.0-only

// Message brokers on the Database screen: a broker connection (Kafka, NATS,
// RabbitMQ) is browsed like a database server — its topics, streams and
// queues, the messages in them, publishing and live tails.
//
// One endpoint carries every operation (API-BROKER-OP), named after the
// client method it serves; each names the authz function it needs, and the
// connection's grant picks the profile it opens with.
package api

import (
	"encoding/json"
	"net/http"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/broker"
	"github.com/melaio/melaio-web-db/internal/conn"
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

// remarshal turns the decoded body back into v (each operation decodes the
// fields it takes).
func remarshal(raw map[string]json.RawMessage, v any) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// brokerCall answers a result, or why it failed.
func brokerCall[T any](w http.ResponseWriter, run func() (T, error)) {
	v, err := run()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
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
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
