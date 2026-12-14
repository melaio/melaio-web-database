// SPDX-License-Identifier: Apache-2.0

// Package api serves melaio-web-db's setup, login, session, invite, user and role
// endpoints (FR-DBS1.2).
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/auth"
	authoidc "github.com/melaio/melaio-web-db/internal/auth/oidc"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/broker"
	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/conn"
	"github.com/melaio/melaio-web-db/internal/files"
	"github.com/melaio/melaio-web-db/internal/mail"
	"github.com/melaio/melaio-web-db/internal/ops"
	"github.com/melaio/melaio-web-db/internal/secret"
	dbsession "github.com/melaio/melaio-web-db/internal/session"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
	"github.com/melaio/melaio-web-db/internal/ws"
)

// SessionCookie and CSRFHeader carry the login; the cookie holds only the
// random token, never the user.
const (
	SessionCookie = "dbs_session"
	CSRFHeader    = "X-CSRF-Token"

	sessionTTL  = 30 * 24 * time.Hour
	inviteTTL   = 7 * 24 * time.Hour
	minPassword = 10
	maxBody     = 1 << 20
	mailTimeout = 15 * time.Second
)

// API registers the account endpoints on the server and keeps the login
// limiter and the live-connection registry.
type API struct {
	cfg         *config.Config
	st          *store.Store
	srv         *web.Server
	limiter     *auth.LoginLimiter
	conns       *auth.Conns
	oidc        *authoidc.Provider
	connections *conn.Service
	brokers     *broker.Service
	dbSessions  *authz.Sessions
	db          *dbsession.Registry
	events      *ws.Hub
	files       *files.Store
	mail        Mailer
	ops         *ops.Service
	refs        *refRuns
	redisMu     sync.Mutex
	redisSubs   map[string]*redisSub
	stopSweep   chan struct{}
	stopOnce    sync.Once
}

// Mailer sends one email; *mail.Mailer in the running server and a fake in a test.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// New wires every endpoint. Dev builds add X-Api-Id per route ID.
func New(cfg *config.Config, st *store.Store, srv *web.Server) *API {
	a := &API{cfg: cfg, st: st, srv: srv,
		limiter:    auth.NewLoginLimiter(10, 15*time.Minute),
		conns:      auth.NewConns(),
		dbSessions: authz.NewSessions(),
		db:         dbsession.New(cfg.DBSessionIdleOrDefault()),
		events:     ws.NewHub(),
		redisSubs:  make(map[string]*redisSub),
		stopSweep:  make(chan struct{}),
		refs:       newRefRuns(),
	}
	a.files = files.New(filepath.Join(cfg.DataDirOrDefault(), "tmp"), files.DefaultTTL, cfg.MaxUploadBytesOrDefault())
	srv.SetAudit(st.WriteAudit)
	for _, ep := range a.endpoints() {
		srv.Handle(ep.route, ep.handler)
	}
	// SCR-DBW-SHARE: what a share link's page answers (US-P4.2.2).
	srv.SetShareCheck(a.sharePageStatus)

	var box *secret.Box
	if len(cfg.MasterKey) > 0 {
		b, err := secret.New(cfg.MasterKey)
		if err != nil {
			slog.Error("connections: cannot use MASTER_KEY", "err", err)
		} else {
			box = b
		}
	}
	a.connections = conn.NewService(st, box, cfg.SQLiteRoot)
	if cfg.SMTPEnabled() {
		m, err := mail.New(mail.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser,
			Password: cfg.SMTPPassword, From: cfg.SMTPFrom, Insecure: cfg.SMTPTLSInsecure,
		})
		if err != nil {
			slog.Error("mail: invites will give a link only", "err", err)
		} else {
			a.mail = m
			slog.Info("mail: invites are emailed", "host", cfg.SMTPHost, "from", cfg.SMTPFrom)
		}
	}
	a.brokers = broker.New(a.connections)
	a.ops = ops.New(st, box)
	srv.OnShutdown("db sessions", func(context.Context) error {
		a.stopOnce.Do(func() { close(a.stopSweep) })
		a.db.CloseAll()
		a.closeRedisSubs()
		return nil
	})
	go a.sweepDB()
	go a.sweepFiles()
	return a
}

// endpoint pairs a declared route with its handler.
type endpoint struct {
	route   web.Route
	handler http.Handler
}

