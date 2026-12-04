package dbc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DataSeedPreview is a bounded window of generated values. It is derived from
// the same per-cell stream a run uses, so previewing never advances the run.
type DataSeedPreview struct {
	Plan   DataSeedPlan           `json:"plan"`
	Tables []DataSeedTablePreview `json:"tables"`
}

// DataSeedTablePreview lists the generated columns in table order and the
// first rows of the run. A nil value is SQL NULL.
type DataSeedTablePreview struct {
	Table     string      `json:"table"`
	Columns   []string    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Total     int         `json:"total"`
	Truncated bool        `json:"truncated,omitempty"`
}

// PreviewDataSeed generates the first rows of every table in a bound plan. It
// reads no database and writes nothing. The generator is stateless per cell, so
// a preview neither advances nor perturbs the stream a later run reads.
func PreviewDataSeed(plan DataSeedPlan) (DataSeedPreview, error) {
	if plan.Version != dataSeedPlanVersion || plan.GeneratorVersion != dataSeedGeneratorVersion {
		return DataSeedPreview{}, fmt.Errorf("the seed plan version is not supported; analyze again")
	}
	digest, err := dataSeedPlanDigest(plan)
	if err != nil || digest != plan.Digest {
		return DataSeedPreview{}, fmt.Errorf("the seed plan does not match its digest; analyze again")
	}
	gen, err := newDataSeedGen(plan)
	if err != nil {
		return DataSeedPreview{}, err
	}
	out := DataSeedPreview{Plan: plan, Tables: make([]DataSeedTablePreview, 0, len(plan.Tables))}
	for _, table := range plan.Tables {
		if table.State != "preview_ready" {
			return DataSeedPreview{}, fmt.Errorf("table %q is not ready for preview", table.Table)
		}
		preview := DataSeedTablePreview{
			Table: table.Table, Columns: []string{}, Rows: [][]*string{}, Total: table.Rows,
		}
		for _, column := range table.Columns {
			if !column.Omit {
				preview.Columns = append(preview.Columns, column.Column)
			}
		}
		limit := table.Rows
		if limit > maxDataSeedPreviewRows {
			limit = maxDataSeedPreviewRows
			preview.Truncated = true
		}
		for row := 0; row < limit; row++ {
			values, err := dataSeedRow(gen, table, row)
			if err != nil {
				return DataSeedPreview{}, err
			}
			preview.Rows = append(preview.Rows, values)
		}
		out.Tables = append(out.Tables, preview)
	}
	return out, nil
}

// dataSeedGen is the generation context of one plan. It carries the resolved
// parent prefixes of perParent tables so a child row maps to its parent in
// O(log parents) without materializing rows or changing the per-cell stream.
type dataSeedGen struct {
	plan     DataSeedPlan
	loc      *time.Location
	prefixes map[string][]int
}

func newDataSeedGen(plan DataSeedPlan) (*dataSeedGen, error) {
	loc, err := dataSeedLocation(plan.Timezone)
	if err != nil {
		return nil, err
	}
	return &dataSeedGen{plan: plan, loc: loc, prefixes: map[string][]int{}}, nil
}

func (g *dataSeedGen) table(name string) (DataSeedTablePlan, bool) {
	for _, table := range g.plan.Tables {
		if table.Table == name {
			return table, true
		}
	}
	return DataSeedTablePlan{}, false
}

// parentPrefix returns the cumulative child counts of a perParent table:
// prefix[i] is the number of children assigned to parents before row i.
func (g *dataSeedGen) parentPrefix(table DataSeedTablePlan) ([]int, error) {
	if prefix, ok := g.prefixes[table.Table]; ok {
		return prefix, nil
	}
	pp := table.PerParent
	if pp == nil {
		return nil, fmt.Errorf("table %q has no perParent rule", table.Table)
	}
	parent, ok := g.table(pp.Table)
	if !ok {
		return nil, fmt.Errorf("the parent table %q is not part of the plan", pp.Table)
	}
	prefix := make([]int, parent.Rows+1)
	for row := 0; row < parent.Rows; row++ {
		prefix[row+1] = prefix[row] + dataSeedPerParentCount(g.plan.Seed, table.Table, pp.Table, row, pp.Min, pp.Max)
	}
	g.prefixes[table.Table] = prefix
	return prefix, nil
}

