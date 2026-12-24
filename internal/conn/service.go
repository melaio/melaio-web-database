// SPDX-License-Identifier: Apache-2.0

package conn

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/dbc"
	"github.com/melaio/melaio-web-db/internal/esc"
	"github.com/melaio/melaio-web-db/internal/redisc"
	"github.com/melaio/melaio-web-db/internal/s3c"
	"github.com/melaio/melaio-web-db/internal/secret"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/pkgs/brokerc"
)

// Service owns the connection rows, the sealed secrets and the SSH tunnels.
type Service struct {
	st   *store.Store
	box  *secret.Box
	root string
}

// NewService builds the service; sqliteRoot is SQLITE_ROOT.
func NewService(st *store.Store, box *secret.Box, sqliteRoot string) *Service {
	if sqliteRoot == "" {
		sqliteRoot = "/data/sqlite"
	}
	return &Service{st: st, box: box, root: sqliteRoot}
}

// ErrNoKey says the server has no MASTER_KEY, so it can neither seal nor read
// a secret.
var ErrNoKey = errors.New("MASTER_KEY is not set: database credentials can't be stored or read")

// Save creates (id == "") or replaces a connection. An empty profile or SSH
// secret keeps the stored one (AC2), and so does a Kafka service secret the
// params leave out (US-P111.1.1).
func (s *Service) Save(ctx context.Context, id string, in Input) (Connection, error) {
	c, err := Validate(in, s.root)
	if err != nil {
		return Connection{}, err
	}
	if s.box == nil {
		return Connection{}, ErrNoKey
	}
	var old *Connection
	if id != "" {
		o, err := s.Get(ctx, id)
		if err != nil {
			return Connection{}, err
		}
		old = &o
		c.ID = id
	} else if c.ID, err = store.NewID(); err != nil {
		return Connection{}, err
	}
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if p.ID == "" {
			if p.ID, err = store.NewID(); err != nil {
				return Connection{}, err
			}
		}
		if p.Secret == "" && old != nil {
			if o := old.profileFor(p); o != nil {
				p.Secret = o.Secret
			}
		}
	}
	if old != nil && c.Driver == BrokerKafka {
		c.Params = brokerc.KeepSecrets(c.Params, old.Params) // the form sends back the params the list showed
	}
	if c.SSH != nil {
		if c.SSH.Secret == "" && old != nil && old.SSH != nil {
			c.SSH.Secret = old.SSH.Secret
		}
		if c.SSH.Secret == "" {
			what := "private key"
			if c.SSH.Auth == "password" {
				what = "password"
			}
			return Connection{}, bad("the SSH %s is required", what)
		}
	}
	row := store.ConnectionRow{
		ID: c.ID, Name: c.Name, Driver: c.Driver, Host: c.Host, Port: c.Port,
		Database: c.Database, Params: c.Params, ShowSystem: c.ShowSystem,
	}
	if c.SSH != nil {
		row.SSHHost, row.SSHPort, row.SSHUser, row.SSHAuth = c.SSH.Host, c.SSH.Port, c.SSH.User, c.SSH.Auth
		row.SSHKnownHosts, row.SSHKeyID = c.SSH.KnownHosts, s.box.KeyID()
		if row.SSHSecret, err = s.box.Seal(c.SSH.Secret); err != nil {
			return Connection{}, err
		}
	}
	for _, p := range c.Profiles {
		sealed, err := s.box.Seal(p.Secret)
		if err != nil {
			return Connection{}, err
		}
		row.Profiles = append(row.Profiles, store.ProfileRow{ID: p.ID, Name: p.Name, User: p.User, Secret: sealed, KeyID: s.box.KeyID(), ReadOnly: p.ReadOnly})
	}
	if id == "" {
		err = s.st.CreateConnection(ctx, row)
	} else {
		err = s.st.UpdateConnection(ctx, row)
	}
	if err != nil {
		return Connection{}, err
	}
	return s.Get(ctx, c.ID)
}

// SetParams replaces a connection's parameters only, everything else as
// saved (US-P111.2.2: a Kafka connection's masking rules and .proto files).
func (s *Service) SetParams(ctx context.Context, id, params string) (Connection, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return Connection{}, err
	}
	in := Input{Name: c.Name, Driver: c.Driver, Host: c.Host, Port: c.Port, Database: c.Database, Params: params, ShowSystem: c.ShowSystem}
	for _, p := range c.Profiles {
		in.Profiles = append(in.Profiles, ProfileInput{ID: p.ID, Name: p.Name, User: p.User, Secret: p.Secret, ReadOnly: p.ReadOnly})
	}
	if c.SSH != nil {
		in.SSH = &SSHInput{Host: c.SSH.Host, Port: c.SSH.Port, User: c.SSH.User, Auth: c.SSH.Auth, Secret: c.SSH.Secret, KnownHosts: c.SSH.KnownHosts}
	}
	return s.Save(ctx, id, in)
}

