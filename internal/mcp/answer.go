package mcp

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxAnswer is the most text one answer has, in bytes. A model reads all of it, and a list of five
// thousand devices would leave it no room for anything else.
const maxAnswer = 60_000

// list is an answer of rows, of which there can be more than one answer holds.
type list struct {
	// head are members of the answer before the rows, by turns a name and a value.
	head []any
	// total is how many rows there are in all; -1 when the API does not say.
	total int64
	rows  []any
	// offset is the place of the first row among all of them.
	offset int
	// before gives the id of a row, for a list that goes on from an id instead of a place.
	before func(i int) int64
	// more says that there are rows after these, for a list whose total is not known.
	more bool
	// narrow names the arguments that make the list smaller.
	narrow string
}

// rows makes the rows of a list.
func rows[T any](items []T) []any {
	out := make([]any, len(items))
	for i := range items {
		out[i] = items[i]
	}
	return out
}

// render writes a tool's result as compact JSON of at most maxAnswer bytes, or so.
func render(v any) (string, error) {
	if l, ok := v.(*list); ok {
		return l.render()
	}
	b, err := marshal(v)
	if err != nil {
		return "", err
	}
	return cut(string(squeeze(b)), ""), nil
}

// render writes the head, as many rows as there is room for, and how to get the next ones.
func (l *list) render() (string, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	member := func(name string, v any) error {
		raw, err := marshal(v)
		if err != nil {
			return err
		}
		raw = squeeze(raw)
		if t := string(raw); t == "null" || t == `""` || t == "[]" || t == "{}" {
			return nil
		}
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(name) + ":")
		b.Write(raw)
		return nil
	}
	if l.total >= 0 {
		member("total", l.total)
	}
	for i := 0; i+1 < len(l.head); i += 2 {
		if err := member(l.head[i].(string), l.head[i+1]); err != nil {
			return "", err
		}
	}
	if b.Len() > 1 {
		b.WriteByte(',')
	}
	b.WriteString(`"items":[`)
	kept := 0
	for _, r := range l.rows {
		raw, err := marshal(r)
		if err != nil {
			return "", err
		}
		raw = squeeze(raw)
		// Room is left for the end, which names what makes the list smaller: for a list of the API that is every
		// parameter it has. The first row goes in whatever its size, or the next call would stop at it again.
		if kept > 0 && b.Len()+len(raw)+200+len(l.narrow) > maxAnswer {
			break
		}
		if kept > 0 {
			b.WriteByte(',')
		}
		b.Write(raw)
		kept++
	}
	b.WriteByte(']')
	left := kept < len(l.rows)
	switch {
	case kept == 0:
	case l.before != nil:
		if left || l.more {
			member("next", map[string]int64{"before": l.before(kept - 1)})
		}
	case left || l.more || int64(l.offset+kept) < l.total:
		member("next", map[string]int{"offset": l.offset + kept})
	}
	if left {
		note := "Cut at " + strconv.Itoa(maxAnswer/1000) + " KB: the first " + strconv.Itoa(kept) + " of these " + strconv.Itoa(len(l.rows)) + "."
		if l.narrow != "" {
			note += " Narrow it with " + l.narrow + "."
		}
		member("note", note)
	}
	b.WriteByte('}')
	return cut(b.String(), l.narrow), nil
}

// cut shortens a text to what one answer has, and says so at its end with how to get less.
func cut(s, narrow string) string {
	if len(s) <= maxAnswer {
		return s
	}
	end := maxAnswer
	// Not in the middle of a letter.
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	note := "\n[Cut: these are the first " + strconv.Itoa(maxAnswer/1000) + " KB of " + strconv.Itoa((len(s)+999)/1000) + " KB."
	if narrow != "" {
		note += " Narrow it with " + narrow + "."
	}
	return s[:end] + note + "]"
}

// marshal writes JSON with <, > and & as they are: the text is for a model, not for a page.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// squeeze leaves out the members of objects that say nothing: null, "", [] and {}. A device has 60
// fields, of which a switch fills in half. The order stays, and so does every element of a list,
// as its place can mean something.
func squeeze(raw []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(raw))
	// A number stays as it is written.
	dec.UseNumber()
	var b bytes.Buffer
	if _, err := copyValue(dec, &b); err != nil {
		return raw
	}
	return b.Bytes()
}

// copyValue copies one value and tells whether it says nothing.
func copyValue(dec *json.Decoder, b *bytes.Buffer) (bool, error) {
	tok, err := dec.Token()
	if err != nil {
		return false, err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		raw, err := marshal(tok)
		b.Write(raw)
		return tok == nil || tok == "", err
	}
	b.WriteRune(rune(d))
	n := 0
	for dec.More() {
		mark := b.Len()
		if n > 0 {
			b.WriteByte(',')
		}
		if d == '{' {
			key, err := dec.Token()
			if err != nil {
				return false, err
			}
			raw, err := marshal(key)
			if err != nil {
				return false, err
			}
			b.Write(raw)
			b.WriteByte(':')
		}
		empty, err := copyValue(dec, b)
		if err != nil {
			return false, err
		}
		if empty && d == '{' {
			b.Truncate(mark)
			continue
		}
		n++
	}
	end, err := dec.Token()
	if err != nil {
		return false, err
	}
	b.WriteRune(rune(end.(json.Delim)))
	return n == 0, nil
}

// and joins names for a sentence: a, b and c.
func and(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// few names the first things of a list, and how many more there are.
func few[T any](items []T, name func(T) string) string {
	var names []string
	for _, it := range items[:min(len(items), 8)] {
		names = append(names, name(it))
	}
	if more := len(items) - len(names); more > 0 {
		return strings.Join(names, ", ") + " and " + strconv.Itoa(more) + " more"
	}
	return and(names)
}
