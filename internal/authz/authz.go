// SPDX-License-Identifier: Apache-2.0

// Package authz is the permission layer between an HTTP request and the
// database: what a user's roles allow on a connection, database and function,
// which database-user profile a request runs as, and the extra SQL check for a
// query-only grant (FR-DBS1.3, US-DBS1.3.2).
package authz

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// Function is one thing a request can do on a connection.
type Function string

// The functions of US-DBS1.3.2's implementation notes.
const (
	Browse    Function = "browse"
	Query     Function = "query"
	Write     Function = "write"
	DDL       Function = "ddl"
	Export    Function = "export"
	Import    Function = "import"
	Dump      Function = "dump"
	Compare   Function = "compare"
	DataOps   Function = "dataops"
	Monitor   Function = "monitor"
	Terminate Function = "terminate"
	// Security: a Kafka cluster's ACLs, SCRAM users and quotas (P111).
	Security Function = "security"
	// Share: a link to rows of a query result (spec P4); SharePublic: a link
	// that opens without a login, which also allows a private one (FR-P4.1).
	Share       Function = "share"
	SharePublic Function = "share_public"
)

// All lists every function, in the order the story names them.
var All = []Function{Browse, Query, Write, DDL, Export, Import, Dump, Compare, DataOps, Monitor, Terminate, Security, Share, SharePublic}

// Valid reports whether f is one of All.
func Valid(f Function) bool {
	for _, x := range All {
		if x == f {
			return true
		}
	}
	return false
}

// RequiresWrite reports whether a function changes the database, so only a
// writable profile can run it.
func RequiresWrite(f Function) bool {
	switch f {
	case Write, DDL, Import, DataOps, Terminate, Security:
		return true
	}
	return false
}

// Template is a ready-made function set a new role starts from.
type Template struct {
	Name      string     `json:"name"`
	Functions []Function `json:"functions"`
}

// Templates are the built-in viewer, editor and admin presets (AC1). None of
// them grants share_public: a public link is always granted on purpose
// (US-P4.1.1 AC3).
var Templates = []Template{
	{Name: "viewer", Functions: []Function{Browse, Query, Monitor}},
	{Name: "editor", Functions: []Function{Browse, Query, Monitor, Write, Export, Import}},
	{Name: "admin", Functions: without(All, SharePublic)},
}

func without(fns []Function, drop Function) []Function {
	out := make([]Function, 0, len(fns))
	for _, f := range fns {
		if f != drop {
			out = append(out, f)
		}
	}
	return out
}

// Permission is one grant that reaches a user.
type Permission struct {
	RoleID, RoleName string
	Connection       string
	Databases        []string
	Functions        []Function
	Profile          string
}

