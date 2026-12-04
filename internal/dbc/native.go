package dbc

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc/hidewin"
	"github.com/melaio/melaio-web-db/internal/dbc/shellenv"
)

// Native dump: the engine's own tool (pg_dump, mysqldump) when it is installed,
// its output written to the file; the credentials go in the environment, not
// on the command line. Without the tool, Dump writes the file itself.

// nativeArgs is the tool's command line and extra environment for q.
func (d *DB) nativeArgs(q DumpReq) (args, env []string) {
	s := d.spec
	switch d.driver {
	case Postgres:
		db := s.Database
		if db == "" {
			db = "postgres"
		}
		args = []string{"--no-password", "--dbname", db}
		if s.User != "" {
			args = append(args, "--username", s.User)
		}
		if s.Host != "" {
			args = append(args, "--host", s.Host)
		}
		if s.Port > 0 {
			args = append(args, "--port", strconv.Itoa(s.Port))
		}
		if len(q.Tables) == 0 { // -t wins over -n in pg_dump: name the schema only when no table is picked
			args = append(args, "--schema="+d.Quote(q.Schema))
		}
		for _, t := range q.Tables {
			args = append(args, "--table="+d.Quote(q.Schema)+"."+d.Quote(t))
		}
		switch {
		case !q.Data:
			args = append(args, "--schema-only")
		case !q.Structure:
			args = append(args, "--data-only")
		}
		if q.Structure && q.Drop {
			args = append(args, "--clean", "--if-exists")
		}
		if s.Password != "" {
			env = append(env, "PGPASSWORD="+s.Password)
		}
		if p, err := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(s.Params), "?")); err == nil {
			for k, e := range map[string]string{"sslmode": "PGSSLMODE", "sslrootcert": "PGSSLROOTCERT", "sslcert": "PGSSLCERT", "sslkey": "PGSSLKEY"} {
				if v := p.Get(k); v != "" {
					env = append(env, e+"="+v)
				}
			}
		}
	case MySQL:
		args = []string{"--single-transaction", "--routines", "--triggers"}
		if s.User != "" {
			args = append(args, "--user", s.User)
		}
		if s.Host != "" {
			args = append(args, "--host", s.Host)
		}
		if s.Port > 0 {
			args = append(args, "--port", strconv.Itoa(s.Port))
		}
		switch {
		case !q.Data:
			args = append(args, "--no-data")
		case !q.Structure:
			args = append(args, "--no-create-info")
		}
		if q.Structure && !q.Drop {
			args = append(args, "--skip-add-drop-table")
		}
		args = append(args, q.Schema)
		args = append(args, q.Tables...)
		if s.Password != "" {
			env = append(env, "MYSQL_PWD="+s.Password)
		}
	}
	return args, env
}

// nativeDump runs the engine's tool into q.Path. why != "" means it wasn't
// used (no tool for the engine, or not installed) and nothing was written.
func (d *DB) nativeDump(ctx context.Context, q DumpReq) (res DumpRes, why string, err error) {
	tool := map[string]string{Postgres: "pg_dump", MySQL: "mysqldump"}[d.driver]
	if tool == "" {
		return res, fmt.Sprintf("there is no native dump tool for %s — Melaio wrote the dump itself.", d.driver), nil
	}
	bin := shellenv.Find(ctx, tool)
	if bin == "" {
		return res, tool + " isn't installed (or isn't on the PATH) — Melaio wrote the dump itself.", nil
	}
	args, env := d.nativeArgs(q)
	start := time.Now()
	f, err := os.Create(q.Path)
	if err != nil {
		return res, "", err
	}
	var w io.Writer = f
	var z *gzip.Writer
	if strings.HasSuffix(strings.ToLower(q.Path), ".gz") {
		z = gzip.NewWriter(f)
		w = z
	}
	var stderr bytes.Buffer
	cmd := hidewin.CommandContext(ctx, bin, args...)
	cmd.Env = shellenv.Env(ctx, env...)
	cmd.Stdout, cmd.Stderr = w, &stderr
	runErr := cmd.Run()
	if z != nil {
		if e := z.Close(); runErr == nil {
			runErr = e
		}
	}
	if e := f.Close(); runErr == nil {
		runErr = e
	}
	if runErr != nil {
		_ = os.Remove(q.Path)
		if ctx.Err() != nil {
			return res, "", ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 600 {
			msg = "…" + msg[len(msg)-600:]
		}
		if msg == "" {
			return res, "", fmt.Errorf("%s failed: %w", tool, runErr)
		}
		return res, "", errors.New(tool + " failed: " + msg)
	}
	return DumpRes{Tables: len(q.Tables), Ms: time.Since(start).Milliseconds(), Native: tool}, "", nil
}
