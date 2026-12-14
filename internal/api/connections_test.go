// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/config"
	"github.com/melaio/melaio-web-db/internal/secret"
	"golang.org/x/crypto/ssh"
)

func newConnEnv(t *testing.T) (*env, string) {
	t.Helper()
	return newConnEnvAt(t, t.TempDir())
}

// newConnEnvAt is newConnEnv on the data directory dataDir.
func newConnEnvAt(t *testing.T, dataDir string) (*env, string) {
	t.Helper()
	root := t.TempDir()
	return newEnvAt(t, &config.Config{MasterKey: bytes.Repeat([]byte{7}, 32), SQLiteRoot: root}, dataDir), root
}

func driverInput(t *testing.T, root, name, driver string) map[string]any {
	t.Helper()
	in := map[string]any{
		"name": name, "driver": driver, "host": "db.internal", "database": "app", "params": "",
		"profiles": []map[string]any{{"name": "ro", "user": "app_ro", "secret": "secret-" + name, "readOnly": true}},
	}
	switch driver {
	case "sqlite":
		path := filepath.Join(root, name+".db")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		in["host"], in["database"] = "", path
	case "s3":
		in["port"], in["database"] = 9000, ""
	case "redis":
		in["port"], in["database"] = 6379, "0"
	case "elasticsearch":
		in["port"] = 9200
	}
	return in
}

func createConnection(t *testing.T, e *env, s *session, in map[string]any) map[string]any {
	t.Helper()
	w := e.request("POST", "/api/connections", in, s, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create %v: %d %s", in["name"], w.Code, w.Body)
	}
	return decode(t, w)["connection"].(map[string]any)
}

