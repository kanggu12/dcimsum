package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The fields that a company has of its own for its devices and racks, and their values. The fields are defined by an
// admin; the values are written with the device or the rack they are of, at its version.

// fieldWords is how many letters of a value a list is filtered, sorted and searched by.
const fieldWords = 100

// wordsOf is what a value is found and sorted by: its first letters in lower case.
func wordsOf(s string) string {
	if utf8.RuneCountInString(s) > fieldWords {
		s = string([]rune(s)[:fieldWords])
	}
	return strings.ToLower(s)
}

// fieldColumn is the column of field_values that has the values of a thing.
func fieldColumn(target string) string {
	if target == model.OfRack {
		return "rack_id"
	}
	return "device_id"
}

// ListCustomFields lists the fields in their order. With counted, each says how many devices and racks have a value
// in it, which reads every value.
func (s *Store) ListCustomFields(ctx context.Context, q querier, counted bool) ([]model.CustomField, error) {
	out, err := listFields(ctx, q)
	if err != nil || !counted {
		return out, err
	}
	rows, err := q.QueryContext(ctx, "SELECT field_id, count(device_id), count(rack_id) FROM field_values GROUP BY field_id")
	if err != nil {
		return nil, err
	}
	counts := map[int64][2]int64{}
	for rows.Next() {
		var id int64
		var n [2]int64
		if err := rows.Scan(&id, &n[0], &n[1]); err != nil {
			rows.Close()
			return nil, err
		}
		counts[id] = n
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for i := range out {
		n := counts[out[i].ID]
		out[i].Devices, out[i].Racks = &n[0], &n[1]
	}
	return out, nil
}

// listFields are the fields in their order, as they are stored.
func listFields(ctx context.Context, q querier) ([]model.CustomField, error) {
	return queryAll[model.CustomField](ctx, q, selectFrom[model.CustomField]("custom_fields")+" ORDER BY position, id")
}

// GetCustomField is one field, with how many devices and racks have a value in it, and for a choice how many have
// each of its values.
func (s *Store) GetCustomField(ctx context.Context, q querier, id int64) (*model.CustomField, error) {
	f, err := queryOne[model.CustomField](ctx, q, selectFrom[model.CustomField]("custom_fields")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	var devices, racks int64
	if err := q.QueryRowContext(ctx, "SELECT count(device_id), count(rack_id) FROM field_values WHERE field_id = ?", id).Scan(&devices, &racks); err != nil {
		return nil, err
	}
	f.Devices, f.Racks = &devices, &racks
	if f.Kind != model.FieldChoice {
		return f, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT value, count(device_id), count(rack_id) FROM field_values WHERE field_id = ? GROUP BY value", id)
	if err != nil {
		return nil, err
	}
	uses := map[string]model.FieldUse{}
	for rows.Next() {
		var u model.FieldUse
		if err := rows.Scan(&u.Value, &u.Devices, &u.Racks); err != nil {
			rows.Close()
			return nil, err
		}
		uses[u.Value] = u
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	f.Uses = make([]model.FieldUse, len(f.Choices))
	for i, c := range f.Choices {
		f.Uses[i] = model.FieldUse{Value: c, Devices: uses[c].Devices, Racks: uses[c].Racks}
	}
	return f, nil
}

// tidyField puts a field's definition in the form it is kept in, or says what is wrong with it.
func tidyField(in *model.CustomFieldInput) error {
	bad := func(field, detail string) error { return &FieldError{Code: "invalid", Field: field, Detail: detail} }
	in.Unit, in.Description = strings.TrimSpace(in.Unit), strings.TrimSpace(in.Description)
	// In one order, so that the same two are the same text.
	var targets model.Tags
	for _, t := range []string{model.OfDevice, model.OfRack} {
		if slices.Contains(in.Targets, t) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return bad("targets", "a field is of devices, of racks or of both")
	}
	in.Targets = targets
	if in.Kind != model.FieldNumber {
		in.Unit = ""
	}
	if in.Kind != model.FieldChoice {
		in.Choices = model.Tags{}
		return nil
	}
	seen := map[string]bool{}
	choices := model.Tags{}
	for i, c := range in.Choices {
		c = strings.TrimSpace(c)
		at := "choices[" + itoa(i) + "]"
		switch {
		case c == "" || strings.ContainsFunc(c, hidden):
			return bad(at, "a choice is empty, or has a character that does not show")
		case utf8.RuneCountInString(c) > model.MaxFieldChoice:
			return bad(at, fmt.Sprintf("a choice has at most %d letters", model.MaxFieldChoice))
		case seen[strings.ToLower(c)]:
			return bad(at, fmt.Sprintf("%q is in the list twice", c))
		}
		seen[strings.ToLower(c)] = true
		choices = append(choices, c)
	}
	if len(choices) == 0 {
		return bad("choices", "a choice has at least one value to pick")
	}
	in.Choices = choices
	return nil
}

// sameField says of a key or a name that another field has which of the two it is, as the API calls it.
func sameField(err error, in *model.CustomFieldInput) error {
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" {
		return err
	}
	if strings.HasSuffix(fe.Field, "key") {
		return &FieldError{Code: "taken", Field: "key", Detail: fmt.Sprintf("another custom field has the key %q", in.Key)}
	}
	return &FieldError{Code: "taken", Field: "name", Detail: fmt.Sprintf("another custom field is called %q", in.Name)}
}

// CreateCustomField adds a field after the others.
func (s *Store) CreateCustomField(ctx context.Context, tx *sql.Tx, in *model.CustomFieldWrite) (int64, error) {
	if err := tidyField(&in.CustomFieldInput); err != nil {
		return 0, err
	}
	var n, last int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*), ifnull(max(position), 0) FROM custom_fields").Scan(&n, &last); err != nil {
		return 0, err
	}
	if n >= model.MaxCustomFields {
		return 0, &FieldError{Code: "too_many", Field: "key", Detail: fmt.Sprintf("there are %d custom fields already, the most there can be", n)}
	}
	id, err := insertRow(ctx, tx, "custom_fields", &in.CustomFieldInput)
	if err != nil {
		return 0, sameField(err, &in.CustomFieldInput)
	}
	_, err = tx.ExecContext(ctx, "UPDATE custom_fields SET position = ? WHERE id = ?", last+1, id)
	return id, err
}

// FieldTouched are the devices and racks whose values a change of a field changed: each is at another version now.
type FieldTouched struct{ Devices, Racks []int64 }

// touch counts up the versions of the devices and racks that have values where cond holds, before those change: one
// who has such a device open is told so, and does not put the old value back.
func (t *FieldTouched) touch(ctx context.Context, tx *sql.Tx, cond string, args ...any) error {
	for _, c := range []struct {
		col, table string
		ids        *[]int64
	}{{"device_id", "devices", &t.Devices}, {"rack_id", "racks", &t.Racks}} {
		where := " FROM field_values WHERE " + c.col + " IS NOT NULL AND " + cond
		ids, err := idsOf(ctx, tx, "SELECT "+c.col+where, args...)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			continue
		}
		*c.ids = append(*c.ids, ids...)
		if _, err := tx.ExecContext(ctx, "UPDATE "+c.table+" SET version = version + 1, updated_at = ? WHERE id IN (SELECT "+c.col+where+")",
			append([]any{model.Now()}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

// idsOf reads a column of ids.
func idsOf(ctx context.Context, q querier, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, id)
	}
	return out, closeRows(rows)
}

// inValues says how many devices and racks have a value that a change would take away, as "3 devices and 1 rack have";
// it is empty for none.
func inValues(ctx context.Context, q querier, cond string, args ...any) (string, error) {
	var devices, racks int64
	if err := q.QueryRowContext(ctx, "SELECT count(device_id), count(rack_id) FROM field_values WHERE "+cond, args...).Scan(&devices, &racks); err != nil {
		return "", err
	}
	count := func(n int64, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.FormatInt(n, 10) + " " + many
	}
	have := " have"
	if devices+racks == 1 {
		have = " has"
	}
	switch {
	case devices > 0 && racks > 0:
		return count(devices, "device", "devices") + " and " + count(racks, "rack", "racks") + have, nil
	case devices > 0:
		return count(devices, "device", "devices") + have, nil
	case racks > 0:
		return count(racks, "rack", "racks") + have, nil
	}
	return "", nil
}

// UpdateCustomField replaces a field's definition if it is still at version. The devices and racks that have a choice
// with another name now get that name. A change that takes values away, of a choice that is left out or of racks that
// have the field no more, is refused while there are any, unless withValues is set.
func (s *Store) UpdateCustomField(ctx context.Context, tx *sql.Tx, id, version int64, in *model.CustomFieldWrite, withValues bool) (*FieldTouched, error) {
	was, err := s.GetCustomField(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if was.Version != version {
		return nil, &VersionError{Current: was}
	}
	if err := tidyField(&in.CustomFieldInput); err != nil {
		return nil, err
	}
	if in.Key != was.Key {
		return nil, &FieldError{Code: "invalid", Field: "key", Detail: "the key of a field does not change: files and scripts name it by it"}
	}
	if in.Kind != was.Kind && *was.Devices+*was.Racks > 0 {
		return nil, &FieldError{Code: "invalid", Field: "kind", Detail: "what a field is does not change while something has a value in it"}
	}
	renamed := map[string]string{}
	for old, name := range in.Renamed {
		name = strings.TrimSpace(name)
		if !slices.Contains(was.Choices, old) || !slices.Contains(in.Choices, name) {
			return nil, &FieldError{Code: "invalid", Field: "renamed", Detail: fmt.Sprintf("%q was no choice, or %q is none", old, name)}
		}
		if old != name {
			renamed[old] = name
		}
	}
	touched := &FieldTouched{}
	// A channel that picks by a choice goes on with its new name, and one that is left out would tell it nothing more.
	if was.Kind == model.FieldChoice {
		if err := s.renameInRules(ctx, tx, was, in, renamed); err != nil {
			return nil, err
		}
	}
	// A channel picks devices by the field, and none would have it any more.
	if was.Of(model.OfDevice) && !in.Of(model.OfDevice) {
		if err := s.inRules(ctx, tx, was.Key, func(string) bool { return true }, "alert channels pick devices by it"); err != nil {
			return nil, err
		}
	}
	// What takes values away: whose they are no more, and the choices that are gone.
	type loss struct {
		cond string
		args []any
		what string
	}
	var losses []loss
	for _, target := range []string{model.OfDevice, model.OfRack} {
		if was.Of(target) && !in.Of(target) {
			losses = append(losses, loss{"field_id = ? AND " + fieldColumn(target) + " IS NOT NULL", []any{id}, ""})
		}
	}
	if was.Kind == model.FieldChoice {
		var gone []any
		for _, c := range was.Choices {
			if _, other := renamed[c]; !other && !slices.Contains(in.Choices, c) {
				gone = append(gone, c)
			}
		}
		if len(gone) > 0 {
			losses = append(losses, loss{"field_id = ? AND value IN (" + marks(len(gone)) + ")", append([]any{id}, gone...), "a choice that is left out"})
		}
	}
	for _, l := range losses {
		who, err := inValues(ctx, tx, l.cond, l.args...)
		if err != nil {
			return nil, err
		}
		if who == "" {
			continue
		}
		if !withValues {
			what := "a value in it"
			if l.what != "" {
				what = l.what
			}
			return nil, &InUseError{Detail: who + " " + what + "; take the values away with it, or change them first"}
		}
		if err := touched.touch(ctx, tx, l.cond, l.args...); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM field_values WHERE "+l.cond, l.args...); err != nil {
			return nil, err
		}
	}
	if err := updateRow(ctx, tx, "custom_fields", id, version, &in.CustomFieldInput, func() (any, error) { return s.GetCustomField(ctx, tx, id) }); err != nil {
		return nil, sameField(err, &in.CustomFieldInput)
	}
	// Whatever comes in with a name that a choice had before means the choice: a NetBox does not know of the new one.
	if former := was.Former.After(renamed, in.Choices); !maps.Equal(former, was.Former) {
		if _, err := tx.ExecContext(ctx, "UPDATE custom_fields SET former = ? WHERE id = ?", former, id); err != nil {
			return nil, err
		}
	}
	if in.Kind == model.FieldChoice {
		if err := moveChoices(ctx, tx, id, was.Choices, in.Choices, renamed, touched); err != nil {
			return nil, err
		}
	}
	return touched, nil
}

// moveChoices gives the values of a choice their new names, and the places in the list that they are sorted by.
func moveChoices(ctx context.Context, tx *sql.Tx, id int64, was, now model.Tags, renamed map[string]string, touched *FieldTouched) error {
	var olds []any
	for _, old := range slices.Sorted(maps.Keys(renamed)) {
		olds = append(olds, old)
	}
	if len(olds) > 0 {
		cond := "field_id = ? AND value IN (" + marks(len(olds)) + ")"
		if err := touched.touch(ctx, tx, cond, append([]any{id}, olds...)...); err != nil {
			return err
		}
	}
	// All in one statement: two choices that trade their names would be one after the first of two. The name goes last,
	// as MySQL reads a column that is set already with its new value.
	var words, value, number, in strings.Builder
	var wordArgs, valueArgs, args []any
	for i, old := range was {
		name, other := renamed[old]
		if !other {
			name = old
		}
		place := slices.Index(now, name)
		if place < 0 || !other && place == i {
			continue
		}
		words.WriteString(" WHEN ? THEN ?")
		wordArgs = append(wordArgs, old, wordsOf(name))
		value.WriteString(" WHEN ? THEN ?")
		valueArgs = append(valueArgs, old, name)
		number.WriteString(" WHEN ? THEN " + itoa(place))
		args = append(args, old)
		if in.Len() > 0 {
			in.WriteString(", ")
		}
		in.WriteString("?")
	}
	if len(args) == 0 {
		return nil
	}
	all := slices.Concat(args, wordArgs, valueArgs, []any{id}, args)
	_, err := tx.ExecContext(ctx, "UPDATE field_values SET number = CASE value"+number.String()+" END, words = CASE value"+words.String()+
		" END, value = CASE value"+value.String()+" END WHERE field_id = ? AND value IN ("+in.String()+")", all...)
	return err
}

// DeleteCustomField deletes a field if it is still at version. Its values go with it when withValues is set; without,
// a field that something has a value in is refused, with how many.
func (s *Store) DeleteCustomField(ctx context.Context, tx *sql.Tx, id, version int64, withValues bool) (*FieldTouched, error) {
	touched := &FieldTouched{}
	f, err := queryOne[model.CustomField](ctx, tx, selectFrom[model.CustomField]("custom_fields")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	// A channel that picks by the field would tell nobody of anything from then on.
	if err := s.inRules(ctx, tx, f.Key, func(string) bool { return true }, "alert channels pick by it"); err != nil {
		return nil, err
	}
	who, err := inValues(ctx, tx, "field_id = ?", id)
	if err != nil {
		return nil, err
	}
	if who != "" {
		if !withValues {
			return nil, &InUseError{Detail: who + " a value in it; take the values away with it, or first"}
		}
		if err := touched.touch(ctx, tx, "field_id = ?", id); err != nil {
			return nil, err
		}
	}
	return touched, deleteRow(ctx, tx, "custom_fields", id, version, func() (any, error) { return s.GetCustomField(ctx, tx, id) })
}

// OrderCustomFields puts the fields in the order of a list that has every one of them. No version counts up: where a
// field stands is nothing that someone who changes it has open.
func (s *Store) OrderCustomFields(ctx context.Context, tx *sql.Tx, ids []int64) error {
	have, err := idsOf(ctx, tx, "SELECT id FROM custom_fields")
	if err != nil {
		return err
	}
	given := slices.Sorted(slices.Values(ids))
	slices.Sort(have)
	if !slices.Equal(given, have) {
		return &FieldError{Code: "invalid", Field: "ids", Detail: "the list has to have every custom field once"}
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE custom_fields SET position = ? WHERE id = ?", i+1, id); err != nil {
			return err
		}
	}
	return nil
}

// fieldValue is a value of a kind as the API has it, from its columns.
func fieldValue(kind, value string, number sql.NullFloat64) any {
	switch kind {
	case model.FieldNumber:
		return number.Float64
	case model.FieldBoolean:
		return number.Float64 == 1
	}
	return value
}

// fieldValues are the values of devices or racks by their ids; one that has none is left out.
func fieldValues(ctx context.Context, q querier, target string, ids []any) (map[int64]model.FieldValues, error) {
	out := map[int64]model.FieldValues{}
	col := fieldColumn(target)
	for start := 0; start < len(ids); start += fillChunk {
		some := ids[start:min(start+fillChunk, len(ids))]
		rows, err := q.QueryContext(ctx, "SELECT v."+col+", f.field_key, f.kind, v.value, v.number FROM field_values v JOIN custom_fields f ON f.id = v.field_id WHERE v."+
			col+" IN ("+marks(len(some))+")", some...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var key, kind, value string
			var number sql.NullFloat64
			if err := rows.Scan(&id, &key, &kind, &value, &number); err != nil {
				rows.Close()
				return nil, err
			}
			if out[id] == nil {
				out[id] = model.FieldValues{}
			}
			out[id][key] = fieldValue(kind, value, number)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// fillDeviceFields adds the values of the custom fields to devices.
func fillDeviceFields(ctx context.Context, q querier, devs []model.Device) error {
	ids := make([]any, len(devs))
	for i := range devs {
		ids[i] = devs[i].ID
	}
	values, err := fieldValues(ctx, q, model.OfDevice, ids)
	if err != nil {
		return err
	}
	for i := range devs {
		devs[i].Fields = values[devs[i].ID]
	}
	return nil
}

// fillRackFields adds them to racks.
func fillRackFields(ctx context.Context, q querier, racks []model.Rack) error {
	ids := make([]any, len(racks))
	for i := range racks {
		ids[i] = racks[i].ID
	}
	values, err := fieldValues(ctx, q, model.OfRack, ids)
	if err != nil {
		return err
	}
	for i := range racks {
		racks[i].Fields = values[racks[i].ID]
	}
	return nil
}

// fieldRow is a stored value, to hold the ones written against.
type fieldRow struct {
	id, field int64
	value     any
}

// setFields writes the values of a device's or a rack's custom fields: those of in are all it has then. nil leaves
// what is there. An unknown field, one of the other target and a value that is not of the field's kind are refused.
func setFields(ctx context.Context, tx *sql.Tx, target string, id int64, in model.FieldValues) error {
	if in == nil {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT v.id, v.field_id, f.field_key, f.kind, v.value, v.number FROM field_values v JOIN custom_fields f ON f.id = v.field_id WHERE v."+
		fieldColumn(target)+" = ?", id)
	if err != nil {
		return err
	}
	have := map[string]fieldRow{}
	now := model.FieldValues{}
	for rows.Next() {
		var r fieldRow
		var key, kind, value string
		var number sql.NullFloat64
		if err := rows.Scan(&r.id, &r.field, &key, &kind, &value, &number); err != nil {
			rows.Close()
			return err
		}
		r.value = fieldValue(kind, value, number)
		have[key], now[key] = r, r.value
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// Most writes of a device are of something else, and leave these as they are.
	if len(in) == len(now) && (len(in) == 0 || reflect.DeepEqual(in, now)) {
		return nil
	}
	fields, err := listFields(ctx, tx)
	if err != nil {
		return err
	}
	want, err := cleanFields(fields, target, in)
	if err != nil {
		return err
	}
	var gone []any
	for key, r := range have {
		if _, ok := want[key]; !ok {
			gone = append(gone, r.id)
		}
	}
	if len(gone) > 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM field_values WHERE id IN ("+marks(len(gone))+")", gone...); err != nil {
			return err
		}
	}
	add := batch{tx: tx, into: "INSERT INTO field_values (field_id, " + fieldColumn(target) + ", value, words, number)"}
	for i := range fields {
		f := &fields[i]
		v, ok := want[f.Key]
		if !ok {
			continue
		}
		r, there := have[f.Key]
		if there && r.value == v {
			continue
		}
		text, number := model.FieldString(v), sql.NullFloat64{}
		switch v := v.(type) {
		case float64:
			number = sql.NullFloat64{Float64: v, Valid: true}
		case bool:
			number.Valid = true
			if v {
				number.Float64 = 1
			}
		default:
			if f.Kind == model.FieldChoice {
				number = sql.NullFloat64{Float64: float64(slices.Index(f.Choices, text)), Valid: true}
			}
		}
		if there {
			if _, err := tx.ExecContext(ctx, "UPDATE field_values SET value = ?, words = ?, number = ? WHERE id = ?", text, wordsOf(text), number, r.id); err != nil {
				return err
			}
			continue
		}
		if err := add.add(ctx, f.ID, id, text, wordsOf(text), number); err != nil {
			return err
		}
	}
	return add.write(ctx)
}

// cleanFields are the values of in as they are kept, without those that are empty.
func cleanFields(fields []model.CustomField, target string, in model.FieldValues) (model.FieldValues, error) {
	out := model.FieldValues{}
	for _, key := range slices.Sorted(maps.Keys(in)) {
		i := slices.IndexFunc(fields, func(f model.CustomField) bool { return f.Key == key })
		if i < 0 {
			return nil, &FieldError{Code: "not_found", Field: "fields." + key, Detail: fmt.Sprintf("there is no custom field with the key %q", key)}
		}
		f := &fields[i]
		v, wrong := f.Clean(in[key])
		if wrong != "" {
			return nil, &FieldError{Code: "invalid", Field: "fields." + key, Detail: f.Name + " " + wrong}
		}
		if v == nil {
			continue
		}
		if !f.Of(target) {
			return nil, &FieldError{Code: "invalid", Field: "fields." + key, Detail: fmt.Sprintf("%s is not a field of %ss", f.Name, target)}
		}
		out[key] = v
	}
	return out, nil
}

// FieldFilter is what a list is narrowed to by a custom field.
type FieldFilter struct {
	Key string
	// Op is = for the value itself in any case, != for any other or none, ~ for text that has it in it, and >= and <=
	// for a number or a day. With no value, = is one that has none and != one that has any.
	Op    string
	Value string
}

// fieldOps are the ways to compare, those of two letters first.
var fieldOps = []string{"!=", ">=", "<=", "=", "~"}

// ParseFieldFilter reads cost_center=4711, installed>=2026-01-01 and the like.
func ParseFieldFilter(s string) (FieldFilter, error) {
	at := strings.IndexAny(s, "=!<>~")
	if at > 0 {
		for _, op := range fieldOps {
			if value, ok := strings.CutPrefix(s[at:], op); ok {
				return FieldFilter{Key: strings.TrimSpace(s[:at]), Op: op, Value: strings.TrimSpace(value)}, nil
			}
		}
	}
	return FieldFilter{}, &FieldError{Code: "invalid", Field: "field", Detail: fmt.Sprintf("%q is not a key, one of =, !=, ~, >= and <=, and a value, as cost_center=4711", s)}
}

// ParseFieldFilters reads several.
func ParseFieldFilters(list []string) ([]FieldFilter, error) {
	var out []FieldFilter
	for _, s := range list {
		f, err := ParseFieldFilter(s)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// where is the filter as a condition on the id column of a list of devices or racks, with its arguments.
func (f FieldFilter) where(fields []model.CustomField, target, idColumn string) (string, []any, error) {
	i := slices.IndexFunc(fields, func(c model.CustomField) bool { return c.Key == f.Key })
	if i < 0 {
		return "", nil, &FieldError{Code: "not_found", Field: "field", Detail: fmt.Sprintf("there is no custom field with the key %q", f.Key)}
	}
	c := &fields[i]
	col := fieldColumn(target)
	in := func(cond string, args ...any) (string, []any) {
		return idColumn + " IN (SELECT v." + col + " FROM field_values v WHERE v.field_id = ? AND v." + col + " IS NOT NULL" + cond + ")", append([]any{c.ID}, args...)
	}
	if f.Value == "" && (f.Op == "=" || f.Op == "!=") {
		where, args := in("")
		if f.Op == "=" {
			where = "NOT " + where
		}
		return where, args, nil
	}
	refuse := func(why string) error {
		return &FieldError{Code: "invalid", Field: "field", Detail: c.Name + " " + why}
	}
	if f.Op == "~" {
		if c.Kind == model.FieldNumber || c.Kind == model.FieldBoolean || c.Kind == model.FieldDate {
			return "", nil, refuse("is compared with =, >= and <=, and has no text to find")
		}
		where, args := in(` AND v.words LIKE ? ESCAPE '\'`, "%"+likeEscape(strings.ToLower(f.Value))+"%")
		return where, args, nil
	}
	var v any
	var wrong string
	if c.Kind == model.FieldText || c.Kind == model.FieldLink {
		// Whatever is asked for: an address that is no link is one that nothing has.
		v = f.Value
	} else if v, wrong = c.FromText(f.Value); wrong != "" {
		return "", nil, refuse(wrong)
	}
	column, arg := "v.words", any(wordsOf(model.FieldString(v)))
	switch x := v.(type) {
	case float64:
		column, arg = "v.number", x
	case bool:
		column, arg = "v.number", 0.0
		if x {
			arg = 1.0
		}
	}
	switch f.Op {
	case "=", "!=":
		where, args := in(" AND "+column+" = ?", arg)
		if text, ok := v.(string); ok && utf8.RuneCountInString(text) > fieldWords {
			// Past the letters that the index has, the whole text says it.
			where, args = in(" AND v.words = ? AND v.value = ?", arg, text)
		}
		if f.Op == "!=" {
			where = "NOT " + where
		}
		return where, args, nil
	}
	if c.Kind != model.FieldNumber && c.Kind != model.FieldDate {
		return "", nil, refuse("has no larger and smaller values: " + f.Op + " is for numbers and days")
	}
	where, args := in(" AND "+column+" "+f.Op+" ?", arg)
	return where, args, nil
}

// fieldFilters are the conditions of several filters, all of which have to hold.
func fieldFilters(ctx context.Context, q querier, filters []FieldFilter, target, idColumn string) ([]string, []any, error) {
	if len(filters) == 0 {
		return nil, nil, nil
	}
	fields, err := listFields(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	var conds []string
	var args []any
	for _, f := range filters {
		cond, a, err := f.where(fields, target, idColumn)
		if err != nil {
			return nil, nil, err
		}
		conds, args = append(conds, cond), append(args, a...)
	}
	return conds, args, nil
}

// inFields is the condition that a word is in a value of a custom field, for the search. Yes and no are no words.
func inFields(target, idColumn string) string {
	col := fieldColumn(target)
	return idColumn + ` IN (SELECT v.` + col + ` FROM field_values v WHERE v.` + col + ` IS NOT NULL AND v.words LIKE ? ESCAPE '\' AND v.words NOT IN ('true', 'false'))`
}

// sortField is the custom field that a list is sorted by, with how: the join that brings its values, and the column.
// They are empty for another sort, and for a field that is not there any more.
func sortField(ctx context.Context, q querier, sort, target string) (join, column string, err error) {
	key, ok := strings.CutPrefix(strings.TrimPrefix(sort, "-"), "field.")
	if !ok {
		return "", "", nil
	}
	fields, err := listFields(ctx, q)
	if err != nil {
		return "", "", err
	}
	i := slices.IndexFunc(fields, func(f model.CustomField) bool { return f.Key == key })
	if i < 0 {
		return "", "", nil
	}
	column = "o.words"
	switch fields[i].Kind {
	case model.FieldNumber, model.FieldBoolean, model.FieldChoice:
		column = "o.number"
	}
	return " LEFT JOIN field_values o ON o." + fieldColumn(target) + " = d.id AND o.field_id = " + strconv.FormatInt(fields[i].ID, 10), column, nil
}
