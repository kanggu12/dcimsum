package masking

import (
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Words: which of them say whose a machine is, and how one is found in all of its spellings.

// The words that the output of any machine is made of: English ones, and the names of programs, protocols and
// makers. A name of the installation that is one of them is replaced only where the text says that it is a name, and
// in what people write themselves (cron tables, settings, command lines) every word that is not here is taken for a
// name.
//
//go:embed words.txt
var wordList string

var plainWords = func() map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields(wordList) {
		all[w] = true
	}
	return all
}()

// accounts and hosts that are everywhere, and say nothing of a place.
var everywhere = map[string]bool{
	"root": true, "admin": true, "administrator": true, "operator": true, "nobody": true, "guest": true, "user": true, "test": true, "daemon": true, "bin": true,
	"ubuntu": true, "centos": true, "rocky": true, "debian": true, "ec2-user": true, "cloud-user": true, "pi": true, "dcimsum": true, "public": true, "private": true,
	"_lldpd": true, "_chrony": true, "systemd-network": true, "systemd-resolve": true, "systemd-timesync": true, "messagebus": true, "www-data": true, "postgres": true,
	"mysql": true, "redis": true, "sshd": true, "gdm": true, "sddm": true, "lightdm": true, "nginx": true, "apache": true, "syslog": true, "chrony": true, "ntp": true,
	"localhost": true, "localhost.localdomain": true, "localhost6": true, "localhost4": true, "ip6-localhost": true, "ip6-loopback": true, "(none)": true,
	"bridge": true, "host": true, "none": true, "default": true, "_gateway": true, "gateway": true, "broadcasthost": true, "cpe": true,
	"ip6-localnet": true, "ip6-mcastprefix": true, "ip6-allnodes": true, "ip6-allrouters": true, "ip6-allhosts": true, "localhost4.localdomain4": true, "localhost6.localdomain6": true,
}

// numberedParts are what a machine numbers its own parts with. eth0 is never a name of a place, whoever has a
// machine called that.
var numberedParts = func() map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields("eth ens eno enp enx em wlan wlp wwan ib ibp ibs bond team br virbr docker veth vnet tap tun lo dummy vlan vxlan cali flannel cni geneve gre sit " +
		"sd hd vd xvd sr nvme mmcblk md loop dm zram pmem fd zd tty pts ttys ttyama ttyusb hvc cpu core socket thread irq pci pcie usb port ports slot bay bank dimm fan psu ps temp phase " +
		"outlet circuit branch lane mc csrow channel rank mlx hfi hns cxgb irdma rdmap bnxt i igb ixgbe ge xe et gi te hu fo twe fa po swp mgmt vl ae irb nic gpu x86 ipv ip tcp udp raid level " +
		"vg lv swap p l b a c d e f u v x y z h k m n o q r s t w g j") {
		all[w] = true
	}
	return all
}()

// nothings are what stands where there is no value.
var nothings = map[string]bool{
	"n/a": true, "na": true, "[n/a]": true, "[not supported]": true, "none": true, "null": true, "nil": true, "unknown": true, "not specified": true, "not available": true, "not present": true, "not settable": true,
	"not provided": true, "not set": true, "not configured": true, "unspecified": true, "undefined": true, "default": true, "default string": true, "to be filled by o.e.m.": true, "to be filled by o.e.m": true, "o.e.m.": true, "oem": true,
	"empty": true, "no asset tag": true, "no asset information": true, "asset tag": true, "system serial number": true, "base board serial number": true, "chassis serial number": true, "serial number": true, "system asset tag": true,
	"chassis asset tag": true, "invalid": true, "present": true, "absent": true, "internal": true, "external": true, "yes": true, "no": true, "true": true, "false": true, "enabled": true, "disabled": true, "on": true, "off": true, "ok": true,
	"[hidden]": true, "0123456789": true, "123456789": true, "1234567890": true, "12345678": true, "0123456789abcdef": true, "03000200-0400-0500-0006-000700080009": true,
}

