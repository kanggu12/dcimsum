package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The custom fields of a file: what they are, and their values on its racks and devices. A field is known by its key.
// One that is here already keeps what it is, and gets the choices and the targets that only the file has: without
// them the file's values could not go in.

// FieldDefinition is a custom field as a file has it.
type FieldDefinition struct {
	Ref string `json:"-"`
	model.CustomFieldInput
}

// fieldPrefix is what a column of a sheet begins with that has the values of a custom field, and fieldsPrefix what a
// problem and a change of one do, as the API names them.
const (
	fieldPrefix  = "field."
	fieldsPrefix = "fields."
)

// fields takes in the definitions, and reads those that are here for the values that follow.
func (a *applier) fields(d *Document) error {
	a.passed = map[string]bool{}
	for _, f := range d.Fields {
		if err := a.field(f); err != nil {
			return err
		}
	}
	var err error
	a.custom, err = a.st.ListCustomFields(a.ctx, a.tx, false)
	return err
}

// field takes in one definition.
func (a *applier) field(f FieldDefinition) error {
	key := f.Key
	in := model.CustomFieldWrite{CustomFieldInput: f.CustomFieldInput}
	in.Targets, in.Choices = orTags(f.Targets), orTags(f.Choices)
	id, err := a.lookup("custom_field", key, f.Ref, func() (int64, error) {
		return idBy(a.ctx, a.tx, "SELECT id FROM custom_fields WHERE field_key = ?", key)
	})
	if errors.Is(err, errDeletedHere) {
		// Whoever deleted the field here does not want its values either.
		a.delete("custom_field", key)
		a.passed[key] = true
		return nil
	}
	// What the source said the choices and the targets were the last time: one that was taken away here is not added
	// again.
	said, had := model.Tags{}, model.Tags{}
	if a.f != nil {
		if it := a.f.Items[f.Ref]; it != nil {
			_ = json.Unmarshal([]byte(it.Fields["choices"].Said), &said)
			_ = json.Unmarshal([]byte(it.Fields["targets"].Said), &had)
		}
	}
	keep := func(id, version int64) {
		if a.f != nil {
			choices, _ := json.Marshal(in.Choices)
			targets, _ := json.Marshal(in.Targets)
			a.remember("custom_field", key, f.Ref, id, f, version, nil, map[string]store.SourceField{
				"choices": {Said: string(choices), Stored: string(choices)}, "targets": {Said: string(targets), Stored: string(targets)}}, false)
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		if !a.valid("custom_field", key, &in) {
			a.passed[key] = true
			return nil
		}
		if err := a.try(func() (err error) { id, err = a.st.CreateCustomField(a.ctx, a.tx, &in); return err }); err != nil {
			// Said once here, and not again with each device that has a value in it.
			a.passed[key] = true
			var fe *store.FieldError
			if a.opts.Lenient && errors.As(err, &fe) {
				switch fe.Code {
				case "too_many":
					a.note("custom field "+in.Name, "field_too_many", Values{"n": model.MaxCustomFields}, fe.Detail+"; it does not come over")
					return nil
				case "taken":
					a.note("custom field "+in.Name, "field_taken", nil, fe.Detail+"; it does not come over")
					return nil
				}
			}
			return a.fail("custom_field", key, err)
		}
		a.count("custom_field").Created++
		if a.f != nil {
			a.f.know("custom_field", key, id)
			a.change(NetBoxChange{Entity: "custom_field", Key: key, ID: id, Did: created})
		}
		keep(id, 1)
		return a.env.Audit(a.tx, "custom_field", "create", id, in.Name, nil, in.CustomFieldInput)
	}
	if err != nil {
		return err
	}
	was, err := a.st.GetCustomField(a.ctx, a.tx, id)
	if err != nil {
		return err
	}
	now := model.CustomFieldWrite{CustomFieldInput: was.CustomFieldInput}
	now.Targets, now.Choices = slices.Clone(was.Targets), slices.Clone(was.Choices)
	if a.opts.Mode == "update" && a.f == nil {
		now.Name, now.Description = in.Name, in.Description
		if now.Kind == in.Kind {
			now.Unit = in.Unit
		}
	}
	for _, t := range in.Targets {
		if !now.Of(t) && !slices.Contains(had, t) {
			now.Targets = append(now.Targets, t)
		}
	}
	if now.Kind == model.FieldChoice && in.Kind == model.FieldChoice {
		for _, c := range in.Choices {
			// One that a choice was called before is that choice.
			called, _ := was.Former.Now(c).(string)
			if slices.ContainsFunc(now.Choices, func(x string) bool { return strings.EqualFold(x, called) }) || slices.Contains(said, c) ||
				a.opts.Lenient && len(now.Choices) >= model.MaxFieldChoices {
				continue
			}
			now.Choices = append(now.Choices, c)
		}
	}
	// Two targets are kept in one order, whichever came first.
	if len(now.Targets) == 2 {
		now.Targets = model.Tags{model.OfDevice, model.OfRack}
	}
	if same(was.CustomFieldInput, now.CustomFieldInput) {
		if a.opts.Mode == "update" || a.f != nil {
			a.count("custom_field").Unchanged++
		} else {
			a.count("custom_field").Skipped++
		}
		keep(id, was.Version)
		return nil
	}
	if !a.valid("custom_field", key, &now) {
		return nil
	}
	if err := a.try(func() error { _, err := a.st.UpdateCustomField(a.ctx, a.tx, id, was.Version, &now, false); return err }); err != nil {
		return a.fail("custom_field", key, err)
	}
	a.count("custom_field").Updated++
	keep(id, was.Version+1)
	return a.env.Audit(a.tx, "custom_field", "update", id, now.Name, was.CustomFieldInput, now.CustomFieldInput)
}

// valued puts the values a file has of a thing's custom fields over those that are there. A field that is of another
// kind here takes what can be read as one, and a choice by a name it had before is that choice. It is false when a value
// cannot go in, which is noted. Of another DCIM such a value is left out: unfit has its field, as fields.KEY.
func (a *applier) valued(entity, key, target string, was, set model.FieldValues) (all model.FieldValues, unfit map[string]bool, ok bool) {
	if set == nil {
		return was, nil, true
	}
	clean, ok := model.FieldValues{}, true
	for _, name := range sortedNames(set) {
		if a.passed[name] {
			continue
		}
		v := set[name]
		i := slices.IndexFunc(a.custom, func(f model.CustomField) bool { return f.Key == name })
		if i < 0 {
			a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: fieldsPrefix + name, Code: "not_found",
				Message: fmt.Sprintf("there is no custom field with the key %q", name), Value: valueText(v)})
			ok = false
			continue
		}
		f := &a.custom[i]
		if f.Kind == model.FieldChoice {
			v = f.Former.Now(v)
		}
		x, wrong := f.Clean(v)
		if wrong != "" {
			if y, still := f.FromText(model.FieldString(v)); still == "" && y != nil {
				x, wrong = y, ""
			}
		}
		if wrong == "" && x != nil && !f.Of(target) {
			wrong = "is not a field of " + target + "s"
		}
		if wrong != "" && a.opts.Lenient {
			if unfit == nil {
				unfit = map[string]bool{}
			}
			unfit[fieldsPrefix+name] = true
			a.leaveOut(f, key, valueText(v), wrong)
			continue
		}
		if wrong != "" {
			a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: fieldsPrefix + name, Code: "invalid", Message: f.Name + " " + wrong, Value: valueText(v)})
			ok = false
			continue
		}
		clean[name] = x
	}
	return was.With(clean), unfit, ok
}