// endpoints is the router's declaration table (AC5): every API-… with its
// pattern, the authz function it needs and who may call it. The authz matrix
// walks this table, and a route that is not in it answers 403.
func (a *API) endpoints() []endpoint {
	return []endpoint{
		// API-SYS-SETUP
		{web.Route{ID: "API-SYS-SETUP", Pattern: "POST /api/setup", Access: web.AccessPublic}, http.HandlerFunc(a.setup)},
		// API-SYS-SETUP-STATUS: polled by the login page
		{web.Route{ID: "API-SYS-SETUP-STATUS", Pattern: "GET /api/setup", Access: web.AccessPublic, Quiet: true}, http.HandlerFunc(a.setupStatus)},
		// API-AUTH-LOGIN
		{web.Route{ID: "API-AUTH-LOGIN", Pattern: "POST /api/auth/login", Access: web.AccessPublic}, http.HandlerFunc(a.login)},
		// API-AUTH-LOGOUT
		{web.Route{ID: "API-AUTH-LOGOUT", Pattern: "POST /api/auth/logout", Access: web.AccessUser}, a.guarded(true, a.logout)},
		// API-AUTH-ME: read on every app load
		{web.Route{ID: "API-AUTH-ME", Pattern: "GET /api/auth/me", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.me)},
		// API-AUTH-PASSWORD
		{web.Route{ID: "API-AUTH-PASSWORD", Pattern: "POST /api/auth/password", Access: web.AccessUser}, a.guarded(true, a.changePassword)},
		// API-AUTH-ACCEPT-INVITE
		{web.Route{ID: "API-AUTH-ACCEPT-INVITE", Pattern: "POST /api/auth/accept-invite", Access: web.AccessPublic}, http.HandlerFunc(a.acceptInvite)},
		// API-AUTH-OIDC-INFO: whether the login page shows its OIDC button
		{web.Route{ID: "API-AUTH-OIDC-INFO", Pattern: "GET /api/auth/oidc", Access: web.AccessPublic, Quiet: true}, http.HandlerFunc(a.oidcInfo)},
		// API-AUTH-OIDC-START
		{web.Route{ID: "API-AUTH-OIDC-START", Pattern: "GET /auth/oidc/start", Access: web.AccessPublic}, http.HandlerFunc(a.oidcStart)},
		// API-AUTH-OIDC-CALLBACK
		{web.Route{ID: "API-AUTH-OIDC-CALLBACK", Pattern: "GET /auth/oidc/callback", Access: web.AccessPublic}, http.HandlerFunc(a.oidcCallback)},
		// API-USER-INVITE
		{web.Route{ID: "API-USER-INVITE", Pattern: "POST /api/users/invite", Access: web.AccessAdmin}, a.guarded(true, a.createInvite)},
		// API-USER-LIST: read-only screen data
		{web.Route{ID: "API-USER-LIST", Pattern: "GET /api/users", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.listUsers)},
		// API-USER-CREATE
		{web.Route{ID: "API-USER-CREATE", Pattern: "POST /api/users", Access: web.AccessAdmin}, a.guarded(true, a.createUser)},
		// API-USER-DISABLE
		{web.Route{ID: "API-USER-DISABLE", Pattern: "POST /api/users/{id}/disable", Access: web.AccessAdmin}, a.guarded(true, a.disableUser)},
		// API-USER-DELETE
		{web.Route{ID: "API-USER-DELETE", Pattern: "DELETE /api/users/{id}", Access: web.AccessAdmin}, a.guarded(true, a.deleteUser)},
		// API-CONN-LIST: read-only screen data
		{web.Route{ID: "API-CONN-LIST", Pattern: "GET /api/connections", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.listConnections)},
		// API-CONN-SAVE: create and update
		{web.Route{ID: "API-CONN-SAVE", Pattern: "POST /api/connections", Access: web.AccessAdmin}, a.guarded(true, a.createConnection)},
		{web.Route{ID: "API-CONN-SAVE", Pattern: "PUT /api/connections/{id}", Access: web.AccessAdmin}, a.guarded(true, a.updateConnection)},
		// API-CONN-DELETE
		{web.Route{ID: "API-CONN-DELETE", Pattern: "DELETE /api/connections/{id}", Access: web.AccessAdmin}, a.guarded(true, a.deleteConnection)},
		// API-CONN-TEST
		{web.Route{ID: "API-CONN-TEST", Pattern: "POST /api/connections/{id}/test", Access: web.AccessAdmin}, a.guarded(true, a.testConnection)},
		// API-CONN-PROBE: the editor's Test connection, before the connection is saved
		{web.Route{ID: "API-CONN-PROBE", Pattern: "POST /api/connections/probe", Access: web.AccessAdmin}, a.guarded(true, a.probeConnection)},
		// API-CONN-HOSTKEY: list and accept
		{web.Route{ID: "API-CONN-HOSTKEY", Pattern: "GET /api/connections/{id}/host-keys", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.listHostKeys)},
		{web.Route{ID: "API-CONN-HOSTKEY", Pattern: "POST /api/connections/{id}/host-keys", Access: web.AccessAdmin}, a.guarded(true, a.acceptHostKey)},
		// API-CONN-COLOR: the account's own colour for a connection it may use
		{web.Route{ID: "API-CONN-COLOR", Pattern: "PUT /api/connections/{id}/color", Access: web.AccessUser}, a.guarded(true, a.setConnectionColor)},
		// API-ROLE-LIST
		{web.Route{ID: "API-ROLE-LIST", Pattern: "GET /api/roles", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.listRoles)},
		// API-ROLE-SAVE: create and update
		{web.Route{ID: "API-ROLE-SAVE", Pattern: "POST /api/roles", Access: web.AccessAdmin}, a.guarded(true, a.createRole)},
		{web.Route{ID: "API-ROLE-SAVE", Pattern: "PUT /api/roles/{id}", Access: web.AccessAdmin}, a.guarded(true, a.updateRole)},
		// API-ROLE-DELETE
		{web.Route{ID: "API-ROLE-DELETE", Pattern: "DELETE /api/roles/{id}", Access: web.AccessAdmin}, a.guarded(true, a.deleteRole)},
		// API-ROLE-ASSIGN: assign and unassign
		{web.Route{ID: "API-ROLE-ASSIGN", Pattern: "POST /api/roles/{id}/assignments", Access: web.AccessAdmin}, a.guarded(true, a.assignRole)},
		{web.Route{ID: "API-ROLE-ASSIGN", Pattern: "DELETE /api/roles/{id}/assignments", Access: web.AccessAdmin}, a.guarded(true, a.unassignRole)},
		// API-DB-REDIS-SCAN: the key browser
		{web.Route{ID: "API-DB-REDIS-SCAN", Pattern: "POST /api/db/redis/scan", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.redisScan)},
		// API-DB-REDIS-KEY
		{web.Route{ID: "API-DB-REDIS-KEY", Pattern: "POST /api/db/redis/key", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.redisKey)},
		// API-DB-REDIS-INFO
		{web.Route{ID: "API-DB-REDIS-INFO", Pattern: "POST /api/db/redis/info", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.redisInfo)},
		// API-DB-REDIS-CMD: the browser's edits
		{web.Route{ID: "API-DB-REDIS-CMD", Pattern: "POST /api/db/redis/cmd", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.redisCmd)},
		// API-DB-REDIS-EXEC: the workbench
		{web.Route{ID: "API-DB-REDIS-EXEC", Pattern: "POST /api/db/redis/exec", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.redisExec)},
		// API-DB-REDIS-SUBSCRIBE: Pub/Sub listeners
		{web.Route{ID: "API-DB-REDIS-SUBSCRIBE", Pattern: "POST /api/db/redis/subscribe", Access: web.AccessFunction, Function: string(authz.Browse), Quiet: true}, a.guarded(true, a.redisSubscribe)},
		// API-DB-REDIS-MESSAGES
		{web.Route{ID: "API-DB-REDIS-MESSAGES", Pattern: "POST /api/db/redis/messages", Access: web.AccessFunction, Function: string(authz.Browse), Quiet: true}, a.guarded(true, a.redisMessages)},
		// API-DB-REDIS-UNSUBSCRIBE
		{web.Route{ID: "API-DB-REDIS-UNSUBSCRIBE", Pattern: "POST /api/db/redis/unsubscribe", Access: web.AccessFunction, Function: string(authz.Browse), Quiet: true}, a.guarded(true, a.redisUnsubscribe)},
		// API-DB-S3-BUCKETS: the bucket and object browser
		{web.Route{ID: "API-DB-S3-BUCKETS", Pattern: "POST /api/db/s3/buckets", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3Buckets)},
		// API-DB-S3-CHECK-BUCKET
		{web.Route{ID: "API-DB-S3-CHECK-BUCKET", Pattern: "POST /api/db/s3/check-bucket", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3CheckBucket)},
		// API-DB-S3-OBJECTS
		{web.Route{ID: "API-DB-S3-OBJECTS", Pattern: "POST /api/db/s3/objects", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3Objects)},
		// API-DB-S3-HEAD
		{web.Route{ID: "API-DB-S3-HEAD", Pattern: "POST /api/db/s3/head", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3Head)},
		// API-DB-S3-PREVIEW
		{web.Route{ID: "API-DB-S3-PREVIEW", Pattern: "POST /api/db/s3/preview", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3Preview)},
		// API-DB-S3-PRESIGN
		{web.Route{ID: "API-DB-S3-PRESIGN", Pattern: "POST /api/db/s3/presign", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3Presign)},
		// API-DB-S3-SET-META
		{web.Route{ID: "API-DB-S3-SET-META", Pattern: "POST /api/db/s3/set-meta", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3SetMeta)},
		// API-DB-S3-SET-TAGS
		{web.Route{ID: "API-DB-S3-SET-TAGS", Pattern: "POST /api/db/s3/set-tags", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3SetTags)},
		// API-DB-S3-DELETE-PREVIEW
		{web.Route{ID: "API-DB-S3-DELETE-PREVIEW", Pattern: "POST /api/db/s3/delete-preview", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.s3DeletePreview)},
		// API-DB-S3-DELETE
		{web.Route{ID: "API-DB-S3-DELETE", Pattern: "POST /api/db/s3/delete", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3Delete)},
		// API-DB-S3-COPY
		{web.Route{ID: "API-DB-S3-COPY", Pattern: "POST /api/db/s3/copy", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3Copy)},
		// API-DB-S3-RENAME
		{web.Route{ID: "API-DB-S3-RENAME", Pattern: "POST /api/db/s3/rename", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3Rename)},
		// API-DB-S3-MKDIR
		{web.Route{ID: "API-DB-S3-MKDIR", Pattern: "POST /api/db/s3/mkdir", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3Mkdir)},
		// API-DB-S3-CREATE-BUCKET
		{web.Route{ID: "API-DB-S3-CREATE-BUCKET", Pattern: "POST /api/db/s3/create-bucket", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3CreateBucket)},
		// API-DB-S3-DELETE-BUCKET
		{web.Route{ID: "API-DB-S3-DELETE-BUCKET", Pattern: "POST /api/db/s3/delete-bucket", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.s3DeleteBucket)},
		// API-DB-ES-REQUEST: one REST request behind the Cluster, Indices and Console pages
		{web.Route{ID: "API-DB-ES-REQUEST", Pattern: "POST /api/db/es/request", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.esRequest)},
		// API-PERM-ME
		{web.Route{ID: "API-PERM-ME", Pattern: "GET /api/me/permissions", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.myPermissions)},
		// API-SHARE-SETTINGS: the server-wide share switch (US-P4.1.1)
		{web.Route{ID: "API-SHARE-SETTINGS", Pattern: "GET /api/share/settings", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.shareSettings)},
		{web.Route{ID: "API-SHARE-SETTINGS", Pattern: "PUT /api/share/settings", Access: web.AccessAdmin}, a.guarded(true, a.shareSettings)},
		// API-SHARE-CREATE: a snapshot link of rows picked in a query result (US-P4.2.1)
		{web.Route{ID: "API-SHARE-CREATE", Pattern: "POST /api/shares", Access: web.AccessUser}, a.guarded(true, a.shareCreate)},
		// API-SHARE-OPEN: what a share link opens; a public link needs no session
		{web.Route{ID: "API-SHARE-OPEN", Pattern: "GET /api/shares/{token}", Access: web.AccessPublic}, http.HandlerFunc(a.shareOpen)},
		// API-SHARE-LIST: my share links (US-P4.2.3)
		{web.Route{ID: "API-SHARE-LIST", Pattern: "GET /api/shares", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.shareList)},
		// API-SHARE-DELETE: remove (stop) one of my share links (US-P4.2.3)
		{web.Route{ID: "API-SHARE-DELETE", Pattern: "DELETE /api/shares/{id}", Access: web.AccessUser}, a.guarded(true, a.shareDelete)},
		// API-AUDIT-LIST: reading the log must not grow it
		{web.Route{ID: "API-AUDIT-LIST", Pattern: "GET /api/audit", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.listAudit)},
		// API-AUDIT-EXPORT
		{web.Route{ID: "API-AUDIT-EXPORT", Pattern: "GET /api/audit/export.csv", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.exportAudit)},
		// API-BROKER-OP: every broker operation, by the client method's name
		{web.Route{ID: "API-BROKER-OP", Pattern: "POST /api/broker/{op}", Access: web.AccessUser}, a.guarded(true, a.brokerOp)},
		// API-BROKER-TEST: a connection being edited (admin only)
		{web.Route{ID: "API-BROKER-TEST", Pattern: "POST /api/broker/test", Access: web.AccessAdmin}, a.guarded(true, a.brokerTest)},
		// API-DB-OPEN
		{web.Route{ID: "API-DB-OPEN", Pattern: "POST /api/db/open", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbOpen)},
		// API-DB-END-SESSION
		{web.Route{ID: "API-DB-END-SESSION", Pattern: "POST /api/db/end-session", Access: web.AccessUser}, a.guarded(true, a.dbEndSession)},
		// API-DB-CLOSE
		{web.Route{ID: "API-DB-CLOSE", Pattern: "POST /api/db/close", Access: web.AccessUser}, a.guarded(true, a.dbClose)},
		// API-DB-OPEN-IDS: the connections this user has open
		{web.Route{ID: "API-DB-OPEN-IDS", Pattern: "POST /api/db/open-ids", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbOpenIDs)},
		// API-DB-DATABASES
		{web.Route{ID: "API-DB-DATABASES", Pattern: "POST /api/db/databases", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbDatabases)},
		// API-DB-TREE
		{web.Route{ID: "API-DB-TREE", Pattern: "POST /api/db/tree", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbTree)},
		// API-DB-TABLE
		{web.Route{ID: "API-DB-TABLE", Pattern: "POST /api/db/table", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbTable)},
		// API-DB-ROWS
		{web.Route{ID: "API-DB-ROWS", Pattern: "POST /api/db/rows", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbRows)},
		// API-DB-COUNT
		{web.Route{ID: "API-DB-COUNT", Pattern: "POST /api/db/count", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbCount)},
		// API-DB-DISTINCT
		{web.Route{ID: "API-DB-DISTINCT", Pattern: "POST /api/db/distinct", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbDistinct)},
		// API-DB-SEARCH-DATA
		{web.Route{ID: "API-DB-SEARCH-DATA", Pattern: "POST /api/db/search-data", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbSearchData)},
		// API-DB-OBJECTS
		{web.Route{ID: "API-DB-OBJECTS", Pattern: "POST /api/db/objects", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbObjects)},
		// API-DB-OBJECT-DDL
		{web.Route{ID: "API-DB-OBJECT-DDL", Pattern: "POST /api/db/object-ddl", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbObjectDDL)},
		// API-DB-EXEC
		{web.Route{ID: "API-DB-EXEC", Pattern: "POST /api/db/exec", Access: web.AccessFunction, Function: string(authz.Query)}, a.guarded(true, a.dbExec)},
		// API-DB-APPLY
		{web.Route{ID: "API-DB-APPLY", Pattern: "POST /api/db/apply", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.dbApply)},
		// API-DB-PLAN-EDITS
		{web.Route{ID: "API-DB-PLAN-EDITS", Pattern: "POST /api/db/plan-edits", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.dbPlanEdits)},
		// API-DB-PREVIEW-DML
		{web.Route{ID: "API-DB-PREVIEW-DML", Pattern: "POST /api/db/preview-dml", Access: web.AccessFunction, Function: string(authz.Write)}, a.guarded(true, a.dbPreviewDML)},
		// API-DB-CLASSIFY: local parsing, no database call
		{web.Route{ID: "API-DB-CLASSIFY", Pattern: "POST /api/db/classify", Access: web.AccessFunction, Function: string(authz.Query), Quiet: true}, a.guarded(true, a.dbClassify)},
		// API-DB-HISTORY: read from the audit itself
		{web.Route{ID: "API-DB-HISTORY", Pattern: "POST /api/db/history", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbHistory)},
		// API-DB-COL-RULES: grid preferences, no database call
		{web.Route{ID: "API-DB-COL-RULES", Pattern: "POST /api/db/col-rules", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbColRules)},
		// API-DB-ACTIVITY: the monitor auto-refreshes these while open
		{web.Route{ID: "API-DB-ACTIVITY", Pattern: "POST /api/db/activity", Access: web.AccessFunction, Function: string(authz.Monitor), Quiet: true}, a.guarded(true, a.dbActivity)},
		// API-DB-LOCKS
		{web.Route{ID: "API-DB-LOCKS", Pattern: "POST /api/db/locks", Access: web.AccessFunction, Function: string(authz.Monitor), Quiet: true}, a.guarded(true, a.dbLocks)},
		// API-DB-DASHBOARD
		{web.Route{ID: "API-DB-DASHBOARD", Pattern: "POST /api/db/dashboard", Access: web.AccessFunction, Function: string(authz.Monitor), Quiet: true}, a.guarded(true, a.dbDashboard)},
		// API-DB-TOP-TABLES
		{web.Route{ID: "API-DB-TOP-TABLES", Pattern: "POST /api/db/top-tables", Access: web.AccessFunction, Function: string(authz.Monitor), Quiet: true}, a.guarded(true, a.dbTopTables)},
		// API-DB-TERMINATE
		{web.Route{ID: "API-DB-TERMINATE", Pattern: "POST /api/db/terminate", Access: web.AccessFunction, Function: string(authz.Terminate)}, a.guarded(true, a.dbTerminate)},
		// API-DB-CH-MONITOR: ClickHouse's monitor, refreshed while open
		{web.Route{ID: "API-DB-CH-MONITOR", Pattern: "POST /api/db/ch/monitor", Access: web.AccessFunction, Function: string(authz.Monitor), Quiet: true}, a.guarded(true, a.dbCHMonitor)},
		// API-DB-CH-TABLE-STATS: a ClickHouse table's Info page
		{web.Route{ID: "API-DB-CH-TABLE-STATS", Pattern: "POST /api/db/ch/table-stats", Access: web.AccessFunction, Function: string(authz.Browse)}, a.guarded(true, a.dbCHTableStats)},
		// API-DB-CH-QUERYLOG: a ClickHouse database's History and Top queries (system.query_log)
		{web.Route{ID: "API-DB-CH-QUERYLOG", Pattern: "POST /api/db/ch/query-log", Access: web.AccessFunction, Function: string(authz.Monitor)}, a.guarded(true, a.dbCHQueryLog)},
		// API-DB-CH-KILL
		{web.Route{ID: "API-DB-CH-KILL", Pattern: "POST /api/db/ch/kill", Access: web.AccessFunction, Function: string(authz.Terminate)}, a.guarded(true, a.dbCHKill)},
		// API-DB-EXPORT
		{web.Route{ID: "API-DB-EXPORT", Pattern: "POST /api/db/export", Access: web.AccessFunction, Function: string(authz.Export)}, a.guarded(true, a.dbExport)},
		// API-DB-EXPORT-PROGRESS
		{web.Route{ID: "API-DB-EXPORT-PROGRESS", Pattern: "POST /api/db/export-progress", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbExportProgress)},
		// API-DB-IMPORT-PREVIEW
		{web.Route{ID: "API-DB-IMPORT-PREVIEW", Pattern: "POST /api/db/import-preview", Access: web.AccessFunction, Function: string(authz.Import)}, a.guarded(true, a.dbImportPreview)},
		// API-DB-IMPORT
		{web.Route{ID: "API-DB-IMPORT", Pattern: "POST /api/db/import", Access: web.AccessFunction, Function: string(authz.Import)}, a.guarded(true, a.dbImport)},
		// API-DB-IMPORT-PROGRESS
		{web.Route{ID: "API-DB-IMPORT-PROGRESS", Pattern: "POST /api/db/import-progress", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbImportProgress)},
		// API-DB-DUMP
		{web.Route{ID: "API-DB-DUMP", Pattern: "POST /api/db/dump", Access: web.AccessFunction, Function: string(authz.Dump)}, a.guarded(true, a.dbDump)},
		// API-DB-RUN-SCRIPT
		{web.Route{ID: "API-DB-RUN-SCRIPT", Pattern: "POST /api/db/run-script", Access: web.AccessFunction, Function: string(authz.DDL)}, a.guarded(true, a.dbRunScript)},
		// API-DB-COMPARE
		{web.Route{ID: "API-DB-COMPARE", Pattern: "POST /api/db/compare", Access: web.AccessFunction, Function: string(authz.Compare)}, a.guarded(true, a.dbCompare)},
		// API-DB-DIFF-SCHEMA
		{web.Route{ID: "API-DB-DIFF-SCHEMA", Pattern: "POST /api/db/diff-schema", Access: web.AccessFunction, Function: string(authz.Compare)}, a.guarded(true, a.dbDiffSchema)},
		// API-DB-PLAN-ALTER
		{web.Route{ID: "API-DB-PLAN-ALTER", Pattern: "POST /api/db/plan-alter", Access: web.AccessFunction, Function: string(authz.DDL)}, a.guarded(true, a.dbPlanAlter)},
		// API-DB-ALTER
		{web.Route{ID: "API-DB-ALTER", Pattern: "POST /api/db/alter", Access: web.AccessFunction, Function: string(authz.DDL)}, a.guarded(true, a.dbAlter)},
		// API-DB-PLAN-SYNC
		{web.Route{ID: "API-DB-PLAN-SYNC", Pattern: "POST /api/db/plan-sync", Access: web.AccessFunction, Function: string(authz.DDL)}, a.guarded(true, a.dbPlanSync)},
		// API-DB-SYNC
		{web.Route{ID: "API-DB-SYNC", Pattern: "POST /api/db/sync", Access: web.AccessFunction, Function: string(authz.DDL)}, a.guarded(true, a.dbSync)},
		// API-DB-TRANSFER
		{web.Route{ID: "API-DB-TRANSFER", Pattern: "POST /api/db/transfer", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbTransfer)},
		// API-DB-ANALYZE-TRANSFER
		{web.Route{ID: "API-DB-ANALYZE-TRANSFER", Pattern: "POST /api/db/analyze-transfer", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbAnalyzeTransfer)},
		// API-DB-ANALYZE-SEED
		{web.Route{ID: "API-DB-ANALYZE-SEED", Pattern: "POST /api/db/analyze-seed", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbAnalyzeSeed)},
		// API-DB-PREVIEW-SEED
		{web.Route{ID: "API-DB-PREVIEW-SEED", Pattern: "POST /api/db/preview-seed", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbPreviewSeed)},
		// API-DB-EXPORT-SEED
		{web.Route{ID: "API-DB-EXPORT-SEED", Pattern: "POST /api/db/export-seed", Access: web.AccessFunction, Function: string(authz.Export)}, a.guarded(true, a.dbExportSeed)},
		// API-DB-ANALYZE-SUBSET
		{web.Route{ID: "API-DB-ANALYZE-SUBSET", Pattern: "POST /api/db/analyze-subset", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbAnalyzeSubset)},
		// API-DB-PREVIEW-SUBSET
		{web.Route{ID: "API-DB-PREVIEW-SUBSET", Pattern: "POST /api/db/preview-subset", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbPreviewSubset)},
		// API-DB-ANALYZE-MASK
		{web.Route{ID: "API-DB-ANALYZE-MASK", Pattern: "POST /api/db/analyze-mask", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbAnalyzeMask)},
		// API-DB-PREVIEW-MASK
		{web.Route{ID: "API-DB-PREVIEW-MASK", Pattern: "POST /api/db/preview-mask", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbPreviewMask)},
		// API-DB-GENERATE-MASK-KEY
		{web.Route{ID: "API-DB-GENERATE-MASK-KEY", Pattern: "POST /api/db/generate-mask-key", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbGenerateMaskKey)},
		// API-DB-EXPORT-MASK
		{web.Route{ID: "API-DB-EXPORT-MASK", Pattern: "POST /api/db/export-mask", Access: web.AccessFunction, Function: string(authz.Export)}, a.guarded(true, a.dbExportMask)},
		// API-DB-START-OPERATION
		{web.Route{ID: "API-DB-START-OPERATION", Pattern: "POST /api/db/start-operation", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbStartOperation)},
		// API-DB-START-SEED-OPERATION
		{web.Route{ID: "API-DB-START-SEED-OPERATION", Pattern: "POST /api/db/start-seed-operation", Access: web.AccessFunction, Function: string(authz.DataOps)}, a.guarded(true, a.dbStartSeedOperation)},
		// API-DB-OPERATION: the progress poll
		{web.Route{ID: "API-DB-OPERATION", Pattern: "POST /api/db/operation", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbOperation)},
		// API-DB-CANCEL-OPERATION
		{web.Route{ID: "API-DB-CANCEL-OPERATION", Pattern: "POST /api/db/cancel-operation", Access: web.AccessUser}, a.guarded(true, a.dbCancelOperation)},
		// API-DB-OPERATION-RUNS
		{web.Route{ID: "API-DB-OPERATION-RUNS", Pattern: "POST /api/db/operation-runs", Access: web.AccessUser, Quiet: true}, a.guarded(true, a.dbOperationRuns)},
		// API-DB-RECIPE-LIST
		{web.Route{ID: "API-DB-RECIPE-LIST", Pattern: "GET /api/db/recipes", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbRecipeList)},
		// API-DB-RECIPE-GET
		{web.Route{ID: "API-DB-RECIPE-GET", Pattern: "GET /api/db/recipes/{id}", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbRecipeGet)},
		// API-DB-RECIPE-SAVE
		{web.Route{ID: "API-DB-RECIPE-SAVE", Pattern: "POST /api/db/recipes", Access: web.AccessUser}, a.guarded(true, a.dbRecipeSave)},
		// API-DB-RECIPE-DUPLICATE
		{web.Route{ID: "API-DB-RECIPE-DUPLICATE", Pattern: "POST /api/db/recipes/{id}/duplicate", Access: web.AccessUser}, a.guarded(true, a.dbRecipeDuplicate)},
		// API-DB-RECIPE-RENAME
		{web.Route{ID: "API-DB-RECIPE-RENAME", Pattern: "PUT /api/db/recipes/{id}", Access: web.AccessUser}, a.guarded(true, a.dbRecipeRename)},
		// API-DB-RECIPE-DELETE
		{web.Route{ID: "API-DB-RECIPE-DELETE", Pattern: "DELETE /api/db/recipes/{id}", Access: web.AccessUser}, a.guarded(true, a.dbRecipeDelete)},
		// API-DB-RECIPE-EXPORT
		{web.Route{ID: "API-DB-RECIPE-EXPORT", Pattern: "GET /api/db/recipes/{id}/export", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbRecipeExport)},
		// API-DB-RECIPE-IMPORT
		{web.Route{ID: "API-DB-RECIPE-IMPORT", Pattern: "POST /api/db/recipes/import", Access: web.AccessUser}, a.guarded(true, a.dbRecipeImport)},
		// API-DB-SCRIPT-LIST: My scripts, the signed-in account's own
		{web.Route{ID: "API-DB-SCRIPT-LIST", Pattern: "GET /api/db/scripts", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbScriptList)},
		// API-DB-SCRIPT-SAVE
		{web.Route{ID: "API-DB-SCRIPT-SAVE", Pattern: "POST /api/db/scripts", Access: web.AccessUser}, a.guarded(true, a.dbScriptSave)},
		// API-DB-SCRIPT-DELETE
		{web.Route{ID: "API-DB-SCRIPT-DELETE", Pattern: "DELETE /api/db/scripts/{id}", Access: web.AccessUser}, a.guarded(true, a.dbScriptDelete)},
		// API-DB-BOARD-LIST: dashboards the account owns or views (spec P3)
		{web.Route{ID: "API-DB-BOARD-LIST", Pattern: "GET /api/db/boards", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbBoardList)},
		// API-DB-BOARD-PEOPLE: accounts and roles a dashboard can be shared with
		{web.Route{ID: "API-DB-BOARD-PEOPLE", Pattern: "GET /api/db/boards/people", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.dbBoardPeople)},
		// API-DB-BOARD-SAVE
		{web.Route{ID: "API-DB-BOARD-SAVE", Pattern: "POST /api/db/boards", Access: web.AccessUser}, a.guarded(true, a.dbBoardSave)},
		// API-DB-BOARD-DELETE
		{web.Route{ID: "API-DB-BOARD-DELETE", Pattern: "DELETE /api/db/boards/{id}", Access: web.AccessUser}, a.guarded(true, a.dbBoardDelete)},
		// API-DB-BOARD-RUN: one tile, for the viewer (their permissions, read only, cached)
		{web.Route{ID: "API-DB-BOARD-RUN", Pattern: "POST /api/db/boards/{id}/run", Access: web.AccessUser}, a.guarded(true, a.dbBoardRun)},
		// API-DB-TRANSFORM-LIST: a connection's per-table transforms (spec P5, admin only)
		{web.Route{ID: "API-DB-TRANSFORM-LIST", Pattern: "GET /api/db/transforms", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.dbTransformList)},
		// API-DB-TRANSFORM-SAVE
		{web.Route{ID: "API-DB-TRANSFORM-SAVE", Pattern: "POST /api/db/transforms", Access: web.AccessAdmin}, a.guarded(true, a.dbTransformSave)},
		// API-DB-TRANSFORM-DELETE
		{web.Route{ID: "API-DB-TRANSFORM-DELETE", Pattern: "DELETE /api/db/transforms/{id}", Access: web.AccessAdmin}, a.guarded(true, a.dbTransformDelete)},
		// API-DB-OPERATION-RETENTION
		{web.Route{ID: "API-DB-OPERATION-RETENTION", Pattern: "GET /api/db/operation-retention", Access: web.AccessAdmin, Quiet: true}, a.guarded(false, a.dbOperationRetention)},
		{web.Route{ID: "API-DB-OPERATION-RETENTION", Pattern: "PUT /api/db/operation-retention", Access: web.AccessAdmin}, a.guarded(true, a.dbOperationRetention)},
		// API-FILE-UPLOAD
		{web.Route{ID: "API-FILE-UPLOAD", Pattern: "POST /api/files", Access: web.AccessUser}, a.guarded(true, a.fileUpload)},
		// API-FILE-DOWNLOAD
		{web.Route{ID: "API-FILE-DOWNLOAD", Pattern: "GET /api/files/{id}", Access: web.AccessUser}, a.guarded(false, a.fileDownload)},
		// API-WS-EVENTS: the handshake alone says nothing about what was done
		{web.Route{ID: "API-WS-EVENTS", Pattern: "GET /ws", Access: web.AccessUser, Quiet: true}, a.guarded(false, a.wsEvents)},
	}
}

