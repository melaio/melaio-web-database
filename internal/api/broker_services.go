// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/pkgs/brokerc"
)

// US-P111.7.1 over API-BROKER-OP: a Kafka connection's Kafka Connect
// clusters (SCR-KAFKA-CONNECT), its ksqlDB (SCR-KAFKA-KSQLDB) and its
// Redpanda Admin API. They talk to the services the connection names, its
// brokers unopened, but for a ksqlDB stream: kept like a live tail of the
// open connection (BrokerTailMessages, BrokerUntail).

// ksqlFunction is what a ksqlDB statement needs (AC6): Query when every
// statement only reads (SELECT, SHOW, DESCRIBE, LIST, PRINT), else DDL.
func ksqlFunction(raw map[string]json.RawMessage) authz.Function {
	var in struct {
		Req brokerc.KsqlReq `json:"req"`
	}
	if remarshal(raw, &in) == nil && brokerc.KsqlReadOnly(in.Req.SQL) {
		return authz.Query
	}
	return authz.DDL
}

// onSpec runs run on the connection's Kafka spec.
func onSpec[T any](spec func() (brokerc.Spec, error), run func(brokerc.Spec) (T, error)) func() (T, error) {
	return func() (T, error) {
		sp, err := spec()
		if err != nil {
			var zero T
			return zero, err
		}
		return run(sp)
	}
}

func onSpecOk(spec func() (brokerc.Spec, error), run func(brokerc.Spec) error) func() error {
	return func() error {
		sp, err := spec()
		if err != nil {
			return err
		}
		return run(sp)
	}
}

func (a *API) kafkaServiceOp(w http.ResponseWriter, r *http.Request, s sessionCtx, op string, raw map[string]json.RawMessage, id, prof string) {
	ctx := r.Context()
	spec := func() (brokerc.Spec, error) { return a.brokers.KafkaSpec(ctx, id, prof) }
	switch op {
	case "KafkaConnectClusters":
		brokerCall(w, onSpec(spec, func(sp brokerc.Spec) ([]brokerc.ConnectCluster, error) { return brokerc.ConnectClusters(ctx, sp) }))
	case "KafkaConnector":
		var in struct {
			Cluster string `json:"cluster"`
			Name    string `json:"name"`
		}
		brokerDecode(w, raw, &in, onSpec(spec, func(sp brokerc.Spec) (brokerc.ConnectorInfo, error) {
			return brokerc.ConnectorOf(ctx, sp, in.Cluster, in.Name)
		}))
	case "KafkaConnectPlugins":
		var in struct {
			Cluster string `json:"cluster"`
		}
		brokerDecode(w, raw, &in, onSpec(spec, func(sp brokerc.Spec) ([]brokerc.ConnectPlugin, error) {
			return brokerc.ConnectPlugins(ctx, sp, in.Cluster)
		}))
	case "KafkaConnectorValidate", "KafkaConnectorSave":
		var in struct {
			Req brokerc.ConnectorSaveReq `json:"req"`
		}
		save := op == "KafkaConnectorSave"
		brokerDecode(w, raw, &in, onSpec(spec, func(sp brokerc.Spec) (brokerc.ConnectValidation, error) {
			if save {
				return brokerc.SaveConnector(ctx, sp, in.Req)
			}
			return brokerc.ValidateConnector(ctx, sp, in.Req)
		}))
	case "KafkaConnectorAction":
		var in struct {
			Req brokerc.ConnectActionReq `json:"req"`
		}
		brokerDecodeOk(w, raw, &in, onSpecOk(spec, func(sp brokerc.Spec) error { return brokerc.ConnectorAction(ctx, sp, in.Req) }))
	case "KafkaKsqlInfo":
		brokerCall(w, onSpec(spec, func(sp brokerc.Spec) (brokerc.KsqlLists, error) { return brokerc.KsqlInfo(ctx, sp) }))
	case "KafkaKsql":
		var in struct {
			Req brokerc.KsqlReq `json:"req"`
		}
		brokerDecode(w, raw, &in, onSpec(spec, func(sp brokerc.Spec) ([]brokerc.KsqlResult, error) { return brokerc.KsqlRun(ctx, sp, in.Req) }))
	case "KafkaKsqlStream":
		var in struct {
			Req brokerc.KsqlReq `json:"req"`
		}
		brokerDecode(w, raw, &in, func() (brokerc.KsqlStarted, error) { return a.brokers.KafkaKsqlStream(ctx, id, prof, in.Req) })
	case "KafkaKsqlTerminate":
		var in struct {
			Query string `json:"query"`
		}
		brokerDecodeOk(w, raw, &in, onSpecOk(spec, func(sp brokerc.Spec) error { return brokerc.KsqlTerminate(ctx, sp, in.Query) }))
	case "KafkaRedpanda":
		brokerCall(w, onSpec(spec, func(sp brokerc.Spec) (brokerc.RedpandaState, error) { return brokerc.RedpandaOf(ctx, sp) }))
	case "KafkaTransformDelete":
		var in struct {
			Name string `json:"name"`
		}
		brokerDecodeOk(w, raw, &in, onSpecOk(spec, func(sp brokerc.Spec) error { return brokerc.DeleteTransform(ctx, sp, in.Name) }))
	case "KafkaDebugBundleStart":
		brokerCall(w, onSpec(spec, func(sp brokerc.Spec) (brokerc.DebugBundle, error) { return brokerc.StartDebugBundle(ctx, sp) }))
	case "KafkaDebugBundleDownload":
		a.debugBundleDownload(ctx, w, s, raw, id, prof)
	}
}

// debugBundleDownload (AC4): the bundle goes into a result file of the user,
// downloaded through API-FILE-DOWNLOAD within the hour, like an export.
func (a *API) debugBundleDownload(ctx context.Context, w http.ResponseWriter, s sessionCtx, raw map[string]json.RawMessage, id, prof string) {
	var in struct {
		Filename string `json:"filename"`
	}
	if err := remarshal(raw, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	sp, err := a.brokers.KafkaSpec(ctx, id, prof)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pending, err := a.files.Result(s.user.ID, "redpanda-debug-bundle-"+stamp()+".zip")
	if err != nil {
		a.internal(w, "create debug bundle file", err)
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
		a.internal(w, "create debug bundle file", err)
		return
	}
	_, err = brokerc.DownloadDebugBundle(ctx, sp, in.Filename, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error()) // not 502: see brokerCall
		return
	}
	file, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store debug bundle file", err)
		return
	}
	kept = true
	if rec, ok := audit.From(ctx); ok {
		rec.SetDB(id, "", string(authz.DDL), prof, fileNote("redpanda debug bundle", file, 0))
	}
	writeJSON(w, http.StatusOK, map[string]any{"fileId": file.ID, "file": file})
}
