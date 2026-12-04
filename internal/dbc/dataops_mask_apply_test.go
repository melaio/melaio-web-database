package dbc

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func maskTestPlan(t *testing.T, metadata DataSubsetMetadata, rules []DataMaskRule) DataMaskPlan {
	t.Helper()
	plan, _, err := BindDataMaskPlan(metadata, DataMaskRequest{Schema: `main`, KeyRef: `vault:mask`, Rules: rules})
	if err != nil {
		t.Fatalf(`bind: %v`, err)
	}
	return plan
}

func maskTestMasker(t *testing.T, plan DataMaskPlan) *DataMasker {
	t.Helper()
	m, err := NewDataMasker(plan, []byte(`0123456789abcdef0123456789abcdef`))
	if err != nil {
		t.Fatalf(`masker: %v`, err)
	}
	return m
}

func TestDataMaskTokenIsStableAcrossTables(t *testing.T) {
	metadata := subsetTestMetadata(
		maskTestInfo(`users`, []Column{{Name: `email`, Type: `text`}}, nil, nil),
		maskTestInfo(`orders`, []Column{{Name: `email`, Type: `text`}}, nil, nil),
	)
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`, Length: 16},
		{Table: `orders`, Column: `email`, Kind: `token`, Domain: `email`, Length: 16},
	})
	m := maskTestMasker(t, plan)
	user, err := m.Mask(`users`, []string{`email`}, []any{`alice@example.com`})
	if err != nil {
		t.Fatalf(`mask user: %v`, err)
	}
	order, err := m.Mask(`orders`, []string{`email`}, []any{`alice@example.com`})
	if err != nil {
		t.Fatalf(`mask order: %v`, err)
	}
	if user[0] != order[0] {
		t.Fatalf(`same domain produced %v and %v`, user[0], order[0])
	}
	other, err := m.Mask(`users`, []string{`email`}, []any{`bob@example.com`})
	if err != nil {
		t.Fatalf(`mask other: %v`, err)
	}
	if other[0] == user[0] {
		t.Fatal(`different values share a token`)
	}
	if strings.Contains(user[0].(string), `alice`) {
		t.Fatal(`token leaked the original value`)
	}
	if utf8.RuneCountInString(user[0].(string)) != 16 {
		t.Fatalf(`token length = %d`, utf8.RuneCountInString(user[0].(string)))
	}
}

func TestDataMaskTokenCollisionIsReported(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{{Name: `email`, Type: `text`}}, nil, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`, Length: 8, Charset: `digits`},
	})
	m := maskTestMasker(t, plan)
	var collision error
	for i := 0; i < 200000; i++ {
		_, err := m.Mask(`users`, []string{`email`}, []any{fmt.Sprintf(`user%d@example.com`, i)})
		if err != nil {
			collision = err
			break
		}
	}
	if collision == nil {
		t.Fatal(`expected a token collision`)
	}
	if !strings.Contains(collision.Error(), `MASK_COLLISION`) {
		t.Fatalf(`error = %v`, collision)
	}
	if strings.Contains(collision.Error(), `example.com`) {
		t.Fatalf(`error leaked a raw value: %v`, collision)
	}
}

