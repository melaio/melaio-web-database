// SPDX-License-Identifier: AGPL-3.0-only

// Package esc talks to Elasticsearch — and OpenSearch, which answers the same
// REST API — one request at a time: basic auth, TLS, an optional path prefix
// and a dialer for the SSH tunnel.
package esc

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// MaxBody bounds how much of an answer is kept; the rest is cut (the Console
// says so rather than showing a partial JSON as if it were whole).
const MaxBody = 32 << 20

// DialFunc dials the cluster's address (an SSH tunnel's dialer).
type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// Spec is where and how the cluster answers.
type Spec struct {
	Endpoint   string // http://host:port — the scheme picks TLS
	Prefix     string // the path a proxy serves the API under, e.g. /elasticsearch
	User       string
	Password   string
	Insecure   bool   // accept any certificate
	CAFile     string // PEM the cluster's certificate is checked against
	ServerName string // the name on the certificate, and the Host the requests ask for
	Dial       DialFunc
}

// Client sends requests to one cluster.
type Client struct {
	http *http.Client
	base *url.URL
	user string
	pass string
	host string
}

// Open builds the client.
func Open(s Spec) (*Client, error) {
	endpoint := strings.TrimSpace(s.Endpoint)
	if endpoint == "" {
		return nil, errors.New("an Elasticsearch connection needs an endpoint")
	}
	base, err := url.Parse(endpoint)
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("the endpoint %q is not a URL (http://host:port)", endpoint)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, fmt.Errorf("the endpoint %q must start with http:// or https://", endpoint)
	}
	if p := strings.Trim(strings.TrimSpace(s.Prefix), "/"); p != "" {
		base.Path = "/" + p
	} else {
		base.Path = ""
	}
	tr := &http.Transport{DialContext: s.Dial}
	if base.Scheme == "https" {
		cfg := &tls.Config{ServerName: s.ServerName, InsecureSkipVerify: s.Insecure} //nolint:gosec // only with insecure=true
		if s.CAFile != "" {
			pem, err := os.ReadFile(s.CAFile)
			if err != nil {
				return nil, fmt.Errorf("reading the CA certificate: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("the CA file %s holds no certificate", s.CAFile)
			}
			cfg.RootCAs = pool
		}
		tr.TLSClientConfig = cfg
	}
	return &Client{http: &http.Client{Transport: tr}, base: base, user: s.User, pass: s.Password, host: s.ServerName}, nil
}

// Response is what the cluster answered — an error status is an answer too.
type Response struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
	MS     int64  `json:"ms"`
	Cut    bool   `json:"cut,omitempty"`
}

// Request sends one request; path is absolute ("/_search?size=5") and the
// client's prefix goes before it.
func (c *Client) Request(ctx context.Context, method, path string, body []byte) (Response, error) {
	ref, err := url.Parse(path)
	if err != nil {
		return Response{}, fmt.Errorf("the path %q can't be read: %w", path, err)
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.TrimPrefix(ref.Path, "/")
	u.RawPath = ""
	u.RawQuery = ref.RawQuery
	var r io.Reader
	if len(body) > 0 {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.user != "" || c.pass != "" {
		req.SetBasicAuth(c.user, c.pass)
	}
	if c.host != "" {
		req.Host = c.host
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return Response{}, err
	}
	out := Response{Status: resp.StatusCode, Body: string(b), MS: time.Since(start).Milliseconds()}
	if len(b) > MaxBody {
		out.Body, out.Cut = string(b[:MaxBody]), true
	}
	return out, nil
}

// Close ends the client's idle connections.
func (c *Client) Close() error {
	c.http.CloseIdleConnections()
	return nil
}
