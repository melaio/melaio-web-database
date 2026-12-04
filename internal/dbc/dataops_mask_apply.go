package dbc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Masking application is the transform half of FR-DBA.20. The key never lives
// in a plan or a report: NewDataMasker receives it from Vault/Keychain and keeps
// it for the run only. A masker is not safe for concurrent use; its domain maps
// and collision registry belong to one run.
const (
	dataMaskTokenVersion = `melaio-mask-v1`
	dataMaskSep          = "\x00"
	dataMaskMinKeyBytes  = 16
)

// DataMaskReport lists what a plan masks and what it leaves untouched. It is
// deliberately not a claim that the result is fully anonymized.
type DataMaskReport struct {
	Tables []DataMaskReportTable `json:"tables"`
}

// DataMaskReportTable is one table's masked and unmasked columns.
type DataMaskReportTable struct {
	Table    string   `json:"table"`
	Masked   []string `json:"masked"`
	Unmasked []string `json:"unmasked"`
}

// DataMasker applies a reviewed plan to rows. Domain maps keep one value's
// replacement stable across tables; reverse maps detect collisions.
type DataMasker struct {
	plan    DataMaskPlan
	key     []byte
	tables  map[string]map[string]DataMaskColumnPlan
	domains map[string]map[string]any
	reverse map[string]map[string]string
	shifts  map[string]time.Duration
	report  DataMaskReport
}

// NewDataMasker checks the plan digest and copies the key. A key shorter than
// 16 bytes is refused instead of silently weakening the derivation.
func NewDataMasker(plan DataMaskPlan, secret []byte) (*DataMasker, error) {
	if plan.Version != dataMaskPlanVersion {
		return nil, errors.New(`the masking plan version is not supported; analyze again`)
	}
	digest, err := dataMaskPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		return nil, errors.New(`the masking plan does not match its digest; analyze again`)
	}
	if len(secret) < dataMaskMinKeyBytes {
		return nil, fmt.Errorf(`the masking key must be at least %d bytes`, dataMaskMinKeyBytes)
	}
	m := &DataMasker{
		plan: plan, key: append([]byte(nil), secret...),
		tables:  map[string]map[string]DataMaskColumnPlan{},
		domains: map[string]map[string]any{},
		reverse: map[string]map[string]string{},
		shifts:  map[string]time.Duration{},
		report:  DataMaskReport{Tables: []DataMaskReportTable{}},
	}
	for _, table := range plan.Tables {
		columns := map[string]DataMaskColumnPlan{}
		masked := make([]string, 0, len(table.Columns))
		for _, column := range table.Columns {
			columns[column.Column] = column
			masked = append(masked, column.Column)
		}
		m.tables[table.Table] = columns
		m.report.Tables = append(m.report.Tables, DataMaskReportTable{
			Table: table.Table, Masked: masked, Unmasked: append([]string(nil), table.Unmasked...),
		})
	}
	return m, nil
}

// Report lists the columns the plan masks and leaves untouched.
func (m *DataMasker) Report() DataMaskReport { return m.report }

// Mask returns a copy of the row with every planned column transformed. A NULL
// stays NULL and the input slice is not changed.
func (m *DataMasker) Mask(table string, columns []string, values []any) ([]any, error) {
	if len(columns) != len(values) {
		return nil, fmt.Errorf(`the row has %d values for %d columns`, len(values), len(columns))
	}
	out := append([]any(nil), values...)
	planned, ok := m.tables[table]
	if !ok {
		return out, nil
	}
	at := make(map[string]int, len(columns))
	for i, name := range columns {
		at[name] = i
	}
	for _, column := range planned {
		index, ok := at[column.Column]
		if !ok {
			return nil, fmt.Errorf(`the masking plan expects column %q in table %q`, column.Column, table)
		}
		value, err := m.maskValue(column, columns, values, index)
		if err != nil {
			return nil, err
		}
		out[index] = value
	}
	return out, nil
}