// relationValue resolves a child row to the generated key of its parent row.
// With perParent the assignment follows the same cumulative counts the
// analyzer used for the row total; without it the rows are dealt round-robin.
func (g *dataSeedGen) relationValue(table DataSeedTablePlan, column DataSeedColumnPlan, row int) (*string, error) {
	parent, ok := g.table(column.Config.RefTable)
	if !ok {
		return nil, fmt.Errorf("the parent table %q is not part of the plan", column.Config.RefTable)
	}
	parentRow := 0
	// perParent assigns rows to the parent it counts; another relation on the
	// same child table stays round-robin instead of borrowing that prefix.
	if table.PerParent != nil && table.PerParent.Table == column.Config.RefTable {
		prefix, err := g.parentPrefix(table)
		if err != nil {
			return nil, err
		}
		if row < 0 || row >= prefix[len(prefix)-1] {
			return nil, fmt.Errorf("row %d is outside the perParent range of %q", row, table.Table)
		}
		parentRow = sort.Search(len(prefix), func(i int) bool { return prefix[i] > row }) - 1
	} else if parent.Rows > 0 {
		parentRow = row % parent.Rows
	}
	for _, parentColumn := range parent.Columns {
		if parentColumn.Column == column.Config.RefColumn {
			return dataSeedCell(g, parent, parentColumn, parentRow)
		}
	}
	return nil, fmt.Errorf("the parent column %s.%s is not part of the plan", parent.Table, column.Config.RefColumn)
}

// dataSeedRow generates one logical row. Omitted columns are not generated.
func dataSeedRow(g *dataSeedGen, table DataSeedTablePlan, row int) ([]*string, error) {
	values := make([]*string, 0, len(table.Columns))
	for _, column := range table.Columns {
		if column.Omit {
			continue
		}
		value, err := dataSeedCell(g, table, column, row)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func dataSeedCell(g *dataSeedGen, table DataSeedTablePlan, column DataSeedColumnPlan, row int) (*string, error) {
	if column.Omit {
		return nil, fmt.Errorf("column %q is omitted", column.Column)
	}
	if column.Kind == "relation" {
		if column.Config.NullRate != nil {
			rng := dataSeedStream(g.plan.Seed, table.Table, column.Column, "value", row)
			if rng.float() < *column.Config.NullRate {
				return nil, nil
			}
		}
		value, err := g.relationValue(table, column, row)
		if err != nil {
			return nil, fmt.Errorf("%s.%s row %d: %w", table.Table, column.Column, row, err)
		}
		return value, nil
	}
	rng := dataSeedStream(g.plan.Seed, table.Table, column.Column, "value", row)
	value, err := dataSeedValue(g.plan.Seed, g.plan.Driver, table.Table, g.loc, column, column.Config, rng, row)
	if err != nil {
		return nil, fmt.Errorf("%s.%s row %d: %w", table.Table, column.Column, row, err)
	}
	return value, nil
}

// dataSeedStream derives one cell's random stream from the recipe seed, the
// generator version, the table and column identity and the logical row index.
// It is stateless: a cell never depends on batch boundaries or on which rows
// were generated before it (FR-DBA.17).
func dataSeedStream(seed uint64, table, column, salt string, row int) *dataSeedRNG {
	h := sha256.New()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], seed)
	h.Write(buf[:])
	binary.LittleEndian.PutUint64(buf[:], dataSeedGeneratorVersion)
	h.Write(buf[:])
	for _, part := range []string{salt, table, column} {
		binary.LittleEndian.PutUint64(buf[:], uint64(len(part)))
		h.Write(buf[:])
		h.Write([]byte(part))
	}
	binary.LittleEndian.PutUint64(buf[:], uint64(row))
	h.Write(buf[:])
	sum := h.Sum(nil)
	return &dataSeedRNG{state: binary.LittleEndian.Uint64(sum[:8])}
}

type dataSeedRNG struct{ state uint64 }

