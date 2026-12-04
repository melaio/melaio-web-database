// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"strings"
)

// ValidAPIID reports whether id is an API-… correlation ID (AGENTS.md).
func ValidAPIID(id string) bool {
	if !strings.HasPrefix(id, "API-") || len(id) == len("API-") {
		return false
	}
	for _, r := range id[len("API-"):] {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// undeclaredRoute answers a route the declaration table does not name (AC5).
func undeclaredRoute(string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden", "reason": "undeclared route"})
	})
}
