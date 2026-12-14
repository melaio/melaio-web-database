// SPDX-License-Identifier: Apache-2.0

// Elasticsearch endpoints (driver elasticsearch): the REST API the Cluster,
// Indices, Shards, Templates, Snapshots and Console pages send one request at
// a time.

package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/esc"
)

// esReads are the POST paths that only read (Elasticsearch takes them as POST
// because they carry a body). Any other non-read method changes the cluster.
var esReads = []string{
	"/_search", "/_msearch", "/_count", "/_mget", "/_field_caps", "/_validate/query",
	"/_explain", "/_analyze", "/_rank_eval", "/_search_shards", "/_sql", "/_eql/search",
	"/_async_search", "/_pit", "/_termvectors", "/_mtermvectors", "/_render/template",
	"/_msearch/template", "/_search/template", "/_scripts",
}

// esRead reports whether the request only reads the cluster.
func esRead(method, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	case http.MethodPost:
		if i := strings.IndexByte(path, '?'); i >= 0 {
			path = path[:i]
		}
		if strings.HasSuffix(path, "/_execute") { // a stored script run; the script itself is created with PUT
			return true
		}
		for _, rd := range esReads {
			if strings.HasSuffix(path, rd) {
				return true
			}
		}
	}
	return false
}

// API-DB-ES-REQUEST: POST /api/db/es/request
//
// A read (GET, HEAD, or a POST search) needs browse; any other method needs
// write, so a read-only profile never sends one.
func (a *API) esRequest(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Method     string `json:"method"`
		Path       string `json:"path"`
		Body       string `json:"body"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		writeError(w, http.StatusBadRequest, "a request needs a method the cluster takes: GET, HEAD, POST, PUT, PATCH or DELETE")
		return
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	fn := authz.Write
	if esRead(method, path) {
		fn = authz.Browse
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", fn, method+" "+path)
	if !ok {
		return
	}
	var body []byte
	if strings.TrimSpace(in.Body) != "" {
		body = []byte(in.Body)
	}
	a.withElastic(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *esc.Client) error {
		res, err := cl.Request(ctx, method, path, body)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})
}

// withElastic opens the connection for one profile, runs fn and closes the
// client and the tunnel.
func (a *API) withElastic(w http.ResponseWriter, r *http.Request, connectionID, profile string, fn func(context.Context, *esc.Client) error) {
	cl, tunnel, err := a.connections.OpenElasticProfile(r.Context(), connectionID, profile)
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		a.dbError(w, err)
		return
	}
	defer func() {
		_ = cl.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
	}()
	if err := fn(r.Context(), cl); err != nil {
		a.dbError(w, err)
	}
}
