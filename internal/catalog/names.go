package catalog

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// Machines and people name a model otherwise than the library does: "Dell Inc." and "DELL" for Dell,
// "ThinkSystem SR650 -[7X06CTO1WW]-" for ThinkSystem SR650, "JL679A" for the Aruba switch with that part
// number. This is how one is found for the other.
//
// The rule: a model is the same when its maker is the same company, and its name, or its part number, is
// written with the same letters and digits. Case, spaces and dashes do not count, nor do the maker's name
// in front of the model, a machine type in brackets behind it, and the word Server at its end. Where two
// models of the library come out the same, neither is taken. Everything looser than that is a guess: it
// is only ever offered (likely), for a person to say yes to.

// companyWords are words in the names of companies that say nothing about which company it is.
var companyWords = map[string]bool{"inc": true, "incorporated": true, "corp": true, "corporation": true, "co": true, "company": true, "ltd": true, "limited": true, "llc": true,
	"gmbh": true, "ag": true, "sa": true, "plc": true, "bv": true, "ab": true, "oy": true, "lp": true, "computer": true, "computers": true, "computing": true, "technology": true, "technologies": true,
	"international": true, "enterprise": true, "development": true, "systems": true, "system": true, "networks": true, "network": true, "networking": true, "communications": true,
	"electronics": true, "electric": true, "solutions": true, "group": true, "holdings": true, "the": true}

// companies are the names that one company, or one line of its products, goes by, each as companyKey
// writes it. The names on the right are those the library's makers have among them.
var companies = map[string]string{
	"hp": "hpe", "hewlettpackard": "hpe", "aruba": "hpe", "procurve": "hpe", "proliant": "hpe",
	// The x86 servers of IBM went to Lenovo, and the machines of the years between say either.
	"ibm":     "lenovo",
	"dellemc": "dell", "emc": "dell", "force10": "dell",
	"quanta": "qct", "quantacloud": "qct",
	"mellanox": "nvidia",
	"asustek":  "asus",
	// Huawei's servers are xFusion's since 2021.
	"xfusion": "huawei",
	"sun":     "oracle", "sunmicro": "oracle", "sunmicrosystems": "oracle",
	"schneider": "apc", "americanpowerconversion": "apc", "americanpower": "apc",
	"liebert": "vertiv", "geist": "vertiv", "avocent": "vertiv", "emerson": "vertiv", "emersonpower": "vertiv",
	"legrand": "raritan",
	"ubnt":    "ubiquiti",
	"ruckus":  "brocade", "foundry": "brocade", "ruckuswireless": "brocade",
	"accton": "edgecore", "ieit": "inspur",
	"powerware": "eaton", "mgeups": "eaton", "tripplite": "eaton",
	"meraki": "cisco", "ciscomeraki": "cisco", "ciscosmallbusiness": "cisco",
	"fujitsusiemens": "fujitsu",
}

// nothing are the words firmware says where nobody set a name, as squash writes them.
var nothing = map[string]bool{"": true, "none": true, "na": true, "unknown": true, "default": true, "defaultstring": true, "notspecified": true, "notavailable": true, "tobefilledbyoem": true,
	"systemproductname": true, "systemmanufacturer": true, "superserver": true, "invalid": true, "oem": true, "0123456789": true, "123456789": true, "empty": true, "x86": true, "productname": true}

// squash is a name in small letters without what is no letter or digit.
func squash(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r > 127:
			b.WriteRune(r)
		case r == '+':
			// A plus tells two models apart: RS3617xs and RS3617xs+.
			b.WriteString("plus")
		}
	}
	return b.String()
}

// words is a name in small letters cut at everything that is no letter or digit.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) })
}

// companyKey is a company's name in one word: "Super Micro Computer, Inc." is supermicro.
func companyKey(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		if !companyWords[w] {
			b.WriteString(w)
		}
	}
	return b.String()
}

// makerKey is the company a name is of, in one word for all the names it goes by. It is empty for no
// name, and for one that names no company.
func makerKey(s string) string {
	k := companyKey(s)
	if nothing[k] || k == "" {
		return ""
	}
	if to, ok := companies[k]; ok {
		return to
	}
	return k
}

// companyOf is the maker that a name is of among those of the library. A name that goes on after the
// maker's, as "Fujitsu Siemens Computers" or "Dell EMC Networking", is that maker's.
func (l *library) companyOf(name string) string {
	k := makerKey(name)
	if k == "" || slices.Contains(l.companies, k) {
		return k
	}
	w := words(name)
	for n := len(w) - 1; n > 0; n-- {
		if first := makerKey(strings.Join(w[:n], " ")); slices.Contains(l.companies, first) {
			return first
		}
	}
	return k
}

