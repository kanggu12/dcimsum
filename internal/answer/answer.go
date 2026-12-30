// Package answer writes what a device answered to dcimsum into one text, for somebody who helps with a device that is
// read wrong: how each way of reading it ended, what came back word for word, and what dcimsum read of that. What is
// private in it is replaced (internal/masking), so that the text can be shown to anybody.
package answer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Read is one way of reading the device: how it ended the last time, and what the device answered. The two can be of
// different times, as a read that failed leaves the last answer where it is.
type Read struct {
	Source, Scope string
	// Run is nil when it is not known any more how it ended.
	Run *model.Run
	Raw []byte
	// At is when the device answered so.
	At model.Millis
}

// Answer is everything that goes into the file.
type Answer struct {
	Version string
	Now     model.Millis
	Device  *model.Device
	Reads   []Read
	Facts   []model.Fact
	Missing []model.FactMissing
}

// File is the text without what is private in it, and what was replaced.
type File struct {
	Name    string           `json:"name" doc:"What to call the file."`
	Text    string           `json:"text"`
	Counts  []masking.Count  `json:"counts" nullable:"false" doc:"What was replaced: how many different things of each kind, and in how many places."`
	Changes []masking.Change `json:"changes" nullable:"false" doc:"Where something was replaced, in the order of the text. Lines count from 1 and columns from 0, in characters."`
}

// forms are how each source writes what the device answered.
var forms = map[string]masking.Form{"ssh": masking.Probe, "redfish": masking.JSON, "snmp": masking.SNMP}

