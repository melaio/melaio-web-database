// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/store"
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// API-SYS-SETUP: POST /api/setup
func (a *API) setup(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "enter a valid email address")
		return
	}
	if len(in.Password) < minPassword {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("password must be at least %d characters", minPassword))
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		a.internal(w, "hash password", err)
		return
	}
	u, created, err := a.st.CreateFirstAdmin(r.Context(), email, hash)
	if err != nil {
		a.internal(w, "create first admin", err)
		return
	}
	if !created {
		writeError(w, http.StatusConflict, "setup is already done")
		return
	}
	auditUser(r, u)
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(u)})
}

// API-SYS-SETUP-STATUS: GET /api/setup
// Tells the SPA whether the first admin still has to be created (DBS2 US-DBS2.1.1).
func (a *API) setupStatus(w http.ResponseWriter, r *http.Request) {
	has, err := a.st.HasUsers(r.Context())
	if err != nil {
		a.internal(w, "count users", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needed": !has})
}

// SeedAdmin creates the first admin from ADMIN_EMAIL/ADMIN_PASSWORD_FILE,
// unless someone already exists. It reports whether it created one.
func (a *API) SeedAdmin(ctx context.Context, email, password string) (bool, error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return false, fmt.Errorf("ADMIN_EMAIL %q is not a valid email address", email)
	}
	if len(password) < minPassword {
		return false, fmt.Errorf("ADMIN_PASSWORD_FILE must hold a password of at least %d characters", minPassword)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return false, err
	}
	u, created, err := a.st.CreateFirstAdmin(ctx, email, hash)
	if err != nil {
		return false, err
	}
	if created {
		slog.Info("first admin created from ADMIN_EMAIL", "email", u.Email)
	}
	return created, nil
}

// API-AUTH-LOGIN: POST /api/auth/login
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	email := normalizeEmail(in.Email)
	allowed, err := a.passwordAllowed(r, email)
	if err != nil {
		a.internal(w, "read first admin", err)
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "password sign-in is disabled: sign in with your identity provider")
		return
	}
	key := webClientKey(r, email)
	now := time.Now()
	if ok, wait := a.limiter.Allowed(key, now); !ok {
		if wait < time.Second {
			wait = time.Second
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds()+0.5)))
		writeError(w, http.StatusTooManyRequests, "too many failed login attempts: try again later")
		return
	}
	u, err := a.st.UserByEmail(r.Context(), email)
	valid := false
	switch {
	case errors.Is(err, store.ErrNotFound):
		_ = auth.VerifyPassword(in.Password, auth.DummyHash())
	case err != nil:
		a.internal(w, "read user", err)
		return
	default:
		valid = !u.Disabled && auth.VerifyPassword(in.Password, u.PasswordHash) == nil
	}
	if !valid {
		a.limiter.Fail(key, now)
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	a.limiter.Reset(key)
	csrf, err := a.startSession(w, r, u)
	if err != nil {
		a.internal(w, "create session", err)
		return
	}
	auditUser(r, u)
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON(u), "csrfToken": csrf})
}

// API-AUTH-LOGOUT: POST /api/auth/logout
func (a *API) logout(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	if err := a.st.DeleteSession(r.Context(), s.session.ID); err != nil {
		a.internal(w, "drop session", err)
		return
	}
	http.SetCookie(w, a.srv.NewCookie(r, SessionCookie, "", -time.Second))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-AUTH-ME: GET /api/auth/me
func (a *API) me(w http.ResponseWriter, _ *http.Request, s sessionCtx) {
	writeJSON(w, http.StatusOK, map[string]any{
		"user": userJSON(s.user), "isAdmin": s.user.IsAdmin, "csrfToken": s.session.CSRFToken,
		"mailConfigured": a.mail != nil,
	})
}

// API-AUTH-PASSWORD: POST /api/auth/password
func (a *API) changePassword(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if auth.VerifyPassword(in.CurrentPassword, s.user.PasswordHash) != nil {
		writeError(w, http.StatusForbidden, "current password is wrong")
		return
	}
	if len(in.NewPassword) < minPassword {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("password must be at least %d characters", minPassword))
		return
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		a.internal(w, "hash password", err)
		return
	}
	if err := a.st.SetPasswordHash(r.Context(), s.user.ID, hash); err != nil {
		a.internal(w, "set password", err)
		return
	}
	if err := a.st.DeleteUserSessionsExcept(r.Context(), s.user.ID, s.session.ID); err != nil {
		a.internal(w, "drop other sessions", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-AUTH-ACCEPT-INVITE: POST /api/auth/accept-invite
func (a *API) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Token == "" {
		writeError(w, http.StatusBadRequest, "invite token is required")
		return
	}
	if len(in.Password) < minPassword {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("password must be at least %d characters", minPassword))
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		a.internal(w, "hash password", err)
		return
	}
	u, err := a.st.AcceptInvite(r.Context(), auth.HashToken(in.Token), hash, time.Now())
	switch {
	case err == nil:
	case errors.Is(err, store.ErrInviteUsed):
		writeError(w, http.StatusConflict, "invite was already used")
		return
	case errors.Is(err, store.ErrInviteExpired):
		writeError(w, http.StatusGone, "invite has expired")
		return
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email is already registered")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, "invite is not valid")
		return
	default:
		a.internal(w, "accept invite", err)
		return
	}
	auditUser(r, u)
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(u)})
}

// startSession starts a login for u: a random cookie token, a CSRF token and
// the session row. The caller writes the JSON or the redirect.
func (a *API) startSession(w http.ResponseWriter, r *http.Request, u store.User) (string, error) {
	token, sessionID, err := auth.NewToken()
	if err != nil {
		return "", err
	}
	_, csrf, err := auth.NewToken()
	if err != nil {
		return "", err
	}
	if err := a.st.CreateSession(r.Context(), sessionID, u.ID, csrf, time.Now().Add(sessionTTL)); err != nil {
		return "", err
	}
	http.SetCookie(w, a.srv.NewCookie(r, SessionCookie, token, sessionTTL))
	return csrf, nil
}

// passwordAllowed reports whether password login may go on. With OIDC_ONLY
// only the first admin keeps it, so the server is never locked out (AC4).
func (a *API) passwordAllowed(r *http.Request, email string) (bool, error) {
	if !a.cfg.OIDCOnly {
		return true, nil
	}
	first, ok, err := a.st.FirstAdminID(r.Context())
	if err != nil || !ok {
		return false, err
	}
	u, err := a.st.UserByEmail(r.Context(), email)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return u.ID == first, nil
}