// nothing is whether a value says nothing: a placeholder, or one letter all through, as in 00000000.
func nothing(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" || nothings[v] {
		return true
	}
	first := byte(0)
	for i := 0; i < len(v); i++ {
		if c := v[i]; alnum(c) || c >= utf8.RuneSelf {
			if first != 0 && c != first {
				return false
			}
			first = c
		}
	}
	return true
}

// word is a name or a serial number that is looked for in all of the text.
type word struct {
	text string
	kind Kind
	as   string
}

// know takes a word that the installation has.
func (m *masker) know(k Known) {
	t := strings.TrimSpace(k.Text)
	if k.Kind == Address {
		if a, err := netip.ParseAddr(cutPrefix(t)); err == nil {
			m.addresses[a.String()] = address{Addr: a, known: true}
			return
		}
		// An address on record may be a name.
		k.Kind, k.As = Name, "host"
	}
	if k.Kind == Name && k.As == "rack" && shortCode.MatchString(t) {
		return
	}
	m.learn(t, k.Kind, k.As)
}

// shortCode is a rack called A01. It says nothing of whose it is, and a BIOS has that revision and a memory module
// that slot. A user or a customer with as short a name is somebody's, and is not left in.
var shortCode = regexp.MustCompile(`^[A-Za-z]{1,2}[-_ ]?\d{1,3}$`)

func cutPrefix(a string) string { a, _, _ = strings.Cut(a, "/"); return a }

// learn takes a word to look for in all of the text, unless it is one that any text has. A name with a domain is
// taken apart: the machine is called by the first part alone as well.
func (m *masker) learn(t string, kind Kind, as string) {
	t = strings.TrimSpace(t)
	low := strings.ToLower(t)
	if nothing(t) || everywhere[low] || m.keep[low] || len(t) > 400 {
		return
	}
	if _, err := netip.ParseAddr(cutPrefix(t)); err == nil {
		return
	}
	if kind == Name && as == "host" {
		if host, domain, ok := strings.Cut(strings.Trim(low, "."), "."); ok && hostName(low) {
			m.domain(domain)
			t, low = t[:len(host)], host
		}
	}
	if m.words[low] == nil && lookFor(t, kind) != never {
		m.words[low] = &word{t, kind, as}
	}
}

// domain takes what the names of machines here end in.
func (m *masker) domain(d string) {
	d = strings.ToLower(strings.Trim(d, "."))
	if d != "" && !publicDomain(d) && !localDomains[d] && hostName(d) {
		m.domains[d] = true
	}
}

// hostName is whether a text can be the name of a host.
func hostName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	some := false
	for i := 0; i < len(s); i++ {
		if c := s[i]; letter(c) {
			some = true
		} else if !digit(c) && c != '-' && c != '.' && c != '_' {
			return false
		}
	}
	return some
}

// How a word is looked for.
type manner int

const (
	// never: only where the text says that it is a name.
	never manner = iota
	// exactly: as a word of its own, with the letters as they are. For node1, which NODE1 need not be.
	exactly
	// whole: as a word of its own.
	whole
	// anywhere: also inside of another word, as a serial number is in the name of a BMC.
	anywhere
)

func lookFor(t string, kind Kind) manner {
	letters, digits, other := 0, 0, false
	for _, r := range t {
		switch {
		case r < utf8.RuneSelf && letter(byte(r)):
			letters++
		case r < utf8.RuneSelf && digit(byte(r)):
			digits++
		case r >= utf8.RuneSelf && unicode.IsLetter(r):
			other = true
		}
	}
	if other {
		// Two letters of Hangul are a city.
		if utf8.RuneCountInString(t) < 2 {
			return never
		}
		return anywhere
	}
	if letters+digits < 3 {
		return never
	}
	if letters == 0 {
		// Only digits, which also count things.
		if kind == Serial && digits >= 6 {
			return whole
		}
		return never
	}
	parts := strings.FieldsFunc(t, func(r rune) bool { return r < utf8.RuneSelf && !alnum(byte(r)) })
	known := true
	for _, p := range parts {
		known = known && common(p)
	}
	if kind == Serial {
		if digits == 0 && known {
			return never
		}
		if letters+digits >= 6 {
			return anywhere
		}
		return whole
	}
	if len(parts) == 1 {
		stem := strings.TrimRight(strings.ToLower(t), "0123456789")
		switch {
		case numberedParts[stem] && stem != "gpu" && !strings.HasPrefix(t[len(stem):], "0"):
			return never
		case known && digits == 0:
			return never
		case known:
			return exactly
		case letters+digits >= 6 && digits > 0 || letters >= 8:
			return anywhere
		}
		return whole
	}
	if known && letters+digits < 6 {
		return exactly
	}
	return whole
}