func (m *DataMasker) maskValue(column DataMaskColumnPlan, columns []string, values []any, index int) (any, error) {
	original := values[index]
	if original == nil {
		return nil, nil
	}
	switch column.Kind {
	case dataMaskNull:
		return nil, nil
	case dataMaskRedact:
		if column.Config.Constant == nil {
			return nil, errors.New(`the redact rule has no constant value`)
		}
		return dataMaskConstantValue(dataMaskType(column), *column.Config.Constant)
	case dataMaskToken:
		return m.token(column, original)
	case dataMaskSynthetic:
		return m.synthetic(column, original)
	case dataMaskDateShift:
		return m.dateShift(column, columns, values, index)
	}
	return nil, fmt.Errorf(`the masking kind %q is not recognized`, column.Kind)
}

// token derives a keyed replacement for one value. The derivation uses the
// declared domain, so the same value in another table gets the same token.
func (m *DataMasker) token(column DataMaskColumnPlan, original any) (any, error) {
	canonical, ok := dataMaskText(original)
	if !ok {
		return nil, fmt.Errorf(`a token rule needs a text value in column %q`, column.Column)
	}
	domain := column.Domain
	if domain == "" {
		domain = column.Table + `.` + column.Column
	}
	if m.domains[domain] == nil {
		m.domains[domain] = map[string]any{}
	}
	if cached, ok := m.domains[domain][canonical]; ok {
		return cached, nil
	}
	raw := dataMaskEncode(m.derive(`token`, domain, canonical), column.Config.Charset, column.Config.Length)
	full := column.Config.Prefix + raw + column.Config.Suffix
	if m.reverse[domain] == nil {
		m.reverse[domain] = map[string]string{}
	}
	if previous, ok := m.reverse[domain][raw]; ok && previous != canonical {
		return nil, fmt.Errorf(`MASK_COLLISION: two values in domain %q map to the same token; increase the token length`, domain)
	}
	m.reverse[domain][raw] = canonical
	m.domains[domain][canonical] = full
	return full, nil
}

// synthetic replaces a value with a keyed value of the same type family. The
// domain (or the column, when no domain is declared) keeps it consistent.
func (m *DataMasker) synthetic(column DataMaskColumnPlan, original any) (any, error) {
	canonical, ok := dataMaskCanonical(original)
	if !ok {
		return nil, nil
	}
	domain := column.Domain
	if domain == "" {
		domain = column.Table + `.` + column.Column
	}
	if m.domains[domain] == nil {
		m.domains[domain] = map[string]any{}
	}
	if cached, ok := m.domains[domain][canonical]; ok {
		return cached, nil
	}
	value, err := dataMaskSyntheticValue(column, m.derive(`synthetic`, domain, canonical))
	if err != nil {
		return nil, err
	}
	key, _ := dataMaskCanonical(value)
	if m.reverse[domain] == nil {
		m.reverse[domain] = map[string]string{}
	}
	if previous, ok := m.reverse[domain][key]; ok && previous != canonical {
		return nil, fmt.Errorf(`MASK_COLLISION: two values in domain %q map to the same replacement; widen the range or use a longer token`, domain)
	}
	m.reverse[domain][key] = canonical
	m.domains[domain][canonical] = value
	return value, nil
}

