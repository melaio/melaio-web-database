// SPDX-License-Identifier: Apache-2.0

// Package conn keeps the database connections the admin declares: the spec
// of one engine, one to n database-user profiles, at most one SSH tunnel, and
// the rules of what can be saved (FR-DBS1.3).
package conn

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// Drivers are the engines a connection can name (the eight of the spec).
var Drivers = []string{dbc.Postgres, dbc.MySQL, dbc.SQLite, dbc.MongoDB, dbc.ClickHouse, dbc.Redis, dbc.Elasticsearch, dbc.S3}

// The message brokers a connection can be: the Database tool browses their
// topics, streams and queues the way it browses a database server.
const (
	BrokerKafka    = "kafka"
	BrokerNATS     = "nats"
	BrokerRabbitMQ = "rabbitmq"
)

// BrokerDrivers are the brokers a connection can name.
var BrokerDrivers = []string{BrokerKafka, BrokerNATS, BrokerRabbitMQ}

// Connection is one declared database server. Secrets are plaintext here and
// only until Service seals them for the store.
type Connection struct {
	ID        string
	Name      string
	Driver    string
	Host      string
	Port      int
	Database  string
	Params    string
	Profiles  []Profile
	SSH       *SSH
	CreatedAt time.Time
	UpdatedAt time.Time
	// ShowSystem shows the server's system schemas in the tree to everyone
	// who uses the connection (US-P6.2.1); false for an engine without them.
	ShowSystem bool
}

// Profile is one database user a request may run as.
type Profile struct {
	ID       string
	Name     string
	User     string
	Secret   string
	ReadOnly bool
}

// SSH is the hop every database connection of this connection goes through.
type SSH struct {
	Host       string
	Port       int
	User       string
	Auth       string // key | password
	Secret     string
	KnownHosts string
}

// Input is what an admin sends to create or save a connection.
type Input struct {
	Name     string         `json:"name"`
	Driver   string         `json:"driver"`
	Host     string         `json:"host"`
	Port     int            `json:"port"`
	Database string         `json:"database"`
	Params   string         `json:"params"`
	Profiles []ProfileInput `json:"profiles"`
	SSH      *SSHInput      `json:"ssh,omitempty"`
	// ShowSystem is kept for PostgreSQL, MySQL and ClickHouse only.
	ShowSystem bool `json:"showSystem"`
}

// ProfileInput is one profile; an empty secret on a save keeps the stored one.
type ProfileInput struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	User     string `json:"user"`
	Secret   string `json:"secret"`
	ReadOnly bool   `json:"readOnly"`
}

// SSHInput is the tunnel; an empty secret on a save keeps the stored one.
type SSHInput struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Auth       string `json:"auth"`
	Secret     string `json:"secret"`
	KnownHosts string `json:"knownHosts"`
}

// ValidationError is a request the admin can fix: the API answers 400.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func bad(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// IsValidation reports whether err is a ValidationError (or wraps one).
func IsValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

// IsDriver reports whether d is one of the eight engines or a broker.
func IsDriver(d string) bool {
	if IsBrokerDriver(d) {
		return true
	}
	for _, x := range Drivers {
		if x == d {
			return true
		}
	}
	return false
}

// IsBrokerDriver reports whether d is a message broker.
func IsBrokerDriver(d string) bool {
	for _, x := range BrokerDrivers {
		if x == d {
			return true
		}
	}
	return false
}

// hasSystemSchemas reports whether the tree of driver d can show system
// schemas (US-P6.2.1).
func hasSystemSchemas(d string) bool {
	return d == dbc.Postgres || d == dbc.MySQL || d == dbc.ClickHouse
}