// Permissions is the union of every grant of every role assigned to userID
// (AC2). Identical grants collapse into one. An admin is not limited by roles:
// every profile of every connection carries every function without a grant.
func Permissions(ctx context.Context, st *store.Store, userID string) ([]Permission, error) {
	user, err := st.UserByID(ctx, userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err == nil && user.IsAdmin {
		return adminPermissions(ctx, st)
	}
	rows, err := st.EffectiveGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Permission, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		p := Permission{
			RoleID: row.RoleID, RoleName: row.RoleName,
			Connection: row.ConnectionID, Databases: row.Databases, Profile: row.Profile,
		}
		for _, name := range row.Functions {
			if f := Function(name); Valid(f) {
				p.Functions = append(p.Functions, f)
			}
		}
		if len(p.Functions) == 0 {
			continue
		}
		key := grantKey(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out, nil
}

// adminPermissions is an admin's access: every profile of every connection,
// every database and every function. A connection with no profile grants
// nothing, as there is no database user to run as.
func adminPermissions(ctx context.Context, st *store.Store) ([]Permission, error) {
	rows, err := st.Connections(ctx)
	if err != nil {
		return nil, err
	}
	var out []Permission
	for _, c := range rows {
		for _, p := range c.Profiles {
			out = append(out, Permission{
				Connection: c.ID,
				Databases:  []string{"*"},
				Functions:  append([]Function(nil), All...),
				Profile:    p.Name,
			})
		}
	}
	return out, nil
}

func grantKey(p Permission) string {
	dbs := append([]string(nil), p.Databases...)
	sort.Strings(dbs)
	fns := make([]string, len(p.Functions))
	for i, f := range p.Functions {
		fns[i] = string(f)
	}
	sort.Strings(fns)
	return strings.Join([]string{p.Connection, strings.Join(dbs, "\x00"), strings.Join(fns, "\x00"), p.Profile}, "\x01")
}

// Covers reports whether granted databases cover database; an empty database
// names the connection as a whole, and "*" covers every database.
func Covers(granted []string, database string) bool {
	if database == "" {
		return true
	}
	for _, d := range granted {
		if d == "*" || d == database {
			return true
		}
	}
	return false
}

// FilterDatabases keeps the databases of all that a grant's list covers
// (AC6): the tree, the database list and search results call it, and a grant
// of "*" keeps every one.
func FilterDatabases(all, granted []string) []string {
	every := false
	for _, d := range granted {
		if d == "*" {
			every = true
			break
		}
	}
	out := make([]string, 0, len(all))
	for _, d := range all {
		if every || Covers(granted, d) {
			out = append(out, d)
		}
	}
	return out
}

// ProfileInfo is what the choice needs from a connection profile.
type ProfileInfo struct {
	Name     string
	ReadOnly bool
}

// Decision is the profile a request runs as.
type Decision struct {
	Profile  string
	ReadOnly bool
}

// Choose picks the least-privileged profile that still suffices for fn on
// connection and database (AC4): for a reading function a read-only profile
// when one is granted, otherwise the writable one; for a writing function
// only a writable profile.
func Choose(perms []Permission, connection, database string, fn Function, profiles []ProfileInfo) (Decision, bool) {
	byName := make(map[string]ProfileInfo, len(profiles))
	for _, p := range profiles {
		byName[p.Name] = p
	}
	var readOnly, writable *Permission
	for i := range perms {
		p := &perms[i]
		if p.Connection != connection || !includesFunction(p.Functions, fn) || !Covers(p.Databases, database) {
			continue
		}
		info, ok := byName[p.Profile]
		if !ok {
			continue
		}
		if info.ReadOnly {
			if readOnly == nil {
				readOnly = p
			}
		} else if writable == nil {
			writable = p
		}
	}
	if RequiresWrite(fn) {
		if writable != nil {
			return Decision{Profile: writable.Profile}, true
		}
		return Decision{}, false
	}
	if readOnly != nil {
		return Decision{Profile: readOnly.Profile, ReadOnly: true}, true
	}
	if writable != nil {
		return Decision{Profile: writable.Profile}, true
	}
	return Decision{}, false
}

func includesFunction(list []Function, f Function) bool {
	for _, x := range list {
		if x == f {
			return true
		}
	}
	return false
}

// CanShare reports whether perms let a user share rows of connection (FR-P4.1):
// a private link needs share or share_public on it, a public one share_public.
// A share names the connection as a whole, so a grant of any database counts.
func CanShare(perms []Permission, connection string, public bool) bool {
	for _, p := range perms {
		if p.Connection != connection {
			continue
		}
		if includesFunction(p.Functions, SharePublic) || (!public && includesFunction(p.Functions, Share)) {
			return true
		}
	}
	return false
}

// Request is one database request to check.
type Request struct {
	Connection string
	Database   string
	Function   Function
	SQL        string // Exec text: checked for a query-only grant
	Driver     string
}

// Options turns off the secondary SQL check; tests use it to prove that the
// profile's own database user still refuses a write (AC5).
type Options struct {
	SkipSQLCheck bool
}

// Denied is a request the roles don't allow; the API answers 403.
type Denied struct {
	Function Function
	Reason   string
}

func (e *Denied) Error() string { return "forbidden: " + e.Reason }

// Check decides the profile for a request and, for a query-only grant,
// refuses a write or DDL statement before the caller opens the database (AC3,
// AC5).
func Check(perms []Permission, req Request, profiles []ProfileInfo, opt Options) (Decision, error) {
	d, ok := Choose(perms, req.Connection, req.Database, req.Function, profiles)
	if !ok {
		return Decision{}, &Denied{Function: req.Function, Reason: "no grant allows this request"}
	}
	if !opt.SkipSQLCheck && req.Function == Query && strings.TrimSpace(req.SQL) != "" {
		for _, st := range dbc.Classify(req.SQL, req.Driver) {
			if st.Risk == dbc.RiskWrite || st.Risk == dbc.RiskDDL {
				return Decision{}, &Denied{Function: req.Function, Reason: "the statement changes the database (" + string(st.Risk) + ")"}
			}
		}
	}
	return d, nil
}