// dateShift moves a date or timestamp by a keyed offset per entity, so the
// intervals between one entity's rows survive the shift.
func (m *DataMasker) dateShift(column DataMaskColumnPlan, columns []string, values []any, index int) (any, error) {
	original := values[index]
	value, layout, err := dataMaskTimeValue(original)
	if err != nil {
		return nil, err
	}
	entity, ok := dataMaskCanonical(original)
	if !ok {
		return nil, nil
	}
	if column.Config.EntityColumn != "" {
		at := -1
		for i, name := range columns {
			if name == column.Config.EntityColumn {
				at = i
				break
			}
		}
		if at < 0 {
			return nil, fmt.Errorf(`the entity column %q is missing from table %q`, column.Config.EntityColumn, column.Table)
		}
		if value, ok := dataMaskCanonical(values[at]); ok {
			entity = value
		}
	}
	domain := column.Domain
	if domain == "" {
		domain = column.Table + `.` + column.Column
	}
	key := domain + dataMaskSep + entity
	shift, ok := m.shifts[key]
	if !ok {
		sum := m.derive(`shift`, domain, entity)
		days := column.Config.Days
		if days <= 0 {
			days = dataMaskDefaultDays
		}
		span := int64(2*days + 1)
		offset := int64(binary.BigEndian.Uint64(sum[:8])%uint64(span)) - int64(days)
		unit := 24 * time.Hour
		switch column.Config.Unit {
		case `hour`:
			unit = time.Hour
		case `minute`:
			unit = time.Minute
		case `second`:
			unit = time.Second
		}
		shift = time.Duration(offset) * unit
		m.shifts[key] = shift
	}
	shifted := value.Add(shift)
	if column.Family == `date` {
		shifted = time.Date(shifted.Year(), shifted.Month(), shifted.Day(), 0, 0, 0, 0, shifted.Location())
	}
	switch original.(type) {
	case time.Time:
		return shifted, nil
	case []byte:
		return []byte(shifted.Format(layout)), nil
	}
	return shifted.Format(layout), nil
}

func (m *DataMasker) derive(parts ...string) []byte {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte(dataMaskTokenVersion))
	for _, part := range parts {
		mac.Write([]byte(dataMaskSep))
		mac.Write([]byte(part))
	}
	return mac.Sum(nil)
}

func dataMaskSyntheticShape(typ dataSeedType, rule DataMaskRule) (string, string) {
	switch typ.Family {
	case `int`:
		if _, _, err := dataMaskIntBounds(rule.Min, rule.Max, typ.Bits); err != nil {
			return `MASK_RULE_INVALID`, err.Error()
		}
	case `decimal`:
		scale := typ.Scale
		if rule.Scale != nil {
			scale = *rule.Scale
		}
		if scale < 0 || scale > 18 {
			return `MASK_RULE_INVALID`, `The decimal scale must be between 0 and 18.`
		}
		if _, _, err := dataMaskFloatBounds(rule.Min, rule.Max); err != nil {
			return `MASK_RULE_INVALID`, err.Error()
		}
	case `float`:
		if _, _, err := dataMaskFloatBounds(rule.Min, rule.Max); err != nil {
			return `MASK_RULE_INVALID`, err.Error()
		}
	case `date`, `timestamp`:
		if rule.From == nil || rule.To == nil {
			return `MASK_RULE_INVALID`, `A synthetic date needs from and to.`
		}
		from, _, err := dataMaskParseTime(*rule.From)
		if err != nil {
			return `MASK_RULE_INVALID`, err.Error()
		}
		to, _, err := dataMaskParseTime(*rule.To)
		if err != nil {
			return `MASK_RULE_INVALID`, err.Error()
		}
		if to.Before(from) {
			return `MASK_RULE_INVALID`, `The synthetic date range is empty.`
		}
	}
	return "", ""
}