// US-P111.1.1/AC3: a Kafka connection's service passwords and tokens stay out
// of the connections list, and saving it back as listed keeps them.
func TestKafkaServiceSecretsStayOutOfTheList(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	in := driverInput(t, root, "k", "kafka")
	in["database"] = ""
	in["params"] = url.Values{
		"sasl":   {"plain"},
		"sr.url": {"http://sr:8081"}, "sr.auth": {"basic"}, "sr.user": {"u"}, "sr.password": {"sr-pass"},
		"connect.1.name": {"main"}, "connect.1.url": {"http://c:8083"}, "connect.1.auth": {"bearer"}, "connect.1.token": {"c-token"},
		"prom.url": {"http://p:9090"},
	}.Encode()
	created := createConnection(t, e, admin, in)
	id := created["id"].(string)
	check := func(c map[string]any) {
		t.Helper()
		p, _ := c["params"].(string)
		if strings.Contains(p, "sr-pass") || strings.Contains(p, "c-token") || !strings.Contains(p, "sr.user=u") {
			t.Fatalf("params %q", p)
		}
		q, err := url.ParseQuery(p)
		if err != nil || !q.Has("sr.password") || q.Get("sr.password") != "" || !q.Has("connect.1.token") || q.Get("connect.1.token") != "" {
			t.Fatalf("a saved secret is listed empty: %q", p)
		}
	}
	check(created)
	w := e.request("GET", "/api/connections", nil, admin, nil)
	if body := w.Body.String(); strings.Contains(body, "sr-pass") || strings.Contains(body, "c-token") {
		t.Fatalf("the list holds a secret: %s", body)
	}
	check(decode(t, w)["connections"].([]any)[0].(map[string]any))

	in["params"] = created["params"]
	if w := e.request("PUT", "/api/connections/"+id, in, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	var stored string
	if err := e.st.DB.QueryRow(e.st.Rebind(`SELECT params FROM connection WHERE id = ?`), id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	q, err := url.ParseQuery(stored)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("sr.password") != "sr-pass" || q.Get("connect.1.token") != "c-token" {
		t.Fatalf("saved back as listed, stored params %q", stored)
	}
}

func TestConnectionCRUDAllDrivers(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	var pgID, pgProfileID, before string
	for _, driver := range []string{"postgres", "mysql", "sqlite", "mongodb", "clickhouse", "redis", "elasticsearch", "s3"} {
		name := "c-" + driver
		conn := createConnection(t, e, admin, driverInput(t, root, name, driver))
		if conn["name"] != name || conn["driver"] != driver {
			t.Fatalf("%s: %v", driver, conn)
		}
		if _, ok := conn["secret"]; ok {
			t.Fatalf("%s: the connection holds a secret field", driver)
		}
		profs := conn["profiles"].([]any)
		if len(profs) != 1 {
			t.Fatalf("%s profiles: %v", driver, profs)
		}
		p := profs[0].(map[string]any)
		if p["hasSecret"] != true {
			t.Fatalf("%s: hasSecret %v", driver, p)
		}
		if _, ok := p["secret"]; ok {
			t.Fatalf("%s: the profile holds a secret field", driver)
		}
		if driver == "postgres" {
			pgID, pgProfileID = conn["id"].(string), p["id"].(string)
		}
	}

	var keyID string
	if err := e.st.DB.QueryRow(e.st.Rebind(`SELECT secret, key_id FROM connection_profile WHERE id = ?`), pgProfileID).Scan(&before, &keyID); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(before, "v1:") || keyID == "" || strings.Contains(before, "secret-c-postgres") {
		t.Fatalf("stored secret %q key_id %q", before, keyID)
	}

	list := decode(t, e.request("GET", "/api/connections", nil, admin, nil))["connections"].([]any)
	if len(list) != 8 {
		t.Fatalf("list: %d", len(list))
	}

	upd := driverInput(t, root, "c-postgres", "postgres")
	upd["name"] = "c-postgres-renamed"
	prof := upd["profiles"].([]map[string]any)[0]
	prof["id"], prof["secret"] = pgProfileID, ""
	w := e.request("PUT", "/api/connections/"+pgID, upd, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	updated := decode(t, w)["connection"].(map[string]any)
	if updated["name"] != "c-postgres-renamed" || updated["profiles"].([]any)[0].(map[string]any)["hasSecret"] != true {
		t.Fatalf("updated: %v", updated)
	}
	var after string
	if err := e.st.DB.QueryRow(e.st.Rebind(`SELECT secret FROM connection_profile WHERE id = ?`), pgProfileID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := box.Open(after, keyID)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "secret-c-postgres" {
		t.Fatalf("an empty secret on PUT changed the stored one: %q", plain)
	}

	if w := e.request("DELETE", "/api/connections/"+pgID, nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/connections/"+pgID+"/test", nil, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("test a deleted connection: %d %s", w.Code, w.Body)
	}
	if list := decode(t, e.request("GET", "/api/connections", nil, admin, nil))["connections"].([]any); len(list) != 7 {
		t.Fatalf("after delete: %d", len(list))
	}
}

func TestConnectionSecretsNeverLeak(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	const dbSecret, sshSecret = "unique-db-password-9f3c", "unique-ssh-password-7a1b"
	file := filepath.Join(root, "shop.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{{"name": "ro", "secret": dbSecret, "readOnly": true}},
	}
	conn := createConnection(t, e, admin, in)
	id := conn["id"].(string)
	bodies := []string{}
	bodies = append(bodies, e.request("GET", "/api/connections", nil, admin, nil).Body.String())
	bodies = append(bodies, e.request("POST", "/api/connections/"+id+"/test", nil, admin, nil).Body.String())

	// A second connection with an SSH secret, created and updated but never opened.
	pg := map[string]any{
		"name": "pg", "driver": "postgres", "host": "db.internal",
		"profiles": []map[string]any{{"name": "ro", "user": "u", "secret": "db-password-4d2e"}},
		"ssh":      map[string]any{"host": "bastion", "user": "deploy", "auth": "password", "secret": sshSecret},
	}
	pgConn := createConnection(t, e, admin, pg)
	bodies = append(bodies, e.request("GET", "/api/connections", nil, admin, nil).Body.String())
	pgID := pgConn["id"].(string)
	pg["profiles"].([]map[string]any)[0]["id"] = pgConn["profiles"].([]any)[0].(map[string]any)["id"].(string)
	pg["profiles"].([]map[string]any)[0]["secret"] = ""
	w := e.request("PUT", "/api/connections/"+pgID, pg, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("update with empty secrets: %d %s", w.Code, w.Body)
	}
	bodies = append(bodies, w.Body.String())

	for _, body := range bodies {
		for _, secret := range []string{dbSecret, sshSecret, "db-password-4d2e"} {
			if strings.Contains(body, secret) {
				t.Fatalf("a response body holds %q: %s", secret, body)
			}
		}
	}
	for _, secret := range []string{dbSecret, sshSecret, "db-password-4d2e"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("the log holds %q: %s", secret, logs.String())
		}
	}
}

func TestSQLiteConnectionOutsideRoot(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	outside := t.TempDir()
	out := filepath.Join(outside, "x.db")
	if err := os.WriteFile(out, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	traversal := filepath.Join(root, "..", filepath.Base(outside), "x.db")
	link := filepath.Join(root, "link.db")
	if err := os.Symlink(out, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	for _, path := range []string{out, traversal, link} {
		in := map[string]any{"name": "bad", "driver": "sqlite", "database": path,
			"profiles": []map[string]any{{"name": "ro"}}}
		w := e.request("POST", "/api/connections", in, admin, nil)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if !strings.Contains(w.Body.String(), "SQLITE_ROOT") {
			t.Fatalf("%s: message %s", path, w.Body)
		}
	}
}

func TestNonAdminConnectionList(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	createConnection(t, e, admin, driverInput(t, root, "c-postgres", "postgres"))

	w := e.request("GET", "/api/connections", nil, member, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("member list: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "\"host\"") || strings.Contains(w.Body.String(), "\"profiles\"") || strings.Contains(w.Body.String(), "\"ssh\"") {
		t.Fatalf("member list leaks connection details: %s", w.Body)
	}
	if conns := decode(t, w)["connections"].([]any); len(conns) != 0 {
		t.Fatalf("without grants a member sees %v", conns)
	}
	if w := e.request("POST", "/api/connections", driverInput(t, root, "c2", "postgres"), member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member save: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/connections/x/test", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member test: %d %s", w.Code, w.Body)
	}
}

func TestConnectionTestSQLite(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	conn := createConnection(t, e, admin, driverInput(t, root, "c-sqlite", "sqlite"))

	w := e.request("POST", "/api/connections/"+conn["id"].(string)+"/test", nil, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	profs := decode(t, w)["profiles"].([]any)
	if len(profs) != 1 {
		t.Fatalf("profiles: %v", profs)
	}
	p := profs[0].(map[string]any)
	if p["ok"] != true || p["broaderThanGrants"] != false {
		t.Fatalf("profile: %v", p)
	}
	dbs := p["databases"].([]any)
	found := false
	for _, d := range dbs {
		found = found || d == "main"
	}
	if !found {
		t.Fatalf("databases: %v", dbs)
	}
}

func TestConnectionSSHHostKeyFlow(t *testing.T) {
	e, _ := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	srv := newAPISshd(t)
	redisAddr := fakeRedis(t)
	sh, sp, _ := net.SplitHostPort(srv.addr)
	sport, _ := strconv.Atoi(sp)
	rh, rp, _ := net.SplitHostPort(redisAddr)
	rport, _ := strconv.Atoi(rp)

	in := map[string]any{
		"name": "redis", "driver": "redis", "host": rh, "port": rport, "database": "0",
		"profiles": []map[string]any{{"name": "p"}},
		"ssh":      map[string]any{"host": sh, "port": sport, "user": "deploy", "auth": "password", "secret": "anything"},
	}
	conn := createConnection(t, e, admin, in)
	id := conn["id"].(string)

	w := e.request("POST", "/api/connections/"+id+"/test", nil, admin, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("unknown host key: %d %s", w.Code, w.Body)
	}
	fp, _ := decode(t, w)["fingerprint"].(string)
	if !strings.HasPrefix(fp, "SHA256:") {
		t.Fatalf("fingerprint: %q", fp)
	}

	if w := e.request("POST", "/api/connections/"+id+"/host-keys", map[string]string{"fingerprint": fp}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("accept host key: %d %s", w.Code, w.Body)
	}
	if keys := decode(t, e.request("GET", "/api/connections/"+id+"/host-keys", nil, admin, nil))["fingerprints"].([]any); len(keys) != 1 || keys[0] != fp {
		t.Fatalf("host keys: %v", keys)
	}

	w = e.request("POST", "/api/connections/"+id+"/test", nil, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("test after accepting: %d %s", w.Code, w.Body)
	}
	p := decode(t, w)["profiles"].([]any)[0].(map[string]any)
	if p["ok"] != true || p["version"] != "7.2.0" {
		t.Fatalf("profile: %v", p)
	}
	if dbs := p["databases"].([]any); len(dbs) != 16 {
		t.Fatalf("databases: %v", dbs)
	}
}

type apiSSHD struct {
	addr string
	host ssh.Signer
}

func newAPISshd(t *testing.T) *apiSSHD {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go serveAPISSH(raw, cfg)
		}
	}()
	return &apiSSHD{addr: ln.Addr().String(), host: signer}
}

func serveAPISSH(raw net.Conn, cfg *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		raw.Close()
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "direct-tcpip" {
			_ = nc.Reject(ssh.UnknownChannelType, "direct-tcpip only")
			continue
		}
		var p struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "bad payload")
			continue
		}
		go forwardAPISSH(nc, p.Host, int(p.Port))
	}
}

func forwardAPISSH(nc ssh.NewChannel, host string, port int) {
	target, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	defer target.Close()
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	go io.Copy(target, ch)
	_, _ = io.Copy(ch, target)
}

// fakeRedis speaks enough RESP for the Redis probe: PING, INFO server and
// CONFIG GET databases.
func fakeRedis(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeRedis(c)
		}
	}()
	return ln.Addr().String()
}

