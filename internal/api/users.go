// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
)

// API-USER-LIST: GET /api/users
func (a *API) listUsers(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	users, err := a.st.Users(r.Context())
	if err != nil {
		a.internal(w, "list users", err)
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, userJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// API-USER-INVITE: POST /api/users/invite
func (a *API) createInvite(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Email string `json:"email"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "enter a valid email address")
		return
	}
	token, tokenHash, err := auth.NewToken()
	if err != nil {
		a.internal(w, "new invite token", err)
		return
	}
	id, err := store.NewID()
	if err != nil {
		a.internal(w, "new invite id", err)
		return
	}
	expires := time.Now().Add(inviteTTL)
	if err := a.st.CreateInvite(r.Context(), id, tokenHash, email, s.user.ID, expires); err != nil {
		a.internal(w, "create invite", err)
		return
	}
	link := "/join?token=" + token
	if o := a.cfg.PublicOrigin(); o != "" {
		link = o + link
	} else {
		link = requestOrigin(r) + link
	}
	out := map[string]any{
		"invite": map[string]any{"email": email, "expiresAt": expires.UTC().Format(time.RFC3339)},
		"link":   link,
	}
	if a.mail != nil {
		ctx, cancel := context.WithTimeout(r.Context(), mailTimeout)
		defer cancel()
		if err := a.mail.Send(ctx, email, "You're invited to Melaio Web Database", inviteMessage(link, expires)); err != nil {
			slog.Error("invite: cannot send the email", "email", email, "err", err)
			out["emailSent"] = false
			out["emailError"] = "The invite was created, but its email could not be sent. Copy the link and send it yourself."
		} else {
			out["emailSent"] = true
		}
	}
	writeJSON(w, http.StatusCreated, out)
}

// API-USER-DISABLE: POST /api/users/{id}/disable
func (a *API) disableUser(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	id := r.PathValue("id")
	if _, err := a.st.UserByID(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
		} else {
			a.internal(w, "read user", err)
		}
		return
	}
	if err := a.st.DisableUser(r.Context(), id); err != nil {
		a.internal(w, "disable user", err)
		return
	}
	if err := a.st.DeleteUserSessions(r.Context(), id); err != nil {
		a.internal(w, "drop sessions", err)
		return
	}
	closed := a.conns.CloseUser(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closedConnections": closed})
}

// API-USER-DELETE: DELETE /api/users/{id}
// An admin removes an account for good. An admin cannot delete their own
// account, and the last active admin cannot be deleted.
func (a *API) deleteUser(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	id := r.PathValue("id")
	if id == s.user.ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	u, err := a.st.UserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
		} else {
			a.internal(w, "read user", err)
		}
		return
	}
	if u.IsAdmin && !u.Disabled {
		users, err := a.st.Users(r.Context())
		if err != nil {
			a.internal(w, "list users", err)
			return
		}
		active := 0
		for _, o := range users {
			if o.IsAdmin && !o.Disabled {
				active++
			}
		}
		if active <= 1 {
			writeError(w, http.StatusConflict, "the last active administrator cannot be deleted")
			return
		}
	}
	if err := a.st.DeleteUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
		} else {
			a.internal(w, "delete user", err)
		}
		return
	}
	closed := a.conns.CloseUser(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closedConnections": closed})
}

// API-USER-CREATE: POST /api/users
// An admin adds an account with a first password. The account must choose its
// own password at the first sign-in; API-AUTH-PASSWORD clears the flag.
func (a *API) createUser(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"isAdmin"`
	}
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
	u, err := a.st.CreateUserWithPassword(r.Context(), email, hash, in.IsAdmin)
	if errors.Is(err, store.ErrEmailTaken) {
		writeError(w, http.StatusConflict, "email is already registered")
		return
	}
	if err != nil {
		a.internal(w, "create user", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(u)})
}

// requestOrigin is the origin the browser used, for an invite link when
// PUBLIC_URL is unset.
func requestOrigin(r *http.Request) string {
	scheme := "http"
	if web.IsHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// inviteMessage is the text of the invite email.
func inviteMessage(link string, expires time.Time) string {
	return fmt.Sprintf(`You have been invited to Melaio Web Database.

Open this link to choose your password. It works once and expires %s.

%s

If you did not expect this invite, you can ignore this email.
`, expires.UTC().Format("2 January 2006 15:04 UTC"), link)
}
