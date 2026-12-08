package brokerc

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kafka Connect (US-P111.7.1/AC1–AC2, SCR-KAFKA-CONNECT): the connectors of
// every Connect cluster the connection names (connect.N.*), over Connect's
// REST API. Every call is bounded by serviceTimeout, and a cluster that
// doesn't answer is named without hiding the others (AC5).

// ConnectHidden stands for a sensitive config value (AC1, NFR-P111.4). A
// config saved with it keeps the value the connector has.
const ConnectHidden = "******"

// sensitiveConfig matches the config keys whose values are hidden.
var sensitiveConfig = regexp.MustCompile(`(?i)(password|passwd|secret|token|credential|jaas\.config|api[._-]?key|private[._-]?key|access[._-]?key|keystore\.key)`)

// ErrNoConnect is a Connect call on a connection that names no Connect cluster.
var ErrNoConnect = errors.New("this connection names no Kafka Connect cluster: add one in the connection's Kafka Connect section")

// ConnectCluster is a Connect cluster and its connectors. Error: why they
// couldn't be listed (the other clusters still are).
type ConnectCluster struct {
	Name       string      `json:"name"` // connect.N.name, else its URL
	URL        string      `json:"url"`
	Error      string      `json:"error,omitempty"`
	Connectors []Connector `json:"connectors"`
}

// Connector is a connector with its state and its tasks'. Trace: the error a
// failed one stopped on (ConnectorOf only).
type Connector struct {
	Name   string        `json:"name"`
	Type   string        `json:"type"`   // source or sink
	Plugin string        `json:"plugin"` // connector.class
	State  string        `json:"state"`  // RUNNING, PAUSED, STOPPED, FAILED, UNASSIGNED, RESTARTING
	Worker string        `json:"worker,omitempty"`
	Trace  string        `json:"trace,omitempty"`
	Tasks  []ConnectTask `json:"tasks"`
}

// ConnectTask is one of a connector's tasks.
type ConnectTask struct {
	ID     int    `json:"id"`
	State  string `json:"state"`
	Worker string `json:"worker,omitempty"`
	Trace  string `json:"trace,omitempty"`
}

// ConnectorInfo is a connector with its config, sensitive values hidden.
type ConnectorInfo struct {
	Connector
	Cluster string            `json:"cluster"`
	Config  map[string]string `json:"config"`
}

// ConnectPlugin is a connector plugin the cluster has.
type ConnectPlugin struct {
	Class   string `json:"class"`
	Type    string `json:"type"`
	Version string `json:"version,omitempty"`
}

// ConnectorSaveReq creates a connector (Create) or replaces its config.
type ConnectorSaveReq struct {
	Cluster string            `json:"cluster"`
	Name    string            `json:"name"`
	Create  bool              `json:"create,omitempty"`
	Config  map[string]string `json:"config"`
}

// ConnectValidation is what Connect's validate found wrong, by config key
// (AC2); Saved when the config was saved too.
type ConnectValidation struct {
	ErrorCount int                 `json:"errorCount"`
	Errors     map[string][]string `json:"errors"`
	Saved      bool                `json:"saved,omitempty"`
}

// ConnectActionReq is what to do to a connector: pause, resume, restart
// (with its tasks), restart-task (Task) or delete.
type ConnectActionReq struct {
	Cluster string `json:"cluster"`
	Name    string `json:"name"`
	Action  string `json:"action"`
	Task    int    `json:"task,omitempty"`
}

// clusterName is how a Connect cluster is named: its name, else its URL.
func clusterName(sv Service) string {
	if sv.Name != "" {
		return sv.Name
	}
	return sv.URL
}

func connectClusters(s Spec) ([]Service, error) {
	svcs, err := s.Services()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(svcs, func(sv Service) bool { return sv.Kind != KafkaConnect }), nil
}

// connectOf is the Connect cluster named cluster ("": the only one).
func connectOf(s Spec, cluster string) (Service, error) {
	all, err := connectClusters(s)
	if err != nil {
		return Service{}, err
	}
	if len(all) == 0 {
		return Service{}, ErrNoConnect
	}
	for _, sv := range all {
		if clusterName(sv) == cluster {
			return sv, nil
		}
	}
	if cluster == "" && len(all) == 1 {
		return all[0], nil
	}
	return Service{}, fmt.Errorf("this connection names no Kafka Connect cluster %q", cluster)
}

func connectorPath(name string, rest ...string) string {
	return "/connectors/" + url.PathEscape(name) + strings.Join(rest, "")
}

