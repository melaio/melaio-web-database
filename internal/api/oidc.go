// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"time"

	authoidc "github.com/melaio/melaio-web-db/internal/auth/oidc"
	"github.com/melaio/melaio-web-db/internal/store"
)

// oidcStateCookie ties the callback to the browser that started the login.
const (
	oidcStateCookie = "dbs_oidc_state"
	oidcStateTTL    = 10 * time.Minute
)

var errOIDCDenied = errors.New("oidc: account is not allowed")

// API-AUTH-OIDC-INFO: GET /api/auth/oidc
func (a *API) oidcInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": a.oidc != nil})
}

// API-AUTH-OIDC-START: GET /auth/oidc/start
func (a *API) oidcStart(w http.ResponseWriter, r *http.Request) {
	if a.oidc == nil {
		writeError(w, http.StatusNotFound, "oidc is not configured")
		return
	}
	state, url, err := a.oidc.Begin()
	if err != nil {
		a.internal(w, "start oidc login", err)
		return
	}
	http.SetCookie(w, a.srv.NewCookie(r, oidcStateCookie, state, oidcStateTTL))
	http.Redirect(w, r, url, http.StatusFound)
}

// API-AUTH-OIDC-CALLBACK: GET /auth/oidc/callback
func (a *API) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if a.oidc == nil {
		writeError(w, http.StatusNotFound, "oidc is not configured")
		return
	}
	q := r.URL.Query()
	c, err := r.Cookie(oidcStateCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(c.Value)) != 1 {
		writeError(w, http.StatusBadRequest, "invalid oidc state")
		return
	}
	http.SetCookie(w, a.srv.NewCookie(r, oidcStateCookie, "", -time.Second))

	claims, err := a.oidc.Complete(r.Context(), q.Get("state"), q.Get("code"))
	if err != nil {
		// A bad state, code, signature, audience or nonce all end here: no session (AC2).
		slog.Warn("oidc callback rejected", "err", err)
		writeError(w, http.StatusBadRequest, "oidc sign-in failed")
		return
	}
	u, err := a.oidcUser(r.Context(), claims)
	if errors.Is(err, errOIDCDenied) {
		writeError(w, http.StatusForbidden, "this email is not allowed to sign in")
		return
	}
	if err != nil {
		a.internal(w, "resolve oidc user", err)
		return
	}
	auditUser(r, u)
	if _, err := a.startSession(w, r, u); err != nil {
		a.internal(w, "create session", err)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

// oidcUser links the verified email to a local account, or creates one when
// the email's domain is allowed (AC3).
func (a *API) oidcUser(ctx context.Context, c authoidc.Claims) (store.User, error) {
	email := normalizeEmail(c.Email)
	if email == "" || !c.EmailVerified || !validEmail(email) {
		return store.User{}, errOIDCDenied
	}
	u, err := a.st.UserByEmail(ctx, email)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		if !a.oidc.DomainAllowed(email) {
			return store.User{}, errOIDCDenied
		}
		u, err = a.st.CreateUser(ctx, email, "")
		if errors.Is(err, store.ErrEmailTaken) {
			u, err = a.st.UserByEmail(ctx, email) // another callback created it first
		}
		if err != nil {
			return store.User{}, err
		}
	default:
		return store.User{}, err
	}
	if u.Disabled {
		return store.User{}, errOIDCDenied
	}
	return u, nil
}