// Write makes the file. known are the words of this installation, and hide those that the person adds. The error is that
// of the context, when nobody waits for the file any more.
func Write(ctx context.Context, a Answer, known []masking.Known, hide []string) (File, error) {
	var p []masking.Piece
	put := func(form masking.Form, text string) { p = append(p, masking.Piece{Form: form, Text: text}) }
	line := func(label, value string) {
		if value != "" {
			put(masking.Fixed, fmt.Sprintf("%-14s", label))
			put(masking.Plain, value+"\n")
		}
	}
	title := func(t string) { put(masking.Fixed, "\n======== "+t+" ========\n") }

	facts := map[string]string{}
	for _, f := range a.Facts {
		var s string
		if json.Unmarshal([]byte(f.Value), &s) == nil {
			facts[f.Key] = s
		}
	}
	first := func(all ...string) string {
		for _, v := range all {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
		return ""
	}
	d := a.Device
	maker := first(d.RecordedManufacturer, d.Observed.Manufacturer, facts["system.manufacturer"], facts["bmc.system.manufacturer"])
	kind := first(d.RecordedModel, d.Observed.Model, facts["system.product"], facts["bmc.system.model"])
	put(masking.Fixed, "What a device answered to dcimsum, and what dcimsum read of it.\nNames, addresses, serial numbers and secrets are replaced, the same one by the same in all of the text.\n\n")
	put(masking.Fixed, fmt.Sprintf("%-14s%s\n%-14s%s\n%-14s%s\n", "dcimsum", a.Version, "day", day(a.Now), "kind", d.Kind))
	line("maker", maker)
	line("model", kind)
	line("firmware", facts["snmp.firmware"])
	line("BIOS", facts["bios.version"])
	line("BMC", strings.TrimSpace(first(facts["bmc.model"], facts["bmc.vendor"])+" "+facts["bmc.firmware"]))
	line("system", strings.TrimSpace(facts["os.name"]+" "+facts["kernel.release"]))

	title("how each read ended")
	for _, r := range a.Reads {
		if r.Run == nil || r.Run.Outcome == nil {
			continue
		}
		put(masking.Fixed, fmt.Sprintf("%-8s %-7s %-8s %s", r.Source, r.Scope, *r.Run.Outcome, day(r.Run.StartedAt)))
		if r.Run.ErrorClass != "" {
			put(masking.Fixed, "  "+r.Run.ErrorClass)
		}
		if r.Run.ErrorDetail != "" {
			put(masking.Fixed, "\n    ")
			put(masking.Plain, strings.ReplaceAll(strings.TrimSpace(r.Run.ErrorDetail), "\n", "\n    "))
		}
		put(masking.Fixed, "\n")
	}
	for _, r := range a.Reads {
		if len(r.Raw) == 0 {
			continue
		}
		title(r.Source + ", " + r.Scope + " read, " + day(r.At))
		text := string(r.Raw)
		form, ok := forms[r.Source]
		if form == masking.JSON {
			// One line of a megabyte is nothing to look at.
			var b bytes.Buffer
			if json.Indent(&b, r.Raw, "", " ") == nil {
				text = b.String()
			}
		}
		if !ok || form == masking.Probe && !strings.Contains(text, "@@dcimsum ") {
			form = masking.Plain
		}
		put(form, strings.TrimRight(text, "\n")+"\n")
	}

	title("what dcimsum read")
	for _, f := range a.Facts {
		put(masking.Fixed, f.Key+" = ")
		p = append(p, masking.Piece{Form: masking.Fact, Key: f.Key, Text: rows(f.Value)})
		put(masking.Fixed, "\n")
	}
	if len(a.Missing) > 0 {
		title("what it could not read")
		for _, f := range a.Missing {
			put(masking.Fixed, f.Key+": "+f.Reason+"\n")
		}
	}

	r, err := masking.Mask(ctx, p, masking.Options{Known: known, Keep: append(kept(a.Facts), maker, kind, d.RecordedManufacturer, d.RecordedModel), Hide: hide})
	if err != nil {
		return File{}, err
	}
	name := "dcimsum-answer"
	for _, w := range []string{maker, kind} {
		if s := slug(w); s != "" && !hidden(s, hide) {
			name += "-" + s
		}
	}
	if name == "dcimsum-answer" {
		name += "-" + d.Kind
	}
	if r.Counts == nil {
		r.Counts = []masking.Count{}
	}
	if r.Changes == nil {
		r.Changes = []masking.Change{}
	}
	return File{Name: name + ".txt", Text: r.Text, Counts: r.Counts, Changes: r.Changes}, nil
}

func day(t model.Millis) string { return t.Time().UTC().Format("2006-01-02") }

// rows writes a table with a line for each row.
func rows(v model.RawJSON) string {
	var all []json.RawMessage
	if json.Unmarshal([]byte(v), &all) != nil || len(all) == 0 || all[0][0] != '{' {
		return string(v)
	}
	lines := make([]string, len(all))
	for i, r := range all {
		lines[i] = "  " + string(r)
	}
	return "[\n" + strings.Join(lines, ",\n") + "\n]"
}

// public are the columns, and the last words of the facts, that say what a thing is and not whose.
var public = []string{"manufacturer", "vendor", "model", "product", "family", "version", "firmware", "part_number", "revision", "driver_version", "vbios_version", "ca_type", "release"}

// kept are the makers, the models and the versions among the facts.
func kept(facts []model.Fact) []string {
	var out []string
	add := func(k string, v any) {
		if s, ok := v.(string); ok && s != "" && slices.Contains(public, k[strings.LastIndexByte(k, '.')+1:]) {
			out = append(out, s)
		}
	}
	for _, f := range facts {
		var v any
		if json.Unmarshal([]byte(f.Value), &v) != nil {
			continue
		}
		add(f.Key, v)
		if list, ok := v.([]any); ok {
			for _, r := range list {
				if r, ok := r.(map[string]any); ok {
					for k, v := range r {
						add(k, v)
					}
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// slug is a text as a part of a file's name.
func slug(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func hidden(s string, hide []string) bool {
	return slices.ContainsFunc(hide, func(w string) bool { w = slug(w); return w != "" && strings.Contains(s, w) })
}
