package brokerc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

func srSpec(u string) Spec {
	return Spec{Driver: Kafka, Host: "localhost:1", Params: url.Values{"sr.url": {u}}.Encode()}
}

// US-P111.2.1/AC6: a connection without a registry URL lists nothing and
// isn't an error; a call that needs the registry says how to add one.
func TestSchemasWithoutRegistry(t *testing.T) {
	l, err := Schemas(context.Background(), Spec{Driver: Kafka, Host: "localhost:1"})
	if err != nil || l.Configured || l.Subjects == nil || len(l.Subjects) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := SchemaSubjectOf(context.Background(), Spec{Driver: Kafka}, "x"); !errors.Is(err, ErrNoRegistry) {
		t.Fatalf("subject: %v", err)
	}
}

// US-P111.2.1 AC1–AC5 against a fake registry (TestSchemaRegistryStack runs
// the same on Confluent's and Redpanda's, with their compatibility checks).
func TestSchemaRegistryFlow(t *testing.T) {
	reg := srfake.New()
	defer reg.Close()
	schemaFlow(t, srSpec(reg.URL()), false)
}

// NFR-P111.3: a registry that doesn't answer is named, within the timeout.
func TestSchemasTimeOut(t *testing.T) {
	old := serviceTimeout
	serviceTimeout = 300 * time.Millisecond
	t.Cleanup(func() { serviceTimeout = old })
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	start := time.Now()
	_, err := Schemas(context.Background(), srSpec(slow.URL))
	want := "Schema Registry at " + slow.URL + " didn't answer in 300ms"
	if err == nil || err.Error() != want || time.Since(start) > 3*time.Second {
		t.Fatalf("after %s: %v, want %q", time.Since(start), err, want)
	}
}

// US-P111.2.1/AC8 (and AC1–AC5 live): the page's round on Confluent's Schema
// Registry and on Redpanda's —
//
//	docker compose -f scripts/kafka-stack.yml up -d --wait
//	KAFKA_STACK=1 go test ./pkgs/brokerc -run TestSchemaRegistryStack -v
func TestSchemaRegistryStack(t *testing.T) {
	if os.Getenv("KAFKA_STACK") == "" {
		t.Skip("set KAFKA_STACK=1 with scripts/kafka-stack.yml up")
	}
	t.Run("confluent", func(t *testing.T) { schemaFlow(t, srSpec("http://localhost:18081"), true) })
	t.Run("redpanda", func(t *testing.T) { schemaFlow(t, srSpec("http://localhost:28081"), true) })
}

func findSubject(rows []SchemaSubject, name string) *SchemaSubject {
	i := slices.IndexFunc(rows, func(r SchemaSubject) bool { return r.Subject == name })
	if i < 0 {
		return nil
	}
	return &rows[i]
}

