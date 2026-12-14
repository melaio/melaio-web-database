// SPDX-License-Identifier: Apache-2.0

package web

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// spa serves the melaio-db-web build: real files as they are, /assets/*
// cached for good (file names carry a hash), any other path gets index.html.
func spa(static fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if static == nil {
			http.Error(w, "web build not found: set WEB_DIR to the melaio-db-web dist folder", http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if strings.HasPrefix(name, "assets/") {
			if !isFile(static, name) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			http.ServeFileFS(w, r, static, name)
			return
		}
		// /join is the invite link: the page itself is join.html.
		if name == "join" || name == "join/" {
			target := "/join.html"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if name != "" && name != "index.html" && isFile(static, name) {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, static, name)
			return
		}
		serveIndex(w, r, static)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, static fs.FS) {
	w.Header().Set("Cache-Control", "no-cache")
	writeIndex(w, r, static, http.StatusOK)
}

// writeIndex answers with the SPA's index.html and status; the SPA then
// renders the screen the address names.
func writeIndex(w http.ResponseWriter, r *http.Request, static fs.FS, status int) {
	if static == nil {
		http.Error(w, "web build not found: set WEB_DIR to the melaio-db-web dist folder", http.StatusNotFound)
		return
	}
	b, err := fs.ReadFile(static, "index.html")
	if err != nil {
		http.Error(w, "web build not found: index.html is missing from WEB_DIR", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status == http.StatusOK {
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(b))
		return
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

// sharePage answers a share link's page, SCR-DBW-SHARE (/share/<token>,
// US-P4.2.2). The token is in the path and the page tells the browser to send
// no Referer from it, so the token leaves in neither a query string nor a
// Referer header (AC3). A token that opens nothing gets a 404, the same for one
// that never existed and one whose share was removed or stopped (AC4); a
// private link without a session goes to the login page, which comes back here
// after sign-in (AC1); otherwise the SPA renders the rows (AC2).
func (s *Server) sharePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	status := http.StatusNotFound
	if s.shareCheck != nil {
		status = s.shareCheck(r, r.PathValue("token"))
	}
	switch status {
	case http.StatusOK, http.StatusNotFound:
		writeIndex(w, r, s.static, status)
	case http.StatusUnauthorized:
		w.Header().Set("Location", loginURL(r.URL.Path))
		w.WriteHeader(http.StatusFound)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// loginURL is the login page, then back to path. The address goes after #, so
// a share token is never in a query string (loginURL in web/src/lib/share.ts).
func loginURL(path string) string {
	return "/login.html#next=" + url.QueryEscape(path)
}

func isFile(fsys fs.FS, name string) bool {
	fi, err := fs.Stat(fsys, name)
	return err == nil && fi.Mode().IsRegular()
}
