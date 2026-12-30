package masking

import (
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What is known by its shape alone, wherever it stands.

type address struct {
	netip.Addr
	// known is one that the installation has on record, so that it is not a version that looks like one.
	known bool
}

// number is a MAC address, a WWN, a UUID: digits that are looked for with every separator.
type number struct {
	kind Kind
	put  func() string
}

func (m *masker) shapes() {
	m.blocks()
	m.mails()
	m.links()
	m.dotted()
	m.colons()
	m.tokens()
	m.hosts()
	m.homes()
	m.shares()
	m.targets()
	m.foreign()
}

// Addresses that say nothing of a place: this host, all hosts, masks.
func plainAddress(a netip.Addr) bool {
	if a.Is4In6() {
		a = a.Unmap()
	}
	if a.Is4() {
		b := a.As4()
		n := binary.BigEndian.Uint32(b[:])
		// A mask is ones and then zeros.
		mask := n != 0 && ^n&(^n+1) == 0
		return b[0] == 0 || b[0] == 127 || b[0] >= 224 && b[0] < 240 || mask
	}
	if b := a.As16(); b[0] == 0xff {
		// The address by which one neighbour is asked for ends in the last bytes of its own.
		return !(b[11] == 1 && b[12] == 0xff)
	}
	return a.IsUnspecified() || a.IsLoopback()
}

// fakeAddress is what an address becomes.
func (m *masker) fakeAddress(a netip.Addr) netip.Addr {
	switch {
	case plainAddress(a):
		return a
	case a.Is4():
		return m.fakes.ipv4(a)
	case a.Is4In6():
		b := m.fakes.ipv4(a.Unmap()).As4()
		all := a.As16()
		copy(all[12:], b[:])
		return netip.AddrFrom16(all)
	}
	return m.fakes.ipv6(a)
}

// ip claims an address where it stands.
func (m *masker) ip(s span, a netip.Addr) {
	a = a.WithZone("")
	if plainAddress(a) || s.to <= s.from {
		return
	}
	was := m.at(s)
	if _, ok := m.addresses[a.String()]; !ok {
		m.addresses[a.String()] = address{Addr: a}
	}
	m.claim(s, Address, a.String(), func() string {
		put := m.fakeAddress(a)
		if len(was) == 39 {
			return put.StringExpanded()
		}
		return put.String()
	})
}

// addressSpellings are the ways in which an address is written that its shape does not tell.
func (m *masker) addressSpellings(x *index, a address) {
	if plainAddress(a.Addr) {
		return
	}
	n := needle{kind: Address, key: a.String(), in: inNumbers}
	if !a.Is4() {
		if a.known {
			n.text, n.put = a.String(), func(string) string { return m.fakeAddress(a.Addr).String() }
			x.add(n)
		}
		full := a.As16()
		n.in, n.text = inHex, hex.EncodeToString(full[:])
		n.put = func(was string) string { b := m.fakeAddress(a.Addr).As16(); return pour(was, hex.EncodeToString(b[:])) }
		x.add(n)
		return
	}
	b := a.As4()
	plain := a.String()
	if a.known {
		n.text, n.put = plain, func(string) string { return m.fakeAddress(a.Addr).String() }
		x.add(n)
	}
	for _, sep := range []string{"-", "_"} {
		n.text = strings.ReplaceAll(plain, ".", sep)
		n.put = func(string) string { return strings.ReplaceAll(m.fakeAddress(a.Addr).String(), ".", sep) }
		x.add(n)
	}
	// At the end of the number of an SNMP object.
	n.in, n.text = inTail, plain
	n.put = func(string) string { return m.fakeAddress(a.Addr).String() }
	x.add(n)
	if b[3] == 0 {
		// The hexadecimal form of a network is a round number, which much else is.
		return
	}
	n.in, n.text = inNumbers, strconv.FormatUint(uint64(binary.BigEndian.Uint32(b[:])), 10)
	n.put = func(string) string {
		b := m.fakeAddress(a.Addr).As4()
		return strconv.FormatUint(uint64(binary.BigEndian.Uint32(b[:])), 10)
	}
	x.add(n)
	n.in = inHex
	for _, back := range []bool{false, true} {
		written := func(b [4]byte) string {
			if back {
				return hex.EncodeToString(turned(b[:]))
			}
			return hex.EncodeToString(b[:])
		}
		n.put = func(was string) string { return pour(was, written(m.fakeAddress(a.Addr).As4())) }
		for _, sep := range []string{"", ":", " "} {
			n.text = joined(written(b), sep)
			x.add(n)
		}
	}
}

// forMany is whether a MAC address is one of those that no machine has: a group's of IP, of bridges or of LLDP. An odd
// first byte alone does not tell, as a BMC that is badly set up has any address.
func forMany(digits string) bool {
	return strings.HasPrefix(digits, "01005e") || strings.HasPrefix(digits, "3333") || strings.HasPrefix(digits, "0180c2") || strings.HasPrefix(digits, "01000c")
}

// number gives what is known of a number of hexadecimal digits, and remembers it. Some are nobody's.
func (m *masker) number(digits string, kind Kind) (number, bool) {
	if nothing(digits) || digits == "03000200040005000006000700080009" {
		return number{}, false
	}
	if n, ok := m.numbers[digits]; ok {
		return n, true
	}
	n := number{kind: kind}
	switch len(digits) {
	case 12:
		if forMany(digits) {
			return n, false
		}
		n.kind, n.put = MAC, func() string { return m.fakeMAC(digits) }
	case 16:
		n.put = func() string {
			// A GUID is made of the MAC address of the card, with two bytes between its halves.
			if n, ok := m.numbers[digits[:6]+digits[10:]]; ok && n.kind == MAC {
				mac := m.fakeMAC(digits[:6] + digits[10:])
				return mac[:6] + digits[6:10] + mac[6:]
			}
			return m.fakes.digits(digits, 7)
		}
	case 32:
		n.put = func() string { return m.fakes.uuid(digits) }
	default:
		n.put = func() string { return m.fakes.digits(digits, 0) }
	}
	m.numbers[digits] = n
	return n, true
}

// fakeMAC is what a MAC address becomes. Of one that stands there backwards as well the maker's half would be the
// other's own half, so neither keeps any of it.
func (m *masker) fakeMAC(digits string) string {
	b, _ := hex.DecodeString(digits)
	back := hex.EncodeToString(turned(b))
	if _, both := m.numbers[back]; !both || back == digits {
		return m.fakes.mac(digits)
	}
	first := m.fakes.digits(min(digits, back), 0)
	if first = "02" + first[2:]; digits < back {
		return first
	}
	b, _ = hex.DecodeString(first)
	return hex.EncodeToString(turned(b))
}

// turned is bytes from the last to the first.
func turned(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[len(b)-1-i] = c
	}
	return out
}