// connectStatus is Connect's status of a connector; connectInfo its info.
type connectStatus struct {
	Type      string `json:"type"`
	Connector struct {
		State  string `json:"state"`
		Worker string `json:"worker_id"`
		Trace  string `json:"trace"`
	} `json:"connector"`
	Tasks []struct {
		ID     int    `json:"id"`
		State  string `json:"state"`
		Worker string `json:"worker_id"`
		Trace  string `json:"trace"`
	} `json:"tasks"`
}

type connectInfo struct {
	Type   string            `json:"type"`
	Config map[string]string `json:"config"`
}

func connectorOf(name string, info connectInfo, st connectStatus, traces bool) Connector {
	c := Connector{Name: name, Type: info.Type, Plugin: info.Config["connector.class"], State: st.Connector.State, Worker: st.Connector.Worker, Tasks: []ConnectTask{}}
	if c.Type == "" {
		c.Type = st.Type
	}
	if traces {
		c.Trace = st.Connector.Trace
	}
	for _, t := range st.Tasks {
		task := ConnectTask{ID: t.ID, State: t.State, Worker: t.Worker}
		if traces {
			task.Trace = t.Trace
		}
		c.Tasks = append(c.Tasks, task)
	}
	slices.SortFunc(c.Tasks, func(a, b ConnectTask) int { return a.ID - b.ID })
	return c
}

// hideConfig is cfg with its sensitive values as ConnectHidden.
func hideConfig(cfg map[string]string) map[string]string {
	out := make(map[string]string, len(cfg))
	for k, v := range cfg {
		if v != "" && sensitiveConfig.MatchString(k) {
			v = ConnectHidden
		}
		out[k] = v
	}
	return out
}

// ConnectClusters lists the connectors of every Connect cluster, all at once:
// their type, plugin, state and tasks (AC1). One that fails says why in its
// Error, and the others still list (AC5).
func ConnectClusters(ctx context.Context, s Spec) ([]ConnectCluster, error) {
	all, err := connectClusters(s)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectCluster, len(all))
	var wg sync.WaitGroup
	for i, sv := range all {
		wg.Go(func() {
			c := ConnectCluster{Name: clusterName(sv), URL: sv.URL, Connectors: []Connector{}}
			if cs, err := listConnectors(ctx, sv); err != nil {
				c.Error = err.Error()
			} else {
				c.Connectors = cs
			}
			out[i] = c
		})
	}
	wg.Wait()
	return out, nil
}

