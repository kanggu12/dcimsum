// Package catalog is a list of the device models of many makers: how high and how heavy each is, what
// its power supplies give, and the ports it has. It is made of the NetBox community's device type
// library, which is in the public domain (CC0-1.0), by scripts/devicetypes, and is in the binary
// compressed. What people keep of a model themselves is in the store, and goes before it.
package catalog

import (
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed"
	"errors"
	"hash/maphash"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed models.gz
var packed []byte

// Source is where the library is.
const Source = "https://github.com/netbox-community/devicetype-library"

// Kinds are the kinds of device as the file has them, each a letter. They are those of model.DeviceKinds.
var kinds = map[string]string{"s": "server", "w": "switch", "t": "storage", "p": "pdu", "n": "patch_panel", "u": "ups", "c": "cooling", "o": "other"}

// airflows are the ways the air goes through a device as the file has them, by NetBox's names.
var airflows = map[string]string{"f": "front-to-rear", "r": "rear-to-front", "l": "left-to-right", "t": "right-to-left", "s": "side-to-rear", "e": "rear-to-side",
	"b": "bottom-to-top", "d": "top-to-bottom", "p": "passive", "m": "mixed"}

// Entry is one model.
type Entry struct {
	Maker, Model string
	// Part is the model's part number, or several with a comma between them.
	Part string
	Kind string
	// HeightU is in units, and may have half of one; nil for what stands in a chassis, whose units are the
	// chassis's.
	HeightU  *float64
	Half     bool // takes one face of the rack only
	WeightKG float64
	Airflow  string
	// Inlets are the power supplies, or the bays for them, with what each gives as far as the library has it.
	Inlets   []Ports
	Network  []Ports
	Console  []Ports
	Outlets  []Ports
	Front    []Ports
	Rear     []Ports
	Bays     []Ports // for modules, drives and cards
	position int32
}

// Units is how many whole units it takes, nil when the library has no height.
func (e *Entry) Units() *int64 {
	if e.HeightU == nil {
		return nil
	}
	n := int64(math.Ceil(*e.HeightU))
	return &n
}

// Watts is the most it draws, 0 when the library does not say what its power supplies give. Of several
// supplies it is what half of them give, as the others are there for when one side fails.
func (e *Entry) Watts() int64 {
	var each []int64
	for _, p := range e.Inlets {
		for range Count(p.Names) {
			if p.Watts > 0 {
				each = append(each, p.Watts)
			}
		}
	}
	// One of them that says nothing leaves the rest a part of the whole.
	if n := CountAll(e.Inlets); n == 0 || len(each) < n {
		return 0
	}
	slices.SortFunc(each, func(a, b int64) int { return cmp.Compare(b, a) })
	var sum int64
	for _, w := range each[:(len(each)+1)/2] {
		sum += w
	}
	return sum
}

// Pairs is how many front ports of a patch panel are each wired to a rear port of their own, 0 when
// they are not wired one to one.
func (e *Entry) Pairs() int {
	n := CountAll(e.Front)
	if n == 0 || n != CountAll(e.Rear) || slices.ContainsFunc(e.Rear, func(p Ports) bool { return p.Positions > 1 }) {
		return 0
	}
	return n
}

// head is a model as it is kept in memory: its names, and the rest of its line as it is in the file,
// which is read when somebody asks for the model. All of them are parts of one text.
type head struct {
	maker             uint16
	model, part, rest string
}

// library is the file as it is in memory.
type library struct {
	commit, date string
	heads        []head
	// keys leads from the names of a model, as keysOf writes them, to where it is in heads. It is sorted
	// by the hash of the key, which takes a fifth of what a map of texts would.
	keys []key
	// makers are the names of the makers as the library writes them, sorted, and companies the company that
	// each of them is, as makerKey writes it.
	makers, companies []string
}

type key struct {
	hash uint64
	at   int32
}

var seed = maphash.MakeSeed()

// lib is read when somebody first asks for a model. Few installations do so in the first minutes, and
// all of it takes some two megabytes, so that it stays once it is there.
var lib = sync.OnceValue(func() *library {
	l, err := read(packed)
	if err != nil {
		// The file is a part of this build, and a test reads it: it cannot be wrong in one that was
		// released.
		panic("catalog: " + err.Error())
	}
	return l
})

// firstLine is what the file begins with, before the commit and its day.
const firstLine = "dcimsum device models 1"

// read opens a file as Encode writes it.
func read(b []byte) (*library, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	first, text, _ := strings.Cut(text, "\n")
	is := strings.Split(first, "\t")
	if len(is) != 3 || is[0] != firstLine {
		return nil, errors.New("not a list of device models of a form this build reads")
	}
	l := &library{commit: is[1], date: is[2]}
	n := strings.Count(text, "\n")
	l.heads, l.keys = make([]head, 0, n), make([]key, 0, 2*n)
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		if m, ok := strings.CutPrefix(line, "#"); ok {
			l.makers, l.companies = append(l.makers, m), append(l.companies, makerKey(m))
			continue
		}
		if len(l.makers) == 0 {
			return nil, errors.New("a model comes before the first maker")
		}
		h := head{maker: uint16(len(l.makers) - 1)}
		h.model, h.rest, _ = strings.Cut(line, "\t")
		h.part, h.rest, _ = strings.Cut(h.rest, "\t")
		at := int32(len(l.heads))
		l.heads = append(l.heads, h)
		for _, k := range l.keysOf(&h) {
			l.keys = append(l.keys, key{maphash.String(seed, k), at})
		}
	}
	slices.SortFunc(l.keys, func(a, b key) int { return cmp.Or(cmp.Compare(a.hash, b.hash), cmp.Compare(a.at, b.at)) })
	return l, nil
}