func (r *dataSeedRNG) next() uint64 {
	r.state += 0x9E3779B97F4A7C15
	z := r.state
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// float returns a value in [0, 1) with 53 bits of precision.
func (r *dataSeedRNG) float() float64 {
	return float64(r.next()>>11) / float64(uint64(1)<<53)
}

// uniform returns a value in [0, n) without modulo bias. n must be positive.
func (r *dataSeedRNG) uniform(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	threshold := -n % n
	for {
		value := r.next()
		if value >= threshold {
			return value % n
		}
	}
}

func dataSeedMix(value uint64) uint64 {
	value += 0x9E3779B97F4A7C15
	value = (value ^ (value >> 30)) * 0xBF58476D1CE4E5B9
	value = (value ^ (value >> 27)) * 0x94D049BB133111EB
	return value ^ (value >> 31)
}

// dataSeedPermute maps a logical row to a distinct index in [0, n). The affine
// map is a bijection when its multiplier is coprime with n, so a unique
// generator never needs a retry loop. A domain smaller than the row count is a
// finite error, not a silent row reduction.
func dataSeedPermute(seed uint64, n *big.Int, row int) (*big.Int, error) {
	if n.Sign() <= 0 {
		return nil, fmt.Errorf("the unique domain is empty")
	}
	if n.Cmp(big.NewInt(int64(row)+1)) < 0 {
		return nil, fmt.Errorf("the unique domain has %s values, fewer than the %d rows", n.String(), row+1)
	}
	one := big.NewInt(1)
	a := new(big.Int).SetUint64(3 + 2*(seed%1000))
	for tries := 0; tries < 1000; tries++ {
		if new(big.Int).GCD(nil, nil, a, n).Cmp(one) == 0 {
			break
		}
		a.Add(a, big.NewInt(2))
	}
	if new(big.Int).GCD(nil, nil, a, n).Cmp(one) != 0 {
		a = big.NewInt(1)
	}
	b := new(big.Int).SetUint64(dataSeedMix(seed))
	b.Mod(b, n)
	index := new(big.Int).Mul(a, big.NewInt(int64(row)))
	index.Add(index, b)
	return index.Mod(index, n), nil
}

func dataSeedValue(seed uint64, driver, table string, loc *time.Location, column DataSeedColumnPlan, gen DataSeedColumnGenerator, rng *dataSeedRNG, row int) (*string, error) {
	if column.Kind != "fixture" && gen.NullRate != nil && rng.float() < *gen.NullRate {
		return nil, nil
	}
	switch column.Kind {
	case "fixture":
		if row < 0 || row >= len(gen.Fixture) {
			return nil, fmt.Errorf("the fixture has no value for row %d", row)
		}
		return gen.Fixture[row], nil
	case "constant":
		if gen.Constant == nil {
			return nil, fmt.Errorf("the constant generator has no value")
		}
		value := *gen.Constant
		return &value, nil
	case "sequence":
		start, step := int64(0), int64(1)
		if gen.Start != nil {
			start = *gen.Start
		}
		if gen.Step != nil {
			step = *gen.Step
		}
		last, ok := dataSeedSequenceLast(start, step, row+1)
		if !ok {
			return nil, fmt.Errorf("the sequence overflows int64 at row %d", row)
		}
		value := strconv.FormatInt(last, 10)
		return &value, nil
	case "uuid":
		return dataSeedUUID(seed, table, column.Column, row), nil
	case "text":
		return dataSeedText(column, gen, rng, row)
	case "number":
		return dataSeedNumber(seed, column, gen, rng, row)
	case "time":
		return dataSeedTime(seed, driver, column, gen, loc, rng, row)
	case "enum":
		return dataSeedEnum(column, gen, rng, row)
	case "boolean":
		return dataSeedBoolean(driver, column, rng, row), nil
	case "json":
		return dataSeedJSON(seed, driver, table, column, loc, row)
	}
	return nil, fmt.Errorf("the generator kind %q is not recognized", column.Kind)
}

// dataSeedUUID keeps the row index in the low 62 bits, so values are distinct
// without a collision check while version and variant bits stay well formed.
func dataSeedUUID(seed uint64, table, column string, row int) *string {
	h := sha256.New()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], seed)
	h.Write(buf[:])
	h.Write([]byte("uuid"))
	h.Write([]byte(table))
	h.Write([]byte(column))
	binary.LittleEndian.PutUint64(buf[:], uint64(row))
	h.Write(buf[:])
	var b [16]byte
	copy(b[:], h.Sum(nil))
	binary.BigEndian.PutUint64(b[8:], uint64(row))
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	value := fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	return &value
}

