// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/config"
)

// A download aborted midway fails for the client and still writes its audit
// row, as an error.
func TestAbortedRequestIsAudited(t *testing.T) {
	s := New(&config.Config{}, nil, nil)
	rows := make(chan audit.Entry, 1)
	s.SetAudit(func(_ context.Context, e audit.Entry) error { rows <- e; return nil })
	s.Handle(Route{ID: "API-TEST-ABORT", Pattern: "GET /api/abort", Access: AccessPublic}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("part"))
		panic(http.ErrAbortHandler)
	}))
	srv := httptest.NewServer(s)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/abort")
	if err == nil {
		_, err = io.ReadAll(res.Body)
		_ = res.Body.Close()
	}
	if err == nil {
		t.Error("the client took a cut answer for a whole one")
	}
	select {
	case e := <-rows:
		if e.Result != audit.Error || e.APIID != "API-TEST-ABORT" {
			t.Errorf("audit row: %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no audit row")
	}
}
