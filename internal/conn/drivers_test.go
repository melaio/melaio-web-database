// SPDX-License-Identifier: AGPL-3.0-only

package conn

import (
	"context"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// TestDrivers opens each engine from a container and lists what the profile
// sees. Set DBS1_TEST_<DRIVER> to host:port (and its _USER, _PASSWORD,
// _DATABASE); a driver without it is skipped.
func TestDrivers(t *testing.T) {
	for _, tc := range []struct {
		name, env, driver string
	}{
		{"postgres", "POSTGRES", dbc.Postgres},
		{"mysql", "MYSQL", dbc.MySQL},
		{"mongodb", "MONGODB", dbc.MongoDB},
		{"clickhouse", "CLICKHOUSE", dbc.ClickHouse},
		{"redis", "REDIS", dbc.Redis},
		{"elasticsearch", "ELASTICSEARCH", dbc.Elasticsearch},
		{"s3", "S3", dbc.S3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := os.Getenv("DBS1_TEST_" + tc.env)
			if addr == "" {
				t.Skipf("DBS1_TEST_%s is not set", tc.env)
			}
			host, port := splitTestAddr(t, addr)
			c := Connection{Driver: tc.driver, Host: host, Port: port, Database: os.Getenv("DBS1_TEST_" + tc.env + "_DATABASE")}
			p := Profile{Name: "test", User: os.Getenv("DBS1_TEST_" + tc.env + "_USER"), Secret: os.Getenv("DBS1_TEST_" + tc.env + "_PASSWORD")}
			if tc.driver == dbc.S3 {
				if region := os.Getenv("DBS1_TEST_S3_REGION"); region != "" {
					c.Params = "region=" + region
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			r := testProfile(ctx, c, p, nil)
			if !r.OK {
				t.Fatalf("%s: %s", tc.name, r.Error)
			}
			if len(r.Databases) == 0 && tc.driver != dbc.S3 {
				t.Fatalf("%s sees no database", tc.name)
			}
			t.Logf("%s %s sees %v", tc.name, r.Version, r.Databases)
		})
	}
}

func splitTestAddr(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%q is not host:port: %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("%q: %v", addr, err)
	}
	return host, port
}