func TestDataMaskDateShiftKeepsEntityIntervals(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`events`, []Column{
		{Name: `id`, Type: `integer`, Key: true},
		{Name: `user_id`, Type: `integer`},
		{Name: `created_at`, Type: `timestamp`},
	}, []Index{{Name: `events_pkey`, Columns: []string{`id`}, Unique: true, Primary: true}}, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `events`, Column: `created_at`, Kind: `date_shift`, Domain: `created`, EntityColumn: `user_id`, Days: 30, Unit: `day`},
	})
	m := maskTestMasker(t, plan)
	first := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	second := first.Add(48 * time.Hour)
	columns := []string{`id`, `user_id`, `created_at`}
	a, err := m.Mask(`events`, columns, []any{int64(1), int64(7), first})
	if err != nil {
		t.Fatalf(`mask first: %v`, err)
	}
	b, err := m.Mask(`events`, columns, []any{int64(2), int64(7), second})
	if err != nil {
		t.Fatalf(`mask second: %v`, err)
	}
	ta, ok := a[2].(time.Time)
	if !ok {
		t.Fatalf(`first value type = %T`, a[2])
	}
	tb, ok := b[2].(time.Time)
	if !ok {
		t.Fatalf(`second value type = %T`, b[2])
	}
	if tb.Sub(ta) != 48*time.Hour {
		t.Fatalf(`interval = %v`, tb.Sub(ta))
	}
	if ta.Equal(first) {
		t.Fatal(`the date shift did not move the value`)
	}
	if d := ta.Sub(first); d < -31*24*time.Hour || d > 31*24*time.Hour {
		t.Fatalf(`shift outside the declared range: %v`, d)
	}
}

func TestDataMaskSyntheticTextFitsColumn(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{{Name: `name`, Type: `varchar(20)`}}, nil, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `name`, Kind: `synthetic`, Prefix: `u_`, Length: 12},
	})
	m := maskTestMasker(t, plan)
	value, err := m.Mask(`users`, []string{`name`}, []any{`Alice`})
	if err != nil {
		t.Fatalf(`mask: %v`, err)
	}
	text, ok := value[0].(string)
	if !ok {
		t.Fatalf(`value type = %T`, value[0])
	}
	if !strings.HasPrefix(text, `u_`) || utf8.RuneCountInString(text) != 14 {
		t.Fatalf(`synthetic value = %q`, text)
	}
	again, err := m.Mask(`users`, []string{`name`}, []any{`Alice`})
	if err != nil {
		t.Fatalf(`mask again: %v`, err)
	}
	if again[0] != text {
		t.Fatal(`the same value produced two replacements`)
	}
}

func TestDataMaskApplyRedactAndNull(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{
		{Name: `note`, Type: `text`, Nullable: true},
		{Name: `name`, Type: `text`, Nullable: true},
	}, nil, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `note`, Kind: `redact`, Constant: maskStr(`[redacted]`)},
		{Table: `users`, Column: `name`, Kind: `null`},
	})
	m := maskTestMasker(t, plan)
	row, err := m.Mask(`users`, []string{`note`, `name`}, []any{`secret`, `Alice`})
	if err != nil {
		t.Fatalf(`mask: %v`, err)
	}
	if row[0] != `[redacted]` || row[1] != nil {
		t.Fatalf(`row = %v`, row)
	}
	null, err := m.Mask(`users`, []string{`note`, `name`}, []any{nil, `Alice`})
	if err != nil {
		t.Fatalf(`mask null: %v`, err)
	}
	if null[0] != nil {
		t.Fatalf(`NULL was replaced with %v`, null[0])
	}
}

func TestDataMaskReportListsColumns(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{
		{Name: `email`, Type: `text`},
		{Name: `name`, Type: `text`},
	}, nil, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`},
	})
	m := maskTestMasker(t, plan)
	report := m.Report()
	if len(report.Tables) != 1 || report.Tables[0].Table != `users` {
		t.Fatalf(`report = %+v`, report)
	}
	if len(report.Tables[0].Masked) != 1 || report.Tables[0].Masked[0] != `email` {
		t.Fatalf(`masked = %v`, report.Tables[0].Masked)
	}
	if len(report.Tables[0].Unmasked) != 1 || report.Tables[0].Unmasked[0] != `name` {
		t.Fatalf(`unmasked = %v`, report.Tables[0].Unmasked)
	}
}

func TestDataMaskerRejectsShortKey(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{{Name: `email`, Type: `text`}}, nil, nil))
	plan := maskTestPlan(t, metadata, []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`},
	})
	if _, err := NewDataMasker(plan, []byte(`short`)); err == nil {
		t.Fatal(`a short key should be refused`)
	}
}
