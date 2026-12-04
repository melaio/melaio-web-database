// SPDX-License-Identifier: AGPL-3.0-only

package conn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
	"golang.org/x/crypto/ssh"
)

func TestValidate(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "app.db")
	writeFile(t, db)

	pg := Input{Name: "shop", Driver: dbc.Postgres, Host: "db", Profiles: []ProfileInput{{Name: "ro", User: "ro", Secret: "pw"}}}
	c, err := Validate(pg, root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 5432 || c.Name != "shop" || len(c.Profiles) != 1 {
		t.Fatalf("validated: %+v", c)
	}
	pg.Port = 6543
	if c, err = Validate(pg, root); err != nil || c.Port != 6543 {
		t.Fatalf("explicit port: %+v %v", c, err)
	}

	bad := map[string]Input{
		"no name":            {Driver: dbc.Postgres, Profiles: []ProfileInput{{Name: "ro"}}},
		"unknown driver":     {Name: "x", Driver: "oracle", Profiles: []ProfileInput{{Name: "ro"}}},
		"no profile":         {Name: "x", Driver: dbc.Postgres},
		"duplicate profiles": {Name: "x", Driver: dbc.Postgres, Profiles: []ProfileInput{{Name: "ro"}, {Name: "RO"}}},
		"s3 without port":    {Name: "x", Driver: dbc.S3, Profiles: []ProfileInput{{Name: "p", User: "k", Secret: "s"}}},
		"redis database":     {Name: "x", Driver: dbc.Redis, Database: "many", Profiles: []ProfileInput{{Name: "p"}}},
		"sqlite with ssh":    {Name: "x", Driver: dbc.SQLite, Database: db, Profiles: []ProfileInput{{Name: "p"}}, SSH: &SSHInput{Host: "bastion"}},
		"ssh without user":   {Name: "x", Driver: dbc.Postgres, Profiles: []ProfileInput{{Name: "p"}}, SSH: &SSHInput{Host: "bastion"}},
	}
	for name, in := range bad {
		if _, err := Validate(in, root); !IsValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSQLiteRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	inside := filepath.Join(root, "app.db")
	writeFile(t, inside)
	out := filepath.Join(outside, "app.db")
	writeFile(t, out)

	want, err := filepath.EvalSymlinks(inside)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := SQLitePath(root, inside); err != nil || got != want {
		t.Fatalf("inside: %q %v", got, err)
	}
	if _, err := SQLitePath(root, out); !IsValidation(err) {
		t.Fatalf("outside: %v", err)
	}
	traversal := filepath.Join(root, "..", filepath.Base(outside), "app.db")
	if _, err := SQLitePath(root, traversal); !IsValidation(err) {
		t.Fatalf("a path with .. that leaves SQLITE_ROOT: %v", err)
	}
	link := filepath.Join(root, "link.db")
	if err := os.Symlink(out, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if _, err := SQLitePath(root, link); !IsValidation(err) {
		t.Fatalf("a symlink that leaves SQLITE_ROOT: %v", err)
	}
}

func TestBroaderThanGrants(t *testing.T) {
	for _, c := range []struct {
		seen, granted []string
		want          bool
	}{
		{[]string{"shop"}, nil, false},
		{[]string{"shop", "other"}, []string{"shop"}, true},
		{[]string{"shop"}, []string{"*"}, false},
		{[]string{"shop"}, []string{"shop", "other"}, false},
	} {
		if got := broaderThanGrants(c.seen, c.granted); got != c.want {
			t.Errorf("broaderThanGrants(%v, %v) = %v, want %v", c.seen, c.granted, got, c.want)
		}
	}
}

func TestSSHHostKeyAndTunnel(t *testing.T) {
	srv := newSSHD(t)
	host, portStr, err := net.SplitHostPort(srv.addr)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	s := SSH{Host: host, Port: port, User: "deploy", Auth: "key", Secret: clientKeyPEM(t)}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = OpenTunnel(ctx, s, func(string) bool { return false })
	var hk *HostKeyError
	if !errors.As(err, &hk) {
		t.Fatalf("an unknown host key must be refused: %v", err)
	}
	if want := ssh.FingerprintSHA256(srv.host.PublicKey()); hk.Fingerprint != want {
		t.Fatalf("fingerprint %q, want %q", hk.Fingerprint, want)
	}

	tunnel, err := OpenTunnel(ctx, s, func(fp string) bool { return fp == hk.Fingerprint })
	if err != nil {
		t.Fatalf("accepted host key: %v", err)
	}
	defer tunnel.Close()
	echo := echoServer(t)
	c, err := tunnel.Dial(ctx, "tcp", echo)
	if err != nil {
		t.Fatalf("dial through the tunnel: %v", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo: %q %v", buf, err)
	}

	auth := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(srv.host.PublicKey())))
	known := s
	known.KnownHosts = "bastion.example " + auth
	kt, err := OpenTunnel(ctx, known, func(string) bool { return false })
	if err != nil {
		t.Fatalf("known_hosts: %v", err)
	}
	kt.Close()

	pw := s
	pw.Auth, pw.Secret = "password", "anything"
	pt, err := OpenTunnel(ctx, pw, func(string) bool { return true })
	if err != nil {
		t.Fatalf("password auth: %v", err)
	}
	pt.Close()
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func clientKeyPEM(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

type testSSHD struct {
	addr string
	host ssh.Signer
}

func newSSHD(t *testing.T) *testSSHD {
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
			go serveSSH(raw, cfg)
		}
	}()
	return &testSSHD{addr: ln.Addr().String(), host: signer}
}

func serveSSH(raw net.Conn, cfg *ssh.ServerConfig) {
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
			_ = nc.Reject(ssh.ConnectionFailed, "bad direct-tcpip payload")
			continue
		}
		go forwardSSH(nc, p.Host, int(p.Port))
	}
}

func forwardSSH(nc ssh.NewChannel, host string, port int) {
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

func echoServer(t *testing.T) string {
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
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	return ln.Addr().String()
}
