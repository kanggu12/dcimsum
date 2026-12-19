package drift

import (
	"cmp"
	"slices"
	"strings"
)

// Comparing devices with each other, where Compute compares one device with its own record: two
// devices that look like one machine, and a device that is not like the others of its kind.

// Named is a device by what could tell that it is the same machine as another.
type Named struct {
	ID int64
	// Serials and Hosts are its serials and hostnames, by who says so: "record", "ssh" or "bmc".
	Serials map[string]string
	Hosts   map[string]string
}

// Twin is one serial or one hostname that several devices have.
type Twin struct {
	// Kind is "serial" or "hostname".
	Kind  string
	Value string
	On    []TwinOn
}

// TwinOn is a device that has it, and who says so.
type TwinOn struct {
	ID  int64
	How []string
}

// sides are who says a device's serial or hostname, the record first.
var sides = []string{"record", "ssh", "bmc"}

// Twins finds the serials and the hostnames that more than one device has, the serials first. A
// value the firmware came with and the name localhost are nobody's.
func Twins(devs []Named) []Twin {
	out := twins("serial", devs, func(d Named) map[string]string { return d.Serials }, func(v string) string {
		if !known(v) {
			return ""
		}
		return squash(v)
	})
	return append(out, hostTwins(devs)...)
}

// twins groups devices by key(value) and keeps the groups of more than one, in the order of their
// values.
func twins(kind string, devs []Named, values func(Named) map[string]string, key func(string) string) []Twin {
	groups := map[string]*Twin{}
	for _, d := range devs {
		// A device that says the same thing twice is in the group once, with both sides.
		how := map[string][]string{}
		for _, side := range sides {
			v := values(d)[side]
			k := key(v)
			if k == "" {
				continue
			}
			how[k] = append(how[k], side)
			if groups[k] == nil {
				groups[k] = &Twin{Kind: kind, Value: strings.TrimSpace(v)}
			}
		}
		for k, h := range how {
			groups[k].On = append(groups[k].On, TwinOn{d.ID, h})
		}
	}
	var out []Twin
	for _, g := range groups {
		if len(g.On) > 1 {
			out = append(out, *g)
		}
	}
	slices.SortFunc(out, func(a, b Twin) int { return cmp.Compare(strings.ToLower(a.Value), strings.ToLower(b.Value)) })
	return out
}

// hostTwins groups devices by hostname. web1 in one domain is not web1 in another, and web1 with
// no domain may be either: names are grouped by their short name, and apart by domain only when
// every one of them has one.
func hostTwins(devs []Named) []Twin {
	short := twins("hostname", devs, func(d Named) map[string]string { return d.Hosts }, func(v string) string {
		if h := ShortHost(v); h != "localhost" {
			return h
		}
		return ""
	})
	byID := map[int64]Named{}
	for _, d := range devs {
		byID[d.ID] = d
	}
	var out []Twin
	for _, g := range short {
		// The whole name of each device in the group, the longest it says; "" for one without a
		// domain.
		full := map[int64]string{}
		bare := false
		for _, on := range g.On {
			for _, side := range on.How {
				if v := strings.ToLower(strings.TrimSpace(byID[on.ID].Hosts[side])); strings.Contains(v, ".") && len(v) > len(full[on.ID]) {
					full[on.ID] = v
				}
			}
			bare = bare || full[on.ID] == ""
		}
		if bare {
			out = append(out, g)
			continue
		}
		parts := map[string]*Twin{}
		var order []string
		for _, on := range g.On {
			f := full[on.ID]
			if parts[f] == nil {
				parts[f] = &Twin{Kind: g.Kind, Value: f}
				order = append(order, f)
			}
			parts[f].On = append(parts[f].On, on)
		}
		slices.Sort(order)
		for _, f := range order {
			if len(parts[f].On) > 1 {
				out = append(out, *parts[f])
			}
		}
	}
	return out
}

// Member is a device of a group that should be alike, by what it says under each key.
type Member struct {
	ID     int64
	Group  string
	Values map[string]any
}

// Odd is a device whose value is not the one its group has.
type Odd struct {
	ID    int64
	Group string
	Key   string
	Value any
	// Usual is the value most of the group has: Same of the Of devices that say anything.
	Usual    any
	Same, Of int
}

// alike is how near two sizes of memory are when they are the same one: the kernel keeps some for
// itself, and how much differs between two machines that are built alike.
const alike = 0.02

// same tells whether two values of a fact are the same one.
func same(a, b any) bool {
	x, okx := a.(float64)
	y, oky := b.(float64)
	if okx && oky {
		return max(x, y)-min(x, y) <= alike*max(x, y)
	}
	return a == b
}

// Odds finds, in each group, the devices whose value for a key is not the usual one. A group has
// a usual value when at least two thirds of three devices or more share it: in the middle of an
// upgrade there is none, and every second device would be odd.
func Odds(members []Member, keys []string) []Odd {
	groups := map[string][]Member{}
	var order []string
	for _, m := range members {
		if groups[m.Group] == nil {
			order = append(order, m.Group)
		}
		groups[m.Group] = append(groups[m.Group], m)
	}
	var out []Odd
	for _, g := range order {
		for _, key := range keys {
			count := map[any]int{}
			n := 0
			for _, m := range groups[g] {
				if v, ok := m.Values[key]; ok {
					count[v]++
					n++
				}
			}
			if n < 3 || len(count) == 1 {
				continue
			}
			// The value with the most like it; of those, the one most devices say.
			var usual any
			best, exact := 0, 0
			for v, c := range count {
				near := 0
				for w, d := range count {
					if same(v, w) {
						near += d
					}
				}
				if near > best || near == best && (c > exact || c == exact && before(v, usual)) {
					usual, best, exact = v, near, c
				}
			}
			if best*3 < n*2 {
				continue
			}
			for _, m := range groups[g] {
				if v, ok := m.Values[key]; ok && !same(v, usual) {
					out = append(out, Odd{ID: m.ID, Group: g, Key: key, Value: v, Usual: usual, Same: best, Of: n})
				}
			}
		}
	}
	return out
}

// before orders two values of one fact, so that a tie falls the same way each time.
func before(a, b any) bool {
	x, okx := a.(float64)
	y, oky := b.(float64)
	if okx && oky {
		return x < y
	}
	s, _ := a.(string)
	t, _ := b.(string)
	return s < t
}