func dataMaskSyntheticValue(column DataMaskColumnPlan, sum []byte) (any, error) {
	rule := column.Config
	switch column.Family {
	case `text`:
		length := rule.Length
		if length == 0 {
			length = dataMaskDefaultSyntheticLength
		}
		return rule.Prefix + dataMaskEncode(sum, rule.Charset, length) + rule.Suffix, nil
	case `int`:
		lo, hi, err := dataMaskIntBounds(rule.Min, rule.Max, column.TypeBits)
		if err != nil {
			return nil, err
		}
		if lo == seedMinInt64 && hi == seedMaxInt64 {
			return int64(binary.BigEndian.Uint64(sum[:8])), nil
		}
		span := uint64(hi) - uint64(lo) + 1
		return int64(uint64(lo) + binary.BigEndian.Uint64(sum[:8])%span), nil
	case `decimal`:
		lo, hi, err := dataMaskFloatBounds(rule.Min, rule.Max)
		if err != nil {
			return nil, err
		}
		scale := column.TypeScale
		if rule.Scale != nil {
			scale = *rule.Scale
		}
		value := dataMaskBetween(lo, hi, sum)
		return strconv.FormatFloat(value, 'f', scale, 64), nil
	case `float`:
		lo, hi, err := dataMaskFloatBounds(rule.Min, rule.Max)
		if err != nil {
			return nil, err
		}
		bits := column.TypeBits
		if bits != 32 {
			bits = 64
		}
		return strconv.FormatFloat(dataMaskBetween(lo, hi, sum), 'g', -1, bits), nil
	case `bool`:
		return binary.BigEndian.Uint64(sum[:8])%2 == 0, nil
	case `uuid`:
		return dataMaskUUIDFrom(sum), nil
	case `date`, `timestamp`:
		if rule.From == nil || rule.To == nil {
			return nil, errors.New(`a synthetic date needs from and to`)
		}
		from, _, err := dataMaskParseTime(*rule.From)
		if err != nil {
			return nil, err
		}
		to, _, err := dataMaskParseTime(*rule.To)
		if err != nil {
			return nil, err
		}
		span := to.Unix() - from.Unix()
		if span < 0 {
			return nil, errors.New(`the synthetic date range is empty`)
		}
		offset := int64(0)
		if span > 0 {
			offset = int64(binary.BigEndian.Uint64(sum[:8]) % uint64(span+1))
		}
		value := time.Unix(from.Unix()+offset, 0).UTC()
		if column.Family == `date` {
			value = time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
		}
		return value, nil
	}
	return nil, fmt.Errorf(`a synthetic mask does not support the %s type`, column.Type)
}

func dataMaskBetween(lo, hi float64, sum []byte) float64 {
	span := hi - lo
	if span <= 0 {
		return lo
	}
	return lo + float64(binary.BigEndian.Uint64(sum[:8])>>11)/float64(1<<53)*span
}

func dataMaskConstantValue(typ dataSeedType, value string) (any, error) {
	value = strings.TrimSpace(value)
	switch typ.Family {
	case `text`:
		if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
			return nil, errors.New(`CONSTANT_INVALID: a text value must be valid UTF-8 without NUL characters`)
		}
		return value, nil
	case `int`:
		bits := typ.Bits
		if bits <= 0 || bits > 64 {
			bits = 64
		}
		n, err := strconv.ParseInt(value, 10, bits)
		if err != nil {
			return nil, fmt.Errorf(`CONSTANT_INVALID: the value is not an integer within the %d-bit range of the column type`, bits)
		}
		return n, nil
	case `decimal`:
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New(`CONSTANT_INVALID: the value is not a finite decimal`)
		}
		return value, nil
	case `float`:
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New(`CONSTANT_INVALID: the value is not a finite number`)
		}
		return f, nil
	case `bool`:
		switch strings.ToLower(value) {
		case `true`:
			return true, nil
		case `false`:
			return false, nil
		}
		return nil, errors.New(`CONSTANT_INVALID: a boolean value must be true or false`)
	case `uuid`:
		if !dataMaskUUIDShape(value) {
			return nil, errors.New(`CONSTANT_INVALID: the value is not a UUID`)
		}
		return strings.ToLower(value), nil
	case `date`, `timestamp`:
		parsed, _, err := dataMaskParseTime(value)
		if err != nil {
			return nil, fmt.Errorf(`CONSTANT_INVALID: %w`, err)
		}
		return parsed, nil
	}
	return nil, fmt.Errorf(`MASK_TYPE_UNSUPPORTED: a constant mask does not support the %s type`, typ.Family)
}

