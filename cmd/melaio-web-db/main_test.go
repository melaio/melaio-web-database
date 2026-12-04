// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "melaio-web-db-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin = filepath.Join(dir, "melaio-web-db")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func env(dataDir string, extra ...string) []string {
	return append([]string{
		"PATH=" + os.Getenv("PATH"),
		"DATA_DIR=" + dataDir,
		"LISTEN_ADDR=127.0.0.1:0",
		"WEB_DIR=" + filepath.Join(dataDir, "no-web"),
	}, extra...)
}

func TestConfigErrorsExitNonZero(t *testing.T) {
	cases := []struct {
		name string
		env  []string
		want string
	}{
		{"missing", nil, "MASTER_KEY is not set"},
		{"short", []string{"MASTER_KEY=" + base64.StdEncoding.EncodeToString(make([]byte, 16))}, "exactly 32 bytes"},
		{"unreadable file", []string{"MASTER_KEY_FILE=/nonexistent/key"}, "MASTER_KEY_FILE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin)
			cmd.Env = env(t.TempDir(), c.env...)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() == 0 {
				t.Fatalf("want non-zero exit, got %v", err)
			}
			if !strings.Contains(stderr.String(), c.want) {
				t.Fatalf("stderr %q does not say %q", stderr.String(), c.want)
			}
		})
	}
}

var listenRe = regexp.MustCompile(`msg=listening addr=(\S+)`)

func TestSIGTERMExitsZeroWithin10s(t *testing.T) {
	dataDir := t.TempDir()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	cmd := exec.Command(bin)
	cmd.Env = env(dataDir, "MASTER_KEY="+key)
	logs := &logBuf{}
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	var addr string
	for deadline := time.Now().Add(15 * time.Second); addr == "" && time.Now().Before(deadline); {
		if m := listenRe.FindStringSubmatch(logs.String()); m != nil {
			addr = m[1]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if addr == "" {
		t.Fatalf("server never listened:\n%s", logs.String())
	}

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("/healthz %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "melaio-web-db.db")); err != nil {
		t.Fatalf("melaio-web-db.db not created: %v", err)
	}

	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit after SIGTERM: %v\n%s", err, logs.String())
		}
		t.Logf("stopped in %s", time.Since(start))
	case <-time.After(10 * time.Second):
		t.Fatalf("still running 10 s after SIGTERM:\n%s", logs.String())
	}
}
