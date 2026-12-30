// Package masking takes out of a text what tells whose it is, so that somebody can show it to the whole world: the
// names of machines, places and people, the addresses, the serial numbers and the secrets. It is made for what a
// device answered to dcimsum, which a person with a device that is read wrong attaches to a public issue.
//
// Two things are asked of the text that comes out. Nothing private is in it, however it was written: a MAC address
// also stands in decimal in the numbers of SNMP objects, a serial number in the path of a Redfish resource, a name
// in hexadecimal. And it is still an answer: read again, it gives the same facts but for the names, the addresses and
// the serial numbers. So each thing is replaced by another of its kind, the same one by the same all through the
// text, and an address stays in its network.
//
// What is private is known in three ways. The caller says which words the installation has for its things. The text
// itself says it, where it names what follows: "Serial Number:", "HostName", the column of a table. And the rest is
// known by its shape, as an address is. Whatever was found in one place is then replaced in all the others as well.
//
// Where it cannot tell, it replaces: a word too many that is gone costs a question, one too few cannot be taken back.
//
// The package depends on nothing else of dcimsum, writes nothing down and keeps nothing: which fake stands for what
// is forgotten when Mask returns.
package masking

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// Kind is what a thing that was replaced is.
type Kind string

const (
	Name    Kind = "name"
	Address Kind = "address"
	MAC     Kind = "mac"
	Serial  Kind = "serial"
	// ID is a number that one part alone has: a UUID, a WWN, a GUID, the hash of something.
	ID Kind = "id"
	// Contact is an e-mail address or a telephone number.
	Contact Kind = "contact"
	Secret  Kind = "secret"
	// Comment is what a person wrote into a settings file for others to read.
	Comment Kind = "comment"
	// Word is one that the caller asked for.
	Word Kind = "word"
)

// Kinds are all of them, in the order in which they are told.
var Kinds = []Kind{Name, Address, MAC, Serial, ID, Contact, Secret, Comment, Word}

// Form is how a piece of the text is written, which says where in it the names stand.
type Form int

const (
	// Plain is lines for people.
	Plain Form = iota
	// Fixed is dcimsum's own words. Only what the caller asked for is replaced in it.
	Fixed
	// Probe is what the probe of a Linux printed, in sections.
	Probe
	// JSON is one document, as of a BMC.
	JSON
	// SNMP is a line for each object: its number, its type and its value.
	SNMP
	// Fact is the value of one fact in JSON. Key says which.
	Fact
)

// Piece is a part of the text.
type Piece struct {
	Form Form
	Key  string
	Text string
}

// Known is a word that the installation has for one of its things.
type Known struct {
	Kind Kind
	// As is what the thing is, for the name it gets instead: "host" becomes host-1, host-2.
	As   string
	Text string
}

// Options are what the caller knows.
type Options struct {
	Known []Known
	// Keep are words that say what the device is: makers, models, versions.
	Keep []string
	// Hide are more words to replace, wherever they stand and whatever is around them.
	Hide []string
}

// Count is how many things of a kind were replaced, and in how many places.
type Count struct {
	Kind   Kind `json:"kind" enum:"name,address,mac,serial,id,contact,secret,comment,word"`
	Values int  `json:"values" doc:"How many different ones there were."`
	Places int  `json:"places" doc:"In how many places they stood."`
}

// Change is a place where something was replaced, in the text that came out. Lines count from 1 and columns from 0,
// in characters.
type Change struct {
	Line int  `json:"line"`
	From int  `json:"from"`
	To   int  `json:"to" doc:"The column after the last character."`
	Kind Kind `json:"kind" enum:"name,address,mac,serial,id,contact,secret,comment,word"`
}

// Result is the text without what was private in it.
type Result struct {
	Text    string
	Counts  []Count
	Changes []Change
}