// common is whether a word is one that any machine may print, with a number behind it or without.
func common(p string) bool {
	low := strings.ToLower(p)
	if len(low) == 1 || plainWords[low] {
		return true
	}
	stem := strings.Trim(low, "0123456789")
	return stem == "" || len(stem) == 1 || plainWords[stem] || numberedParts[stem] || strings.HasSuffix(stem, "d") && len(stem) > 3 && plainWords[stem[:len(stem)-1]]
}

// needle is one spelling of something to be replaced.
type needle struct {
	text string
	how  manner
	// in says what may not stand beside it.
	in    surrounding
	kind  Kind
	key   string
	put   func(was string) string
	stem  bool
	exact string
}

type surrounding int

const (
	inText surrounding = iota
	// inHex: beside digits of a hexadecimal number.
	inHex
	// inNumbers: beside decimal digits.
	inNumbers
	// inTail: at the end of the number of an SNMP object, whose table has the address in its index.
	inTail
)

// index finds needles: by the first three bytes how long those are that begin so, and by the text the needle.
type index struct {
	by    map[string][]needle
	long  map[[3]byte][]int
	first [1 << 16]bool
}

func (x *index) add(n needle) {
	n.exact, n.text = n.text, lowerASCII(n.text)
	if len(n.text) < 3 {
		return
	}
	k := [3]byte{n.text[0], n.text[1], n.text[2]}
	x.by[n.text] = append(x.by[n.text], n)
	// The longest first.
	if at, ok := slices.BinarySearchFunc(x.long[k], len(n.text), func(a, b int) int { return b - a }); !ok {
		x.long[k] = slices.Insert(x.long[k], at, len(n.text))
	}
	x.first[uint16(k[0])<<8|uint16(k[1])] = true
}

// search finds every spelling of what is known and of what was learned.
func (m *masker) search() {
	x := &index{by: map[string][]needle{}, long: map[[3]byte][]int{}}
	// In one order, so that two names that can be written alike are always taken for the same one of them.
	for _, k := range slices.Sorted(maps.Keys(m.words)) {
		m.spellings(x, m.words[k])
	}
	for _, k := range slices.Sorted(maps.Keys(m.addresses)) {
		m.addressSpellings(x, m.addresses[k])
	}
	for _, k := range slices.Sorted(maps.Keys(m.numbers)) {
		m.numberSpellings(x, k, m.numbers[k])
	}
	for _, w := range m.hide {
		put := func(string) string { return m.fakes.name("hidden", w) }
		m.spell(x, w, needle{how: anywhere, kind: Word, key: strings.ToLower(w), put: put})
		if len(w) < 3 {
			// Too short for the index, and asked for all the same.
			for at := 0; ; {
				i := strings.Index(m.lower[at:], lowerASCII(w))
				if i < 0 {
					break
				}
				at += i + len(w)
				m.claim(span{at - len(w), at}, Word, strings.ToLower(w), func() string { return m.fakes.name("hidden", w) })
			}
		}
	}
	m.find(x, m.text, m.lower, func(s span, n needle, key string) {
		was := m.at(s)
		m.claim(s, n.kind, key, func() string { return n.put(was) })
	})
	m.bytesOf(x)
}

