package importer

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The custom attributes of an openDCIM. Its API has no list of them, and has each on a device as a property with the
// attribute's label for a name (classes/Device.class.php, GetCustomValues). A list of devices with every property would
// have their SNMP communities and passwords in it, so the attributes are asked for by their labels, which an admin
// gives. An attribute goes into the custom field here that has its name or key, as what that field is; for one that
// there is no field for, a field of text is made, as the API does not say what an attribute is.

// odSecret tells whether a label is that of a property of openDCIM's own that is a secret.
func odSecret(label string) bool {
	s := strings.ToLower(label)
	return strings.Contains(s, "passphrase") || strings.Contains(s, "password") || s == "snmpcommunity"
}

// attributes are the labels that are asked for: those given, once each, without what cannot be asked for by name. A
// comma would be two of them.
func (src *OpenDCIMSource) attributes() []string {
	var out []string
	for _, a := range src.Attributes {
		a = strings.TrimSpace(a)
		if a != "" && !strings.Contains(a, ",") && !odSecret(a) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// odCustom are the values of the attributes of each device, by its id and their labels.
func odCustom(raw json.RawMessage, labels []string) (map[int64]map[string]string, error) {
	list, err := listOf[map[string]json.RawMessage](raw)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]string{}
	for _, v := range list {
		var id dnum
		if err := json.Unmarshal(v["DeviceID"], &id); err != nil {
			continue
		}
		for _, label := range labels {
			var s dtext
			if json.Unmarshal(v[label], &s) != nil || s.s() == "" {
				continue
			}
			if out[id.int()] == nil {
				out[id.int()] = map[string]string{}
			}
			out[id.int()][label] = s.s()
		}
	}
	return out, nil
}

// fields makes a field of each attribute that is read, or finds the one that is here.
func (c *odConverter) fields() {
	keys := map[string]bool{}
	for i, label := range c.in.attributes {
		key := model.FieldKey(label)
		if key == "" {
			key = "attribute_" + strconv.Itoa(i+1)
		}
		var former model.Former
		f := model.CustomFieldInput{Key: key, Name: cutLetters(label, 100), Kind: model.FieldText, Targets: model.Tags{model.OfDevice}}
		if at := slices.IndexFunc(c.in.custom, func(x model.CustomField) bool { return strings.EqualFold(x.Name, label) || x.Key == key }); at >= 0 {
			f, former = c.in.custom[at].CustomFieldInput, c.in.custom[at].Former
			f.Targets = model.Tags{model.OfDevice}
		}
		if keys[f.Key] {
			continue
		}
		keys[f.Key] = true
		n := 0
		for _, v := range c.in.values {
			if v[label] != "" {
				n++
			}
		}
		if n == 0 {
			// A label that is written otherwise than openDCIM's has nothing.
			c.note("custom attribute "+label, "attribute_none", Values{"label": label}, "no device has a value in it, or openDCIM has no custom attribute with this label")
			continue
		}
		c.custom = append(c.custom, odField{label: label, field: f, former: former})
		c.doc.Fields = append(c.doc.Fields, FieldDefinition{CustomFieldInput: f})
	}
}

// odField is an attribute on its way over.
type odField struct {
	label  string
	field  model.CustomFieldInput
	former model.Former
}

// values are the values of a device's attributes, as the fields here have them.
func (c *odConverter) values(key string, id int64) model.FieldValues {
	var out model.FieldValues
	for _, f := range c.custom {
		s := c.in.values[id][f.label]
		// A day of openDCIM's own that nobody gave is written so, as odDay says.
		if s == "" || s == "1969-12-31" || s == "1970-01-01" {
			continue
		}
		if f.field.Kind == model.FieldDate {
			s = odCustomDay(s)
		}
		if utf8.RuneCountInString(s) > model.MaxFieldValue {
			c.note(key, "field_cut", Values{"field": f.label, "n": model.MaxFieldValue}, fmt.Sprintf("its custom attribute %s has more than %d letters, and the first of them come over", f.label, model.MaxFieldValue))
			s = cutLetters(s, model.MaxFieldValue)
		}
		s, _ = f.former.Now(s).(string)
		v, wrong := f.field.FromText(s)
		if wrong != "" {
			c.note(key, "attribute_unread", Values{"field": f.field.Name, "value": valueText(s)}, fmt.Sprintf("its custom attribute %s is %s, and the field here %s; it is left out", f.label, short(s), wrong))
			continue
		}
		if v == nil {
			continue
		}
		if out == nil {
			out = model.FieldValues{}
		}
		out[f.field.Key] = v
	}
	return out
}

// odCustomDay is a day of a custom attribute, which openDCIM takes as month, day and year with slashes or hyphens
// between them (DeviceCustomAttribute.class.php, checkdate), as 2027-03-31.
func odCustomDay(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '-' })
	if len(parts) != 3 || len(parts[2]) != 4 {
		return s
	}
	m, err1 := strconv.Atoi(parts[0])
	d, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return s
	}
	return fmt.Sprintf("%s-%02d-%02d", parts[2], m, d)
}