func dataSeedText(column DataSeedColumnPlan, gen DataSeedColumnGenerator, rng *dataSeedRNG, row int) (*string, error) {
	length := 12
	if gen.Length != nil {
		length = *gen.Length
	}
	if length <= 0 {
		return nil, fmt.Errorf("the text length must be positive")
	}
	if column.TypeMaxLen > 0 && length > column.TypeMaxLen {
		return nil, fmt.Errorf("length %d exceeds the column limit %d", length, column.TypeMaxLen)
	}
	if len(gen.Prefix) > length {
		return nil, fmt.Errorf("the prefix is longer than the value")
	}
	remaining := length - len(gen.Prefix)
	var b strings.Builder
	b.WriteString(gen.Prefix)
	if column.Unique {
		suffix := strconv.FormatUint(uint64(row), 36)
		if len(suffix) > remaining {
			return nil, fmt.Errorf("the unique suffix does not fit in %d characters", remaining)
		}
		b.WriteString(strings.Repeat("0", remaining-len(suffix)))
		b.WriteString(suffix)
	} else {
		const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
		for i := 0; i < remaining; i++ {
			b.WriteByte(alphabet[rng.uniform(uint64(len(alphabet)))])
		}
	}
	value := b.String()
	return &value, nil
}

func dataSeedNumber(seed uint64, column DataSeedColumnPlan, gen DataSeedColumnGenerator, rng *dataSeedRNG, row int) (*string, error) {
	if gen.Min == nil || gen.Max == nil {
		return nil, fmt.Errorf("the number generator needs min and max")
	}
	lo, hi := *gen.Min, *gen.Max
	scale := 0
	if gen.Scale != nil {
		scale = *gen.Scale
	}
	switch column.Family {
	case "int":
		value, err := dataSeedIntValue(seed, int64(lo), int64(hi), row, column.Unique, rng)
		if err != nil {
			return nil, err
		}
		text := strconv.FormatInt(value, 10)
		return &text, nil
	case "decimal":
		return dataSeedDecimalValue(seed, lo, hi, scale, row, column.Unique, rng)
	case "float":
		span := hi - lo
		value := lo
		if span > 0 {
			value = lo + rng.float()*span
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("the range does not produce a finite value")
		}
		bits := column.TypeBits
		if bits != 32 {
			bits = 64
		}
		text := strconv.FormatFloat(value, 'g', -1, bits)
		return &text, nil
	}
	return nil, fmt.Errorf("the column type %s is not numeric", column.Type)
}

func dataSeedIntValue(seed uint64, lo, hi int64, row int, unique bool, rng *dataSeedRNG) (int64, error) {
	if hi < lo {
		return 0, fmt.Errorf("the integer range is empty")
	}
	span := uint64(hi) - uint64(lo)
	if unique {
		n := new(big.Int).SetUint64(span)
		n.Add(n, big.NewInt(1))
		index, err := dataSeedPermute(seed, n, row)
		if err != nil {
			return 0, err
		}
		return int64(uint64(lo) + index.Uint64()), nil
	}
	var offset uint64
	if span == ^uint64(0) {
		offset = rng.next()
	} else {
		offset = rng.uniform(span + 1)
	}
	return int64(uint64(lo) + offset), nil
}

func dataSeedDecimalValue(seed uint64, lo, hi float64, scale, row int, unique bool, rng *dataSeedRNG) (*string, error) {
	loScaled := dataSeedCeilScaled(lo, scale)
	hiScaled := dataSeedScaled(hi, scale)
	if hiScaled.Cmp(loScaled) < 0 {
		return nil, fmt.Errorf("the range has no value at scale %d", scale)
	}
	n := new(big.Int).Sub(hiScaled, loScaled)
	n.Add(n, big.NewInt(1))
	var index *big.Int
	if unique {
		var err error
		index, err = dataSeedPermute(seed, n, row)
		if err != nil {
			return nil, err
		}
	} else if n.IsUint64() {
		index = new(big.Int).SetUint64(rng.uniform(n.Uint64()))
	} else {
		index = new(big.Int).SetUint64(rng.next())
		index.Mod(index, n)
	}
	value := new(big.Int).Add(loScaled, index)
	text := dataSeedFormatDecimal(value, scale)
	return &text, nil
}

// dataSeedCeilScaled is ceil(value * 10^scale) as an exact integer.
func dataSeedCeilScaled(value float64, scale int) *big.Int {
	r := new(big.Rat).SetFloat64(value)
	if r == nil {
		return new(big.Int)
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	r.Mul(r, new(big.Rat).SetInt(pow))
	q, rem := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

func dataSeedFormatDecimal(value *big.Int, scale int) string {
	if scale == 0 {
		return value.String()
	}
	negative := value.Sign() < 0
	digits := new(big.Int).Abs(value).String()
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale-len(digits)+1) + digits
	}
	text := digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
	if negative {
		text = "-" + text
	}
	return text
}

