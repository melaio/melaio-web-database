// SPDX-License-Identifier: Apache-2.0

// Package mail sends this server's email through an SMTP server: the invite
// link, and a share link to its recipients. With no SMTP server configured the
// inviter or sharer copies the link instead.
package mail

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	netmail "net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Config is one SMTP server. Port 465 uses TLS from the first byte; any other
// port uses STARTTLS when the server offers it.
type Config struct {
	Host     string // SMTP_HOST
	Port     int    // SMTP_PORT, 587 by default
	User     string // SMTP_USER, empty for a relay that takes no login
	Password string // SMTP_PASSWORD
	From     string // SMTP_FROM, the From: address
	Insecure bool   // SMTP_TLS_INSECURE: accept a certificate that does not verify
}

// Mailer sends one message per call over a new SMTP connection.
type Mailer struct {
	cfg     Config
	from    *netmail.Address
	tlsConf *tls.Config
	timeout time.Duration
}

// New checks c and returns the mailer it describes.
func New(c Config) (*Mailer, error) {
	c.Host = strings.TrimSpace(c.Host)
	if c.Host == "" {
		return nil, errors.New("mail: SMTP host is empty")
	}
	if c.Port == 0 {
		c.Port = 587
	}
	if c.Port < 1 || c.Port > 65535 {
		return nil, fmt.Errorf("mail: SMTP port %d is not 1 to 65535", c.Port)
	}
	if (c.User == "") != (c.Password == "") {
		return nil, errors.New("mail: SMTP user and password must be set together")
	}
	from, err := netmail.ParseAddress(strings.TrimSpace(c.From))
	if err != nil {
		return nil, fmt.Errorf("mail: SMTP from %q is not an address", c.From)
	}
	// SMTP_TLS_INSECURE is for an internal mail server whose certificate is
	// self-signed; it never applies to the default configuration.
	tlsConf := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: c.Insecure}
	return &Mailer{cfg: c, from: from, tlsConf: tlsConf, timeout: 20 * time.Second}, nil
}

// Send delivers one plain-text message to to.
func (m *Mailer) Send(ctx context.Context, to, subject, body string) error {
	rcpt, err := netmail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("mail: %q is not an address: %w", to, err)
	}
	msg := m.message(rcpt, subject, body)
	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	d := &net.Dialer{Timeout: m.timeout}
	var conn net.Conn
	if m.cfg.Port == 465 {
		conn, err = tls.DialWithDialer(d, "tcp", addr, m.tlsConf)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("mail: cannot reach %s: %w", addr, err)
	}
	defer conn.Close()
	deadline := time.Now().Add(m.timeout)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	defer c.Close()
	if m.cfg.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(m.tlsConf); err != nil {
				return fmt.Errorf("mail: STARTTLS: %w", err)
			}
		}
	}
	if m.cfg.User != "" {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Password, m.cfg.Host)); err != nil {
				return fmt.Errorf("mail: sign in: %w", err)
			}
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return fmt.Errorf("mail: sender refused: %w", err)
	}
	if err := c.Rcpt(rcpt.Address); err != nil {
		return fmt.Errorf("mail: recipient refused: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return fmt.Errorf("mail: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	return nil
}

// message is the MIME text of one message; the body is base64 so any text
// (line breaks, dots, UTF-8) goes through unchanged.
func (m *Mailer) message(to *netmail.Address, subject, body string) []byte {
	var b strings.Builder
	b.WriteString("From: " + m.from.String() + "\r\n")
	toHeader := to.Address
	if to.Name != "" {
		toHeader = to.String()
	}
	b.WriteString("To: " + toHeader + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return []byte(b.String())
}
