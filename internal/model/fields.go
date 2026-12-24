package model

import (
	"database/sql/driver"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
)

// The kinds of custom field.
const (
	FieldText    = "text"
	FieldNumber  = "number"
	FieldDate    = "date"
	FieldChoice  = "choice"
	FieldBoolean = "boolean"
	FieldLink    = "link"
)

// The limits of custom fields: how many there are, how long a value is, and how many a choice has to pick from.
const (
	MaxCustomFields = 60
	MaxFieldValue   = 2000
	MaxFieldChoices = 200
	MaxFieldChoice  = 100
	// maxFieldNumber is the largest number, either way: up to here a whole number is kept as it is.
	maxFieldNumber = 1e15
)

// The things that have custom fields.
const (
	OfDevice = "device"
	OfRack   = "rack"
)

// CustomFieldInput is a field that a company has of its own for its devices or racks.
type CustomFieldInput struct {
	Key         string `db:"field_key" json:"key" minLength:"1" maxLength:"40" pattern:"^[a-z][a-z0-9_]*$" doc:"What the API, the command line and a file call it: lower-case letters, digits and underscores, from a letter on. It never changes."`
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"What people read. Unique, in any case."`
	Kind        string `db:"kind" json:"kind" enum:"text,number,date,choice,boolean,link" doc:"What a value is: text, a number, a date as 2027-03-31, one of choices, true or false, or an http or https address. It cannot be changed while something has a value."`
	Unit        string `db:"unit" json:"unit,omitempty" maxLength:"20" doc:"What a number is of, as kW."`
	Description string `db:"description" json:"description,omitempty" maxLength:"500" doc:"What goes in, shown with the field in the forms."`
	Targets     Tags   `db:"targets" json:"targets" minItems:"1" maxItems:"2" nullable:"false" enum:"device,rack" doc:"What has it: devices, racks or both."`
	Choices     Tags   `db:"choices" json:"choices,omitempty" maxItems:"200" nullable:"false" doc:"For a choice: the values there are, in the order they are shown and sorted in. Each has at most 100 letters."`
}

// CustomFieldWrite is a new or replaced field, with what becomes of the choices that are called something else now.
type CustomFieldWrite struct {
	CustomFieldInput
	Renamed map[string]string `db:"-" json:"renamed,omitempty" doc:"The choices that get another name, the old one and the new one, as {\"Interal\": \"Internal\"}: the devices and racks that have the old one get the new one. A choice that is neither among choices nor here is taken away."`
}

// CustomField is a stored field.
type CustomField struct {
	Meta
	CustomFieldInput
	Former   Former `db:"former" json:"former,omitempty" doc:"What choices were called before, and what they are called now, as {\"Production\": \"Live\"}. A file, a sheet and a DCIM that comes in with the old one mean the new one."`
	Position int64  `db:"position" json:"position" doc:"Where it stands among the others."`
	// Counted only where it is asked for: it takes a read of every value.
	Devices *int64     `db:"-" json:"devices,omitempty" doc:"How many devices have a value in it, where that is asked for."`
	Racks   *int64     `db:"-" json:"racks,omitempty" doc:"How many racks have."`
	Uses    []FieldUse `db:"-" json:"uses,omitempty" nullable:"false" doc:"For one field that is a choice: how many devices and racks have each of its values."`
}

// Former are the names that choices had before, each with the one it has now.
type Former map[string]string

// Value and Scan store them as JSON.
func (f Former) Value() (driver.Value, error) {
	if f == nil {
		f = Former{}
	}
	return toJSON(f)
}
func (f *Former) Scan(src any) error { return fromJSON(src, f) }

// Now is what a value that comes from elsewhere is called here: a choice by a name it had before gets the one it has.
func (f Former) Now(v any) any {
	s, ok := v.(string)
	if !ok || len(f) == 0 {
		return v
	}
	s = strings.TrimSpace(s)
	if name, ok := f[s]; ok {
		return name
	}
	for old, name := range f {
		if strings.EqualFold(old, s) {
			return name
		}
	}
	return v
}

// After is what is known of former names once some choices got others: a name that is a choice again means that one,
// and one of a choice that is gone means nothing.
func (f Former) After(renamed map[string]string, choices []string) Former {
	out := Former{}
	put := func(old, name string) {
		if next, ok := renamed[name]; ok && old != name {
			name = next
		}
		same := func(c string) bool { return strings.EqualFold(c, old) }
		if slices.Contains(choices, name) && !slices.ContainsFunc(choices, same) {
			out[old] = name
		}
	}
	for old, name := range f {
		put(old, name)
	}
	for old, name := range renamed {
		same := func(c string) bool { return strings.EqualFold(c, old) }
		if !slices.ContainsFunc(choices, same) {
			out[old] = name
		}
	}
	return out
}

// FieldUse is how often a value of a choice is picked.
type FieldUse struct {
	Value   string `json:"value"`
	Devices int64  `json:"devices"`
	Racks   int64  `json:"racks"`
}

// FieldValues are the values of a device's or a rack's custom fields, by the keys of the fields: text, a number, or
// true and false. nil is none said, and a write then leaves those that are there; a value of nil is one taken away.
type FieldValues map[string]any

// Schema tells the API description what a value can be.
func (FieldValues) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: &huma.Schema{AnyOf: []*huma.Schema{
		{Type: huma.TypeString, Nullable: true}, {Type: huma.TypeNumber}, {Type: huma.TypeBoolean},
	}}}
}

// Clone is a copy that can be changed.
func (v FieldValues) Clone() FieldValues {
	out := make(FieldValues, len(v))
	for k, x := range v {
		out[k] = x
	}
	return out
}

// With is v with the values of set over it, those of set that are nil or empty taken away. It is never nil: what is
// written with it is all there is.
func (v FieldValues) With(set FieldValues) FieldValues {
	out := v.Clone()
	for k, x := range set {
		if x == nil || x == "" {
			delete(out, k)
			continue
		}
		out[k] = x
	}
	return out
}

// Of tells whether devices, or racks, have the field.
func (f *CustomFieldInput) Of(target string) bool { return slices.Contains(f.Targets, target) }

// Clean is a value as it is kept, or what is wrong with it in a sentence that goes on after the field's name. An
// empty text is no value: nil.
func (f *CustomFieldInput) Clean(v any) (any, string) {
	switch v := v.(type) {
	case nil:
		return nil, ""
	case string:
		s := strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n"))
		if s == "" {
			return nil, ""
		}
		return f.cleanText(s)
	case bool:
		if f.Kind == FieldBoolean {
			return v, ""
		}
	case float64:
		if f.Kind == FieldNumber {
			if math.IsNaN(v) || math.Abs(v) > maxFieldNumber {
				return nil, "takes numbers up to 1,000,000,000,000,000"
			}
			// There is no zero below zero.
			if v == 0 {
				v = 0
			}
			return v, ""
		}
	case int:
		return f.Clean(float64(v))
	case int64:
		return f.Clean(float64(v))
	}
	return nil, f.takes()
}

// takes says what a value of the field is.
func (f *CustomFieldInput) takes() string {
	switch f.Kind {
	case FieldNumber:
		return "takes a number"
	case FieldDate:
		return "takes a day written as 2027-03-31"
	case FieldChoice:
		return "takes one of: " + fewOf(f.Choices)
	case FieldBoolean:
		return "takes true or false"
	case FieldLink:
		return "takes an address that begins with http:// or https://"
	}
	return "takes text"
}

// fewOf names the first few of a list.
func fewOf(list []string) string {
	const most = 8
	if len(list) <= most {
		return strings.Join(list, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(list[:most], ", "), len(list)-most)
}

func (f *CustomFieldInput) cleanText(s string) (any, string) {
	switch f.Kind {
	case FieldText, FieldLink:
		if utf8.RuneCountInString(s) > MaxFieldValue {
			return nil, fmt.Sprintf("takes at most %d letters", MaxFieldValue)
		}
		// Nothing that does not show, but for the breaks between lines and tabs.
		if strings.ContainsFunc(s, func(r rune) bool { return r < ' ' && r != '\n' && r != '\t' || r == 0x7f }) {
			return nil, "has a character that does not show"
		}
		if f.Kind == FieldLink {
			// Whatever opens it opens a page: javascript: and the like are not links.
			u, err := url.Parse(s)
			if err != nil || u.Host == "" || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || strings.ContainsAny(s, " \n\t") {
				return nil, f.takes()
			}
		}
		return s, ""
	case FieldDate:
		if t, err := time.Parse(time.DateOnly, s); err != nil || t.Year() < 1900 || t.Year() > 2200 {
			return nil, f.takes()
		}
		return s, ""
	case FieldChoice:
		if i := f.choice(s); i >= 0 {
			return f.Choices[i], ""
		}
	}
	return nil, f.takes()
}

// choice is the place of a value among the choices, in any case, or -1.
func (f *CustomFieldInput) choice(s string) int {
	if i := slices.Index(f.Choices, s); i >= 0 {
		return i
	}
	return slices.IndexFunc(f.Choices, func(c string) bool { return strings.EqualFold(c, s) })
}

// yesNo are the words that yes and no are said with where a value is typed.
var yesNo = map[string]bool{"true": true, "yes": true, "y": true, "on": true, "1": true, "o": true, "예": true, "네": true, "사용": true, "켬": true, "있음": true,
	"false": false, "no": false, "n": false, "off": false, "0": false, "x": false, "아니요": false, "아니오": false, "미사용": false, "끔": false, "없음": false}

// FromText is a value as someone types it, in a sheet or on the command line: a number may have commas between
// thousands and its unit after it, and yes and no have several words.
func (f *CustomFieldInput) FromText(s string) (any, string) {
	s = strings.TrimSpace(s)
	switch f.Kind {
	case FieldNumber:
		if s == "" {
			return nil, ""
		}
		n := s
		if f.Unit != "" && len(n) > len(f.Unit) && strings.EqualFold(n[len(n)-len(f.Unit):], f.Unit) {
			n = strings.TrimSpace(n[:len(n)-len(f.Unit)])
		}
		// A comma is between thousands, or stands before the part below one as some countries write it.
		if whole, part, one := strings.Cut(n, ","); one && !strings.ContainsAny(part, ",.") && len(part) != 3 {
			n = whole + "." + part
		}
		v, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
		if err != nil {
			return nil, f.takes()
		}
		return f.Clean(v)
	case FieldBoolean:
		if s == "" {
			return nil, ""
		}
		if v, ok := yesNo[strings.ToLower(s)]; ok {
			return v, ""
		}
		return nil, f.takes()
	}
	return f.Clean(s)
}

// FieldString is a value as text, as a sheet and the command line have it.
func FieldString(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// FieldKey makes the key of a field out of a name that another program or a person has for it: it is empty when
// nothing of the name can be in a key.
func FieldKey(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	s := b.String()
	if s == "" {
		return ""
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "f_" + s
	}
	return strings.TrimRight(s[:min(len(s), 40)], "_")
}