// Validate checks an input and resolves what can be resolved (the SQLite
// path, the default port, the SSH auth).
func Validate(in Input, sqliteRoot string) (Connection, error) {
	c := Connection{
		Name:     strings.TrimSpace(in.Name),
		Driver:   strings.TrimSpace(in.Driver),
		Host:     strings.TrimSpace(in.Host),
		Port:     in.Port,
		Database: strings.TrimSpace(in.Database),
		Params:   strings.TrimSpace(in.Params),
	}
	c.ShowSystem = in.ShowSystem && hasSystemSchemas(c.Driver)
	if c.Name == "" || len(c.Name) > 120 {
		return Connection{}, bad("a connection needs a name of at most 120 characters")
	}
	if !IsDriver(c.Driver) {
		return Connection{}, bad("driver %q is not one of %s", c.Driver, strings.Join(append(append([]string{}, Drivers...), BrokerDrivers...), ", "))
	}
	if c.Port < 0 || c.Port > 65535 {
		return Connection{}, bad("port %d is not a valid TCP port", c.Port)
	}
	switch c.Driver {
	case dbc.SQLite:
		if c.Database == "" {
			return Connection{}, bad("a SQLite connection needs the file path in database")
		}
		p, err := SQLitePath(sqliteRoot, c.Database)
		if err != nil {
			return Connection{}, err
		}
		c.Database = p
		if in.SSH != nil && strings.TrimSpace(in.SSH.Host) != "" {
			return Connection{}, bad("a SQLite connection opens a file and can't use SSH")
		}
	case dbc.S3:
		if c.Port == 0 {
			return Connection{}, bad("an S3 connection needs the endpoint's port (MinIO uses 9000)")
		}
	case dbc.Redis:
		if c.Database != "" {
			n, err := strconv.Atoi(c.Database)
			if err != nil || n < 0 {
				return Connection{}, bad("a Redis database is a number (0, 1, 2…), not %q", c.Database)
			}
		}
	}
	if c.Port == 0 && c.Driver != dbc.SQLite {
		switch c.Driver {
		case BrokerKafka:
			c.Port = 9092
		case BrokerNATS:
			c.Port = 4222
		case BrokerRabbitMQ:
			c.Port = 5672
		default:
			c.Port = dbc.DefaultPort(c.Driver)
		}
	}
	if len(in.Profiles) == 0 {
		return Connection{}, bad("a connection needs at least one profile (a database user)")
	}
	if len(in.Profiles) > 20 {
		return Connection{}, bad("a connection holds at most 20 profiles")
	}
	names := map[string]bool{}
	for i, pi := range in.Profiles {
		name := strings.TrimSpace(pi.Name)
		if name == "" || len(name) > 80 {
			return Connection{}, bad("profile %d needs a name of at most 80 characters", i+1)
		}
		key := strings.ToLower(name)
		if names[key] {
			return Connection{}, bad("two profiles are both named %q", name)
		}
		names[key] = true
		c.Profiles = append(c.Profiles, Profile{
			ID: strings.TrimSpace(pi.ID), Name: name, User: strings.TrimSpace(pi.User),
			Secret: pi.Secret, ReadOnly: pi.ReadOnly,
		})
	}
	if in.SSH != nil {
		s, err := validateSSH(*in.SSH)
		if err != nil {
			return Connection{}, err
		}
		c.SSH = &s
	}
	return c, nil
}

func validateSSH(in SSHInput) (SSH, error) {
	s := SSH{Host: strings.TrimSpace(in.Host), Port: in.Port, User: strings.TrimSpace(in.User), Auth: strings.TrimSpace(in.Auth), Secret: in.Secret, KnownHosts: in.KnownHosts}
	if s.Host == "" {
		return SSH{}, bad("an SSH tunnel needs a host")
	}
	if s.Port == 0 {
		s.Port = 22
	}
	if s.Port < 0 || s.Port > 65535 {
		return SSH{}, bad("the SSH port %d is not a valid TCP port", s.Port)
	}
	if s.User == "" {
		return SSH{}, bad("an SSH tunnel needs a user")
	}
	switch s.Auth {
	case "", "key":
		s.Auth = "key"
	case "password":
	default:
		return SSH{}, bad("an SSH tunnel signs in with auth %q or %q, not %q", "key", "password", s.Auth)
	}
	return s, nil
}

// Addr is the host:port the engine answers on, the driver's default port
// filling what the connection leaves out.
func (c Connection) Addr() string {
	host, port := c.Host, c.Port
	if host == "" {
		host = "127.0.0.1"
	}
	if port == 0 {
		port = dbc.DefaultPort(c.Driver)
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// Spec builds the dbc.Spec one profile reaches the database with; dial is
// the SSH tunnel's (nil: the driver dials by itself). SQLite never dials.
func (c Connection) Spec(p Profile, dial dbc.DialFunc) dbc.Spec {
	s := dbc.Spec{Driver: c.Driver, Host: c.Host, Port: c.Port, User: p.User, Password: p.Secret, Database: c.Database, Params: c.Params}
	if c.Driver != dbc.SQLite {
		s.Dial = dial
	}
	return s
}

// SQLitePath resolves p and checks it is under root (AC5). Both sides are
// resolved through symlinks first, so ".." and a link inside root pointing
// outside are refused too.
func SQLitePath(root, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", bad("a SQLite connection needs the file path in database")
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", bad("the SQLite path %q can't be resolved", p)
	}
	if strings.TrimSpace(root) == "" {
		root = "/data/sqlite"
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", bad("SQLITE_ROOT %q can't be resolved", root)
	}
	resolved, err := resolveExisting(abs)
	if err != nil {
		return "", err
	}
	resolvedRoot, err := resolveExisting(rootAbs)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", bad("%s is outside SQLITE_ROOT (%s): a SQLite connection only opens files under that folder", p, resolvedRoot)
	}
	return resolved, nil
}

// resolveExisting resolves the symlinks of the longest part of p that exists,
// so a file that is not created yet can still be checked.
func resolveExisting(p string) (string, error) {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r, nil
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p, nil
	}
	rd, err := resolveExisting(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(rd, filepath.Base(p)), nil
}