// profileFor finds the profile an update keeps the secret of: by id, then by
// name.
func (c *Connection) profileFor(p *Profile) *Profile {
	for i := range c.Profiles {
		if p.ID != "" && c.Profiles[i].ID == p.ID {
			return &c.Profiles[i]
		}
	}
	for i := range c.Profiles {
		if strings.EqualFold(c.Profiles[i].Name, p.Name) {
			return &c.Profiles[i]
		}
	}
	return nil
}

// Get reads a connection and opens its secrets.
func (s *Service) Get(ctx context.Context, id string) (Connection, error) {
	row, err := s.st.ConnectionByID(ctx, id)
	if err != nil {
		return Connection{}, err
	}
	return s.fromRow(row)
}

func (s *Service) fromRow(row store.ConnectionRow) (Connection, error) {
	c := Connection{
		ID: row.ID, Name: row.Name, Driver: row.Driver, Host: row.Host,
		Port: row.Port, Database: row.Database, Params: row.Params,
		ShowSystem: row.ShowSystem, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if s.box == nil {
		return Connection{}, ErrNoKey
	}
	for _, p := range row.Profiles {
		plain, err := s.box.Open(p.Secret, p.KeyID)
		if err != nil {
			return Connection{}, fmt.Errorf("profile %s: %w", p.Name, err)
		}
		c.Profiles = append(c.Profiles, Profile{ID: p.ID, Name: p.Name, User: p.User, Secret: plain, ReadOnly: p.ReadOnly})
	}
	if row.SSHHost != "" || row.SSHUser != "" {
		plain, err := s.box.Open(row.SSHSecret, row.SSHKeyID)
		if err != nil {
			return Connection{}, fmt.Errorf("the SSH tunnel: %w", err)
		}
		c.SSH = &SSH{Host: row.SSHHost, Port: row.SSHPort, User: row.SSHUser, Auth: row.SSHAuth, Secret: plain, KnownHosts: row.SSHKnownHosts}
	}
	return c, nil
}

// List reads every connection.
func (s *Service) List(ctx context.Context) ([]Connection, error) {
	rows, err := s.st.Connections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rows))
	for _, row := range rows {
		c, err := s.fromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Delete removes a connection with its profiles and accepted host keys.
func (s *Service) Delete(ctx context.Context, id string) error { return s.st.DeleteConnection(ctx, id) }

// VisibleConnection is what someone without admin may learn (AC6): the
// connection's name, its driver and the databases their grants allow — never
// the host, the user or a profile.
type VisibleConnection struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Driver    string   `json:"driver"`
	Databases []string `json:"databases"`
}