// masker is one text on its way.
type masker struct {
	ctx context.Context
	// ticks counts steps of the long loops, so that not each of them asks whether somebody still waits.
	ticks int
	text  string
	// lower is the same text in lower case, byte for byte in the same places.
	lower  string
	claims []claim
	fixed  []span
	// words are the names and serial numbers to look for in all of the text, by their lower-case form.
	words map[string]*word
	hide  []string
	keep  map[string]bool
	// addresses are those that were seen or are known, to be found in their other forms as well.
	addresses map[string]address
	// domains are what the names of this place end in.
	domains map[string]bool
	// numbers are the MAC addresses, the UUIDs and the like, by their digits.
	numbers map[string]number
	fakes   *fakes
	// ordinary is what usual said of each word, and spoken the words with which the device describes itself.
	ordinary map[string]bool
	spoken   map[string]bool
	// wordFrom and wordTo are the last word that value read.
	wordFrom, wordTo int
}

type span struct{ from, to int }

// claim is a place whose text is replaced.
type claim struct {
	span
	kind Kind
	// key is the same for the same thing, for counting.
	key string
	// put gives what comes there. It is asked in the order of the text, so that the first name in it is the first.
	put func() string
}

// stopped is what ends the work where nobody waits for it any more.
type stopped struct{ error }

// tick is called at every step of a loop over the text.
func (m *masker) tick() {
	if m.ticks++; m.ticks&1023 == 0 {
		m.waited()
	}
}

// waited ends the work when the context is over.
func (m *masker) waited() {
	if err := m.ctx.Err(); err != nil {
		panic(stopped{err})
	}
}

// Mask puts the pieces together and replaces what is private in them. The error is that of the context, when that ends
// before the work does.
func Mask(ctx context.Context, pieces []Piece, o Options) (r Result, err error) {
	defer func() {
		switch p := recover().(type) {
		case nil:
		case stopped:
			r, err = Result{}, p.error
		default:
			panic(p)
		}
	}()
	m := &masker{ctx: ctx, ordinary: map[string]bool{}, spoken: map[string]bool{}, words: map[string]*word{}, keep: map[string]bool{}, addresses: map[string]address{}, numbers: map[string]number{}, domains: map[string]bool{}}
	var all strings.Builder
	at := make([]span, len(pieces))
	for i, p := range pieces {
		t := strings.ToValidUTF8(p.Text, "\uFFFD")
		if p.Form != Fixed {
			// Some BMCs write every letter that is not ASCII as an escape, and a name would hide behind it.
			t = unescape(t)
		}
		at[i].from = all.Len()
		all.WriteString(t)
		at[i].to = all.Len()
		if p.Form == Fixed {
			m.fixed = append(m.fixed, at[i])
		}
	}
	m.text = all.String()
	m.lower = lowerASCII(m.text)
	m.fakes = newFakes(m.lower, m.taken)
	for _, w := range o.Keep {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
			m.keep[w] = true
		}
	}
	for _, w := range o.Hide {
		if w = strings.TrimSpace(w); w != "" {
			m.hide = append(m.hide, w)
		}
	}
	for _, k := range o.Known {
		m.know(k)
	}
	// What the text itself says of its parts comes first: it is learned for all of the text.
	for i, p := range pieces {
		s := at[i]
		switch p.Form {
		case Probe:
			m.probe(s)
		case JSON:
			m.document(s, m.answers())
		case SNMP:
			m.objects(s)
		case Fact:
			m.fact(p.Key, s)
		}
	}
	slices.SortFunc(m.fixed, func(a, b span) int { return a.from - b.from })
	for _, step := range []func(){m.labels, m.shapes, m.search} {
		m.waited()
		step()
	}
	m.waited()
	return m.write(), nil
}

// taken is whether something in the text is called that.
func (m *masker) taken(v string) bool {
	_, a := m.addresses[v]
	_, n := m.numbers[v]
	return a || n || m.words[v] != nil
}

// claim says that a place is replaced.
func (m *masker) claim(s span, kind Kind, key string, put func() string) {
	m.tick()
	if s.to > s.from {
		m.claims = append(m.claims, claim{s, kind, key, put})
	}
}

