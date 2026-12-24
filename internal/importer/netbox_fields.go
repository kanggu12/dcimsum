package importer

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The custom fields of a NetBox. A field that racks or devices have comes over with its values: text, numbers, days,
// yes or no, addresses of the web and one of a list as what they are. What dcimsum has no kind for (a day with a time,
// several of a list, another object, JSON) comes as text, and a note says so. Its key is NetBox's name of it in lower
// case, and what people read its label. NetBox has no units for numbers.

// The fields asked for of a custom field and of a set of choices.
const (
	customFieldFields = "id,name,label,type,description,object_types,weight,group_name,choice_set,status,ui_visible"
	choiceSetFields   = "id,extra_choices"
)

type nbCustomField struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        nbChoice `json:"type"`
	Description string   `json:"description"`
	ObjectTypes []string `json:"object_types"`
	Weight      int64    `json:"weight"`
	Group       string   `json:"group_name"`
	ChoiceSet   *nbRef   `json:"choice_set"`
	// Visible is hidden for one that NetBox shows nobody.
	Visible *nbChoice `json:"ui_visible"`
	// Status is active for one in use; one that is being made or deleted has no values to read. A NetBox before 4.7
	// does not say it.
	Status *nbChoice `json:"status"`
}

type nbChoiceSet struct {
	ID int64 `json:"id"`
	// Extra are the choices, each as its value and its label.
	Extra [][]string `json:"extra_choices"`
}

// nbField is a field on its way over: its key here, what it is, and how a choice's values read.
type nbField struct {
	key, kind string
	from      string
	labels    map[string]string
}

// fields brings over the definitions, and keeps how the values are read.
func (c *converter) fields() {
	c.custom = map[string]nbField{}
	if c.in.fieldsRefused {
		c.note("custom fields", "fields_refused", nil, "the token may not read what they are (extras > custom field, and custom field choice set), so none comes over")
		return
	}
	sets := map[int64][][]string{}
	for _, s := range c.in.choices {
		sets[s.ID] = s.Extra
	}
	list := slices.Clone(c.in.fields)
	// As NetBox shows them: by group, then weight, then name.
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		return cmp.Or(cmp.Compare(strings.ToLower(a.Group), strings.ToLower(b.Group)), cmp.Compare(a.Weight, b.Weight), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))) < 0
	})
	keys, names := map[string]bool{}, map[string]bool{}
	for _, f := range list {
		var targets model.Tags
		if slices.Contains(f.ObjectTypes, "dcim.device") {
			targets = append(targets, model.OfDevice)
		}
		if slices.Contains(f.ObjectTypes, "dcim.rack") {
			targets = append(targets, model.OfRack)
		}
		if len(targets) == 0 || f.Status != nil && f.Status.Value != "active" {
			continue
		}
		at := fmt.Sprintf("custom field %s (id %d)", f.Name, f.ID)
		// Its values are in the API all the same, and here everybody who may see the device would read them.
		if f.Visible != nil && f.Visible.Value == "hidden" {
			c.note(at, "field_hidden", nil, "NetBox hides it from its pages, so it does not come over")
			continue
		}
		key := model.FieldKey(f.Name)
		if key == "" {
			key = "field_" + strconv.FormatInt(f.ID, 10)
		}
		// Two names of a NetBox may be one in lower case.
		for n, first := 2, key; keys[key]; n++ {
			key = first[:min(len(first), 36)] + "_" + strconv.Itoa(n)
		}
		name := strings.TrimSpace(cmp.Or(strings.TrimSpace(f.Label), f.Name))
		if names[strings.ToLower(name)] {
			name += " (" + f.Name + ")"
		}
		keys[key], names[strings.ToLower(name)] = true, true
		in := model.CustomFieldInput{Key: key, Name: name, Description: cutLetters(f.Description, 500), Targets: targets}
		way := nbField{key: key, from: f.Type.Value, labels: map[string]string{}}
		switch f.Type.Value {
		case "integer", "decimal":
			in.Kind = model.FieldNumber
		case "boolean":
			in.Kind = model.FieldBoolean
		case "date":
			in.Kind = model.FieldDate
		case "text", "longtext":
			in.Kind = model.FieldText
		case "url":
			// An address of something else, as ssh://, is text here: a link is one that a page opens.
			in.Kind = model.FieldLink
			link := model.CustomFieldInput{Kind: model.FieldLink}
			for _, v := range c.valuesOf(f.Name) {
				var s string
				if _, wrong := link.Clean(textIn(v, &s)); wrong != "" {
					in.Kind = model.FieldText
					break
				}
			}
		case "select":
			in.Kind = model.FieldChoice
			if f.ChoiceSet != nil {
				for _, x := range sets[f.ChoiceSet.ID] {
					if len(x) == 2 {
						way.labels[x[0]] = strings.TrimSpace(cmp.Or(x[1], x[0]))
						in.Choices = addChoice(in.Choices, way.labels[x[0]])
					}
				}
			}
			// Those of a list of NetBox's own, as the codes of airports, are the ones that are picked.
			for _, v := range c.valuesOf(f.Name) {
				if s := way.picked(v); s != "" {
					in.Choices = addChoice(in.Choices, s)
				}
			}
			if len(in.Choices) == 0 || len(in.Choices) > model.MaxFieldChoices || slices.ContainsFunc(in.Choices, func(s string) bool { return utf8.RuneCountInString(s) > model.MaxFieldChoice }) {
				in.Kind, in.Choices = model.FieldText, nil
			}
		default:
			in.Kind = model.FieldText
			c.note(at, "field_as_text", Values{"type": f.Type.Value}, fmt.Sprintf("dcimsum has no field of the kind %s; its values come as text", f.Type.Value))
		}
		way.kind = in.Kind
		c.custom[f.Name] = way
		c.doc.Fields = append(c.doc.Fields, FieldDefinition{Ref: ref("custom-field", f.ID), CustomFieldInput: in})
	}
}