func dataSeedTime(seed uint64, driver string, column DataSeedColumnPlan, gen DataSeedColumnGenerator, loc *time.Location, rng *dataSeedRNG, row int) (*string, error) {
	if gen.From == nil || gen.To == nil {
		return nil, fmt.Errorf("the time generator needs from and to")
	}
	from, err := dataSeedParseTime(*gen.From, loc)
	if err != nil {
		return nil, err
	}
	to, err := dataSeedParseTime(*gen.To, loc)
	if err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, fmt.Errorf("to is before from")
	}
	if column.Family == "date" {
		fromDay := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
		toDay := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
		days := int64(toDay.Sub(fromDay)/(24*time.Hour)) + 1
		var offset int64
		if column.Unique {
			index, err := dataSeedPermute(seed, big.NewInt(days), row)
			if err != nil {
				return nil, err
			}
			offset = index.Int64()
		} else {
			offset = int64(rng.uniform(uint64(days)))
		}
		value := from.AddDate(0, 0, int(offset)).Format("2006-01-02")
		return &value, nil
	}
	span := to.Unix() - from.Unix() + 1
	if span <= 0 {
		return nil, fmt.Errorf("the time range is empty")
	}
	var offset int64
	if column.Unique {
		index, err := dataSeedPermute(seed, big.NewInt(span), row)
		if err != nil {
			return nil, err
		}
		offset = index.Int64()
	} else {
		offset = int64(rng.uniform(uint64(span)))
	}
	value := time.Unix(from.Unix()+offset, 0).In(loc)
	if driver == MySQL {
		text := value.Format("2006-01-02 15:04:05")
		return &text, nil
	}
	text := value.Format(time.RFC3339)
	return &text, nil
}

func dataSeedEnum(column DataSeedColumnPlan, gen DataSeedColumnGenerator, rng *dataSeedRNG, row int) (*string, error) {
	if len(gen.Values) == 0 {
		return nil, fmt.Errorf("the enum generator has no values")
	}
	index := 0
	if column.Unique {
		if row >= len(gen.Values) {
			return nil, fmt.Errorf("the enum has %d values, fewer than the %d unique rows", len(gen.Values), row+1)
		}
		index = row
	} else if len(gen.Weights) == len(gen.Values) {
		total := 0
		for _, weight := range gen.Weights {
			total += weight
		}
		if total <= 0 {
			return nil, fmt.Errorf("the enum weights do not select any value")
		}
		pick := int(rng.uniform(uint64(total)))
		for i, weight := range gen.Weights {
			if pick < weight {
				index = i
				break
			}
			pick -= weight
		}
	} else {
		index = int(rng.uniform(uint64(len(gen.Values))))
	}
	value := gen.Values[index]
	return &value, nil
}

func dataSeedBoolean(driver string, column DataSeedColumnPlan, rng *dataSeedRNG, row int) *string {
	value := rng.next()&1 == 1
	if column.Unique {
		value = row%2 == 0
	}
	text := "false"
	if value {
		text = "true"
	}
	if driver == MySQL {
		text = "0"
		if value {
			text = "1"
		}
	}
	return &text
}

func dataSeedJSON(seed uint64, driver, table string, column DataSeedColumnPlan, loc *time.Location, row int) (*string, error) {
	if len(column.Fields) == 0 {
		return nil, fmt.Errorf("the JSON generator has no fields")
	}
	object := make(map[string]any, len(column.Fields))
	for _, field := range column.Fields {
		rng := dataSeedStream(seed, table, column.Column+"."+field.Field, "field", row)
		value, err := dataSeedValue(seed, driver, table, loc, field, field.Config, rng, row)
		if err != nil {
			return nil, err
		}
		if value == nil {
			object[field.Field] = nil
			continue
		}
		object[field.Field] = dataSeedJSONValue(field.Family, *value)
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	text := string(encoded)
	return &text, nil
}

func dataSeedJSONValue(family, value string) any {
	switch family {
	case "int", "decimal", "float":
		return json.Number(value)
	case "bool":
		return value == "true" || value == "1"
	case "json":
		return json.RawMessage(value)
	}
	return value
}