// at is the text at a place.
func (m *masker) at(s span) string { return m.text[s.from:s.to] }

// inFixed is whether a place is in dcimsum's own words.
func (m *masker) inFixed(s span) bool {
	i, found := slices.BinarySearchFunc(m.fixed, s.from, func(f span, at int) int { return f.from - at })
	if !found {
		i--
	}
	return i >= 0 && s.from < m.fixed[i].to || i+1 < len(m.fixed) && s.to > m.fixed[i+1].from
}

// settled are the claims in the order of the text, none over another. Of two over the same place the longer is
// taken, and one that sticks out of the other is taken with it: nothing that somebody claimed stays.
func (m *masker) settled() []claim {
	all := slices.DeleteFunc(m.claims, func(c claim) bool { return c.kind != Word && m.inFixed(c.span) })
	slices.SortStableFunc(all, func(a, b claim) int {
		if a.from != b.from {
			return a.from - b.from
		}
		return b.to - a.to
	})
	out := all[:0]
	for _, c := range all {
		if n := len(out); n > 0 && c.from < out[n-1].to {
			last := &out[n-1]
			if c.to > last.to {
				if c.to-c.from > last.to-last.from {
					last.kind, last.key, last.put = c.kind, c.key, c.put
				}
				last.to = c.to
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

// write makes the text that comes out.
func (m *masker) write() Result {
	var out strings.Builder
	out.Grow(len(m.text) + len(m.text)/16)
	r := Result{}
	values := map[Kind]map[string]bool{}
	places := map[Kind]int{}
	line, column := 1, 0
	step := func(s string) {
		out.WriteString(s)
		if i := strings.LastIndexByte(s, '\n'); i >= 0 {
			line += strings.Count(s, "\n")
			column, s = 0, s[i+1:]
		}
		column += utf8.RuneCountInString(s)
	}
	// ahead is how much longer than before the line has become: a gap between two columns of a table takes it up, so
	// that what stands under each other still does.
	at, ahead := 0, 0
	keep := func(to int) {
		rest := m.text[at:to]
		at = to
		for ahead != 0 && rest != "" {
			i := strings.IndexAny(rest, " \n")
			if i < 0 {
				break
			}
			if rest[i] == '\n' {
				ahead = 0
				break
			}
			gap := len(rest[i:]) - len(strings.TrimLeft(rest[i:], " "))
			step(rest[:i])
			rest = rest[i+gap:]
			if gap > 1 && rest != "" && rest[0] != '\n' && rest[0] != '"' {
				now := max(gap-ahead, 1)
				ahead -= gap - now
				gap = now
			}
			step(strings.Repeat(" ", gap))
		}
		step(rest)
	}
	for _, c := range m.settled() {
		m.tick()
		keep(c.from)
		put := c.put()
		was := Change{Line: line, From: column, Kind: c.kind}
		if strings.Contains(m.text[c.from:c.to], "\n") {
			ahead = 0
		} else {
			ahead += utf8.RuneCountInString(put) - utf8.RuneCountInString(m.text[c.from:c.to])
		}
		// What takes several lines, as a certificate, is a change on each.
		for i, part := range strings.Split(put, "\n") {
			if i > 0 {
				step("\n")
				was = Change{Line: line, Kind: c.kind}
			}
			step(part)
			if was.To = column; was.To > was.From {
				r.Changes = append(r.Changes, was)
			}
		}
		if values[c.kind] == nil {
			values[c.kind] = map[string]bool{}
		}
		values[c.kind][c.key] = true
		places[c.kind]++
		at = c.to
	}
	keep(len(m.text))
	for _, k := range Kinds {
		if places[k] > 0 {
			r.Counts = append(r.Counts, Count{k, len(values[k]), places[k]})
		}
	}
	r.Text = out.String()
	return r
}

// lowerASCII makes the letters A to Z small and leaves every byte in its place.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