// Visible lists the connections userID may use (AC6): the connections their
// grants name, with the union of the databases those grants allow — never the
// host, the user or a profile.
func (s *Service) Visible(ctx context.Context, userID string) ([]VisibleConnection, error) {
	perms, err := authz.Permissions(ctx, s.st, userID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*VisibleConnection, len(perms))
	every := make(map[string]bool, len(perms))
	var order []string
	for _, p := range perms {
		c := byID[p.Connection]
		if c == nil {
			row, err := s.st.ConnectionByID(ctx, p.Connection)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			c = &VisibleConnection{ID: row.ID, Name: row.Name, Driver: row.Driver, Databases: []string{}}
			byID[p.Connection] = c
			order = append(order, p.Connection)
		}
		for _, d := range p.Databases {
			if d == "*" {
				every[p.Connection] = true
				continue
			}
			if !containsString(c.Databases, d) {
				c.Databases = append(c.Databases, d)
			}
		}
	}
	out := make([]VisibleConnection, 0, len(order))
	for _, id := range order {
		c := byID[id]
		if every[id] {
			c.Databases = []string{"*"}
		} else {
			sort.Strings(c.Databases)
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// HostKeys lists the SSH fingerprints accepted for a connection.
func (s *Service) HostKeys(ctx context.Context, id string) ([]string, error) {
	if _, err := s.st.ConnectionByID(ctx, id); err != nil {
		return nil, err
	}
	return s.st.SSHHostKeys(ctx, id)
}

// AcceptHostKey records a fingerprint the admin accepted after seeing it in a
// HostKeyError (AC3).
func (s *Service) AcceptHostKey(ctx context.Context, id, fingerprint string) error {
	fingerprint = strings.TrimSpace(fingerprint)
	if !strings.HasPrefix(fingerprint, "SHA256:") || len(fingerprint) < len("SHA256:")+8 {
		return bad("a host key fingerprint looks like SHA256:… (the format of ssh-keygen -lf)")
	}
	if _, err := s.st.ConnectionByID(ctx, id); err != nil {
		return err
	}
	return s.st.AddSSHHostKey(ctx, id, fingerprint)
}

// ProfileResult is what API-CONN-TEST says about one profile.
type ProfileResult struct {
	Profile           string   `json:"profile"`
	OK                bool     `json:"ok"`
	Version           string   `json:"version,omitempty"`
	Databases         []string `json:"databases"`
	BroaderThanGrants bool     `json:"broaderThanGrants"`
	Error             string   `json:"error,omitempty"`
}

// Test opens the connection once (through SSH when it has one) and tries every
// profile (AC4). A host key that is not accepted yet is a HostKeyError.
func (s *Service) Test(ctx context.Context, id string) ([]ProfileResult, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	var dial dbc.DialFunc
	if c.SSH != nil && c.Driver != dbc.SQLite {
		accepted, err := s.st.SSHHostKeys(ctx, id)
		if err != nil {
			return nil, err
		}
		seen := make(map[string]bool, len(accepted))
		for _, f := range accepted {
			seen[f] = true
		}
		t, err := OpenTunnel(ctx, *c.SSH, func(fp string) bool { return seen[fp] })
		if err != nil {
			return nil, err
		}
		defer t.Close()
		dial = t.Dial
	}
	out := make([]ProfileResult, 0, len(c.Profiles))
	for _, p := range c.Profiles {
		r := testProfile(ctx, c, p, dial)
		granted, err := s.st.GrantDatabases(ctx, id, p.Name)
		if err != nil {
			return nil, err
		}
		r.BroaderThanGrants = broaderThanGrants(r.Databases, granted)
		out = append(out, r)
	}
	return out, nil
}

// Probe is what a connection being edited reached (the editor's Test
// connection): the server's answer before the connection is saved.
type Probe struct {
	OK        bool     `json:"ok"`
	Version   string   `json:"version,omitempty"`
	Database  string   `json:"database,omitempty"`
	Via       string   `json:"via,omitempty"`
	Databases []string `json:"databases"`
	Error     string   `json:"error,omitempty"`
}

// ProbeDraft tests a connection as the editor has it, without saving it. id
// names the saved connection whose secrets (and SSH tunnel) fill what the
// input leaves out.
func (s *Service) ProbeDraft(ctx context.Context, id string, in Input) (Probe, error) {
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "test"
	}
	c, err := Validate(in, s.root)
	if err != nil {
		return Probe{}, err
	}
	if id != "" {
		old, err := s.Get(ctx, id)
		if err != nil {
			return Probe{}, err
		}
		c.ID = id
		for i := range c.Profiles {
			p := &c.Profiles[i]
			if p.Secret == "" {
				if o := old.profileFor(p); o != nil {
					p.Secret = o.Secret
				}
			}
		}
		if c.SSH == nil {
			c.SSH = old.SSH
		} else if c.SSH.Secret == "" && old.SSH != nil {
			c.SSH.Secret = old.SSH.Secret
		}
	}
	dial, tunnel, err := s.dialFor(ctx, c)
	if err != nil {
		return Probe{}, err
	}
	if tunnel != nil {
		defer tunnel.Close()
	}
	r := testProfile(ctx, c, c.Profiles[0], dial)
	out := Probe{OK: r.OK, Version: r.Version, Database: c.Database, Databases: r.Databases, Error: r.Error}
	if tunnel != nil {
		out.Via = "SSH tunnel"
	}
	return out, nil
}

func testProfile(ctx context.Context, c Connection, p Profile, dial dbc.DialFunc) ProfileResult {
	r := ProfileResult{Profile: p.Name, Databases: []string{}}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var version string
	var dbs []string
	var err error
	switch c.Driver {
	case dbc.Redis:
		version, dbs, err = probeRedis(tctx, c, p, dial)
	case dbc.Elasticsearch:
		version, dbs, err = probeElastic(tctx, c, p, dial)
	case dbc.S3:
		version, dbs, err = probeS3(tctx, c, p, dial)
	default:
		var db *dbc.DB
		if db, err = dbc.Open(tctx, c.Spec(p, dial)); err == nil {
			defer db.Close()
			version, _ = db.Info(tctx)
			dbs = databases(tctx, db, c.Driver)
		}
	}
	if err != nil {
		r.Error = redact(err, p.Secret, sshSecret(c))
		return r
	}
	r.OK, r.Version = true, version
	if dbs != nil {
		r.Databases = dbs
	}
	return r
}

// databases lists what a profile sees: the server's databases where the
// engine has several, and the tree's schemas (SQLite: "main").
func databases(ctx context.Context, db *dbc.DB, driver string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	add := func(names []string) {
		for _, n := range names {
			if n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	if driver == dbc.Postgres || driver == dbc.MySQL {
		add(db.ServerDatabases(ctx))
	}
	if tree, err := db.Tree(ctx); err == nil {
		for _, sch := range tree {
			add([]string{sch.Name})
		}
	}
	return out
}

// broaderThanGrants reports whether seen holds a database the grants don't
// name ("*" names every database).
func broaderThanGrants(seen, granted []string) bool {
	if len(granted) == 0 {
		return false
	}
	allowed := make(map[string]bool, len(granted))
	for _, g := range granted {
		allowed[strings.TrimSpace(g)] = true
	}
	if allowed["*"] {
		return false
	}
	for _, d := range seen {
		if !allowed[d] {
			return true
		}
	}
	return false
}

func redact(err error, secrets ...string) string {
	msg := err.Error()
	for _, s := range secrets {
		if len(s) >= 4 {
			msg = strings.ReplaceAll(msg, s, "***")
		}
	}
	return msg
}

func sshSecret(c Connection) string {
	if c.SSH == nil {
		return ""
	}
	return c.SSH.Secret
}

// OpenResult is one database opened for a profile. DB is nil for Redis,
// Elasticsearch and S3: those engines have their own browser and no SQL handle.
type OpenResult struct {
	DB       *dbc.DB
	Tunnel   *Tunnel
	Info     DBInfo
	ReadOnly bool
}

// Close ends the database and its tunnel.
func (o OpenResult) Close() error {
	var errs []error
	if o.DB != nil {
		errs = append(errs, o.DB.Close())
	}
	if o.Tunnel != nil {
		errs = append(errs, o.Tunnel.Close())
	}
	return errors.Join(errs...)
}

// DBInfo is what opening reached: the engine, its version, the database it is
// in, the SSH host it went through and the databases the profile sees.
type DBInfo struct {
	Driver    string   `json:"driver"`
	Version   string   `json:"version"`
	Database  string   `json:"database,omitempty"`
	Via       string   `json:"via,omitempty"`
	Databases []string `json:"databases"`
}

// OpenProfile opens one profile of a connection (through SSH when it has one)
// and reads what it reached. The caller closes the DB and the tunnel.
func (s *Service) OpenProfile(ctx context.Context, id, profileName string) (OpenResult, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return OpenResult{}, err
	}
	var p *Profile
	for i := range c.Profiles {
		if strings.EqualFold(c.Profiles[i].Name, profileName) {
			p = &c.Profiles[i]
			break
		}
	}
	if p == nil {
		return OpenResult{}, bad("connection %q has no profile %q", c.Name, profileName)
	}
	dial, tunnel, err := s.dialFor(ctx, c)
	if err != nil {
		return OpenResult{}, err
	}
	res := OpenResult{Tunnel: tunnel, ReadOnly: p.ReadOnly}
	if c.Driver == dbc.Redis || c.Driver == dbc.Elasticsearch || c.Driver == dbc.S3 {
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var version string
		var dbs []string
		switch c.Driver {
		case dbc.Redis:
			version, dbs, err = probeRedis(pctx, c, *p, dial)
		case dbc.Elasticsearch:
			version, dbs, err = probeElastic(pctx, c, *p, dial)
		default:
			version, dbs, err = probeS3(pctx, c, *p, dial)
		}
		if err != nil {
			if tunnel != nil {
				_ = tunnel.Close()
			}
			return OpenResult{}, openError(err, *p, c)
		}
		if tunnel != nil {
			_ = tunnel.Close()
			res.Tunnel = nil
		}
		res.Info = DBInfo{Driver: c.Driver, Version: version, Databases: stringList(dbs)}
		if c.SSH != nil {
			res.Info.Via = c.SSH.Host
		}
		return res, nil
	}
	db, err := dbc.Open(ctx, c.Spec(*p, dial))
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		return OpenResult{}, openError(err, *p, c)
	}
	version, current := db.Info(ctx)
	res.DB = db
	res.Info = DBInfo{Driver: c.Driver, Version: version, Database: current, Databases: stringList(databases(ctx, db, c.Driver))}
	if c.SSH != nil {
		res.Info.Via = c.SSH.Host
	}
	return res, nil
}

// OpenRedisProfile opens a Redis profile for its browser (through SSH when the
// connection has one). The caller closes the client and the tunnel.
func (s *Service) OpenRedisProfile(ctx context.Context, id, profileName string) (*redisc.Client, *Tunnel, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if c.Driver != dbc.Redis {
		return nil, nil, bad("connection %q is not a Redis connection", c.Name)
	}
	var p *Profile
	for i := range c.Profiles {
		if strings.EqualFold(c.Profiles[i].Name, profileName) {
			p = &c.Profiles[i]
			break
		}
	}
	if p == nil {
		return nil, nil, bad("connection %q has no profile %q", c.Name, profileName)
	}
	db := 0
	if d := strings.TrimSpace(c.Database); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 0 {
			return nil, nil, bad("a Redis database is a number (0, 1, 2…), not %q", d)
		}
		db = n
	}
	dial, tunnel, err := s.dialFor(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	cl, err := redisc.Open(ctx, redisc.Spec{
		Host: c.Host, Port: c.Port, User: p.User, Password: p.Secret,
		DB: db, Params: c.Params, Dial: dial,
	})
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		return nil, nil, openError(err, *p, c)
	}
	return cl, tunnel, nil
}

// OpenS3Profile opens an S3 profile for its browser (through SSH when the
// connection has one). The caller closes the client and the tunnel.
func (s *Service) OpenS3Profile(ctx context.Context, id, profileName string) (*s3c.Client, *Tunnel, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if c.Driver != dbc.S3 {
		return nil, nil, bad("connection %q is not an S3 connection", c.Name)
	}
	var p *Profile
	for i := range c.Profiles {
		if strings.EqualFold(c.Profiles[i].Name, profileName) {
			p = &c.Profiles[i]
			break
		}
	}
	if p == nil {
		return nil, nil, bad("connection %q has no profile %q", c.Name, profileName)
	}
	// Same scheme and port as the probe: a bare host is http unless the params
	// ask for TLS, and Addr carries the port the S3 client must dial.
	cfg, err := s3c.Parse(s3Endpoint(c), c.Params)
	if err != nil {
		return nil, nil, err
	}
	cfg.AccessKey, cfg.SecretKey = p.User, p.Secret
	dial, tunnel, err := s.dialFor(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	if dial != nil {
		cfg.Dial = dial
	}
	cl, err := s3c.New(ctx, cfg)
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		return nil, nil, openError(err, *p, c)
	}
	return cl, tunnel, nil
}

// OpenElasticProfile opens an Elasticsearch connection for one profile: the
// REST client and the SSH tunnel (nil: none), both closed by the caller.
func (s *Service) OpenElasticProfile(ctx context.Context, id, profileName string) (*esc.Client, *Tunnel, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if c.Driver != dbc.Elasticsearch {
		return nil, nil, bad("connection %q is not an Elasticsearch connection", c.Name)
	}
	var p *Profile
	for i := range c.Profiles {
		if strings.EqualFold(c.Profiles[i].Name, profileName) {
			p = &c.Profiles[i]
			break
		}
	}
	if p == nil {
		return nil, nil, bad("connection %q has no profile %q", c.Name, profileName)
	}
	dial, tunnel, err := s.dialFor(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	cl, err := esc.Open(elasticSpec(c, *p, dial))
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		return nil, nil, openError(err, *p, c)
	}
	return cl, tunnel, nil
}

// dialFor opens the SSH tunnel a connection goes through (nil when it has none).
func (s *Service) dialFor(ctx context.Context, c Connection) (dbc.DialFunc, *Tunnel, error) {
	if c.SSH == nil || c.Driver == dbc.SQLite {
		return nil, nil, nil
	}
	accepted, err := s.st.SSHHostKeys(ctx, c.ID)
	if err != nil {
		return nil, nil, err
	}
	seen := make(map[string]bool, len(accepted))
	for _, f := range accepted {
		seen[f] = true
	}
	t, err := OpenTunnel(ctx, *c.SSH, func(fp string) bool { return seen[fp] })
	if err != nil {
		return nil, nil, err
	}
	return t.Dial, t, nil
}

// openError turns a driver error into a message without a secret; a
// HostKeyError is kept so the API can answer 409 with its fingerprint.
func openError(err error, p Profile, c Connection) error {
	var hk *HostKeyError
	if errors.As(err, &hk) {
		return err
	}
	return errors.New(redact(err, p.Secret, sshSecret(c)))
}

func stringList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