var (
	// reType is the type of a machine that Lenovo and IBM write behind its name: -[7X06CTO1WW]-.
	reType = regexp.MustCompile(`:?\s*-\[[^\]]*\]-?\s*`)
	// reServer is a word at the end of a name that others leave out.
	reServer = regexp.MustCompile(`(?i)\s+(rack |tower )?(server|series)$`)
	// reCrypto is the end of a Cisco part number that says it is allowed to be exported with encryption.
	reCrypto = regexp.MustCompile(`(?i)[/-]K9$`)
)

// plain is a model's name without what only some write: the maker in front, the machine's type and the
// word Server behind.
func plain(maker, model string) string {
	s := strings.TrimSpace(reType.ReplaceAllString(model, " "))
	s = reServer.ReplaceAllString(s, "")
	if maker == "" {
		return s
	}
	// The maker's name is one, two or three words: "IBM System x3650", "Hewlett Packard Enterprise ProLiant".
	// The fewest that name it are taken, as "System" is a word of the model there.
	f := strings.Fields(s)
	for n := 1; n < min(4, len(f)); n++ {
		// "HP ProLiant" is HP's, and "ProLiant" alone is a part of the name.
		if k := companyKey(strings.Join(f[:n], " ")); k == "proliant" || k == "procurve" || makerKey(k) != maker {
			continue
		}
		for n < len(f)-1 && ofCompany[strings.ToLower(strings.Trim(f[n], ".,"))] {
			n++
		}
		s = strings.Join(f[n:], " ")
		break
	}
	for _, r := range spelled[maker] {
		s = r.is.ReplaceAllString(s, r.as)
	}
	return s
}

// ofCompany are the words of a company's name that follow its first in front of a model.
var ofCompany = map[string]bool{"inc": true, "corp": true, "corporation": true, "co": true, "ltd": true, "enterprise": true, "emc": true, "networks": true, "technologies": true}

// spelled are the ways one company writes its models in two ways, and the one they are compared in.
var spelled = map[string][]struct {
	is *regexp.Regexp
	as string
}{
	// The generations of ProLiant were G7 in their firmware and Gen7 in the papers.
	"hpe": {{regexp.MustCompile(`(?i)\bG(\d{1,2})\b`), "Gen$1"}},
	// UCSC-C220-M5SX is the part number of a UCS C220 M5SX.
	"cisco": {{regexp.MustCompile(`(?i)^UCS[CBSX]-([CBSX])`), "UCS-$1"}, {reCrypto, ""}},
	// How a FortiGate calls itself: FGT_60F.
	"fortinet": {{regexp.MustCompile(`^FG[TR][_-]`), "FortiGate "}},
}

