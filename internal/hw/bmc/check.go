package bmc

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
)

// missingReasons are the reasons a result may give for a fact it could not read.
var missingReasons = map[string]bool{"needs_root": true, "not_installed": true, "unsupported": true, "error": true, "forbidden": true}

// Words lists the values each word-valued fact and column may take, so that a reader that
// starts writing "Critical" or "OK" is caught by the tests and not by a page.
var Words = map[string][]string{
	"bmc.power_state":    {"on", "off"},
	"bmc.health":         {OK, Warning, Critical},
	"bmc.sensors.kind":   {Temperature, Fan, Voltage, Current, Power, Other},
	"bmc.sensors.status": {OK, Warning, Critical, Unknown},
	"bmc.sel.severity":   {"info", Warning, Critical},
	"bmc.psus.state":     {OK, Warning, Critical, "absent", Unknown},
	"bmc.nics.link":      {"up", "down", ""},
	"bmc.drives.health":  {OK, Warning, Critical, ""},
	"bmc.drives.media":   {"hdd", "ssd", "smr", ""},
}

// Check tells whether a result keeps to the fact catalog: every fact is registered as a bmc
// fact with the value's type, table rows have exactly the catalog's columns, words are from
// their lists, and missing facts give a known reason. The tests of both readers use it.
func Check(r *collect.Result) error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	keys := make([]string, 0, len(r.Facts))
	for k := range r.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f, ok := facts.Lookup(k)
		if !ok {
			add("%s is not in the fact catalog", k)
			continue
		}
		if f.Source != "bmc" {
			add("%s is a %s fact, not a bmc one", k, f.Source)
		}
		if _, also := r.Missing[k]; also {
			add("%s is both reported and missing", k)
		}
		v := r.Facts[k]
		if f.Type == facts.Table {
			checkTable(k, f, v, add)
			continue
		}
		if !typeOK(f.Type, v) {
			add("%s is %T, the catalog says %s", k, v, f.Type)
			continue
		}
		if words, ok := Words[k]; ok && !contains(words, v) {
			add("%s is %q, not one of %v", k, v, words)
		}
	}
	for k, why := range r.Missing {
		if _, ok := facts.Lookup(k); !ok {
			add("missing %s is not in the fact catalog", k)
		}
		if !missingReasons[why] {
			add("missing %s gives the reason %q", k, why)
		}
	}
	for _, a := range r.Addresses {
		if a.Interface != "bmc" {
			add("address %v is not on the bmc interface", a)
		}
		if a.MAC != "" && MAC(a.MAC) != a.MAC {
			add("address %v has a MAC not in lower case with colons", a)
		}
	}
	if len(r.Raw) > MaxRaw {
		add("raw output is %d bytes, over %d", len(r.Raw), MaxRaw)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// checkTable checks the rows of a table fact.
func checkTable(k string, f facts.Fact, v any, add func(string, ...any)) {
	rows, ok := v.([]map[string]any)
	if !ok {
		add("%s is %T, a table is []map[string]any", k, v)
		return
	}
	cols := map[string]facts.Type{}
	for _, c := range f.Columns {
		cols[c.Key] = c.Type
	}
	ids := map[any]bool{}
	for i, row := range rows {
		if len(row) != len(cols) {
			add("%s row %d has %d columns, the catalog has %d", k, i, len(row), len(cols))
		}
		for c, cv := range row {
			t, ok := cols[c]
			if !ok {
				add("%s row %d has column %s, which the catalog does not have", k, i, c)
				continue
			}
			// A null cell is a value the BMC did not give.
			if cv != nil && !typeOK(t, cv) {
				add("%s row %d column %s is %T, the catalog says %s", k, i, c, cv, t)
			}
			if words, ok := Words[k+"."+c]; ok && !contains(words, cv) {
				add("%s row %d column %s is %q, not one of %v", k, i, c, cv, words)
			}
			if k == "bmc.sel" && c == "time" {
				// RFC 3339 in UTC, or empty for a time the BMC did not know.
				if s, _ := cv.(string); s != "" {
					if t, err := time.Parse(time.RFC3339, s); err != nil || t.Location() != time.UTC {
						add("bmc.sel row %d time %q is not RFC 3339 in UTC", i, s)
					}
				}
			}
		}
		for c := range cols {
			if _, ok := row[c]; !ok {
				add("%s row %d lacks column %s", k, i, c)
			}
		}
		if f.Identity != "" {
			// Rows are compared between runs by identity; two rows with one identity would
			// be mixed up.
			id := row[f.Identity]
			if ids[id] {
				add("%s has two rows with %s %v", k, f.Identity, id)
			}
			ids[id] = true
		}
	}
}

// typeOK says whether a Go value is of a catalog type.
func typeOK(t facts.Type, v any) bool {
	switch t {
	case facts.String:
		_, ok := v.(string)
		return ok
	case facts.Integer:
		switch v.(type) {
		case int64, int:
			return true
		}
	case facts.Number:
		switch v.(type) {
		case float64, int64, int:
			return true
		}
	case facts.Bool:
		_, ok := v.(bool)
		return ok
	case facts.List:
		_, ok := v.([]string)
		return ok
	}
	return false
}

// contains says whether a word list holds v.
func contains(words []string, v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	for _, w := range words {
		if w == s {
			return true
		}
	}
	return false
}
