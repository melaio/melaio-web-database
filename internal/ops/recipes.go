// SPDX-License-Identifier: AGPL-3.0-only

// Saved recipes: a recipe is a configuration the user keeps on the server,
// never what happened. Each user sees only their own (US-DBS1.4.2 AC6).
package ops

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// RecipeVersion is the document format a recipe is written in.
const RecipeVersion = 1

// RecipeKind is whether a recipe transfers tables or seeds them.
type RecipeKind string

const (
	RecipeTransfer RecipeKind = "transfer"
	RecipeSeed     RecipeKind = "seed"
)

// Recipe is one saved configuration.
type Recipe struct {
	ID         string                      `json:"id"`
	Version    int                         `json:"version"`
	Revision   int64                       `json:"revision"`
	Kind       RecipeKind                  `json:"kind"`
	Name       string                      `json:"name"`
	CreatedAt  int64                       `json:"createdAt"`
	UpdatedAt  int64                       `json:"updatedAt"`
	Src        Side                        `json:"src"`
	Dst        Side                        `json:"dst"`
	Tables     []dbc.DataTransferTablePair `json:"tables,omitempty"`
	Options    *dbc.DataTransferOptions    `json:"options,omitempty"`
	SeedTables []string                    `json:"seedTables,omitempty"`
	Seed       *dbc.DataSeedRequest        `json:"seed,omitempty"`
}

// RecipeConnection describes a connection a recipe names, so a file can be
// remapped on another server. It never carries a credential.
type RecipeConnection struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Driver   string `json:"driver,omitempty"`
	Host     string `json:"host,omitempty"`
	Database string `json:"database,omitempty"`
}

// RecipeFile is a recipe as a file.
type RecipeFile struct {
	Version     int                `json:"version"`
	ExportedAt  int64              `json:"exportedAt"`
	Recipe      Recipe             `json:"recipe"`
	Connections []RecipeConnection `json:"connections"`
}

// RecipeImportReq imports a recipe file, remapping connection ids.
type RecipeImportReq struct {
	File  RecipeFile        `json:"file"`
	Remap map[string]string `json:"remap,omitempty"`
	Name  string            `json:"name,omitempty"`
}

// RecipeImportRes is the saved recipe and the connection ids the server lacks.
type RecipeImportRes struct {
	Recipe  Recipe   `json:"recipe"`
	Missing []string `json:"missing"`
}

func (s *Service) recipeKey(userID string) string { return "db.recipe." + userID }

func (s *Service) loadRecipes(ctx context.Context, userID string) ([]Recipe, error) {
	v, ok, err := s.st.Setting(ctx, s.recipeKey(userID))
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(v) == "" {
		return []Recipe{}, nil
	}
	var out []Recipe
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Recipe{}
	}
	return out, nil
}