// find gives every place in a text where a needle is.
func (m *masker) find(x *index, text, lower string, f func(s span, n needle, key string)) {
	for i := 0; i+3 <= len(lower); i++ {
		if i&0xffff == 0xffff {
			m.waited()
		}
		if !x.first[uint16(lower[i])<<8|uint16(lower[i+1])] {
			continue
		}
	lengths:
		for _, long := range x.long[[3]byte{lower[i], lower[i+1], lower[i+2]}] {
			if i+long > len(lower) {
				continue
			}
			for _, n := range x.by[lower[i:i+long]] {
				s, key := span{i, i + long}, n.key
				if n.stem {
					for s.to < len(text) && digit(text[s.to]) {
						s.to++
					}
					if s.to-i-long != len(n.key) {
						continue
					}
					key = lower[s.from:s.to]
				}
				if stands(text, lower, s, n) {
					f(s, n, key)
					break lengths
				}
			}
		}
	}
}

// bytesOf finds the words where a text stands as its bytes: in hexadecimal, in a row or apart, in decimal as in the
// number of an SNMP object, and in base64. What comes there is as long as what was.
func (m *masker) bytesOf(x *index) {
	look := func(b []byte, at []span, write func(c byte, was string) string) {
		text := string(b)
		m.find(x, text, lowerASCII(text), func(s span, n needle, key string) {
			if n.in != inText {
				return
			}
			to := span{at[s.from].from, at[s.to-1].to}
			m.claim(to, n.kind, key, func() string {
				put := fitted(n.put(text[s.from:s.to]), s.to-s.from)
				var out strings.Builder
				for i := s.from; i < s.to; i++ {
					if i > s.from {
						out.WriteString(m.text[at[i-1].to:at[i].from])
					}
					out.WriteString(write(put[i-s.from], m.at(at[i])))
				}
				return out.String()
			})
		})
	}
	inHexadecimal := func(c byte, was string) string { return pour(was, hex.EncodeToString([]byte{c})) }
	inDecimal := func(c byte, _ string) string { return strconv.Itoa(int(c)) }
	t := m.text
	// packed is where the last run of base64 ends, whose parts between two slashes are looked at as well.
	packed := 0
	for i := 0; i < len(t); i++ {
		if !alnum(t[i]) || i > 0 && alnum(t[i-1]) {
			continue
		}
		m.tick()
		s := span{i, i}
		hexed, decimal := true, true
		for s.to < len(t) && alnum(t[s.to]) {
			hexed = hexed && hexDigit(t[s.to])
			decimal = decimal && digit(t[s.to])
			s.to++
		}
		if strings.HasPrefix(m.lower[i:s.to], "0x") {
			s.from, hexed = s.from+2, strings.Trim(m.lower[i+2:s.to], "0123456789abcdef") == ""
		}
		long := s.to - s.from
		switch {
		case hexed && long >= 6 && long%2 == 0:
			var b []byte
			var at []span
			for j := s.from; j < s.to; j += 2 {
				v, _ := strconv.ParseUint(t[j:j+2], 16, 8)
				b, at = append(b, byte(v)), append(at, span{j, j + 2})
			}
			look(b, at, inHexadecimal)
			i = s.to
		case hexed && long == 2, decimal && long < 4:
			// Bytes apart, all with the same sign between.
			end := s.to
			if hexed && long == 2 {
				if b, at := m.apart(s, 16); len(b) >= 3 {
					look(b, at, inHexadecimal)
					end = at[len(at)-1].to
				}
			}
			if decimal {
				if b, at := m.apart(s, 10); len(b) >= 3 {
					look(b, at, inDecimal)
					end = max(end, at[len(at)-1].to)
				}
			}
			i = end - 1
		case long >= 6:
			within := s.from < packed
			if within {
				s.to = packed
			}
			for s.to < len(t) && (alnum(t[s.to]) || t[s.to] == '+' || t[s.to] == '/' || t[s.to] == '=') {
				s.to++
			}
			if packed = s.to; within && s.to-s.from > 2048 {
				i = max(i, s.from+long-1)
				continue
			}
			b, err := base64.StdEncoding.DecodeString(m.at(s))
			if err != nil {
				b, err = base64.RawStdEncoding.DecodeString(m.at(s))
			}
			if err != nil || len(b) < 3 {
				i = max(i, s.from+long-1)
				continue
			}
			text, hit := string(b), false
			put := []byte(text)
			key, kind := "", Name
			m.find(x, text, lowerASCII(text), func(at span, n needle, k string) {
				if n.in == inText {
					hit, key, kind = true, k, n.kind
				}
			})
			if hit {
				m.claim(s, kind, key, func() string {
					m.find(x, text, lowerASCII(text), func(at span, n needle, _ string) {
						if n.in == inText {
							copy(put[at.from:at.to], fitted(n.put(text[at.from:at.to]), at.to-at.from))
						}
					})
					return base64.StdEncoding.EncodeToString(put)[:s.to-s.from]
				})
			}
			i = max(i, s.from+long-1)
		}
	}
}