// note says what was left out of another DCIM.
func (a *applier) note(key, code string, values Values, message string) {
	a.res.Unfit = append(a.res.Unfit, Note{Key: key, Code: code, Values: values, Message: message})
}

// unfitValue is a value of another DCIM that a custom field here does not take, and what has it.
type unfitValue struct {
	field, value, wrong string
	of                  []string
	seen                map[string]bool
}

// leaveOut notes a value that is left out of a device or a rack. A thing that is taken in twice says it once.
func (a *applier) leaveOut(f *model.CustomField, key, value, wrong string) {
	i := slices.IndexFunc(a.unfit, func(u *unfitValue) bool { return u.field == f.Name && u.value == value && u.wrong == wrong })
	if i < 0 {
		i = len(a.unfit)
		a.unfit = append(a.unfit, &unfitValue{field: f.Name, value: value, wrong: wrong, seen: map[string]bool{}})
	}
	if u := a.unfit[i]; !u.seen[key] {
		u.of, u.seen[key] = append(u.of, key), true
	}
}

// tellUnfit writes one note for each value that was left out, however many devices have it: a choice that was taken away
// here can be that of a thousand.
func (a *applier) tellUnfit() {
	const named = 3
	for _, u := range a.unfit {
		first := strings.Join(u.of[:min(len(u.of), named)], ", ")
		who, names := first, first
		if more := len(u.of) - named; more > 0 {
			who, names = first+fmt.Sprintf(" and %d more", more), first+", …"
		}
		has := fmt.Sprintf("it %s, and %s has %s; the value is left out", u.wrong, who, short(u.value))
		a.note("custom field "+u.field, "field_unfit", Values{"field": u.field, "value": u.value, "n": len(u.of), "names": names}, has)
	}
}

// saysFields adds the custom fields that a source fills to what it says of a thing.
func saysFields(said map[string]bool, v model.FieldValues) map[string]bool {
	for key, x := range v {
		said[fieldsPrefix+key] = x != nil && x != ""
	}
	return said
}

// groupsOf are the fields that a source can fill of a kind of thing, with the custom ones of racks and devices.
func (a *applier) groupsOf(entity string) []group {
	all := groups[entity]
	if entity != model.OfDevice && entity != model.OfRack {
		return all
	}
	all = slices.Clip(all)
	for _, f := range a.custom {
		if f.Of(entity) {
			all = append(all, single(fieldsPrefix+f.Key, fieldsPrefix+f.Key, "null"))
		}
	}
	return all
}