// digits claims a number of hexadecimal digits where it stands.
func (m *masker) digits(s span, kind Kind, digits string) {
	digits = strings.ToLower(digits)
	if n, ok := m.number(digits, kind); ok {
		was := m.at(s)
		m.claim(s, n.kind, digits, func() string { return pour(was, n.put()) })
	}
}

// numberSpellings are the ways in which such a number is written.
func (m *masker) numberSpellings(x *index, digits string, n number) {
	at := needle{kind: n.kind, key: digits, in: inHex, put: func(was string) string { return pour(was, n.put()) }}
	for _, sep := range []string{"", ":", "-", " "} {
		at.text = joined(digits, sep)
		x.add(at)
	}
	raw, err := hex.DecodeString(digits)
	if err != nil {
		return
	}
	switch len(digits) {
	case 12:
		at.text = digits[:4] + "." + digits[4:8] + "." + digits[8:]
		x.add(at)
		// Backwards, as some put it on a bus.
		at.put = func(was string) string {
			b, _ := hex.DecodeString(n.put())
			return pour(was, hex.EncodeToString(turned(b)))
		}
		for _, sep := range []string{"", ":", "-", " "} {
			at.text = joined(hex.EncodeToString(turned(raw)), sep)
			x.add(at)
		}
	case 32:
		at.text = digits[:8] + "-" + digits[8:12] + "-" + digits[12:16] + "-" + digits[16:20] + "-" + digits[20:]
		x.add(at)
	}
	at.in, at.text = inNumbers, numbers(raw, ".")
	at.put = func(string) string { b, _ := hex.DecodeString(n.put()); return numbers(b, ".") }
	x.add(at)
}

// before is the byte before a place, 0 where a word can begin: after the letter of an escape in a string too.
func (m *masker) before(at int) byte {
	if at == 0 || at > 1 && m.text[at-2] == '\\' && strings.IndexByte("nrtbf", m.text[at-1]) >= 0 {
		return 0
	}
	return m.text[at-1]
}

func (m *masker) after(at int) byte {
	if at >= len(m.text) {
		return 0
	}
	return m.text[at]
}

// says is whether what stands before a place calls what comes a version.
func (m *masker) saysVersion(at int) bool {
	from := max(0, at-48)
	line := m.lower[from:at]
	if i := strings.LastIndexByte(line, '\n'); i >= 0 {
		line = line[i+1:]
	}
	line = strings.TrimRight(line, " \t\":=([v'")
	for _, w := range []string{"version", "firmware", "firmwareversion", "fw", "rev", "revision", "release", "driver", "bios", "build", "microcode", "vbios", "bootrom", "boot code", "nvm", "software"} {
		if strings.HasSuffix(line, w) {
			return true
		}
	}
	return false
}

// saysMaker is whether what stands before a place calls what comes a maker or a kind of part: a DIMM whose maker the
// firmware does not know has its number there, in as many digits as a MAC address.
func (m *masker) saysMaker(at int) bool {
	line := strings.TrimRight(m.lower[max(0, at-32):at], " \t\":=")
	for _, w := range []string{"manufacturer", "vendor", "part number", "partnumber", "model", "product name"} {
		if strings.HasSuffix(line, w) {
			return true
		}
	}
	return false
}

// dotted finds the addresses of four decimal numbers.
func (m *masker) dotted() {
	t := m.text
	for i := 0; i < len(t); i++ {
		if !digit(t[i]) {
			continue
		}
		m.tick()
		s := span{i, i}
		dots := 0
		for s.to < len(t) && (digit(t[s.to]) || t[s.to] == '.' && s.to+1 < len(t) && digit(t[s.to+1])) {
			if t[s.to] == '.' {
				dots++
			}
			s.to++
		}
		i = s.to
		if dots < 2 || dots > 4 {
			continue
		}
		before, after := m.before(s.from), m.after(s.to)
		if strings.HasPrefix(m.lower[s.to:], ".in-addr.arpa") && dots <= 3 {
			m.reversed(s)
			continue
		}
		if dots < 3 {
			continue
		}
		if dots == 4 {
			// tcpdump puts the port behind another dot.
			s.to = s.from + strings.LastIndexByte(m.at(s), '.')
		}
		a, err := netip.ParseAddr(m.at(s))
		if err != nil || a.String() != m.at(s) || a.String() == "1.3.6.1" {
			continue
		}
		on := m.addresses[a.String()].known
		inside := a.IsPrivate() || a.IsLinkLocalUnicast()
		if !on && dots == 4 && !inside {
			continue
		}
		if !on && (letter(before) || before == '-' && !inside || before == '.' || before == '_') {
			// v1.2.3.4, and kernel-1.2.3.4.
			continue
		}
		if !on && !inside && (after == '-' || after == '_' || after == '+' || after == '~' || letter(after)) {
			continue
		}
		if !on && m.saysVersion(s.from) {
			continue
		}
		m.ip(s, a)
	}
	if !strings.Contains(m.lower, "ip6.arpa") {
		return
	}
	for _, at := range nibbles.FindAllStringIndex(m.lower, -1) {
		// The name of an IPv6 address in the DNS: its digits from the last to the first.
		s := span{at[0], at[1] - len(".ip6.arpa")}
		was := strings.Split(m.at(s), ".")
		m.claim(s, Address, m.at(s), func() string {
			fake := "20010db8" + strings.Repeat("0", 24)
			var out []string
			for i := len(was) - 1; i >= 0; i-- {
				out = append(out, fake[i:i+1])
			}
			return strings.Join(out, ".")
		})
	}
}

