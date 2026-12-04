// SPDX-License-Identifier: AGPL-3.0-only

// Command ssh-fixture is a test-only SSH server for the DBS2 Playwright
// suite: it accepts any client, forwards direct-tcpip to the database and
// writes its address and host-key fingerprint as JSON.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"strconv"

	"golang.org/x/crypto/ssh"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:0", "address to listen on")
	out := flag.String("out", "", "file to write {addr,fingerprint} to")
	flag.Parse()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		log.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	info := map[string]string{"addr": ln.Addr().String(), "fingerprint": ssh.FingerprintSHA256(signer.PublicKey())}
	if *out != "" {
		b, _ := json.Marshal(info)
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	for {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		go serve(raw, cfg)
	}
}

func serve(raw net.Conn, cfg *ssh.ServerConfig) {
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
		go forward(nc, p.Host, int(p.Port))
	}
}

func forward(nc ssh.NewChannel, host string, port int) {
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