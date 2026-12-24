// Package facts is the list of everything dcimsum collects: each fact's key, the kind of value,
// its unit, where it comes from and whether reading it needs root. The list is a contract. The
// parsers may only report keys that are in it (a test checks), and the pages show facts by it, so
// a fact cannot be dropped from collection without the pages and their tests noticing. The
// earlier tool emptied a column of its pages by removing one collected value.
package facts

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// Type is the kind of value a fact holds.
type Type string

const (
	String  Type = "string"
	Integer Type = "integer"
	Number  Type = "number"
	Bool    Type = "bool"
	// List is a JSON array of strings; Table is a JSON array of objects with the Columns given.
	List  Type = "list"
	Table Type = "table"
)

// Fact describes one fact.
type Fact struct {
	Key  string `json:"key"`
	Type Type   `json:"type" enum:"string,integer,number,bool,list,table"`
	Unit string `json:"unit,omitempty" doc:"bytes, mhz, mbps, seconds, celsius, watts, rpm, volts, amps, percent, hours, bytes_per_sec, or empty."`
	// Source is the way that reads the fact. Those of the operating system's that a switch tells
	// over SNMP too are under ssh, with SNMP set.
	Source string `json:"source" enum:"ssh,bmc,snmp"`
	SNMP   bool   `json:"snmp,omitempty" doc:"The fact is read over SNMP as well."`
	// Group is the part of a device page the fact belongs on.
	Group string `json:"group" enum:"system,cpu,memory,storage,network,gpu,infiniband,software,bmc,power,cooling,room"`
	// Root says that the fact needs root (sudo) to read on most systems.
	Root bool `json:"root,omitempty"`
	// Columns are the fields of each row of a Table, in the order a page shows them.
	Columns []Column `json:"columns,omitempty"`
	// Identity is the column that tells rows apart, for comparing two runs row by row.
	Identity string `json:"identity,omitempty"`
	// Volatile is a fact whose changes are not kept in a device's history: a reading that moves
	// on every run (power draw, load), or a log that is its own history. Its value is still kept
	// up to date. Kept, every five-minute BMC read would add a row per device.
	Volatile bool `json:"volatile,omitempty"`
}

// Momentary tells whether a fact is how the device was at one moment: a power draw, a load, what
// each GPU is doing. A run that looks for it and does not find it leaves nothing known of it, where
// a serial number that could not be read once is still the serial number.
func Momentary(key string) bool {
	f, ok := Lookup(key)
	return ok && f.Volatile && (f.Type == Integer || f.Type == Number || key == "gpu.state" || key == "net.traffic" || key == "storage.io" || key == "sessions.signed_in")
}

// Column is a field of a table fact.
type Column struct {
	Key  string `json:"key"`
	Type Type   `json:"type"`
	Unit string `json:"unit,omitempty"`
	// Volatile is a column that moves on every run (a sensor's reading): a change only in it is
	// not a change for the device's history, while a change in another column of the row is.
	Volatile bool `json:"volatile,omitempty"`
	// Private is a column that can hold a secret (a password given on a command line or in a
	// crontab line): only operators and admins get it, and viewers get the rows without it.
	Private bool `json:"private,omitempty" doc:"Only operators and admins get this column; rows sent to viewers leave it out."`
}

// WithoutPrivate is a fact's value without its private columns, for a viewer. A value that is
// not rows of a table with such columns comes back as it is.
func WithoutPrivate(key string, value []byte) []byte {
	f, ok := Lookup(key)
	if !ok {
		return value
	}
	var private []string
	for _, c := range f.Columns {
		if c.Private {
			private = append(private, c.Key)
		}
	}
	if len(private) == 0 || len(value) == 0 {
		return value
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(value, &rows); err != nil {
		// Not rows (a null in the history): nothing private in it.
		return value
	}
	for _, r := range rows {
		for _, k := range private {
			delete(r, k)
		}
	}
	out, err := json.Marshal(rows)
	if err != nil {
		// Cannot happen for what was just read; leave nothing out rather than send it whole.
		return []byte("null")
	}
	return out
}

var (
	mu  sync.RWMutex
	all = map[string]Fact{}
)

// register adds facts to the catalog; the files of each source call it in init. A key given
// twice is a programming mistake and stops the program at start.
func register(fs ...Fact) {
	mu.Lock()
	defer mu.Unlock()
	for _, f := range fs {
		if _, dup := all[f.Key]; dup {
			panic("facts: " + f.Key + " is registered twice")
		}
		all[f.Key] = f
	}
}

// Lookup is the fact with a key.
func Lookup(key string) (Fact, bool) {
	mu.RLock()
	defer mu.RUnlock()
	f, ok := all[key]
	return f, ok
}

// All is the catalog sorted by key.
func All() []Fact {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Fact, 0, len(all))
	for _, f := range all {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// SourceOf is the source a run's facts are kept under: ssh, snmp, or bmc for a BMC read over
// Redfish or IPMI. Both of a BMC's protocols report the same keys, so a BMC that moves from one to the other keeps
// its history, and a complete read of either deletes what the BMC no longer reports.
func SourceOf(runSource string) string {
	if runSource == "ssh" || runSource == "snmp" {
		return runSource
	}
	return "bmc"
}

// Shared are the facts both the operating system over SSH and an agent over SNMP can tell. A
// device has one value of each: the store keeps the one read over SSH while there is one.
func Shared() []string {
	mu.RLock()
	defer mu.RUnlock()
	var out []string
	for k, f := range all {
		if f.SNMP && f.Source == "ssh" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// OwnedBy tells whether a key belongs to a source: bmc.* facts come from the BMC, the rest from
// SSH or SNMP, whichever the device is read by. A run deletes facts of its own source that it did not report, never another's.
func OwnedBy(source, key string) bool {
	isBMC := strings.HasPrefix(key, "bmc.")
	if source == "ssh" || source == "snmp" {
		return !isBMC
	}
	return isBMC
}

// Steady is a fact's value as JSON without what moves on every run, for telling a change worth
// keeping in the history from a new reading: empty for a volatile fact, the rows without their
// volatile columns for a table, the value itself otherwise. An unknown key or a value that is
// not JSON is returned as it is.
func Steady(key, value string) string {
	f, ok := Lookup(key)
	if !ok {
		return value
	}
	if f.Volatile {
		return ""
	}
	var drop []string
	for _, c := range f.Columns {
		if c.Volatile {
			drop = append(drop, c.Key)
		}
	}
	if len(drop) == 0 {
		return value
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(value), &rows); err != nil {
		return value
	}
	for _, r := range rows {
		for _, k := range drop {
			delete(r, k)
		}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return value
	}
	return string(b)
}
