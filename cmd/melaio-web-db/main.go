// SPDX-License-Identifier: AGPL-3.0-only

// Command melaio-web-db is the self-hosted Melaio Web Database server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	// Database drivers and operations; sessions (US-DBS1.3.1) register them.
	_ "github.com/melaio/melaio-web-db/internal/dbc"

	"github.com/melaio/melaio-web-db/internal/api"
	authoidc "github.com/melaio/melaio-web-db/internal/auth/oidc"
	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
)

// shutdownTimeout stays under the 10 s `docker stop` grace period.
const shutdownTimeout = 8 * time.Second

func main() { os.Exit(run()) }

// purgeAudit removes the audit rows older than AUDIT_RETENTION_DAYS (AC4).
func purgeAudit(ctx context.Context, st *store.Store, days int) {
	if days < 1 {
		return
	}
	n, err := st.PurgeAudit(ctx, time.Now().AddDate(0, 0, -days))
	if err != nil {
		slog.Warn("audit: cannot purge expired rows", "err", err)
		return
	}
	if n > 0 {
		slog.Info("audit: purged expired rows", "rows", n, "days", days)
	}
}

// auditRetention runs purgeAudit once a day until the server stops.
func auditRetention(ctx context.Context, st *store.Store, days int) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			purgeAudit(ctx, st, days)
		}
	}
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)

	cfg, err := config.FromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "melaio-web-db: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	st, err := store.Open(ctx, store.Options{DataDir: cfg.DataDir, DatabaseURL: cfg.DatabaseURL})
	if err != nil {
		fmt.Fprintf(os.Stderr, "melaio-web-db: %v\n", err)
		return 1
	}

	var static fs.FS
	if fi, err := os.Stat(cfg.WebDir); err == nil && fi.IsDir() {
		static = os.DirFS(cfg.WebDir)
	} else {
		log.Warn("web build not found, only the API is served", "dir", cfg.WebDir)
	}

	// DB sessions and SSH tunnels register themselves with srv.OnShutdown.
	srv := web.New(cfg, st, static)
	accounts := api.New(cfg, st, srv)
	if cfg.OIDCEnabled() {
		p, err := authoidc.New(ctx, authoidc.Params{
			Issuer:         cfg.OIDCIssuer,
			ClientID:       cfg.OIDCClientID,
			ClientSecret:   cfg.OIDCClientSecret,
			RedirectURL:    cfg.OIDCRedirectURL(),
			AllowedDomains: cfg.OIDCAllowedDomains,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "melaio-web-db: %v\n", err)
			st.Close()
			return 1
		}
		accounts.SetOIDC(p)
		log.Info("oidc sign-in enabled", "issuer", cfg.OIDCIssuer)
	}
	if cfg.AdminEmail != "" {
		pw, err := os.ReadFile(cfg.AdminPasswordFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "melaio-web-db: ADMIN_PASSWORD_FILE %q cannot be read (%v): point it to a file that holds the first admin's password\n", cfg.AdminPasswordFile, err)
			st.Close()
			return 1
		}
		if _, err := accounts.SeedAdmin(ctx, cfg.AdminEmail, strings.TrimSpace(string(pw))); err != nil {
			fmt.Fprintf(os.Stderr, "melaio-web-db: cannot create the first admin from ADMIN_EMAIL: %v\n", err)
			st.Close()
			return 1
		}
	}
	if cfg.SeedConnectionsFile != "" {
		n, err := accounts.SeedConnections(ctx, cfg.SeedConnectionsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "melaio-web-db: cannot seed connections from SEED_CONNECTIONS_FILE: %v\n", err)
		} else if n > 0 {
			log.Info("connections: seeded", "count", n, "file", cfg.SeedConnectionsFile)
		}
	}

	// The audit log only grows; a daily job drops rows past the retention window.
	purgeAudit(ctx, st, cfg.AuditRetentionDays)
	go auditRetention(ctx, st, cfg.AuditRetentionDays)

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "melaio-web-db: cannot listen on LISTEN_ADDR %s: %v\n", cfg.Addr, err)
		st.Close()
		return 1
	}
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	log.Info("listening", "addr", ln.Addr().String(), "store", string(st.Dialect()))

	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()

	select {
	case err := <-errc:
		log.Error("server stopped", "err", err)
		st.Close()
		return 1
	case <-ctx.Done():
	}

	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	// Stop accepting while closing sessions and tunnels, so requests held by
	// a long query end instead of holding up the shutdown.
	done := make(chan error, 1)
	go func() { done <- hs.Shutdown(sctx) }()
	if err := srv.Close(sctx); err != nil {
		log.Warn("closing sessions and tunnels", "err", err)
	}
	if err := <-done; err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Warn("forcing open connections closed", "err", err)
		hs.Close()
	}
	if err := st.Close(); err != nil {
		log.Warn("closing store", "err", err)
	}
	log.Info("stopped")
	return 0
}