var nibbles = regexp.MustCompile(`(?:[0-9a-f]\.){7,31}[0-9a-f]\.ip6\.arpa`)

// reversed is the name of an address in the DNS, its numbers from the last to the first; of a network there are fewer.
func (m *masker) reversed(s span) {
	parts := strings.Split(m.at(s), ".")
	n := len(parts)
	full := make([]string, 4)
	for i := range full {
		if full[i] = "0"; i < n {
			full[i] = parts[n-1-i]
		}
	}
	a, err := netip.ParseAddr(strings.Join(full, "."))
	if err != nil || plainAddress(a) {
		return
	}
	m.claim(s, Address, a.String(), func() string {
		put := strings.Split(m.fakeAddress(a).String(), ".")
		out := make([]string, n)
		for i := range out {
			out[i] = put[n-1-i]
		}
		return strings.Join(out, ".")
	})
}

// colons finds what is written in hexadecimal with a sign between: MAC and IPv6 addresses, WWNs, fingerprints.
func (m *masker) colons() {
	t := m.text
	for i := 0; i < len(t); i++ {
		if !hexDigit(t[i]) && t[i] != ':' {
			continue
		}
		m.tick()
		s := span{i, i}
		sep := byte(0)
		n := 0
		for s.to < len(t) {
			c := t[s.to]
			if c == ':' || c == '-' && s.to+1 < len(t) && hexDigit(t[s.to+1]) && s.to > s.from {
				if sep != 0 && sep != c {
					break
				}
				sep = c
				n++
			} else if !hexDigit(c) {
				break
			}
			s.to++
		}
		i = s.to
		if n < 2 {
			continue
		}
		// What is glued to a word before or behind is a part of that.
		if b := m.before(s.from); alnum(b) {
			s.from += strings.IndexByte(m.at(s), sep) + 1
		}
		if a := m.after(s.to); alnum(a) {
			s.to = s.from + max(strings.LastIndexByte(m.at(s), sep), 0)
		}
		if s.to-s.from < 2 {
			continue
		}
		run := m.at(s)
		if sep == ':' {
			if m.after(s.to) == '.' && strings.Contains(run, "::") && s.to+1 < len(t) && digit(t[s.to+1]) {
				// ::ffff:10.0.0.1 is found by its second half.
				continue
			}
			if !strings.HasPrefix(run, "::") {
				trimmed := strings.TrimLeft(run, ":")
				s.from += len(run) - len(trimmed)
			}
			if run = m.at(s); !strings.HasSuffix(run, "::") {
				s.to -= len(run) - len(strings.TrimRight(run, ":"))
			}
			run = m.at(s)
		}
		groups := strings.Split(run, string(sep))
		of := func(n int) bool {
			for _, g := range groups {
				if len(g) != n {
					return false
				}
			}
			return true
		}
		plain := strings.Join(groups, "")
		switch {
		case len(groups) == 6 && of(2):
			m.digits(s, MAC, plain)
		case len(groups) == 7 && of(2) && groups[0] < "08":
			// The type of an identifier and the MAC address that it is.
			m.digits(span{s.from + 3, s.to}, MAC, plain[2:])
		case len(groups) == 3 && of(4) && (sep == '-' && strings.ContainsAny(plain, "abcdefABCDEF") && count(plain) > 0 || m.saysNumber(s.from, macWords)):
			// As switches of some makers write it. With colons it is the number of a PCI card as well.
			m.digits(s, MAC, plain)
		case len(groups) == 6 && sep == ':' && !strings.Contains(run, "::") && len(run) < 17 && len(run) > 6 && short(groups):
			// BSD and SNMP tools leave out the zeros.
			full := ""
			for _, g := range groups {
				full += strings.Repeat("0", 2-len(g)) + g
			}
			if n, ok := m.number(strings.ToLower(full), MAC); ok {
				m.claim(s, MAC, strings.ToLower(full), func() string { return joined(n.put(), ":") })
			}
		case len(groups) == 8 && of(2):
			m.digits(s, ID, plain)
		case len(groups) == 4 && of(4) && sep == ':':
			m.digits(s, ID, plain)
		case len(groups) == 20 && of(2) && strings.EqualFold(plain[8:12], "fe80"):
			// The address of an InfiniBand port ends in its GUID.
			m.digits(span{s.to - 23, s.to}, ID, plain[24:])
		case len(groups) > 8 && of(2):
			m.digits(s, ID, plain)
		case sep == ':':
			a, err := netip.ParseAddr(run)
			if err != nil {
				continue
			}
			b := a.As16()
			if len(groups) == 8 && !strings.Contains(run, "::") || b[0]&0xe0 == 0x20 || b[0]&0xfe == 0xfc || b[0] == 0xfe || b[0] == 0xff || b[0] == 0 && b[1] == 0x64 || strings.HasPrefix(run, "::") && len(plain) > 4 {
				m.ip(s, a)
			}
		}
	}
	for i := 0; i+14 <= len(t); i++ {
		if c := t[i]; !hexDigit(c) || !hexDigit(t[i+1]) || alnum(m.before(i)) {
			continue
		}
		// Six bytes with a space or a stroke between, and no seventh before or behind; or three pairs of them with points.
		s := span{i, i + 17}
		if sep := t[i+2]; sep == '_' && s.to <= len(t) {
			ok := m.before(i) != '_' && !alnum(m.after(s.to)) && m.after(s.to) != '_'
			for j := 0; ok && j < 17; j++ {
				ok = (j%3 == 2) == (t[i+j] == '_') && (j%3 == 2 || hexDigit(t[i+j]))
			}
			if ok {
				m.digits(s, MAC, strings.ReplaceAll(m.lower[s.from:s.to], "_", ""))
			}
			continue
		}
		if t[i+2] == ' ' && s.to <= len(t) {
			ok := !alnum(m.after(s.to)) && !(i > 2 && t[i-1] == ' ' && hexDigit(t[i-2]) && hexDigit(t[i-3]) && (i == 3 || !alnum(t[i-4]))) &&
				!(s.to+3 <= len(t) && t[s.to] == ' ' && hexDigit(t[s.to+1]) && hexDigit(t[s.to+2]) && !alnum(m.after(s.to+3)))
			for j := 0; ok && j < 17; j++ {
				ok = (j%3 == 2) == (t[i+j] == ' ') && (j%3 == 2 || hexDigit(t[i+j]))
			}
			if run := strings.ReplaceAll(m.lower[s.from:min(s.to, len(t))], " ", ""); ok && strings.ContainsAny(run, "abcdef") {
				m.digits(s, MAC, run)
			}
			continue
		}
		if s.to = i + 14; t[i+4] == '.' && t[i+9] == '.' && m.before(i) != '.' && !alnum(m.after(s.to)) && m.after(s.to) != '.' {
			if run := strings.ReplaceAll(m.lower[s.from:s.to], ".", ""); len(run) == 12 && strings.Trim(run, "0123456789abcdef") == "" {
				m.digits(s, MAC, run)
			}
		}
	}
}