func listConnectors(ctx context.Context, sv Service) ([]Connector, error) {
	var m map[string]struct {
		Info   connectInfo   `json:"info"`
		Status connectStatus `json:"status"`
	}
	if err := sv.call(ctx, http.MethodGet, "/connectors?expand=info&expand=status", nil, &m); err != nil {
		return nil, err
	}
	out := make([]Connector, 0, len(m))
	for name, x := range m {
		out = append(out, connectorOf(name, x.Info, x.Status, false))
	}
	slices.SortFunc(out, func(a, b Connector) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// ConnectorOf is a connector with its config, sensitive values hidden, and
// its tasks with their traces (AC1).
func ConnectorOf(ctx context.Context, s Spec, cluster, name string) (ConnectorInfo, error) {
	sv, err := connectOf(s, cluster)
	if err != nil {
		return ConnectorInfo{}, err
	}
	var info connectInfo
	if err := sv.call(ctx, http.MethodGet, connectorPath(name), nil, &info); err != nil {
		return ConnectorInfo{}, err
	}
	var st connectStatus
	if err := sv.call(ctx, http.MethodGet, connectorPath(name, "/status"), nil, &st); err != nil {
		return ConnectorInfo{}, err
	}
	return ConnectorInfo{Connector: connectorOf(name, info, st, true), Cluster: clusterName(sv), Config: hideConfig(info.Config)}, nil
}

// ConnectPlugins is the connector plugins a cluster has, by class.
func ConnectPlugins(ctx context.Context, s Spec, cluster string) ([]ConnectPlugin, error) {
	sv, err := connectOf(s, cluster)
	if err != nil {
		return nil, err
	}
	ps := []ConnectPlugin{}
	if err := sv.call(ctx, http.MethodGet, "/connector-plugins", nil, &ps); err != nil {
		return nil, err
	}
	slices.SortFunc(ps, func(a, b ConnectPlugin) int { return strings.Compare(a.Class, b.Class) })
	return ps, nil
}

// connectorReq is the cluster and the config to send: its name set, hidden
// values back to the ones the connector has.
func connectorReq(ctx context.Context, s Spec, req ConnectorSaveReq) (Service, map[string]string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Service{}, nil, errors.New("a connector needs its name")
	}
	cfg := maps.Clone(req.Config)
	if cfg == nil {
		cfg = map[string]string{}
	}
	if strings.TrimSpace(cfg["connector.class"]) == "" {
		return Service{}, nil, errors.New("the config needs connector.class: the plugin it runs")
	}
	if cfg["name"] == "" {
		cfg["name"] = name
	} else if cfg["name"] != name {
		return Service{}, nil, fmt.Errorf("the config's name, %s, isn't the connector's, %s", cfg["name"], name)
	}
	sv, err := connectOf(s, req.Cluster)
	if err != nil {
		return Service{}, nil, err
	}
	var old map[string]string
	for k, v := range cfg {
		if v != ConnectHidden {
			continue
		}
		if req.Create {
			return Service{}, nil, fmt.Errorf("type the value of %s", k)
		}
		if old == nil {
			if err := sv.call(ctx, http.MethodGet, connectorPath(name, "/config"), nil, &old); err != nil {
				return Service{}, nil, err
			}
		}
		saved, ok := old[k]
		if !ok {
			return Service{}, nil, fmt.Errorf("type the value of %s", k)
		}
		cfg[k] = saved
	}
	return sv, cfg, nil
}

func validate(ctx context.Context, sv Service, cfg map[string]string) (ConnectValidation, error) {
	var r struct {
		ErrorCount int `json:"error_count"`
		Configs    []struct {
			Value struct {
				Name   string   `json:"name"`
				Errors []string `json:"errors"`
			} `json:"value"`
		} `json:"configs"`
	}
	path := "/connector-plugins/" + url.PathEscape(cfg["connector.class"]) + "/config/validate"
	if err := sv.call(ctx, http.MethodPut, path, cfg, &r); err != nil {
		return ConnectValidation{}, err
	}
	v := ConnectValidation{ErrorCount: r.ErrorCount, Errors: map[string][]string{}}
	for _, c := range r.Configs {
		if len(c.Value.Errors) > 0 {
			v.Errors[c.Value.Name] = c.Value.Errors
		}
	}
	return v, nil
}

// ValidateConnector checks a config with the plugin's validate (AC2).
func ValidateConnector(ctx context.Context, s Spec, req ConnectorSaveReq) (ConnectValidation, error) {
	sv, cfg, err := connectorReq(ctx, s, req)
	if err != nil {
		return ConnectValidation{}, err
	}
	return validate(ctx, sv, cfg)
}

// SaveConnector validates the config, then — only when nothing is wrong —
// creates the connector or replaces its config (AC2).
func SaveConnector(ctx context.Context, s Spec, req ConnectorSaveReq) (ConnectValidation, error) {
	sv, cfg, err := connectorReq(ctx, s, req)
	if err != nil {
		return ConnectValidation{}, err
	}
	v, err := validate(ctx, sv, cfg)
	if err != nil || v.ErrorCount > 0 {
		return v, err
	}
	if req.Create {
		err = sv.call(ctx, http.MethodPost, "/connectors", map[string]any{"name": cfg["name"], "config": cfg}, nil)
	} else {
		err = sv.call(ctx, http.MethodPut, connectorPath(cfg["name"], "/config"), cfg, nil)
	}
	if err != nil {
		return ConnectValidation{}, err
	}
	v.Saved = true
	return v, nil
}

// ConnectorAction pauses, resumes, restarts (with its tasks) or deletes a
// connector, or restarts one of its tasks (AC1).
func ConnectorAction(ctx context.Context, s Spec, req ConnectActionReq) error {
	if strings.TrimSpace(req.Name) == "" {
		return errors.New("name the connector")
	}
	if req.Task < 0 {
		return fmt.Errorf("no task %d", req.Task)
	}
	var method, path string
	switch req.Action {
	case "pause":
		method, path = http.MethodPut, connectorPath(req.Name, "/pause")
	case "resume":
		method, path = http.MethodPut, connectorPath(req.Name, "/resume")
	case "restart":
		method, path = http.MethodPost, connectorPath(req.Name, "/restart?includeTasks=true")
	case "restart-task":
		method, path = http.MethodPost, connectorPath(req.Name, "/tasks/", strconv.Itoa(req.Task), "/restart")
	case "delete":
		method, path = http.MethodDelete, connectorPath(req.Name)
	default:
		return fmt.Errorf("unknown connector action %q", req.Action)
	}
	sv, err := connectOf(s, req.Cluster)
	if err != nil {
		return err
	}
	return sv.call(ctx, method, path, nil, nil)
}