// spread takes the custom fields of an input's JSON apart, each to a field of its own, and gathered puts them together
// again: a source fills them one by one.
func spread(fields map[string]json.RawMessage) {
	var custom map[string]json.RawMessage
	if json.Unmarshal(fields["fields"], &custom) == nil {
		for key, v := range custom {
			fields[fieldsPrefix+key] = v
		}
	}
	delete(fields, "fields")
}

func gathered(fields map[string]json.RawMessage) {
	custom := map[string]json.RawMessage{}
	for name, v := range fields {
		if key, ok := strings.CutPrefix(name, fieldsPrefix); ok {
			if !bare(v) {
				custom[key] = v
			}
			delete(fields, name)
		}
	}
	fields["fields"], _ = json.Marshal(custom)
}

// moveDays moves the days in the custom fields of a file, as MoveDaysTo does the others.
func (d *Document) moveFieldDays(move func(day *string)) {
	of := func(v model.FieldValues) {
		for _, f := range d.Fields {
			if day, ok := v[f.Key].(string); ok && f.Kind == model.FieldDate {
				move(&day)
				v[f.Key] = day
			}
		}
	}
	for i := range d.Devices {
		of(d.Devices[i].Fields)
	}
	for i := range d.Racks {
		of(d.Racks[i].Fields)
	}
}

// exportFields writes what the custom fields are. Of one room, those that something in the file has a value in.
func exportFields(ctx context.Context, st *store.Store, q store.Querier, d *Document, roomID int64) error {
	list, err := st.ListCustomFields(ctx, q, false)
	if err != nil {
		return err
	}
	used := func(key string) bool {
		return slices.ContainsFunc(d.Devices, func(v Device) bool { return v.Fields[key] != nil }) ||
			slices.ContainsFunc(d.Racks, func(v Rack) bool { return v.Fields[key] != nil })
	}
	for _, f := range list {
		if roomID == 0 || used(f.Key) {
			d.Fields = append(d.Fields, FieldDefinition{CustomFieldInput: f.CustomFieldInput})
		}
	}
	return nil
}

// Sheets

// CustomColumns are the names of the columns that have custom fields of devices, in the order of the fields.
func CustomColumns(fields []model.CustomField) []string {
	var out []string
	for _, f := range fields {
		if f.Of(model.OfDevice) {
			out = append(out, fieldPrefix+f.Key)
		}
	}
	return out
}

// customCell is a value of a custom field in a sheet: yes and no in words, as a person ticks them off.
func customCell(v any) any {
	switch v := v.(type) {
	case bool:
		if v {
			return "yes"
		}
		return "no"
	case float64, string:
		return v
	}
	return nil
}

// guessCustom maps the columns that are named after a custom field: field.cost_center as an export writes it, and the
// name of the field, which goes before the many names that the other fields are looked for by. A column that has just
// the name of one of those stays that one's.
func guessCustom(columns, folded []string, fields []model.CustomField, m Mapping, taken map[int]bool) {
	own := func(column string) bool {
		return slices.ContainsFunc(TableFields, func(f Field) bool { return strings.EqualFold(f.Name, strings.TrimSpace(column)) })
	}
	for _, f := range fields {
		if !f.Of(model.OfDevice) {
			continue
		}
		at := slices.IndexFunc(columns, func(c string) bool { return strings.EqualFold(strings.TrimSpace(c), fieldPrefix+f.Key) })
		if at < 0 {
			for i := range columns {
				if !taken[i] && folded[i] != "" && folded[i] == fold(f.Name) && !own(columns[i]) {
					at = i
					break
				}
			}
		}
		if at >= 0 && !taken[at] {
			m[fieldPrefix+f.Key], taken[at] = at, true
		}
	}
}

// tableFields reads the custom fields of a device from a row of a sheet.
func tableFields(v *Device, fields []model.CustomField, set func(string, func(string) bool), unread func(field, code, value, message string)) {
	for i := range fields {
		f := &fields[i]
		set(fieldPrefix+f.Key, func(s string) bool {
			typed := s
			if f.Kind == model.FieldDate {
				if day, ok := dayOf(s); ok {
					typed = day
				}
			}
			if f.Kind == model.FieldChoice {
				typed, _ = f.Former.Now(typed).(string)
			}
			x, wrong := f.FromText(typed)
			if wrong != "" {
				code := "invalid"
				if f.Kind == model.FieldNumber {
					code = "not_number"
				}
				unread(fieldsPrefix+f.Key, code, s, f.Name+" "+wrong)
				return false
			}
			if v.Fields == nil {
				v.Fields = model.FieldValues{}
				v.Has["fields"] = true
			}
			v.Fields[f.Key] = x
			return false
		})
	}
}

// daysMoved is how a day moves by some days.
func daysMoved(by int) func(day *string) {
	return func(day *string) {
		if t, err := time.Parse(time.DateOnly, *day); err == nil {
			*day = t.AddDate(0, 0, by).Format(time.DateOnly)
		}
	}
}