func (s *Service) saveRecipes(ctx context.Context, userID string, list []Recipe) error {
	if list == nil {
		list = []Recipe{}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.st.SetSetting(ctx, s.recipeKey(userID), string(b))
}

// Recipes lists the user's recipes, the newest change first.
func (s *Service) Recipes(ctx context.Context, userID string) ([]Recipe, error) {
	s.recipeMu.Lock()
	defer s.recipeMu.Unlock()
	list, err := s.loadRecipes(ctx, userID)
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].UpdatedAt != list[j].UpdatedAt {
			return list[i].UpdatedAt > list[j].UpdatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

// Recipe is one of the user's recipes.
func (s *Service) Recipe(ctx context.Context, userID, id string) (Recipe, error) {
	s.recipeMu.Lock()
	defer s.recipeMu.Unlock()
	list, err := s.loadRecipes(ctx, userID)
	if err != nil {
		return Recipe{}, err
	}
	id = strings.TrimSpace(id)
	for _, r := range list {
		if r.ID == id {
			return r, nil
		}
	}
	return Recipe{}, Errorf("RECIPE_NOT_FOUND", "no recipe has the id %s", id)
}

// SaveRecipe stores a recipe: a new one gets an id and revision 1, an existing
// one takes the next revision.
func (s *Service) SaveRecipe(ctx context.Context, userID string, in Recipe) (Recipe, error) {
	s.recipeMu.Lock()
	defer s.recipeMu.Unlock()
	list, err := s.loadRecipes(ctx, userID)
	if err != nil {
		return Recipe{}, err
	}
	in.ID = strings.TrimSpace(in.ID)
	in.Name = strings.TrimSpace(in.Name)
	normalizeRecipe(&in)
	if err := validateRecipe(in); err != nil {
		return Recipe{}, err
	}
	idx := -1
	for i := range list {
		if list[i].ID == in.ID {
			idx = i
			break
		}
	}
	now := time.Now().UnixMilli()
	in.Version = RecipeVersion
	if in.ID == "" {
		in.ID = NewID()
		in.Revision = 1
		in.CreatedAt = now
	} else {
		if idx < 0 {
			return Recipe{}, Errorf("RECIPE_NOT_FOUND", "no recipe has the id %s", in.ID)
		}
		in.CreatedAt = list[idx].CreatedAt
		in.Revision = list[idx].Revision + 1
	}
	in.UpdatedAt = now
	if idx >= 0 {
		list[idx] = in
	} else {
		list = append(list, in)
	}
	if err := s.saveRecipes(ctx, userID, list); err != nil {
		return Recipe{}, err
	}
	return in, nil
}

// DuplicateRecipe saves a copy under a new id and name.
func (s *Service) DuplicateRecipe(ctx context.Context, userID, id, name string) (Recipe, error) {
	src, err := s.Recipe(ctx, userID, id)
	if err != nil {
		return Recipe{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = src.Name + " copy"
	}
	src.ID = ""
	src.Name = name
	return s.SaveRecipe(ctx, userID, src)
}

// RenameRecipe renames a recipe; its configuration and revision stay.
func (s *Service) RenameRecipe(ctx context.Context, userID, id, name string) (Recipe, error) {
	s.recipeMu.Lock()
	defer s.recipeMu.Unlock()
	list, err := s.loadRecipes(ctx, userID)
	if err != nil {
		return Recipe{}, err
	}
	id, name = strings.TrimSpace(id), strings.TrimSpace(name)
	if name == "" {
		return Recipe{}, Errorf("RECIPE_NAME_REQUIRED", "a recipe needs a name")
	}
	for i := range list {
		if list[i].ID == id {
			list[i].Name = name
			list[i].UpdatedAt = time.Now().UnixMilli()
			if err := s.saveRecipes(ctx, userID, list); err != nil {
				return Recipe{}, err
			}
			return list[i], nil
		}
	}
	return Recipe{}, Errorf("RECIPE_NOT_FOUND", "no recipe has the id %s", id)
}

// DeleteRecipe removes one of the user's recipes.
func (s *Service) DeleteRecipe(ctx context.Context, userID, id string) error {
	s.recipeMu.Lock()
	defer s.recipeMu.Unlock()
	list, err := s.loadRecipes(ctx, userID)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	out := make([]Recipe, 0, len(list))
	for _, r := range list {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return s.saveRecipes(ctx, userID, out)
}

// ExportRecipe is a recipe file with the connections it names, described for
// remapping.
func (s *Service) ExportRecipe(ctx context.Context, userID, id string) (RecipeFile, error) {
	r, err := s.Recipe(ctx, userID, id)
	if err != nil {
		return RecipeFile{}, err
	}
	return RecipeFile{
		Version:     RecipeVersion,
		ExportedAt:  time.Now().UnixMilli(),
		Recipe:      r,
		Connections: s.recipeConnections(ctx, r.Src.Conn, r.Dst.Conn),
	}, nil
}

// ImportRecipe saves a recipe file, remapping its connection ids.
func (s *Service) ImportRecipe(ctx context.Context, userID string, req RecipeImportReq) (RecipeImportRes, error) {
	if req.File.Version < 1 || req.File.Version > RecipeVersion {
		return RecipeImportRes{}, Errorf("RECIPE_VERSION_UNSUPPORTED", "the recipe file is version %d; this server reads version %d", req.File.Version, RecipeVersion)
	}
	r := req.File.Recipe
	r.ID = ""
	r.Revision = 0
	r.CreatedAt, r.UpdatedAt = 0, 0
	if name := strings.TrimSpace(req.Name); name != "" {
		r.Name = name
	}
	r.Src.Conn = remapConn(req.Remap, r.Src.Conn)
	r.Dst.Conn = remapConn(req.Remap, r.Dst.Conn)
	missing := s.recipeMissing(ctx, r)
	saved, err := s.SaveRecipe(ctx, userID, r)
	if err != nil {
		return RecipeImportRes{}, err
	}
	return RecipeImportRes{Recipe: saved, Missing: missing}, nil
}

func remapConn(remap map[string]string, id string) string {
	if to := strings.TrimSpace(remap[strings.TrimSpace(id)]); to != "" {
		return to
	}
	return id
}

func normalizeRecipe(r *Recipe) {
	switch r.Kind {
	case RecipeTransfer:
		r.SeedTables, r.Seed = nil, nil
	case RecipeSeed:
		r.Tables, r.Options = nil, nil
	}
}

func validateRecipe(r Recipe) error {
	if r.Name == "" {
		return Errorf("RECIPE_NAME_REQUIRED", "a recipe needs a name")
	}
	switch r.Kind {
	case RecipeTransfer:
		if r.Src.Conn == "" || r.Dst.Conn == "" {
			return Errorf("CONNECTION_REQUIRED", "a transfer recipe needs a source and a target connection")
		}
	case RecipeSeed:
		if r.Dst.Conn == "" {
			return Errorf("CONNECTION_REQUIRED", "a seed recipe needs a target connection")
		}
	default:
		return Errorf("RECIPE_KIND_INVALID", "a recipe is a transfer or a seed")
	}
	return nil
}

func (s *Service) recipeConnections(ctx context.Context, ids ...string) []RecipeConnection {
	out := []RecipeConnection{}
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		c := RecipeConnection{ID: id}
		if row, err := s.st.ConnectionByID(ctx, id); err == nil {
			c.Name, c.Driver, c.Host, c.Database = row.Name, row.Driver, row.Host, row.Database
		}
		out = append(out, c)
	}
	return out
}

func (s *Service) recipeMissing(ctx context.Context, r Recipe) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, id := range []string{strings.TrimSpace(r.Src.Conn), strings.TrimSpace(r.Dst.Conn)} {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := s.st.ConnectionByID(ctx, id); err != nil {
			out = append(out, id)
		}
	}
	return out
}