// keysOf are the names one model is found by: its maker and its name, and its maker and each of its part
// numbers, in one spelling.
func (l *library) keysOf(h *head) []string {
	mk := l.companies[h.maker]
	var out []string
	add := func(s string) {
		// A name of one or two letters, or of nothing but a short number, says too little.
		if k := squash(s); len(k) > 2 && !nothing[k] {
			if k = mk + "\x00" + k; !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	name := plain(mk, h.model)
	add(name)
	for _, p := range strings.FieldsFunc(h.part, func(r rune) bool { return r == ',' || r == ';' }) {
		add(plain(mk, strings.TrimSpace(p)))
	}
	return out
}

// mostLikely is how many guesses are given.
const mostLikely = 8

// Find looks a model up by what a machine or a person calls it. same is the one model it is by the rule
// above, or nil. likely are those it may be, the closest first, when it is none: nothing is taken from
// them before a person has said which.
func Find(maker, model string) (same *Entry, likely []*Entry) {
	l := lib()
	if nothing[squash(model)] {
		return nil, nil
	}
	mk := l.companyOf(maker)
	name := plain(mk, strings.TrimSpace(model))
	if mk != "" {
		hits := l.at(mk + "\x00" + squash(name))
		// One by its own name goes before one by a part number.
		if len(hits) > 1 {
			if named := slices.DeleteFunc(slices.Clone(hits), func(at int32) bool { return squash(plain(mk, l.heads[at].model)) != squash(name) }); len(named) > 0 {
				hits = named
			}
		}
		if len(hits) == 1 || len(hits) > 1 && l.alike(hits) {
			return l.entry(hits[0]), nil
		}
		if len(hits) > 1 {
			for _, at := range hits[:min(len(hits), mostLikely)] {
				likely = append(likely, l.entry(at))
			}
			return nil, likely
		}
	}
	return nil, l.near(mk, name)
}

// alike tells whether models that go by one name are one in everything the list has of them: the library
// has some twice.
func (l *library) alike(at []int32) bool {
	for _, x := range at[1:] {
		if l.heads[x].rest != l.heads[at[0]].rest {
			return false
		}
	}
	return true
}

// near are the models whose name has all the words of a name in a row, or whose words are in a row in it:
// "R760" and "PowerEdge R760", and "PowerEdge R650" and "PowerEdge R650 Rack". With no maker known, only
// a name with a digit in it is looked for, as "Switch" is a word of hundreds.
func (l *library) near(maker, name string) []*Entry {
	w := words(name)
	if len(w) == 0 || maker == "" && !strings.ContainsAny(name, "0123456789") {
		return nil
	}
	type hit struct {
		at    int32
		extra int
	}
	var hits []hit
	for i := range l.heads {
		h := &l.heads[i]
		if maker != "" && l.companies[h.maker] != maker {
			continue
		}
		// The words are cut only for a name that has the first of them, or a part of one: few do.
		if !hasFold(h.model, w[0]) && !hasFold(h.part, w[0]) && !hasFold(name, firstWord(h.model)) {
			continue
		}
		best := -1
		for _, s := range append([]string{h.model}, strings.FieldsFunc(h.part, func(r rune) bool { return r == ',' || r == ';' })...) {
			x := words(plain(l.companies[h.maker], s))
			extra := len(x) - len(w)
			if !inARow(x, w) {
				// A model that is only the first word of a longer name, as "PowerEdge", is not it: at least a
				// word with a digit has to be the same.
				if !inARow(w, x) || !slices.ContainsFunc(x, func(s string) bool { return strings.ContainsAny(s, "0123456789") }) {
					continue
				}
				extra = len(w) - len(x)
			}
			if best < 0 || extra < best {
				best = extra
			}
		}
		if best >= 0 {
			hits = append(hits, hit{int32(i), best})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(a.extra, b.extra), cmp.Compare(len(l.heads[a.at].model), len(l.heads[b.at].model)))
	})
	var out []*Entry
	for _, h := range hits[:min(len(hits), mostLikely)] {
		out = append(out, l.entry(h.at))
	}
	return out
}

// firstWord is the first word of a name in small letters, for a look at whether another name has it.
func firstWord(s string) string {
	end := strings.IndexFunc(s, func(r rune) bool { return !letter(byte(min(r, 200))) })
	if end < 0 {
		end = len(s)
	}
	if end == 0 {
		return "\x00"
	}
	return strings.ToLower(s[:end])
}

// inARow tells whether the words of short are words of long, next to each other and in order.
func inARow(long, short []string) bool {
	if len(short) == 0 {
		return false
	}
	for i := 0; i+len(short) <= len(long); i++ {
		if slices.Equal(long[i:i+len(short)], short) {
			return true
		}
	}
	return false
}

// Same tells whether two names are of one model by the rule at the top: of the same company, and written
// with the same letters and digits. Two with no maker are the same by the name alone.
func Same(maker, model, maker2, model2 string) bool {
	if strings.EqualFold(maker, maker2) && strings.EqualFold(model, model2) {
		return true
	}
	a, b := lib().companyOf(maker), lib().companyOf(maker2)
	if a != b {
		return false
	}
	x, y := squash(plain(a, model)), squash(plain(b, model2))
	return x == y && !nothing[x]
}

// Key is a model's names in the one spelling they are compared in: two for which Same is true have one key.
func Key(maker, model string) string {
	mk := lib().companyOf(maker)
	return mk + "\x00" + squash(plain(mk, model))
}

// Says tells whether a name says anything: an empty one, and what firmware has where nobody set a name
// ("To be filled by O.E.M."), do not.
func Says(name string) bool { return !nothing[squash(name)] }

// SameMaker tells whether two names are of one company.
func SameMaker(a, b string) bool {
	k := lib().companyOf(a)
	return k != "" && k == lib().companyOf(b)
}

// SameModel tells whether two names are of one model: written the same (Same), or both those of one model of
// the library, as a Nexus 93180YC-FX says that it is an N9K-C93180YC-FX.
func SameModel(maker, model, maker2, model2 string) bool {
	if Same(maker, model, maker2, model2) {
		return true
	}
	a, _ := Find(maker, model)
	if a == nil {
		return false
	}
	b, _ := Find(maker2, model2)
	return b != nil && a.position == b.position
}