// apart reads the bytes that begin at a place and stand apart, to a base: 67:70:75, 0x67, 0x70, or 103.112.117.
func (m *masker) apart(first span, base int) (b []byte, at []span) {
	t, sep := m.text, ""
	for s := first; ; {
		v, err := strconv.ParseUint(m.at(s), base, 16)
		if err != nil || v > 255 {
			return b, at
		}
		b, at = append(b, byte(v)), append(at, s)
		next := s.to
		for next < len(t) && next-s.to < 4 && !alnum(t[next]) && t[next] != '\n' && t[next] != '"' {
			next++
		}
		if base == 16 && strings.HasPrefix(m.lower[next:], "0x") {
			next += 2
		}
		if between := t[s.to:next]; between == "" || sep != "" && between != sep {
			return b, at
		} else if sep = between; base == 10 && sep != "." && sep != ", " && sep != "," {
			return b, at
		}
		s = span{next, next}
		for s.to < len(t) && alnum(t[s.to]) {
			s.to++
		}
		if long := s.to - s.from; base == 16 && long != 2 || long == 0 || long > 3 {
			return b, at
		}
	}
}

// stands is whether what is around a place lets it be the thing.
func stands(text, lower string, s span, n needle) bool {
	before, after := byte(0), byte(0)
	if s.from > 0 {
		before = text[s.from-1]
	}
	if s.to < len(text) {
		after = text[s.to]
	}
	// The letter of an escape in a string (\n) is no part of the word behind it.
	if s.from > 1 && letter(before) && text[s.from-2] == '\\' {
		before = 0
	}
	switch n.in {
	case inHex:
		if s.from > 1 && (before == 'x' || before == 'X') && text[s.from-2] == '0' {
			before = 0
		}
		return !alnum(before) && !alnum(after)
	case inNumbers:
		return !alnum(before) && !alnum(after)
	case inTail:
		head := s.from
		for head > max(0, s.from-512) && (digit(text[head-1]) || text[head-1] == '.') {
			head--
		}
		return before == '.' && !alnum(after) && after != '.' && strings.Count(text[head:s.from], ".") > 8
	}
	switch n.how {
	case exactly:
		if text[s.from:s.to] != n.exact && !n.stem {
			return false
		}
		return !alnum(before) && !alnum(after) && !ofMachine(lower, s)
	case whole:
		return !alnum(before) && !alnum(after)
	}
	// node1 is not in node12.
	return !(digit(before) && digit(text[s.from])) && !(digit(after) && digit(text[s.to-1])) || n.kind == Word
}

// ofMachine is whether the machine speaks of its own part there: the NUMA node0 of a processor.
func ofMachine(lower string, s span) bool {
	before := lower[max(0, s.from-24):s.from]
	return strings.HasSuffix(before, "numa ") || strings.HasSuffix(before, "/node/") || strings.HasSuffix(before, "/cpu/")
}

