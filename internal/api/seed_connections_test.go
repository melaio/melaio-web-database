// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestSeedConnections(t *testing.T) {
	e, _ := newConnEnv(t)
	file := filepath.Join(t.TempDir(), "connections.json")
	doc := `{"connections": [
		{"name": "Shop", "driver": "postgres", "host": "db.internal", "port": 5432, "database": "shop", "profiles": [{"name": "demo", "user": "demo", "secret": "demo"}]},
		{"name": "Search", "driver": "elasticsearch", "host": "search.internal", "port": 9200, "profiles": [{"name": "default"}]}
	]}`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := e.api.SeedConnections(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("created %d, want 2", n)
	}
	// Again: the two exist, so a restart creates none and overwrites nothing.
	if n, err = e.api.SeedConnections(context.Background(), file); err != nil || n != 0 {
		t.Fatalf("second run: %d, %v", n, err)
	}
	rows, err := e.st.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	if len(names) != 2 || names[0] != "Search" || names[1] != "Shop" {
		t.Fatalf("names = %v", names)
	}
}

func TestSeedConnectionsBareArray(t *testing.T) {
	e, _ := newConnEnv(t)
	file := filepath.Join(t.TempDir(), "connections.json")
	if err := os.WriteFile(file, []byte(`[{"name": "Cache", "driver": "redis", "host": "redis.internal", "port": 6379, "profiles": [{"name": "none"}]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := e.api.SeedConnections(context.Background(), file); err != nil || n != 1 {
		t.Fatalf("created %d, %v", n, err)
	}
}