func short(groups []string) bool {
	for _, g := range groups {
		if g == "" || len(g) > 2 {
			return false
		}
	}
	return true
}

// tokens finds the numbers that stand in one word.
func (m *masker) tokens() {
	t := m.text
	for i := 0; i < len(t); i++ {
		if !alnum(t[i]) {
			continue
		}
		m.tick()
		s := span{i, i}
		for s.to < len(t) && alnum(t[s.to]) {
			s.to++
		}
		i = s.to
		if s.to-s.from == 6 && s.to+7 <= len(t) && t[s.to] == '-' && !alnum(m.after(s.to+7)) && m.after(s.to+7) != '-' && m.before(s.from) != '-' {
			// A MAC address in two halves.
			run := m.lower[s.from:s.to] + m.lower[s.to+1:s.to+7]
			if strings.Trim(run, "0123456789abcdef") == "" && count(run) > 0 && count(run) < 12 {
				m.digits(span{s.from, s.to + 7}, MAC, run)
				i = s.to + 7
				continue
			}
		}
		if s.from > 0 && t[s.from-1] == '\\' && s.to-s.from > 8 && strings.IndexByte("nrtbf", t[s.from]) >= 0 {
			// The letter of an escape in front of the word.
			s.from++
		}
		long := s.to - s.from
		if long < 8 {
			continue
		}
		run := m.lower[s.from:s.to]
		marked := strings.HasPrefix(run, "0x")
		if marked {
			s.from, run, long = s.from+2, run[2:], long-2
		}
		if long == 15 && (strings.HasPrefix(run, "enx") || strings.HasPrefix(run, "wlx") || strings.HasPrefix(run, "wwx")) {
			s.from, run, long = s.from+3, run[3:], 12
		}
		letters, digits := false, false
		all := true
		for j := 0; j < len(run); j++ {
			switch c := run[j]; {
			case digit(c):
				digits = true
			case hexDigit(c):
				letters = true
			default:
				all = false
			}
		}
		if !all {
			continue
		}
		if long == 8 && m.uuidAt(s.from) {
			whole := span{s.from, s.from + 36}
			m.digits(whole, ID, strings.ReplaceAll(m.at(whole), "-", ""))
			i = whole.to
			continue
		}
		if m.saysMaker(s.from) {
			continue
		}
		both := letters && digits
		switch {
		case long == 12 && (both || m.saysNumber(s.from, macWords)):
			m.digits(s, MAC, run)
		case long == 16 && marked && !strings.HasPrefix(run, "0000") && !strings.HasPrefix(run, "ffff"):
			m.digits(s, ID, run)
		case long == 16 && !both && m.saysNumber(s.from, wideWords):
			m.digits(s, ID, run)
		case long == 16 && both && !marked, long == 16 && run[0] == '5' && !both && (m.before(s.from) == '.' || m.before(s.from) == '-'):
			m.digits(s, ID, run)
		case long == 32 && both, long >= 20 && both:
			m.digits(s, ID, run)
		}
	}
}

// What is said in front of a MAC address and of a number of 16 digits. All of their digits can be decimal ones, and
// then nothing else tells them from a count.
var (
	macWords  = strings.Fields("mac macaddr macaddress address hwaddr hwaddress ether lladdr bssid")
	wideWords = strings.Fields("wwn wwpn wwnn wwid guid eui sasaddress")
)

// saysNumber is whether what stands before a place ends in one of these words.
func (m *masker) saysNumber(at int, words []string) bool {
	line := strings.TrimRight(m.lower[max(0, at-24):at], " \t\":=.")
	for _, w := range words {
		if strings.HasSuffix(line, w) {
			return true
		}
	}
	return false
}

// uuidAt is whether 8-4-4-4-12 digits begin at a place.
func (m *masker) uuidAt(at int) bool {
	if at+36 > len(m.text) || alnum(m.after(at+36)) {
		return false
	}
	for i := 0; i < 36; i++ {
		c := m.text[at+i]
		if dash := i == 8 || i == 13 || i == 18 || i == 23; dash != (c == '-') || !dash && !hexDigit(c) {
			return false
		}
	}
	return true
}

