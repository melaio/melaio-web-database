// SPDX-License-Identifier: AGPL-3.0-only

// Seeding connections (SEED_CONNECTIONS_FILE): a deployment — or the demo —
// declares its connections in a JSON file, and the server creates the ones it
// doesn't have yet at startup.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/melaio/melaio-web-db/internal/conn"
)

// seededConnections is the file's shape; a bare array works too.
type seededConnections struct {
	Connections []conn.Input `json:"connections"`
}

// SeedConnections creates every connection of file the server doesn't have
// yet (by name, case-insensitively) and answers how many it created. A
// connection that exists is left as it is, so a restart never overwrites an
// admin's edit.
func (a *API) SeedConnections(ctx context.Context, file string) (int, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	var doc seededConnections
	if err := json.Unmarshal(data, &doc); err != nil {
		var list []conn.Input
		if err2 := json.Unmarshal(data, &list); err2 != nil {
			return 0, fmt.Errorf("%s is not JSON: %w", file, err)
		}
		doc.Connections = list
	}
	if len(doc.Connections) == 0 {
		return 0, nil
	}
	have, err := a.st.Connections(ctx)
	if err != nil {
		return 0, err
	}
	seen := make(map[string]bool, len(have))
	for _, row := range have {
		seen[strings.ToLower(row.Name)] = true
	}
	created := 0
	for _, in := range doc.Connections {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return created, errors.New("a seeded connection has no name")
		}
		if seen[strings.ToLower(name)] {
			continue
		}
		if _, err := a.connections.Save(ctx, "", in); err != nil {
			return created, fmt.Errorf("connection %q: %w", name, err)
		}
		seen[strings.ToLower(name)] = true
		created++
	}
	return created, nil
}