// textIn reads a text out of JSON, empty for anything else.
func textIn(v json.RawMessage, s *string) string {
	_ = json.Unmarshal(v, s)
	return *s
}

// addChoice adds one that is not there yet, in any case.
func addChoice(list model.Tags, s string) model.Tags {
	if s == "" || slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) }) {
		return list
	}
	return append(list, s)
}

// valuesOf are the values that racks and devices have in a field.
func (c *converter) valuesOf(name string) []json.RawMessage {
	var out []json.RawMessage
	add := func(v map[string]json.RawMessage) {
		if x := v[name]; !bare(x) {
			out = append(out, x)
		}
	}
	for i := range c.in.racks {
		add(c.in.racks[i].Custom)
	}
	for i := range c.in.devices {
		add(c.in.devices[i].Custom)
	}
	return out
}

// picked is the label of a picked choice, which NetBox writes as its value alone or, from 4.7 on, as value and label.
func (f nbField) picked(v json.RawMessage) string {
	var both struct {
		Value json.RawMessage `json:"value"`
		Label string          `json:"label"`
	}
	value := v
	if bytes.HasPrefix(v, []byte("{")) && json.Unmarshal(v, &both) == nil {
		value = both.Value
	}
	var s string
	if json.Unmarshal(value, &s) != nil {
		s = string(value)
	}
	return strings.TrimSpace(cmp.Or(both.Label, f.labels[s], s))
}

// values are what a rack or a device of the NetBox has in the fields that come over, by their keys here.
func (c *converter) values(key string, custom map[string]json.RawMessage) model.FieldValues {
	var out model.FieldValues
	for _, name := range sortedNames(custom) {
		f, ok := c.custom[name]
		if v := custom[name]; ok && !bare(v) {
			x := f.read(v)
			if s, ok := x.(string); ok {
				if utf8.RuneCountInString(s) > model.MaxFieldValue {
					c.note(key, "field_cut", Values{"field": name, "n": model.MaxFieldValue}, fmt.Sprintf("its custom field %s has more than %d letters, and the first of them come over", name, model.MaxFieldValue))
					x = cutLetters(s, model.MaxFieldValue)
				}
			}
			if x == nil || x == "" {
				continue
			}
			if out == nil {
				out = model.FieldValues{}
			}
			out[f.key] = x
		}
	}
	return out
}

// read is a value of the NetBox as its field has it here.
func (f nbField) read(v json.RawMessage) any {
	if f.from == "select" {
		return f.picked(v)
	}
	var x any
	if json.Unmarshal(v, &x) != nil {
		return nil
	}
	switch x := x.(type) {
	case string, bool, float64:
		if f.kind == model.FieldText {
			return model.FieldString(x)
		}
		return x
	}
	if f.from == "json" {
		return string(v)
	}
	// Several of a list, or other objects: their names.
	if list, ok := x.([]any); ok {
		var raw []json.RawMessage
		_ = json.Unmarshal(v, &raw)
		names := make([]string, 0, len(list))
		for _, r := range raw {
			names = append(names, f.named(r))
		}
		return strings.Join(names, ", ")
	}
	return f.named(v)
}

// named is what an object in a value is called: its label, the way NetBox shows it, or its name.
func (f nbField) named(v json.RawMessage) string {
	var o struct {
		Display string `json:"display"`
		Name    string `json:"name"`
	}
	if f.from != "multiselect" && json.Unmarshal(v, &o) == nil && cmp.Or(o.Display, o.Name) != "" {
		return cmp.Or(o.Display, o.Name)
	}
	return f.picked(v)
}

// cutLetters is the first n letters of a text.
func cutLetters(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}