// SetOIDC turns on OIDC sign-in; main calls it when OIDC_ISSUER is set.
func (a *API) SetOIDC(p *authoidc.Provider) { a.oidc = p }

// TrackConn registers a live WebSocket so disabling its user closes it (AC5).
// The WebSocket handler (US-DBS1.4.1) calls this and Leave when it ends.
func (a *API) TrackConn(userID string, closer func() error) *auth.Conn {
	return a.conns.Track(userID, closer)
}

type sessionCtx struct {
	user    store.User
	session store.Session
}

type sessionHandler func(http.ResponseWriter, *http.Request, sessionCtx)

// guarded resolves the session, then the access level the route declared
// (admin, 403) and the CSRF check (403) when the endpoint asks for it.
func (a *API) guarded(csrf bool, next sessionHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := a.authenticate(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "not authenticated")
			return
		}
		// Record the caller before any 403, so a denied row still says who.
		if rec, ok := audit.From(r.Context()); ok {
			rec.SetUser(s.user.ID, s.user.Email)
		}
		rt, hasRoute := web.RouteFrom(r.Context())
		if hasRoute && rt.Access == web.AccessAdmin && !s.user.IsAdmin {
			writeError(w, http.StatusForbidden, "admin only")
			return
		}
		// An account an admin created chooses its first password before anything else.
		if s.user.MustChangePassword && (!hasRoute || !passwordChangeAllowed(rt.ID)) {
			writeError(w, http.StatusForbidden, "choose a new password before using the server")
			return
		}
		if csrf && !csrfOK(r, s) {
			writeError(w, http.StatusForbidden, "invalid csrf token")
			return
		}
		next(w, r, s)
	})
}