func dataMaskIntBounds(min, max *string, bits int) (int64, int64, error) {
	if bits <= 0 || bits > 64 {
		bits = 64
	}
	lo, hi := int64(1), int64(1_000_000)
	if min != nil {
		n, err := strconv.ParseInt(strings.TrimSpace(*min), 10, bits)
		if err != nil {
			return 0, 0, errors.New(`the minimum is not an integer within the column range`)
		}
		lo = n
	}
	if max != nil {
		n, err := strconv.ParseInt(strings.TrimSpace(*max), 10, bits)
		if err != nil {
			return 0, 0, errors.New(`the maximum is not an integer within the column range`)
		}
		hi = n
	}
	if hi < lo {
		return 0, 0, errors.New(`the range is empty`)
	}
	return lo, hi, nil
}

func dataMaskFloatBounds(min, max *string) (float64, float64, error) {
	lo, hi := 0.0, 1_000_000.0
	if min != nil {
		f, err := strconv.ParseFloat(strings.TrimSpace(*min), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, 0, errors.New(`the minimum is not a finite number`)
		}
		lo = f
	}
	if max != nil {
		f, err := strconv.ParseFloat(strings.TrimSpace(*max), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, 0, errors.New(`the maximum is not a finite number`)
		}
		hi = f
	}
	if hi < lo {
		return 0, 0, errors.New(`the range is empty`)
	}
	return lo, hi, nil
}

func dataMaskType(column DataMaskColumnPlan) dataSeedType {
	return dataSeedType{Family: column.Family, Bits: column.TypeBits, MaxLen: column.TypeMaxLen, Scale: column.TypeScale}
}

func dataMaskText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case []byte:
		return string(v), true
	}
	return "", false
}

func dataMaskCanonical(value any) (string, bool) {
	switch v := value.(type) {
	case nil:
		return "", false
	case string:
		return v, true
	case []byte:
		return string(v), true
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano), true
	case bool:
		if v {
			return `true`, true
		}
		return `false`, true
	case int64:
		return strconv.FormatInt(v, 10), true
	case int:
		return strconv.Itoa(v), true
	case int32:
		return strconv.FormatInt(int64(v), 10), true
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(v), 'g', -1, 32), true
	case json.Number:
		return v.String(), true
	}
	return fmt.Sprint(value), true
}

func dataMaskTimeValue(value any) (time.Time, string, error) {
	switch v := value.(type) {
	case time.Time:
		return v, time.RFC3339Nano, nil
	case string:
		return dataMaskParseTime(v)
	case []byte:
		return dataMaskParseTime(string(v))
	}
	return time.Time{}, "", errors.New(`the value is not a date or timestamp`)
}

func dataMaskParseTime(value string) (time.Time, string, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339Nano, `2006-01-02 15:04:05.999999999`, `2006-01-02 15:04:05`, `2006-01-02`} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), layout, nil
		}
	}
	return time.Time{}, "", errors.New(`the value is not a supported date or timestamp`)
}

// dataMaskEncode turns a derived digest into a fixed-length token over the
// chosen alphabet; it rehashes when the digest runs out of bytes.
func dataMaskEncode(sum []byte, charset string, length int) string {
	alphabet := `abcdefghijklmnopqrstuvwxyz0123456789`
	switch charset {
	case `lower`:
		alphabet = `abcdefghijklmnopqrstuvwxyz`
	case `upper`:
		alphabet = `ABCDEFGHIJKLMNOPQRSTUVWXYZ`
	case `digits`:
		alphabet = `0123456789`
	case `hex`:
		alphabet = `0123456789abcdef`
	}
	var out strings.Builder
	block := sum
	for counter := byte(0); out.Len() < length; counter++ {
		if counter != 0 {
			next := sha256.Sum256(append(append([]byte(nil), block...), counter))
			block = next[:]
		}
		for _, b := range block {
			out.WriteByte(alphabet[int(b)%len(alphabet)])
			if out.Len() == length {
				break
			}
		}
	}
	return out.String()
}

func dataMaskUUIDFrom(sum []byte) string {
	var b [16]byte
	copy(b[:], sum)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf(`%x-%x-%x-%x-%x`, b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func dataMaskUUIDShape(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
