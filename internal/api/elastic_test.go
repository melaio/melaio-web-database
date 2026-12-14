// SPDX-License-Identifier: Apache-2.0

package api

import "testing"

// TestESReadOpsPages: the Shards, Templates and Snapshots pages (P1) read
// with browse; a snapshot made, restored or deleted and a template saved or
// deleted need write, so a read-only profile is refused them.
func TestESReadOpsPages(t *testing.T) {
	cases := []struct {
		method, path string
		read         bool
	}{
		{"GET", "/_cat/shards?format=json&bytes=b", true},
		{"GET", "/_cat/recovery?format=json&active_only=true", true},
		{"GET", "/_index_template", true},
		{"PUT", "/_index_template/logs-app", false},
		{"DELETE", "/_index_template/logs-app", false},
		{"GET", "/_snapshot", true},
		{"GET", "/_snapshot/backups/_all", true},
		{"GET", "/_snapshot/backups/snap-1/_status", true},
		{"PUT", "/_snapshot/backups/snap-1", false},
		{"POST", "/_snapshot/backups/snap-1/_restore", false},
		{"DELETE", "/_snapshot/backups/snap-1", false},
	}
	for _, c := range cases {
		if got := esRead(c.method, c.path); got != c.read {
			t.Errorf("esRead(%s %s) = %v, want %v", c.method, c.path, got, c.read)
		}
	}
}
