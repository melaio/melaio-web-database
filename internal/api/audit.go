// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/csv"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
)

const (
	auditDefaultLimit = 200
	auditMaxLimit     = 5000
	auditExportLimit  = 10000
)

// API-AUDIT-LIST: GET /api/audit
func (a *API) listAudit(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	f, ok := a.auditFilter(w, r)
	if !ok {
		return
	}
	if f.Limit == 0 {
		f.Limit = auditDefaultLimit
	}
	rows, err := a.st.AuditRows(r.Context(), f)
	if err != nil {
		a.internal(w, "read audit", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, e := range rows {
		out = append(out, auditJSON(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

// API-AUDIT-EXPORT: GET /api/audit/export.csv
func (a *API) exportAudit(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	f, ok := a.auditFilter(w, r)
	if !ok {
		return
	}
	if f.Limit == 0 {
		f.Limit = auditExportLimit
	}
	rows, err := a.st.AuditRows(r.Context(), f)
	if err != nil {
		a.internal(w, "read audit", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ts", "user_id", "user_email", "ip", "api_id", "connection", "database", "function", "profile", "result", "rows", "duration_ms", "statement"})
	for _, e := range rows {
		_ = cw.Write([]string{
			e.TS.UTC().Format(time.RFC3339Nano), e.UserID, e.UserEmail, e.IP, e.APIID,
			e.Connection, e.Database, e.Function, e.Profile, string(e.Result),
			strconv.FormatInt(e.Rows, 10), strconv.FormatInt(e.Duration.Milliseconds(), 10), e.Statement,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		slog.Error("audit: write csv", "err", err)
	}
}

// auditFilter reads the shared query of API-AUDIT-LIST and API-AUDIT-EXPORT
// (AC3).
func (a *API) auditFilter(w http.ResponseWriter, r *http.Request) (audit.Filter, bool) {
	q := r.URL.Query()
	f := audit.Filter{
		User:       strings.TrimSpace(q.Get("user")),
		Connection: strings.TrimSpace(q.Get("connection")),
		Function:   strings.TrimSpace(q.Get("function")),
		Result:     audit.Result(strings.TrimSpace(q.Get("result"))),
	}
	switch f.Result {
	case "", audit.OK, audit.Denied, audit.Error:
	default:
		writeError(w, http.StatusBadRequest, "result must be ok, denied or error")
		return audit.Filter{}, false
	}
	for _, p := range []struct {
		name string
		dst  *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		s := strings.TrimSpace(q.Get(p.name))
		if s == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			writeError(w, http.StatusBadRequest, p.name+" must be an RFC 3339 time")
			return audit.Filter{}, false
		}
		*p.dst = t
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.From.After(f.To) {
		writeError(w, http.StatusBadRequest, "from must not be after to")
		return audit.Filter{}, false
	}
	if s := strings.TrimSpace(q.Get("limit")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > auditMaxLimit {
			writeError(w, http.StatusBadRequest, "limit must be 1 to "+strconv.Itoa(auditMaxLimit))
			return audit.Filter{}, false
		}
		f.Limit = n
	}
	return f, true
}

func auditJSON(e audit.Entry) map[string]any {
	return map[string]any{
		"ts": e.TS.Format(time.RFC3339Nano), "user": e.UserID, "email": e.UserEmail,
		"ip": e.IP, "apiId": e.APIID, "connection": e.Connection, "database": e.Database,
		"function": e.Function, "profile": e.Profile, "statement": e.Statement,
		"result": string(e.Result), "rows": e.Rows, "durationMs": e.Duration.Milliseconds(),
	}
}
