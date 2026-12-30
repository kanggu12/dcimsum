package masking

import (
	"encoding/hex"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The objects of an SNMP agent. Which one it is says what its value is, and in many tables the address that a row
// is of is a part of the row's number.

// Tables whose rows are numbered by an address. The letters behind the number of the row's entry and the column say
// what comes: 4 is an IPv4 address, m a MAC address, a an address with its kind and length in front, l one with its
// length alone, n one number, v numbers with how many in front.
var indexed = []struct{ entry, index string }{
	{"1.3.6.1.2.1.3.1.1.", "nn4"}, {"1.3.6.1.2.1.4.20.1.", "4"}, {"1.3.6.1.2.1.4.21.1.", "4"}, {"1.3.6.1.2.1.4.22.1.", "n4"}, {"1.3.6.1.2.1.4.24.4.1.", "4nnnnn4"},
	{"1.3.6.1.2.1.4.24.7.1.", "anva"}, {"1.3.6.1.2.1.4.32.1.", "nan"}, {"1.3.6.1.2.1.4.34.1.", "a"}, {"1.3.6.1.2.1.4.35.1.", "na"}, {"1.3.6.1.2.1.4.37.1.", "an"},
	{"1.3.6.1.2.1.6.13.1.", "4n4n"}, {"1.3.6.1.2.1.6.19.1.", "anan"}, {"1.3.6.1.2.1.6.20.1.", "an"}, {"1.3.6.1.2.1.7.5.1.", "4n"}, {"1.3.6.1.2.1.7.7.1.", "ananan"},
	{"1.3.6.1.2.1.14.1.1.", "4"}, {"1.3.6.1.2.1.14.2.1.", "4"}, {"1.3.6.1.2.1.14.4.1.", "4n44"}, {"1.3.6.1.2.1.14.7.1.", "4n"}, {"1.3.6.1.2.1.14.8.1.", "4n"}, {"1.3.6.1.2.1.14.10.1.", "4n"},
	{"1.3.6.1.2.1.15.3.1.", "4"}, {"1.3.6.1.2.1.15.6.1.", "4n4"}, {"1.3.6.1.2.1.17.4.3.1.", "m"}, {"1.3.6.1.2.1.17.5.1.1.", "m"}, {"1.3.6.1.2.1.17.7.1.2.2.1.", "nm"}, {"1.3.6.1.2.1.17.7.1.2.3.1.", "nm"}, {"1.3.6.1.2.1.17.7.1.3.1.1.", "nm"},
	{"1.0.8802.1.1.2.1.3.8.1.", "a"}, {"1.0.8802.1.1.2.1.4.2.1.", "nnna"}, {"1.3.6.1.4.1.9.9.106.1.2.1.1.", "nn"},
}

// What the values of some objects are, whatever they look like.
var valued = []struct{ object, is string }{
	{"1.3.6.1.2.1.1.4.", "person"}, {"1.3.6.1.2.1.1.5.", "host"}, {"1.3.6.1.2.1.1.6.", "place"},
	{"1.3.6.1.2.1.1.1.", ""}, {"1.3.6.1.2.1.1.9.", ""},
	{"1.3.6.1.2.1.31.1.1.1.18.", "written"}, {"1.3.6.1.2.1.31.1.1.1.1.", "strict"}, {"1.3.6.1.2.1.2.2.1.2.", "strict"},
	{"1.3.6.1.2.1.47.1.1.1.1.11.", "serial"}, {"1.3.6.1.2.1.47.1.1.1.1.15.", "serial"}, {"1.3.6.1.2.1.47.1.1.1.1.14.", "written"}, {"1.3.6.1.2.1.47.1.1.1.1.", ""},
	{"1.0.8802.1.1.2.1.4.1.1.9.", "host"}, {"1.0.8802.1.1.2.1.3.3.", "host"}, {"1.0.8802.1.1.2.1.4.1.1.8.", "written"}, {"1.0.8802.1.1.2.1.4.1.1.7.", "strict"}, {"1.0.8802.1.1.2.1.4.1.1.5.", "chassis"}, {"1.0.8802.1.1.2.1.4.1.1.10.", ""},
	{"1.3.6.1.4.1.9.9.23.1.2.1.1.6.", "host"}, {"1.3.6.1.2.1.17.7.1.4.3.1.1.", "written"}, {"1.3.6.1.4.1.9.9.46.1.3.1.1.4.", "written"}, {"1.3.6.1.4.1.9.2.1.3.", "host"},
	// Lists of ports, a bit for each, that can be six bytes long.
	{"1.3.6.1.2.1.17.7.1.4.", ""}, {"1.3.6.1.2.1.25.1.2.", ""}, {"1.3.6.1.4.1.9.9.46.1.6.1.1.", ""}, {"1.3.6.1.2.1.1.", ""},
	{"1.3.6.1.2.1.25.4.2.1.", "strict"}, {"1.3.6.1.2.1.25.2.3.1.3.", "strict"}, {"1.3.6.1.2.1.25.3.8.1.", "strict"}, {"1.3.6.1.6.3.10.2.1.1.", "engine"},
}

func (m *masker) objects(s span) {
	m.lines(s, func(l span) {
		name, rest, ok := strings.Cut(m.at(l), " = ")
		if !ok {
			return
		}
		m.object(span{l.from, l.from + len(name)})
		kind, _, ok := strings.Cut(rest, ": ")
		if !ok || !strings.HasPrefix(kind, "OctetString") && kind != "STRING" && kind != "Hex-STRING" && kind != "BitString" && kind != "Opaque" {
			return
		}
		name = strings.TrimPrefix(name, ".")
		v := span{l.from + len(name) + 1, l.to}
		v.from = l.to - len(rest) + len(kind) + 2
		is, listed := "", false
		for _, o := range valued {
			if strings.HasPrefix(name+".", o.object) {
				is, listed = o.is, true
				break
			}
		}
		if t := m.at(v); len(t) > 1 && t[0] == '"' {
			v.from++
			v.to = v.from + max(strings.LastIndexByte(t[1:], '"'), 0)
			m.said(v, is, listed)
			return
		}
		m.bytes(v, is, listed)
	})
}

// said is the text of an object.
func (m *masker) said(v span, is string, listed bool) {
	was := m.at(v)
	switch is {
	case "person", "place":
		m.whole(v, is)
		return
	case "host":
		if hostName(was) {
			m.host(v)
		} else {
			m.whole(v, "host")
		}
		return
	case "written", "strict", "chassis":
		// A port that is for a customer is called by the customer.
		m.strict(v, "name")
		return
	case "serial":
		m.serial(v, true)
		return
	}
	if listed || strings.ContainsAny(was, " \t") || m.keep[strings.ToLower(was)] || strings.ContainsFunc(was, func(r rune) bool { return r >= utf8.RuneSelf || !alnum(byte(r)) && r != '-' && r != '_' && r != '.' }) {
		return
	}
	// One word in an object that is not known. A serial number has letters and digits mixed in it, and is long.
	bare := strings.Map(func(r rune) rune {
		if r == '-' {
			return -1
		}
		return r
	}, was)
	if n := count(bare); len(bare) >= 9 && n >= 4 && !strings.ContainsAny(bare, "._") && !m.versioned(was) {
		m.serial(v, true)
	}
}

// versioned is whether a word is one of those that the caller said to keep, or a part of one.
func (m *masker) versioned(w string) bool {
	low := strings.ToLower(w)
	for k := range m.keep {
		if strings.Contains(k, low) {
			return true
		}
	}
	return false
}

// bytes is a value that is no text: two digits for each byte, with a space between.
func (m *masker) bytes(v span, is string, listed bool) {
	digits := strings.ReplaceAll(m.lower[v.from:v.to], " ", "")
	b, err := hex.DecodeString(digits)
	if err != nil || len(b) == 0 {
		return
	}
	if is == "chassis" || !listed || is == "strict" {
		switch len(b) {
		case 6:
			m.digits(v, MAC, digits)
			return
		case 7:
			if b[0] < 8 {
				m.digits(span{v.from + 3, v.to}, MAC, digits[2:])
				return
			}
		case 5:
			// An address with its kind in front.
			if a := netip.AddrFrom4([4]byte(b[1:])); b[0] == 1 && !plainAddress(a) {
				m.claim(span{v.from + 3, v.to}, Address, a.String(), func() string { b := m.fakeAddress(a).As4(); return joined(hex.EncodeToString(b[:]), " ") })
				return
			}
		case 8:
			if b[0]>>4 == 5 || b[0]>>4 == 2 || b[0]>>4 == 1 {
				m.digits(v, ID, digits)
				return
			}
		case 16:
			if a := netip.AddrFrom16([16]byte(b)); b[0]&0xe0 == 0x20 || b[0]&0xfe == 0xfc || b[0] == 0xfe {
				m.claim(v, Address, a.String(), func() string { b := m.fakeAddress(a).As16(); return joined(hex.EncodeToString(b[:]), " ") })
				return
			}
		}
	}
	if is == "engine" {
		m.digits(v, ID, digits)
		return
	}
	// A text that a zero ends, or one in letters that are not of UTF-8.
	text := strings.TrimRight(string(b), "\x00 ")
	if len(text) < 3 || is == "" && listed || strings.ContainsFunc(text, func(r rune) bool { return r != utf8.RuneError && !unicode.IsPrint(r) }) {
		return
	}
	own := m.words[strings.ToLower(text)] != nil || is == "host" || is == "place" || is == "person" || is == "serial" || !utf8.ValidString(text) || m.ownWords(text)
	if !own || m.keep[strings.ToLower(text)] || nothing(text) {
		return
	}
	as := is
	if as != "host" && as != "place" && as != "person" {
		as = "name"
	}
	m.learn(text, Name, as)
	m.claim(v, Name, strings.ToLower(text), func() string {
		put := []byte(fitted(m.fakes.name(as, text), len(text)))
		return joined(hex.EncodeToString(append(put, b[len(text):]...)), " ")
	})
}

// object finds the addresses in the number of an object.
func (m *masker) object(s span) {
	name := m.at(s)
	at := s.from
	if strings.HasPrefix(name, ".") {
		name, at = name[1:], at+1
	}
	// arc is one number and where it stands.
	type arc struct {
		n  int
		at span
	}
	var arcs []arc
	for _, p := range strings.Split(name, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return
		}
		arcs = append(arcs, arc{n, span{at, at + len(p)}})
		at += len(p) + 1
	}
	small := func(from, n int) []byte {
		if from+n > len(arcs) {
			return nil
		}
		b := make([]byte, n)
		for i := range b {
			if arcs[from+i].n > 255 {
				return nil
			}
			b[i] = byte(arcs[from+i].n)
		}
		return b
	}
	// ip claims n numbers as an address, mac six of them.
	ip := func(from, n int) {
		b := small(from, n)
		a, ok := netip.AddrFromSlice(b)
		if !ok || plainAddress(a) {
			return
		}
		if _, ok := m.addresses[a.String()]; !ok {
			m.addresses[a.String()] = address{Addr: a}
		}
		m.claim(span{arcs[from].at.from, arcs[from+n-1].at.to}, Address, a.String(), func() string { return numbers(m.fakeAddress(a).AsSlice(), ".") })
	}
	mac := func(from int) {
		b := small(from, 6)
		if b == nil {
			return
		}
		digits := hex.EncodeToString(b)
		n, ok := m.number(digits, MAC)
		if !ok {
			return
		}
		m.claim(span{arcs[from].at.from, arcs[from+5].at.to}, MAC, digits, func() string { b, _ := hex.DecodeString(n.put()); return numbers(b, ".") })
	}
	for _, t := range indexed {
		if !strings.HasPrefix(name, t.entry) {
			continue
		}
		i := strings.Count(t.entry, ".") + 1
		for _, what := range t.index {
			if i >= len(arcs) {
				return
			}
			switch what {
			case 'n':
				i++
			case 'v':
				i += 1 + arcs[i].n
			case '4':
				ip(i, 4)
				i += 4
			case 'm':
				mac(i)
				i += 6
			case 'a':
				if i+1 >= len(arcs) {
					return
				}
				n := arcs[i+1].n
				if n == 4 || n == 16 {
					ip(i+2, n)
				}
				i += 2 + n
			}
		}
		return
	}
	// A row that is named by a text has its length and its letters as numbers.
	for i := 8; i < len(arcs); i++ {
		n := arcs[i].n
		if n < 3 || n > 64 || i+n >= len(arcs) {
			continue
		}
		b := small(i+1, n)
		letters := 0
		for _, c := range b {
			if letter(c) {
				letters++
			} else if !digit(c) && strings.IndexByte("-_. /:", c) < 0 {
				letters = -1000
			}
		}
		if text := string(b); letters >= 3 && !m.usual(text) {
			m.claim(span{arcs[i+1].at.from, arcs[i+n].at.to}, Name, strings.ToLower(text), func() string { return numbers([]byte(fitted(m.fakes.name("name", text), n)), ".") })
			i += n
		}
	}
}
