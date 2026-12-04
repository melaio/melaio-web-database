// SPDX-License-Identifier: AGPL-3.0-only

package conn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// HostKeyError is an SSH host whose key the connection has not accepted yet.
type HostKeyError struct {
	Fingerprint string
	Addr        string
}

func (e *HostKeyError) Error() string {
	return fmt.Sprintf("the SSH host %s is not known (fingerprint %s): accept its fingerprint for this connection first", e.Addr, e.Fingerprint)
}

// Tunnel is the SSH connection every database connection of a connection
// goes through.
type Tunnel struct{ client *ssh.Client }

// Close ends the tunnel.
func (t *Tunnel) Close() error { return t.client.Close() }

// Dial opens one connection through the tunnel; it is the dbc.Spec.Dial of
// every profile.
func (t *Tunnel) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		c, err := t.client.Dial(network, addr)
		ch <- result{c, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.conn, r.err
	}
}

// OpenTunnel signs in to the SSH host. accept says whether the admin accepted
// a fingerprint before; a key listed in the connection's known_hosts is
// accepted too. Any other key is refused with HostKeyError (AC3).
func OpenTunnel(ctx context.Context, s SSH, accept func(fingerprint string) bool) (*Tunnel, error) {
	port := s.Port
	if port == 0 {
		port = 22
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))
	hostKey := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if accept(fp) || knownHostsHas(s.KnownHosts, key) {
			return nil
		}
		return &HostKeyError{Fingerprint: fp, Addr: addr}
	}
	var auth []ssh.AuthMethod
	if s.Auth == "password" {
		auth = append(auth, ssh.Password(s.Secret))
	} else {
		signer, err := ssh.ParsePrivateKey([]byte(s.Secret))
		if err != nil {
			return nil, fmt.Errorf("the SSH private key can't be read: %v", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	cfg := &ssh.ClientConfig{User: s.User, Auth: auth, HostKeyCallback: hostKey, Timeout: 15 * time.Second}
	d := net.Dialer{Timeout: 15 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connecting to the SSH host %s: %w", addr, err)
	}
	c, chans, reqs, err := ssh.NewClientConn(raw, addr, cfg)
	if err != nil {
		raw.Close()
		var hk *HostKeyError
		if errors.As(err, &hk) {
			return nil, hk
		}
		return nil, fmt.Errorf("signing in to the SSH host %s: %w", addr, err)
	}
	return &Tunnel{client: ssh.NewClient(c, chans, reqs)}, nil
}

// knownHostsHas reports whether key is one of the lines the admin put in
// known_hosts. Hashed host names are skipped; the key itself still matches.
func knownHostsHas(text string, key ssh.PublicKey) bool {
	want := string(key.Marshal())
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 || strings.HasPrefix(f[0], "|") {
			continue
		}
		got, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.Join(f[1:], " ")))
		if err != nil {
			continue
		}
		if string(got.Marshal()) == want {
			return true
		}
	}
	return false
}