var (
	armour = regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]+)-----((?:[^-]|-{1,4}[^-])*)(?:-----END [A-Z0-9 ]+-----)?`)
	// The kinds of SSH keys, and the key itself, which always begins with the length of the kind's name.
	sshKey = regexp.MustCompile(`^(AAAA[BCEI][0-9A-Za-z+/]{20,}={0,2})`)
	sums   = regexp.MustCompile(`^(?:(?:SHA|sha)\d+[:-]([A-Za-z0-9+/]{27,}={0,2})|MD5:((?:[0-9A-Fa-f]{2}:){15}[0-9A-Fa-f]{2}))`)
	// What services give out as a key, which says by its first letters whose it is, and the hash of a password.
	tokenLike   = regexp.MustCompile(`^(eyJ[A-Za-z0-9_-]{8,}(?:\.[A-Za-z0-9_-]*){1,2}|(?:AKIA|ASIA)[A-Z0-9]{16}\b|\$[0-9a-z]+\$[^\s:"'\\,]+|[A-Za-z_.0-9-]+[-_.][A-Za-z0-9_-]{12,}|AIza[A-Za-z0-9_-]{20,})`)
	tokenBegins = strings.Fields("eyJ AKIA ASIA AIza ghp_ gho_ ghu_ ghs_ ghr_ github_pat_ glpat- glrt- gldt- glcbt- glptt- xoxa- xoxb- xoxp- xoxr- xoxs- sk- sk_live_ sk_test_ hf_ nvapi- dcs_ dckr_pat_ npm_ pypi- ya29. hvs. $1$ $2a$ $2b$ $2y$ $5$ $6$ $7$ $8$ $9$ $14$ $y$ $gy$ $apr1$ $argon2i$ $argon2id$")
)

// blocks finds keys and certificates.
func (m *masker) blocks() {
	if strings.Contains(m.text, "-----BEGIN ") {
		for _, at := range armour.FindAllStringSubmatchIndex(m.text, -1) {
			s := span{at[4], at[5]}
			body := m.at(s)
			line := "\n"
			if strings.Contains(body, `\n`) && !strings.Contains(body, "\n") {
				// In a string of JSON.
				line = `\n`
			}
			was, kind := m.at(s), m.text[at[2]:at[3]]
			m.claim(s, Secret, body, func() string {
				if kind == "CERTIFICATE" {
					// The days of it are read again.
					if put := m.standIn(was, line); put != "" {
						return put
					}
				}
				return line + hidden + line
			})
		}
	}
	m.tails()
	m.every("AAAA", sshKey)
	for _, w := range []string{"SHA1:", "SHA256:", "SHA384:", "SHA512:", "sha1-", "sha256-", "sha384-", "sha512-", "MD5:"} {
		m.every(w, sums)
	}
	for _, w := range tokenBegins {
		m.every(w, tokenLike)
	}
}

// tails finds keys whose first line is cut off: what stands before the last one, as long as it is lines of base64.
func (m *masker) tails() {
	for at := 0; ; {
		i := strings.Index(m.text[at:], "-----END ")
		if i < 0 {
			return
		}
		from := at + i
		for from > at {
			head := strings.TrimRight(m.text[at:from], "\r\n")
			line := head[strings.LastIndexByte(head, '\n')+1:]
			// All of its lines are fours of letters, but one that is cut.
			if line == "" || len(line)%4 != 0 && len(line) < 16 || strings.Trim(line, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=") != "" {
				break
			}
			from = at + len(head) - len(line)
		}
		s := span{from, at + i}
		for s.to > s.from && (m.text[s.to-1] == '\n' || m.text[s.to-1] == '\r') {
			s.to--
		}
		m.claim(s, Secret, m.at(s), func() string { return hidden })
		at += i + len("-----END ")
	}
}

// hidden is what comes in the place of a secret, as the readers of dcimsum write it already.
const hidden = "[hidden]"

// every hides what a pattern finds where one of these texts stands at the beginning of a word.
func (m *masker) every(begins string, re *regexp.Regexp) {
	// none is up to where a long word was read in vain: what begins in it is not read as far again.
	none := 0
	for i := 0; ; i++ {
		m.tick()
		next := strings.Index(m.text[i:], begins)
		if next < 0 {
			return
		}
		i += next
		if alnum(m.before(i)) {
			continue
		}
		far := 8192
		if i < none {
			far = 256
		}
		at := re.FindStringSubmatchIndex(m.text[i:min(i+far, len(m.text))])
		if at == nil && i >= none {
			none = i + far
		}
		for g := 2; g < len(at); g += 2 {
			if at[g] >= 0 {
				s := span{i + at[g], i + at[g+1]}
				m.claim(s, Secret, m.at(s), func() string { return hidden })
				i = max(i, s.to-1)
			}
		}
	}
}

var (
	phone = regexp.MustCompile(`^(?:\+\d{1,3}[ .-]?\(?\d{1,4}\)?(?:[ .-]\d{2,4}){1,3}|0\d{1,2}[ -]\d{3,4}-\d{4}\b|01[016789][ .-]?\d{3,4}[ .-]?\d{4}\b|0\d{1,2}\) ?\d{3,4}-\d{4}\b|\(0\d{1,2}\) ?\d{3,4}-\d{4})`)
)

// unitNames are what systemd's units end in: what stands before the @ of getty@tty1.service is no person.
var unitNames = []string{".service", ".socket", ".timer", ".slice", ".mount", ".scope", ".path", ".target", ".device", ".swap"}

// mails finds the addresses of people, and who is signed in where.
func (m *masker) mails() {
	for i := 0; i < len(m.text); i++ {
		next := strings.IndexByte(m.text[i:], '@')
		if next < 0 {
			break
		}
		i += next
		m.tick()
		s := span{i, i + 1}
		for s.from > 0 && (alnum(m.text[s.from-1]) || strings.IndexByte("._%+=~-", m.text[s.from-1]) >= 0) {
			s.from--
		}
		for s.to < len(m.text) && (alnum(m.text[s.to]) || strings.IndexByte("._-", m.text[s.to]) >= 0) {
			s.to++
		}
		for !alnum(m.text[s.to-1]) && s.to > i+1 {
			s.to--
		}
		if s.from == i || s.to == i+1 {
			continue
		}
		if s.from > 0 && m.text[s.from-1] == '\\' {
			s.from++
		}
		who, where := span{s.from, i}, span{i + 1, s.to}
		// deploy=ops@acme.example, and --user=ops@host.
		if eq := strings.LastIndexByte(m.at(who), '='); eq >= 0 {
			who.from += eq + 1
		}
		host := m.lower[where.from:where.to]
		unit := false
		for _, u := range unitNames {
			unit = unit || strings.HasSuffix(host, u)
		}
		switch {
		case ownPart(m.at(who)), strings.HasPrefix(host, "odata."), strings.HasPrefix(host, "redfish."), strings.HasPrefix(host, "message."):
			// eth0@if13 is one end of a pair of interfaces, and Members@odata.count what Redfish says of a value.
			continue
		case unit && who.to > who.from:
			// The part behind the @ is what somebody called it.
			dot := strings.LastIndexByte(host, '.')
			m.strict(span{where.from, where.from + dot}, "name")
			continue
		case who.to <= who.from, host == "openssh.com", host == "libssh.org", strings.HasPrefix(host, "sha256"), strings.HasPrefix(host, "pts"), strings.HasPrefix(host, "tty"), strings.HasPrefix(host, "notty"):
			if strings.HasPrefix(host, "pts") || strings.HasPrefix(host, "tty") || strings.HasPrefix(host, "notty") {
				m.person(who)
			}
			continue
		}
		if strings.Contains(host, ".") && topLevel(host) {
			m.domain(host)
			m.learn(m.at(who), Name, "user")
			m.claim(span{who.from, where.to}, Contact, strings.ToLower(m.text[who.from:where.to]), func() string {
				return strings.Replace(m.fakes.name("mail", m.text[who.from:where.to]), "mail-", "person", 1) + "@example.net"
			})
			continue
		}
		m.person(who)
		m.host(where)
	}
	for i := 0; i+8 < len(m.text); i++ {
		c := m.text[i]
		if c != '+' && c != '0' && c != '(' || c != '0' && !digit(m.text[i+1]) {
			continue
		}
		at := phone.FindStringIndex(m.text[i:min(i+40, len(m.text))])
		if at == nil {
			continue
		}
		s := span{i, i + at[1]}
		if b := m.before(s.from); alnum(b) || b == '-' || b == '.' || b == '+' || alnum(m.after(s.to)) || m.after(s.to) == '-' || count(m.at(s)) < 8 {
			continue
		}
		was := m.at(s)
		m.claim(s, Contact, was, func() string {
			return strings.Map(func(r rune) rune {
				if r >= '1' && r <= '9' {
					return '0'
				}
				return r
			}, was)
		})
	}
}

func count(s string) (digits int) {
	for i := 0; i < len(s); i++ {
		if digit(s[i]) {
			digits++
		}
	}
	return digits
}

func letterless(s string) bool { return !strings.ContainsFunc(s, unicode.IsLetter) }

// person claims the name of a user where the text says that it is one.
func (m *masker) person(s span) {
	low := m.lower[s.from:s.to]
	if low == "" || everywhere[low] || nothing(low) || letterless(m.at(s)) || m.keep[low] {
		return
	}
	was := m.at(s)
	m.learn(was, Name, "user")
	m.claim(s, Name, low, func() string { return m.fakes.name("user", was) })
}

// host claims the name of a machine where the text says that it is one, or its address.
func (m *masker) host(s span) {
	was := m.at(s)
	for len(was) > 0 && strings.IndexByte(".,;:", was[len(was)-1]) >= 0 {
		was, s.to = was[:len(was)-1], s.to-1
	}
	low := strings.ToLower(was)
	if everywhere[low] || nothing(low) || m.keep[low] {
		return
	}
	if a, err := netip.ParseAddr(strings.Trim(was, "[]")); err == nil {
		if was[0] == '[' {
			s.from, s.to = s.from+1, s.to-1
		}
		m.ip(s, a)
		return
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(low, "0x")); err == nil && len(low) >= 16 {
		// What has no name is called by its number.
		m.identifier(s)
		return
	}
	if !hostName(was) || publicDomain(low) {
		return
	}
	m.learn(was, Name, "host")
	name, domain, ok := strings.Cut(low, ".")
	if !ok {
		m.claim(s, Name, low, func() string { return m.fakes.name("host", low) })
		return
	}
	m.claim(s, Name, low, func() string { return m.fakes.name("host", name) + "." + m.fakeDomain(domain) })
}

// localDomains are what networks at home and inside of clusters end in, everywhere.
var localDomains = func() map[string]bool {
	all := map[string]bool{}
	for _, d := range strings.Fields("local localdomain lan internal home intranet arpa in-addr.arpa ip6.arpa home.arpa cluster.local svc.cluster.local default.svc.cluster.local kube-system.svc.cluster.local svc localhost corp private example test invalid example.net example.org example.com") {
		all[d] = true
	}
	return all
}()

func (m *masker) fakeDomain(d string) string {
	if localDomains[d] || publicDomain(d) {
		return d
	}
	return m.fakes.domain(d)
}

// publicDomains are those of the makers and of the projects whose software machines run. They tell what a machine
// is, and are everywhere.
var publicDomains = strings.Fields(`kernel.org docker.io docker.com k8s.io kubernetes.io quay.io ghcr.io gcr.io nvcr.io nvidia.com redhat.com ubuntu.com canonical.com debian.org rockylinux.org almalinux.org
	centos.org fedoraproject.org opensuse.org suse.com alpinelinux.org archlinux.org freedesktop.org dmtf.org snia.org openssl.org openssh.com libssh.org gnu.org intel.com amd.com dell.com hpe.com hp.com lenovo.com
	supermicro.com mellanox.com broadcom.com cisco.com arista.com juniper.net apache.org python.org nginx.org nginx.com postgresql.org mysql.com mariadb.org redis.io grafana.com prometheus.io elastic.co hashicorp.com
	opencontainers.org containerd.io cncf.io projectcalico.org cilium.io rancher.io rancher.com microsoft.com windows.com google.com googleapis.com w3.org ietf.org iana.org ieee.org xmlsoap.org oasis-open.org
	apc.com schneider-electric.com vertiv.com raritan.com eaton.com cyberpower.com rittal.com stulz.com github.com gitlab.com bitbucket.org launchpad.net systemd.io vmware.com netapp.com purestorage.com synology.com qnap.com nvmexpress.org openssh.org isc.org ntp.org lldpd.github.io resf.org`)

// publicDomain is whether a name is one of those, with nothing in front that somebody chose.
func publicDomain(d string) bool {
	for _, p := range publicDomains {
		if d == p {
			return p != "ntp.org"
		}
		if front, ok := strings.CutSuffix(d, "."+p); ok {
			for _, l := range strings.FieldsFunc(front, func(r rune) bool { return r == '.' || r == '-' }) {
				if !common(l) {
					return false
				}
			}
			// A time server says in which country it is asked for.
			return p != "ntp.org"
		}
	}
	return false
}

// links finds whom an address on the web is of: the name and the password in front, the host, and what is asked of it.
func (m *masker) links() {
	// to is where the last link ends, and asked how far what was asked of a host was looked through: one link can stand
	// in another, and ends where that does.
	to, asked := 0, 0
	for i := 0; ; {
		m.tick()
		next := strings.Index(m.text[i:], "://")
		if next < 0 {
			break
		}
		i += next + 3
		s := span{i, max(i, to)}
		if i >= to {
			for s.to < len(m.text) && strings.IndexByte(" \t\r\n\"'<>\\,;)]", m.text[s.to]) < 0 {
				s.to++
			}
			to = s.to
		}
		if s.to == s.from {
			continue
		}
		// Of [::1] the bracket is a part.
		if m.text[s.from] == '[' && m.after(s.to) == ']' {
			for s.to < len(m.text) && strings.IndexByte(" \t\r\n\"'<>\\,;)", m.text[s.to]) < 0 {
				s.to++
			}
		}
		end := s.to
		if i := strings.IndexAny(m.at(s), "/?#"); i >= 0 {
			end = s.from + i
		}
		who, where := span{s.from, s.from}, span{s.from, end}
		if i := strings.LastIndexByte(m.at(where), '@'); i >= 0 {
			who.to, where.from = s.from+i, s.from+i+1
			if j := strings.IndexByte(m.at(who), ':'); j >= 0 {
				word := span{who.from + j + 1, who.to}
				if m.at(word) != hidden {
					m.claim(word, Secret, m.at(word), func() string { return hidden })
				}
				who.to = who.from + j
			}
			m.person(who)
		}
		if t := m.at(where); strings.HasPrefix(t, "[") {
			if i := strings.IndexByte(t, ']'); i > 0 {
				where = span{where.from + 1, where.from + i}
			}
		} else if i := strings.IndexByte(t, ':'); i >= 0 {
			where.to = where.from + i
		}
		host := m.lower[where.from:where.to]
		m.host(where)
		// On a site where everybody has a page the page is whose it is.
		shared := host == "github.com" || host == "gitlab.com" || host == "bitbucket.org" || host == "launchpad.net"
		if end < s.to && asked < s.to && (shared || !publicDomain(host)) && !strings.HasPrefix(m.text[end:s.to], "/redfish/") {
			asked = s.to
			m.strict(span{end, s.to}, "name")
		}
	}
}

// Endings of the names of hosts. Those that are endings of files, of units and of dcimsum's own keys as well count
// only in names of three parts and more.
var endings, fileEndings = set("com net org edu gov mil int kr jp cn de uk fr us eu ca au nl se ch be dk fi cz hu gr ie nz sg hk tw th vn ph br mx ar cl za tr il ae ru es pt ro ua lu si sk bg hr lt lv ee kz qa eg ng ke ir pk bd lk ma tn info biz corp local lan internal intranet home private localdomain arpa cloud tech online site xyz systems asia company science university academy institute hospital bank energy digital network group ac"),
	set("io co me ai dev app in it is id my no pl py sh so rs md cc tv name pro test example link store center zone host space services media world social today run team tools software video email chat page host")

func set(words string) map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields(words) {
		all[w] = true
	}
	return all
}

