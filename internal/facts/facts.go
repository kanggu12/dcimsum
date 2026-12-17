// Package facts is the list of everything dcimsum collects: each fact's key, the kind of value,
// its unit, where it comes from and whether reading it needs root. The list is a contract. The
// parsers may only report keys that are in it (a test checks), and the pages show facts by it, so
// a fact cannot be dropped from collection without the pages and their tests noticing. The
// earlier tool emptied a column of its pages by removing one collected value.
package facts

import (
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
	Key    string `json:"key"`
	Type   Type   `json:"type" enum:"string,integer,number,bool,list,table"`
	Unit   string `json:"unit,omitempty" doc:"bytes, mhz, mbps, seconds, celsius, watts, rpm, volts, amps, percent, or empty."`
	Source string `json:"source" enum:"ssh,bmc"`
	// Group is the part of a device page the fact belongs on.
	Group string `json:"group" enum:"system,cpu,memory,storage,network,gpu,infiniband,software,bmc"`
	// Root says that the fact needs root (sudo) to read on most systems.
	Root bool `json:"root,omitempty"`
	// Columns are the fields of each row of a Table, in the order a page shows them.
	Columns []Column `json:"columns,omitempty"`
	// Identity is the column that tells rows apart, for comparing two runs row by row.
	Identity string `json:"identity,omitempty"`
}

// Column is a field of a table fact.
type Column struct {
	Key  string `json:"key"`
	Type Type   `json:"type"`
	Unit string `json:"unit,omitempty"`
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

// OwnedBy tells whether a key belongs to a source: bmc.* facts come from the BMC, the rest from
// SSH. A run deletes facts of its own source that it did not report, never another's.
func OwnedBy(source, key string) bool {
	isBMC := strings.HasPrefix(key, "bmc.")
	if source == "ssh" {
		return !isBMC
	}
	return isBMC
}