// entry reads the rest of a model's line.
func (l *library) entry(at int32) *Entry {
	h := l.heads[at]
	e := &Entry{Maker: l.makers[h.maker], Model: h.model, Part: h.part, position: at}
	f := strings.Split(h.rest, "\t")
	field := func(i int) string {
		if i < len(f) {
			return f[i]
		}
		return ""
	}
	// Kind, depth and air are a letter each; the height and the weight are numbers.
	if what := field(0); what != "" {
		e.Kind = kinds[what[:1]]
		for _, c := range what[1:] {
			if c == 'h' {
				e.Half = true
			} else {
				e.Airflow = airflows[strings.ToLower(string(c))]
			}
		}
	}
	if v, err := strconv.ParseFloat(field(1), 64); err == nil {
		e.HeightU = &v
	}
	e.WeightKG, _ = strconv.ParseFloat(field(2), 64)
	for i, p := range []*[]Ports{&e.Inlets, &e.Network, &e.Console, &e.Outlets, &e.Front, &e.Rear, &e.Bays} {
		*p = readPorts(field(3 + i))
	}
	return e
}

// at gives the models that have a key.
func (l *library) at(k string) []int32 {
	h := maphash.String(seed, k)
	i, _ := slices.BinarySearchFunc(l.keys, h, func(x key, h uint64) int { return cmp.Compare(x.hash, h) })
	var out []int32
	for ; i < len(l.keys) && l.keys[i].hash == h; i++ {
		// Two names with one hash are told apart by the names themselves.
		if slices.Contains(l.keysOf(&l.heads[l.keys[i].at]), k) {
			out = append(out, l.keys[i].at)
		}
	}
	return out
}

// Version is the commit of the library that the list was made of, and its day.
func Version() (commit, date string) { return lib().commit, lib().date }

// Len is how many models there are.
func Len() int { return len(lib().heads) }

// Makers are the names of the makers, in the order of the alphabet.
func Makers() []string { return slices.Clone(lib().makers) }

// Get is the model of exactly this maker and name as the library writes them, in any case, nil when
// there is none.
func Get(maker, model string) *Entry {
	l := lib()
	for i := range l.heads {
		if h := &l.heads[i]; strings.EqualFold(h.model, model) && strings.EqualFold(l.makers[h.maker], maker) {
			return l.entry(int32(i))
		}
	}
	return nil
}

// All goes over every model, in the order of the file: by maker and then by name.
func All(yield func(*Entry) bool) {
	l := lib()
	for i := range l.heads {
		if !yield(l.entry(int32(i))) {
			return
		}
	}
}

// Search gives the models whose maker, name and part number have every word that was typed, those whose
// name begins with it first. A maker narrows it to that company's models.
func Search(maker, typed string, most int) []*Entry {
	l := lib()
	words := strings.Fields(strings.ToLower(typed))
	mk := l.companyOf(maker)
	whole := squash(typed)
	type hit struct {
		at   int32
		rank int
	}
	var hits []hit
	for i := range l.heads {
		h := &l.heads[i]
		if mk != "" && l.companies[h.maker] != mk {
			continue
		}
		rank := 0
		for _, w := range words {
			switch {
			case hasWord(h.model, w):
			case hasFold(h.model, w), hasFold(h.part, w):
				rank = max(rank, 1)
			case hasFold(l.makers[h.maker], w):
			default:
				rank = 9
			}
		}
		// DL380Gen11 for DL380 Gen11, or a part number without its dashes.
		if rank == 9 && len(whole) >= 4 && (strings.Contains(squash(h.model), whole) || strings.Contains(squash(h.part), whole)) {
			rank = 2
		}
		if rank < 9 {
			hits = append(hits, hit{int32(i), rank})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		x, y := &l.heads[a.at], &l.heads[b.at]
		// The shorter of two names is the plainer one: PowerEdge R760 before PowerEdge R760xd2.
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(len(x.model), len(y.model)), cmp.Compare(x.model, y.model), cmp.Compare(a.at, b.at))
	})
	out := make([]*Entry, 0, min(len(hits), most))
	for _, h := range hits[:min(len(hits), most)] {
		out = append(out, l.entry(h.at))
	}
	return out
}

// hasFold tells whether s has the letters of w, which are small, in any case.
func hasFold(s, w string) bool { return indexFold(s, w) >= 0 }

// hasWord tells whether a word of s begins with w: r760 begins one of PowerEdge R760, and 760 none.
func hasWord(s, w string) bool {
	for from := 0; ; {
		i := indexFold(s[from:], w)
		if i < 0 {
			return false
		}
		i += from
		if i == 0 || !letter(s[i-1]) {
			return true
		}
		from = i + 1
	}
}

func letter(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 127
}

// indexFold is strings.Index in any case of the letters a to z, without a copy of s: a search goes over
// every model at each letter that is typed.
func indexFold(s, w string) int {
	for i := 0; i+len(w) <= len(s); i++ {
		j := 0
		for ; j < len(w); j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != w[j] {
				break
			}
		}
		if j == len(w) {
			return i
		}
	}
	return -1
}
