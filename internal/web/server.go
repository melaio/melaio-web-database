// SPDX-License-Identifier: Apache-2.0

// Package web is melaio-web-db's HTTP front: the Go routes (/api, /auth, /setup,
// /healthz, /ws) and the melaio-db-web SPA build for every other path.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/config"
)

// Health is what /healthz asks: nil once migrations ran and the store answers.
type Health interface {
	Health(ctx context.Context) error
}

// Access is who may call a declared route.
type Access int

const (
	// AccessAdmin is the zero value: a route that names no access level is
	// admin-only, so a forgotten declaration fails closed.
	AccessAdmin Access = iota
	AccessFunction
	AccessUser
	AccessPublic
)

// Route is one endpoint's declaration: its API-… ID, the pattern it answers,
// the authz function it needs and who may call it (AC5).
type Route struct {
	ID       string
	Pattern  string
	Function string
	Access   Access
	// Quiet marks a route that only reads or polls: a successful call to it
	// writes no audit row. A call that is denied or fails still writes one.
	Quiet bool
}

// Server routes every request.
type Server struct {
	cfg     *config.Config
	health  Health
	mux     *http.ServeMux
	handler http.Handler

	routes []Route
	audit  audit.Sink

	// static is the SPA build; shareCheck answers the share page (SetShareCheck).
	static     fs.FS
	shareCheck func(r *http.Request, token string) int

	mu      sync.Mutex
	closers []closer
}

type closer struct {
	name string
	fn   func(context.Context) error
}

// goPaths belong to Go: an unknown one is a JSON 404, never index.html.
// Stories that add these routes register more specific patterns.
var goPaths = []string{"/api", "/api/", "/auth", "/auth/", "/ws", "/ws/"}

// New builds the router. static is the SPA build (nil when missing).
func New(cfg *config.Config, health Health, static fs.FS) *Server {
	s := &Server{cfg: cfg, health: health, mux: http.NewServeMux(), static: static}
	// API-SYS-HEALTH
	s.Handle(Route{ID: "API-SYS-HEALTH", Pattern: "/healthz", Access: AccessPublic}, http.HandlerFunc(s.handleHealth))
	for _, p := range goPaths {
		s.mux.HandleFunc(p, notDeclared)
	}
	// SCR-DBW-SHARE: a share link's page (US-P4.2.2).
	s.mux.HandleFunc("GET /share/{token}", s.sharePage)
	s.mux.Handle("/", spa(static))
	s.handler = s.withClient(s.withAudit(s.mux))
	return s
}

// Handle registers one declared endpoint. Dev builds send its ID as
// X-Api-Id. A route without a valid API-… ID is not declared: it answers 403
// and the startup test fails (AC5).
func (s *Server) Handle(rt Route, h http.Handler) {
	if !ValidAPIID(rt.ID) {
		h = undeclaredRoute(rt.ID)
	}
	s.routes = append(s.routes, rt)
	s.mux.Handle(rt.Pattern, s.withRoute(rt, h))
}

// SetAudit installs the sink every audited request writes its row to.
func (s *Server) SetAudit(sink audit.Sink) { s.audit = sink }

// SetShareCheck installs what the share page asks of its token (US-P4.2.2):
// http.StatusOK to show it, StatusNotFound when the link opens nothing,
// StatusUnauthorized when it needs a session the request lacks, anything else
// for a failure. Without one, every share page is a 404.
func (s *Server) SetShareCheck(fn func(r *http.Request, token string) int) { s.shareCheck = fn }

// Routes is the declaration table the startup test and the authz matrix read.
func (s *Server) Routes() []Route {
	out := make([]Route, len(s.routes))
	copy(out, s.routes)
	return out
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

type routeKey struct{}

// RouteFrom returns the declaration of the endpoint serving the request.
func RouteFrom(ctx context.Context) (Route, bool) {
	rt, ok := ctx.Value(routeKey{}).(Route)
	return rt, ok
}

// withRoute puts the declaration in the request context, names the route for
// the audit row, and adds X-Api-Id in dev builds.
func (s *Server) withRoute(rt Route, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if devBuild {
			w.Header().Set("X-Api-Id", rt.ID)
		}
		if rec, ok := audit.From(r.Context()); ok {
			rec.SetRoute(rt.ID, rt.Function)
			rec.SetQuiet(rt.Quiet)
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), routeKey{}, rt)))
	})
}

// withAudit writes one audit row for every request to /api or /auth, after the
// route declared its ID and the handler filled in what it did (AC1). A quiet
// route keeps only the calls that were denied or failed. The response is
// already sent, so a failed write only logs. A handler that panics (a download
// aborted midway: http.ErrAbortHandler) still gets its row, as an error.
func (s *Server) withAudit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.audit == nil || !auditedPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		rec := audit.NewRecorder()
		sw := &statusWriter{ResponseWriter: w}
		finished := false
		defer func() {
			if !finished {
				rec.SetResult(audit.Error)
			}
			e := rec.Finish(sw.status, ClientIP(r).String())
			if !rec.Keep(e) {
				return
			}
			if err := s.audit(context.WithoutCancel(r.Context()), e); err != nil {
				slog.Error("audit: cannot write a row", "err", err)
			}
		}()
		next.ServeHTTP(sw, r.WithContext(audit.WithRecorder(r.Context(), rec)))
		finished = true
	})
}

// auditedPath is every Go endpoint except healthz and the static SPA.
func auditedPath(p string) bool {
	if p == "/healthz" {
		return false
	}
	return p == "/api" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/auth/")
}

// statusWriter remembers the status the handler answered with.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// OnShutdown registers something to close on SIGTERM: DB sessions, SSH
// tunnels. Closers run in reverse order of registration.
func (s *Server) OnShutdown(name string, fn func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closers = append(s.closers, closer{name: name, fn: fn})
}

// Close runs every closer once and joins their errors.
func (s *Server) Close(ctx context.Context) error {
	s.mu.Lock()
	cs := s.closers
	s.closers = nil
	s.mu.Unlock()
	var errs []error
	for i := len(cs) - 1; i >= 0; i-- {
		if err := cs[i].fn(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", cs[i].name, err))
		}
	}
	return errors.Join(errs...)
}

// API-SYS-HEALTH: GET /healthz
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var err error = errors.New("no store")
	if s.health != nil {
		err = s.health.Health(ctx)
	}
	if err != nil {
		slog.Warn("healthz: store unavailable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "store unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

// notDeclared denies every /api path no route registered (AC5): default deny.
func notDeclared(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden", "reason": "undeclared route"})
		return
	}
	notFound(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