// schemaFlow is the page's round on a registry: a subject, a new version, a
// reference, the list, a subject's versions, compatibility (the subject's and
// the global one), then soft and hard deletes. real: the registry checks
// compatibility (the fake doesn't), so an incompatible version is refused.
func schemaFlow(t *testing.T, s Spec, real bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	base := fmt.Sprintf("melaio-schema-%d", time.Now().UnixNano())
	subject, holder := base+"-value", base+"-holder"
	v1 := `{"type":"record","name":"Order","namespace":"melaio","fields":[{"name":"id","type":"long"}]}`
	v2 := `{"type":"record","name":"Order","namespace":"melaio","fields":[{"name":"id","type":"long"},{"name":"note","type":"string","default":""}]}`
	bad := `{"type":"record","name":"Order","namespace":"melaio","fields":[{"name":"id","type":"long"},{"name":"qty","type":"int"}]}`
	t.Cleanup(func() {
		for _, sub := range []string{holder, subject} {
			_ = DeleteSchema(context.Background(), s, SchemaDeleteReq{Subject: sub})
			_ = DeleteSchema(context.Background(), s, SchemaDeleteReq{Subject: sub, Permanent: true, Confirm: sub})
		}
	})

	// AC3: a new subject, then a new version.
	if v, err := CreateSchema(ctx, s, SchemaCreateReq{Subject: subject, Schema: v1}); err != nil || v.Version != 1 {
		t.Fatalf("create: %+v %v", v, err)
	}
	// AC4: the subject's compatibility.
	if got, err := SetSchemaCompat(ctx, s, subject, "BACKWARD"); err != nil || got != "BACKWARD" {
		t.Fatalf("subject compatibility: %q %v", got, err)
	}
	if v, err := CreateSchema(ctx, s, SchemaCreateReq{Subject: subject, Type: "AVRO", Schema: v2}); err != nil || v.Version != 2 {
		t.Fatalf("version 2: %+v %v", v, err)
	}
	if real {
		// AC3: the registry refuses an incompatible version, in its own words, and makes none.
		_, err := CreateSchema(ctx, s, SchemaCreateReq{Subject: subject, Schema: bad})
		var re *sr.ResponseError
		if !errors.As(err, &re) || err.Error() != re.Message || !strings.Contains(strings.ToLower(err.Error()), "incompatible") {
			t.Fatalf("incompatible version: %v", err)
		}
		t.Logf("the registry refused it: %s", err)
	}
	// AC2: a reference to the subject's version 2.
	ref := SchemaRef{Name: "melaio.Order", Subject: subject, Version: 2}
	holderSchema := `{"type":"record","name":"Holder","namespace":"melaio","fields":[{"name":"order","type":"melaio.Order"}]}`
	if _, err := CreateSchema(ctx, s, SchemaCreateReq{Subject: holder, Schema: holderSchema, References: []SchemaRef{ref}}); err != nil {
		t.Fatalf("holder: %v", err)
	}

	// AC1: the list.
	l, err := Schemas(ctx, s)
	if err != nil || !l.Configured || l.Compatibility == "" {
		t.Fatalf("list: %+v %v", l, err)
	}
	if row := findSubject(l.Subjects, subject); row == nil || row.Version != 2 || row.ID == 0 || row.Type != "AVRO" || row.Compatibility != "BACKWARD" || row.Deleted {
		t.Fatalf("listed %+v", row)
	}
	if row := findSubject(l.Subjects, holder); row == nil || row.Version != 1 {
		t.Fatalf("listed holder %+v", row)
	}

	// AC2: every version, formatted, and the references.
	info, err := SchemaSubjectOf(ctx, s, subject)
	if err != nil || len(info.Versions) != 2 || info.Versions[0].Version != 1 || info.Versions[1].Version != 2 ||
		!strings.Contains(info.Versions[1].Schema, "\n  \"fields\"") || info.Compatibility != "BACKWARD" || info.Global == "" {
		t.Fatalf("subject: %+v %v", info, err)
	}
	hi, err := SchemaSubjectOf(ctx, s, holder)
	if err != nil || len(hi.Versions) != 1 || len(hi.Versions[0].References) != 1 || hi.Versions[0].References[0] != ref {
		t.Fatalf("holder: %+v %v", hi, err)
	}

	// AC4: the global level, changed then put back; the subject back to it.
	other := "FULL"
	if l.Compatibility == other {
		other = "BACKWARD"
	}
	if got, err := SetSchemaCompat(ctx, s, "", other); err != nil || got != other {
		t.Fatalf("global %s: %q %v", other, got, err)
	}
	if got, err := SetSchemaCompat(ctx, s, "", l.Compatibility); err != nil || got != l.Compatibility {
		t.Fatalf("global back to %s: %q %v", l.Compatibility, got, err)
	}
	if got, err := SetSchemaCompat(ctx, s, subject, ""); err != nil || got != "" {
		t.Fatalf("subject back to global: %q %v", got, err)
	}

	// AC5: a hard delete needs the name typed, and only follows a soft one.
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: holder, Permanent: true, Confirm: "nope"}); err == nil || !strings.Contains(err.Error(), "type the subject's name") {
		t.Fatalf("hard delete with a wrong name: %v", err)
	}
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: holder, Permanent: true, Confirm: holder}); err == nil {
		t.Fatal("a hard delete went through before the soft one")
	} else {
		t.Logf("hard delete first: %s", err)
	}
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: holder}); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	if l, err := Schemas(ctx, s); err != nil || findSubject(l.Subjects, holder) == nil || !findSubject(l.Subjects, holder).Deleted {
		t.Fatalf("soft deleted holder listed as %+v %v", findSubject(l.Subjects, holder), err)
	}
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: holder, Permanent: true, Confirm: holder}); err != nil {
		t.Fatalf("hard delete: %v", err)
	}
	if l, err := Schemas(ctx, s); err != nil || findSubject(l.Subjects, holder) != nil {
		t.Fatalf("hard deleted holder still listed: %v", err)
	}
	// A version: soft, then hard.
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: subject, Version: 1}); err != nil {
		t.Fatalf("soft delete v1: %v", err)
	}
	if info, err := SchemaSubjectOf(ctx, s, subject); err != nil || len(info.Versions) != 2 || !info.Versions[0].Deleted || info.Versions[1].Deleted || info.Deleted {
		t.Fatalf("after soft delete of v1: %+v %v", info, err)
	}
	if err := DeleteSchema(ctx, s, SchemaDeleteReq{Subject: subject, Version: 1, Permanent: true, Confirm: subject}); err != nil {
		t.Fatalf("hard delete v1: %v", err)
	}
	if info, err := SchemaSubjectOf(ctx, s, subject); err != nil || len(info.Versions) != 1 || info.Versions[0].Version != 2 {
		t.Fatalf("after hard delete of v1: %+v %v", info, err)
	}
}
