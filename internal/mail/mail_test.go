// SPDX-License-Identifier: AGPL-3.0-only

package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"
)

func TestNewValidates(t *testing.T) {
	for _, c := range []Config{
		{},
		{Host: "smtp.example.com", Port: 99999, From: "a@example.com"},
		{Host: "smtp.example.com", Port: 587, User: "u", From: "a@example.com"},
		{Host: "smtp.example.com", Port: 587, From: "not an address"},
	} {
		if _, err := New(c); err == nil {
			t.Errorf("New(%+v): want error", c)
		}
	}
	if _, err := New(Config{Host: "smtp.example.com", Port: 587, From: "Melaio <no-reply@example.com>"}); err != nil {
		t.Fatal(err)
	}
}

func TestSendOverSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go fakeSMTP(ln, got)
	m, err := New(Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, From: "Database <no-reply@example.com>"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Send(ctx, "person@example.com", "You are invited", "Open /join?token=abc"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-got:
		head, body, ok := strings.Cut(msg, "\r\n\r\n")
		if !ok || !strings.Contains(head, "To: person@example.com") || !strings.Contains(head, "Subject: You are invited") {
			t.Fatalf("message: %q", msg)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\r\n", ""))
		if err != nil || !strings.Contains(string(raw), "/join?token=abc") {
			t.Fatalf("body: %q %v", body, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the server saw no message")
	}
}

// fakeSMTP accepts one connection and speaks enough SMTP for one message.
func fakeSMTP(ln net.Listener, got chan<- string) {
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	reply := func(s string) { bw.WriteString(s + "\r\n"); bw.Flush() }
	reply("220 fake ESMTP")
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			reply("250-fake")
			reply("250 OK")
		case strings.HasPrefix(cmd, "MAIL FROM"), strings.HasPrefix(cmd, "RCPT TO"):
			reply("250 OK")
		case cmd == "DATA":
			reply("354 go ahead")
			var b strings.Builder
			for {
				l, err := br.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			reply("250 queued")
			got <- b.String()
		case cmd == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 OK")
		}
	}
}
