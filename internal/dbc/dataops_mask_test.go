package dbc

import (
	"strings"
	"testing"
)

func maskTestInfo(name string, columns []Column, indexes []Index, fks []ForeignKey) DataSubsetTableMetadata {
	return subsetTestInfo(name, columns, indexes, nil, fks)
}

func maskStr(value string) *string { return &value }

func TestDataMaskBlocksKeyColumns(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{
		{Name: `id`, Type: `integer`, Key: true},
		{Name: `email`, Type: `text`},
		{Name: `tenant_id`, Type: `integer`},
		{Name: `note`, Type: `text`, Nullable: true},
	}, []Index{
		{Name: `users_pkey`, Columns: []string{`id`}, Unique: true, Primary: true},
		{Name: `users_email_key`, Columns: []string{`email`}, Unique: true},
	}, []ForeignKey{
		{Name: `users_tenant_fk`, Columns: []string{`tenant_id`}, RefTable: `tenants`, RefColumns: []string{`id`}},
	}))
	req := DataMaskRequest{Schema: `main`, Rules: []DataMaskRule{
		{Table: `users`, Column: `id`, Kind: `token`, Domain: `id`},
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`},
		{Table: `users`, Column: `tenant_id`, Kind: `token`, Domain: `tenant`},
		{Table: `users`, Column: `note`, Kind: `null`},
	}}
	_, assessment, err := BindDataMaskPlan(metadata, req)
	if err == nil {
		t.Fatal(`bind should block key columns`)
	}
	if !DataMaskBlocked(assessment) {
		t.Fatal(`assessment should be blocked`)
	}
	if len(assessment.Tables) != 1 {
		t.Fatalf(`tables = %d`, len(assessment.Tables))
	}
	if len(assessment.Tables[0].Columns) != 1 || assessment.Tables[0].Columns[0].Column != `note` {
		t.Fatalf(`valid columns = %+v`, assessment.Tables[0].Columns)
	}
	blocked := 0
	for _, issue := range assessment.Tables[0].Issues {
		if issue.Code == `MASK_KEY_UNSUPPORTED` {
			blocked++
		}
	}
	if blocked != 3 {
		t.Fatalf(`key blockers = %d`, blocked)
	}
}

func TestDataMaskRedactAndNull(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{
		{Name: `note`, Type: `text`, Nullable: true},
		{Name: `name`, Type: `text`},
	}, nil, nil))
	_, assessment, err := BindDataMaskPlan(metadata, DataMaskRequest{Schema: `main`, Rules: []DataMaskRule{
		{Table: `users`, Column: `note`, Kind: `redact`, Constant: maskStr(`[redacted]`)},
		{Table: `users`, Column: `name`, Kind: `null`},
	}})
	if err == nil {
		t.Fatal(`null on a NOT NULL column should block`)
	}
	if !DataMaskBlocked(assessment) {
		t.Fatal(`assessment should be blocked`)
	}
	if len(assessment.Tables) != 1 || len(assessment.Tables[0].Columns) != 1 || assessment.Tables[0].Columns[0].Column != `note` {
		t.Fatalf(`valid columns = %+v`, assessment.Tables)
	}
}

func TestDataMaskDomainConflict(t *testing.T) {
	metadata := subsetTestMetadata(
		maskTestInfo(`users`, []Column{{Name: `email`, Type: `text`}}, nil, nil),
		maskTestInfo(`orders`, []Column{{Name: `email`, Type: `text`}}, nil, nil),
	)
	_, assessment, err := BindDataMaskPlan(metadata, DataMaskRequest{Schema: `main`, Rules: []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`, Length: 16},
		{Table: `orders`, Column: `email`, Kind: `token`, Domain: `email`, Length: 32},
	}})
	if err == nil {
		t.Fatal(`different token settings in one domain should block`)
	}
	if !DataMaskBlocked(assessment) {
		t.Fatal(`assessment should be blocked`)
	}
	found := false
	for _, issue := range assessment.Tables[1].Issues {
		if issue.Code == `MASK_DOMAIN_CONFLICT` {
			found = true
		}
	}
	if !found {
		t.Fatalf(`issues = %+v`, assessment.Tables[1].Issues)
	}
}

func TestDataMaskPlanRejectsStaleMetadata(t *testing.T) {
	metadata := subsetTestMetadata(maskTestInfo(`users`, []Column{{Name: `email`, Type: `text`}}, nil, nil))
	plan, _, err := BindDataMaskPlan(metadata, DataMaskRequest{Schema: `main`, Rules: []DataMaskRule{
		{Table: `users`, Column: `email`, Kind: `token`, Domain: `email`},
	}})
	if err != nil {
		t.Fatalf(`bind: %v`, err)
	}
	changed := subsetTestMetadata(maskTestInfo(`users`, []Column{{Name: `email`, Type: `varchar(255)`}}, nil, nil))
	issues := VerifyDataMaskPlan(plan, changed)
	if len(issues) == 0 {
		t.Fatal(`expected a stale plan`)
	}
	if !strings.Contains(issues[0].Code, `PLAN`) && !strings.Contains(issues[0].Code, `METADATA`) {
		t.Fatalf(`issue = %+v`, issues[0])
	}
}