func (a *API) authenticate(r *http.Request) (sessionCtx, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return sessionCtx{}, false
	}
	sess, err := a.st.SessionByID(r.Context(), auth.HashToken(c.Value))
	if err != nil || !time.Now().Before(sess.ExpiresAt) {
		return sessionCtx{}, false
	}
	u, err := a.st.UserByID(r.Context(), sess.UserID)
	if err != nil || u.Disabled {
		return sessionCtx{}, false
	}
	return sessionCtx{user: u, session: sess}, true
}

func csrfOK(r *http.Request, s sessionCtx) bool {
	got := r.Header.Get(CSRFHeader)
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.session.CSRFToken)) == 1
}

// passwordChangeAllowed lists what an account owing a password change may call:
// read who it is, choose the new password, and sign out.
func passwordChangeAllowed(id string) bool {
	switch id {
	case "API-AUTH-ME", "API-AUTH-PASSWORD", "API-AUTH-LOGOUT":
		return true
	}
	return false
}

// webClientKey is the login limiter's key: the caller's IP plus the email
// being tried, so one IP cannot lock every account and one account is counted
// per caller.
func webClientKey(r *http.Request, email string) string {
	return web.ClientIP(r).String() + "|" + email
}

func (a *API) internal(w http.ResponseWriter, what string, err error) {
	slog.Error(what, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func userJSON(u store.User) map[string]any {
	return map[string]any{"id": u.ID, "email": u.Email, "isAdmin": u.IsAdmin, "disabled": u.Disabled, "mustChangePassword": u.MustChangePassword}
}

// auditUser records who a sign-in endpoint authenticated.
func auditUser(r *http.Request, u store.User) {
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetUser(u.ID, u.Email)
	}
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	if email == "" || len(email) > 254 || strings.IndexFunc(email, unicode.IsSpace) >= 0 {
		return false
	}
	at := strings.LastIndexByte(email, '@')
	return at > 0 && at < len(email)-1 && strings.Contains(email[at+1:], ".")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