// spellings are the ways in which a name or a serial number is written.
func (m *masker) spellings(x *index, w *word) {
	n := needle{how: lookFor(w.text, w.kind), kind: w.kind, key: strings.ToLower(w.text)}
	if w.kind == Serial {
		n.put = func(string) string { return m.serialFake(w.text) }
	} else {
		n.put = func(string) string { return m.fakes.name(w.as, w.text) }
	}
	m.spell(x, w.text, n)
	// gpu07 is on record, and gpu08 is a machine that is not any more.
	if w.as == "host" {
		end := len(w.text)
		for end > 0 && !digit(w.text[end-1]) {
			end--
		}
		from := end
		for from > 0 && digit(w.text[from-1]) {
			from--
		}
		stem := w.text[:from]
		if from < end && len(stem) >= 2 && letter(stem[0]) && !numberedParts[strings.ToLower(strings.TrimRight(stem, "-_"))] || end-from > 1 && strings.ToLower(stem) == "gpu" {
			f := n
			f.text, f.stem, f.how = stem, true, exactly
			// As many digits, by a text of that length.
			f.key = w.text[from:end]
			f.put = func(was string) string { return m.fakes.name("host", was) }
			x.add(f)
		}
	}
}

// spell adds a word as it is and as it is written elsewhere.
func (m *masker) spell(x *index, t string, n needle) {
	n.text = t
	x.add(n)
	put := n.put
	// With other separators: hq-gpu-07 as hq_gpu_07, as HQGPU07, and with two dashes, as LVM writes one.
	if strings.ContainsAny(t, " -_./") {
		parts := strings.FieldsFunc(t, func(r rune) bool { return strings.ContainsRune(" -_./", r) })
		if len(parts) > 1 {
			for _, with := range []string{"-", "_", " ", ".", "--", "", "%20", "\\ "} {
				v := strings.Join(parts, with)
				if v == t {
					continue
				}
				o := n
				if o.text = v; with == "" && len(v) < 8 {
					o.how = whole
				}
				if n.kind == Serial {
					// As long as what stands there, and with its separators.
					o.put = func(was string) string { return pourSerial(was, put("")) }
				}
				x.add(o)
			}
		}
	}
	if esc := url.PathEscape(t); esc != t {
		o := n
		o.text = esc
		x.add(o)
	}
}

// joined puts a separator between the bytes of a hexadecimal number.
func joined(h, sep string) string {
	var b strings.Builder
	for i := 0; i+2 <= len(h); i += 2 {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(h[i : i+2])
	}
	return b.String()
}

// numbers writes bytes in decimal, as the number of an SNMP object holds a text.
func numbers(b []byte, sep string) string {
	out := make([]string, len(b))
	for i, c := range b {
		out[i] = strconv.Itoa(int(c))
	}
	return strings.Join(out, sep)
}

// pourSerial writes the letters and digits of a serial number in the place of those that a text has.
func pourSerial(like, serial string) string {
	from := strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf && alnum(byte(r)) {
			return r
		}
		return -1
	}, serial)
	b, i := []byte(like), 0
	for at, c := range b {
		if alnum(c) && i < len(from) {
			b[at] = from[i]
			i++
		}
	}
	return string(b)
}

// serialFake is what a serial number becomes. One that is made of several, as the board's of some makers has the
// machine's in it, keeps them: the part is replaced as it is where it stands alone.
func (m *masker) serialFake(t string) string {
	put := []byte(m.fakes.serial(t))
	each(t, func(s span) {
		part := t[s.from:s.to]
		if w := m.words[strings.ToLower(part)]; len(part) < len(t) && w != nil && w.kind == Serial {
			copy(put[s.from:s.to], m.fakes.serial(w.text))
		}
	})
	return string(put)
}

// each gives the runs of letters and digits of a text.
func each(t string, f func(span)) {
	for i := 0; i < len(t); i++ {
		if !alnum(t[i]) {
			continue
		}
		from := i
		for i < len(t) && alnum(t[i]) {
			i++
		}
		f(span{from, i})
	}
}