func serveFakeRedis(c net.Conn) {
	defer c.Close()
	rd := bufio.NewReader(c)
	for {
		args, err := readRESP(rd)
		if err != nil {
			return
		}
		if len(args) == 0 {
			continue
		}
		switch strings.ToUpper(args[0]) {
		case "PING":
			fmt.Fprint(c, "+PONG\r\n")
		case "INFO":
			body := "redis_version:7.2.0"
			fmt.Fprintf(c, "$%d\r\n%s\r\n", len(body), body)
		case "CONFIG":
			fmt.Fprint(c, "*2\r\n$9\r\ndatabases\r\n$2\r\n16\r\n")
		default:
			fmt.Fprint(c, "-ERR unknown command\r\n")
		}
	}
}

func readRESP(rd *bufio.Reader) ([]string, error) {
	line, err := rd.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSpace(line)
	if len(line) == 0 || line[0] != '*' {
		return nil, fmt.Errorf("want an array, got %q", line)
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		h, err := rd.ReadString('\n')
		if err != nil {
			return nil, err
		}
		h = strings.TrimSpace(h)
		if len(h) == 0 || h[0] != '$' {
			return nil, fmt.Errorf("want a bulk string, got %q", h)
		}
		l, err := strconv.Atoi(h[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, l+2)
		if _, err := io.ReadFull(rd, buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:l]))
	}
	return out, nil
}