func topLevel(name string) bool {
	last := name[strings.LastIndexByte(name, '.')+1:]
	return endings[last] || fileEndings[last]
}

// isHost is whether a name with dots in it is that of a machine, and not of a file or of a setting.
func (m *masker) isHost(name string) bool {
	if len(name) > mostName {
		return false
	}
	for d := name; ; {
		if m.domains[d] {
			return true
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
	}
	parts := strings.Split(name, ".")
	last := parts[len(parts)-1]
	// io.kubernetes.pod.name is written the other way round.
	if len(parts) < 2 || last == "arpa" || strings.Contains(name, "..") || len(parts) > 2 && (endings[parts[0]] || parts[0] == "io" || parts[0] == "dev") && !endings[last] {
		return false
	}
	if !endings[last] && !(fileEndings[last] && len(parts) > 2) || letterless(parts[len(parts)-2]) && len(parts) == 2 {
		return false
	}
	// net.core.somaxconn and java.net are no hosts, nor is kernel.sched.group.
	known := count(name) == 0
	for _, p := range parts {
		known = known && common(p)
	}
	return !known || !(len(parts) == 2 && !surelyEndings[last] || doubtful[last])
}

var surelyEndings, doubtful = set("com kr org jp cn de local lan corp internal"), set("group network name host store test")

// hosts finds the names of machines that end in a domain.
func (m *masker) hosts() {
	t := m.text
	in := func(c byte) bool { return alnum(c) || c == '-' || c == '.' || c == '_' }
	for i := 0; i < len(t); i++ {
		if !alnum(t[i]) {
			continue
		}
		m.tick()
		s := span{i, i}
		dots := 0
		for s.to < len(t) && in(t[s.to]) {
			if t[s.to] == '.' {
				dots++
			}
			s.to++
		}
		i = s.to
		if dots == 0 {
			continue
		}
		if s.from > 0 && t[s.from-1] == '\\' && strings.IndexByte("nrtbf", t[s.from]) >= 0 {
			s.from++
		}
		for s.to > s.from && !alnum(t[s.to-1]) {
			s.to--
		}
		name := m.lower[s.from:s.to]
		if !strings.Contains(name, ".") || publicDomain(name) || m.inFixed(s) {
			continue
		}
		if fileEndings[name[strings.LastIndexByte(name, '.')+1:]] && m.before(s.from) == '/' {
			// A file in a folder.
			continue
		}
		if !m.isHost(name) {
			continue
		}
		if m.domains[name] {
			m.claim(s, Name, name, func() string { return m.fakeDomain(name) })
			continue
		}
		m.host(s)
	}
	// The word that the domain is made of is the name of the company, and stands in much else.
	for d := range m.domains {
		for _, l := range strings.Split(d, ".") {
			if len(l) > 3 && !endings[l] && !fileEndings[l] && !common(l) && !everywhere[l] {
				m.learn(l, Name, "name")
			}
		}
	}
}

// homes finds the names of people in the folders that are theirs.
func (m *masker) homes() {
	for _, folder := range []string{"/home/", "/users/", `\users\`} {
		for at := 0; ; {
			i := strings.Index(m.lower[at:], folder)
			if i < 0 {
				break
			}
			m.tick()
			at += i + len(folder)
			s := span{at, at}
			for s.to < len(m.text) && s.to-at < 64 && (alnum(m.text[s.to]) || strings.IndexByte("._-", m.text[s.to]) >= 0) {
				s.to++
			}
			for s.to > at && !alnum(m.text[s.to-1]) {
				s.to--
			}
			if m.ownWords(m.at(s)) {
				m.person(s)
			}
		}
	}
}

// shares finds the servers of shared folders: //nas/iso, as a BMC names the image that it mounts.
func (m *masker) shares() {
	for at := 0; ; {
		i := strings.Index(m.text[at:], "//")
		if i < 0 {
			return
		}
		m.tick()
		s := span{at + i + 2, at + i + 2}
		for s.to < len(m.text) && s.to-s.from < mostName && (alnum(m.text[s.to]) || strings.IndexByte("._-", m.text[s.to]) >= 0) {
			s.to++
		}
		at = max(s.to, s.from)
		// Behind a colon it is a link, and a path can have two strokes in it.
		if s.to > s.from && m.after(s.to) == '/' && strings.IndexByte(" \t\n\"'(=", m.before(s.from-2)) >= 0 && hostName(m.at(s)) && !common(m.at(s)) {
			m.host(s)
		}
	}
}

// targets finds whose a disk over the network is: iqn.2004-10.example.acme:web1, with the domain the wrong way round.
func (m *masker) targets() {
	for _, begins := range []string{"iqn.", "nqn."} {
		for at := 0; ; {
			i := strings.Index(m.lower[at:], begins)
			if i < 0 {
				break
			}
			m.tick()
			at += i + len(begins)
			if alnum(m.before(at - len(begins))) {
				continue
			}
			// The month in which the domain was theirs.
			s := span{at, at}
			for s.to < len(m.text) && s.to-at < 8 && (digit(m.text[s.to]) || m.text[s.to] == '-') {
				s.to++
			}
			if s.to-at != 7 || m.after(s.to) != '.' {
				continue
			}
			s.from, s.to = s.to+1, s.to+1
			for s.to < len(m.text) && s.to-at < mostName && (alnum(m.text[s.to]) || m.text[s.to] == '.' || m.text[s.to] == '-') {
				s.to++
			}
			parts := strings.Split(m.lower[s.from:s.to], ".")
			slices.Reverse(parts)
			if d := strings.Join(parts, "."); !publicDomain(d) {
				m.strict(s, "name")
			}
			s.from = s.to
			for s.to < len(m.text) && s.to-at < mostName && (alnum(m.text[s.to]) || strings.IndexByte(":._-", m.text[s.to]) >= 0) {
				s.to++
			}
			m.strict(s, "name")
			at = s.to
		}
	}
}

// foreign finds words with letters that are not English ones: no program prints them, somebody wrote them.
func (m *masker) foreign() {
	t := m.text
	in := func(r rune) bool {
		return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '-' || r == '_')
	}
	for i := 0; i < len(t); i++ {
		if t[i] < utf8.RuneSelf {
			continue
		}
		r, size := utf8.DecodeRuneInString(t[i:])
		if r == utf8.RuneError || !unicode.IsLetter(r) || strings.ContainsRune("µμΩΩªº°ⁿ", r) {
			i += size - 1
			continue
		}
		s := span{i, i + size}
		for s.from > 0 {
			r, n := utf8.DecodeLastRuneInString(t[:s.from])
			if !in(r) || n == 1 && m.before(s.from) == 0 {
				break
			}
			s.from -= n
		}
		for s.to < len(t) {
			r, n := utf8.DecodeRuneInString(t[s.to:])
			if !in(r) {
				break
			}
			s.to += n
		}
		was := m.at(s)
		m.claim(s, Name, strings.ToLower(was), func() string { return m.fakes.name("name", was) })
		i = s.to - 1
	}
}
