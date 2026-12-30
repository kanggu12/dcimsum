package masking

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// What comes in the place of what was there. A fake is of the same kind as what it stands for and as long where the
// length has a meaning, and it says nothing of it: it is made of a count, in the order in which the things stand in
// the text. It was a hash of the thing for a while in the drafts of this, and the four thousand million addresses are
// hashed in a second.

type fakes struct {
	// text is the whole text in lower case, and taken tells whether a thing in it is called that: a fake that is in
	// it already would make two things one.
	text  string
	taken func(string) bool
	// clear are the kinds of names that the text has none of, so that it is not searched for each.
	clear map[string]bool
	// made is each fake by what it stands for, with its kind in front.
	made map[string]string
	n    map[string]int
	// nets are the networks of 256 addresses, and hosts how many addresses of each were given out.
	nets map[[3]byte][3]byte
	// there are the networks in the text, and numbered the numbers behind each kind of name in it. Both are read once:
	// a router knows thousands of networks, and the whole text was looked through for each.
	there    map[[3]byte]bool
	numbered map[string]map[string]bool
	hosts    map[[3]byte]int
	pool     int
}

func newFakes(text string, taken func(string) bool) *fakes {
	return &fakes{text: text, taken: taken, clear: map[string]bool{}, made: map[string]string{}, numbered: map[string]map[string]bool{}, n: map[string]int{}, nets: map[[3]byte][3]byte{}, hosts: map[[3]byte]int{}}
}

// one is the fake of a thing, made the first time. next makes the one with a number; the first that is not in the
// text already is taken.
func (f *fakes) one(kind, count, key string, next func(n int) string) string {
	if was, ok := f.made[kind+key]; ok {
		return was
	}
	var put string
	for i := 0; i < 1000; i++ {
		f.n[count]++
		if put = next(f.n[count]); !f.taken(strings.ToLower(put)) {
			break
		}
	}
	f.made[kind+key] = put
	return put
}

// name is host-1, room-2, name-3.
func (f *fakes) name(as, key string) string {
	if _, asked := f.clear[as]; !asked {
		f.clear[as] = !strings.Contains(f.text, as+"-")
	}
	return f.one("name ", as, strings.ToLower(key), func(n int) string {
		put := as + "-" + strconv.Itoa(n)
		for !f.clear[as] && f.behind(as)[put[len(as)+1:]] {
			f.n[as]++
			put = as + "-" + strconv.Itoa(f.n[as])
		}
		return put
	})
}

// domain is a name that nobody can own (RFC 2606).
func (f *fakes) domain(key string) string {
	return f.one("domain ", "domain", strings.ToLower(key), func(n int) string {
		if n <= 3 {
			return []string{"example.net", "example.org", "example.com"}[n-1]
		}
		return "site" + strconv.Itoa(n) + ".example.net"
	})
}

// serial has letters where there were letters and digits where there were digits, so that a reader still sees whose
// serial numbers look like that.
func (f *fakes) serial(s string) string {
	return f.one("serial ", "serial "+pattern(s), strings.ToLower(s), func(n int) string { return numbered(s, n) })
}

// pattern is what a serial number looks like: A for a letter, 0 for a digit.
func pattern(s string) string {
	b := []byte(s)
	for i, c := range b {
		switch {
		case letter(c):
			b[i] = 'A'
		case digit(c):
			b[i] = '0'
		}
	}
	return string(b)
}

// numbered writes a number into the letters and digits of s, from the right.
func numbered(s string, n int) string {
	b := []byte(s)
	first := -1
	for i := len(b) - 1; i >= 0; i-- {
		switch c := b[i]; {
		case digit(c):
			b[i], n, first = byte('0'+n%10), n/10, i
		case letter(c):
			low := c >= 'a'
			b[i], n, first = byte('A'+(23+n%26)%26), n/26, i
			if low {
				b[i] += 'a' - 'A'
			}
		}
	}
	// A number in JSON must not begin with a zero.
	if first >= 0 && b[first] == '0' {
		b[first] = '1'
	}
	return string(b)
}

// Networks for documentation (RFC 5737), then those for measuring (RFC 2544) and those that are reserved and routed
// nowhere: a switch can know more networks than there are for documentation.
func (f *fakes) net() [3]byte {
	n := f.pool
	f.pool++
	switch {
	case n < 3:
		return [][3]byte{{192, 0, 2}, {198, 51, 100}, {203, 0, 113}}[n]
	case n < 3+512:
		n -= 3
		return [3]byte{198, byte(18 + n>>8), byte(n)}
	}
	n -= 3 + 512
	return [3]byte{byte(240 + n>>16&7), byte(n >> 8), byte(n)}
}

// behind are the numbers that the text has behind a kind of name and a dash, each with all that it begins with: host-12
// is in the way of host-1 as well.
func (f *fakes) behind(as string) map[string]bool {
	all, ok := f.numbered[as]
	if !ok {
		all = map[string]bool{}
		f.numbered[as] = all
		for at := 0; ; {
			i := strings.Index(f.text[at:], as+"-")
			if i < 0 {
				break
			}
			at += i + len(as) + 1
			// No count of names comes to more digits than that.
			for to := at + 1; to <= len(f.text) && to-at < 10 && digit(f.text[to-1]); to++ {
				all[f.text[at:to]] = true
			}
		}
	}
	return all
}

// networks are the first three numbers of all that looks like an address in the text.
func (f *fakes) networks() map[[3]byte]bool {
	if f.there != nil {
		return f.there
	}
	f.there = map[[3]byte]bool{}
	var last [3]int
	run := 0
	for i := 0; i < len(f.text); i++ {
		if !digit(f.text[i]) {
			run = 0
			continue
		}
		n := 0
		for ; i < len(f.text) && digit(f.text[i]); i++ {
			n = min(n*10+int(f.text[i]-'0'), 256)
		}
		last = [3]int{last[1], last[2], n}
		if i == len(f.text) || f.text[i] != '.' {
			run = 0
			continue
		}
		if run++; run >= 3 && max(last[0], last[1], last[2]) < 256 {
			f.there[[3]byte{byte(last[0]), byte(last[1]), byte(last[2])}] = true
		}
	}
	return f.there
}

// ipv4 keeps addresses of one network together, and the address of the network and the one for all of it.
func (f *fakes) ipv4(a netip.Addr) netip.Addr {
	b := a.As4()
	from := [3]byte(b[:3])
	to, ok := f.nets[from]
	for !ok {
		to = f.net()
		// One that stands in the text would be taken for the one that was there.
		if ok = !f.networks()[to]; ok {
			f.nets[from] = to
		}
	}
	host := b[3]
	if host != 0 && host != 255 {
		key := "ipv4 " + string(b[:])
		was, ok := f.made[key]
		if !ok {
			f.hosts[from]++
			was = string([]byte{byte(f.hosts[from])})
			f.made[key] = was
		}
		host = was[0]
	}
	return netip.AddrFrom4([4]byte{to[0], to[1], to[2], host})
}

// ipv6 keeps addresses of one network together, in the one for documentation (RFC 3849), and an address of the link
// one of the link.
func (f *fakes) ipv6(a netip.Addr) netip.Addr {
	b := a.As16()
	var to [16]byte
	if a.IsLinkLocalUnicast() {
		to[0], to[1] = 0xfe, 0x80
	} else {
		n, _ := strconv.Atoi(f.one("net6 ", "net6", string(b[:8]), strconv.Itoa))
		copy(to[:], []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, byte(n >> 8), byte(n)})
	}
	if [8]byte(b[8:]) == [8]byte{} {
		return netip.AddrFrom16(to)
	}
	put := f.one("ipv6 ", "ipv6 "+string(b[:8]), string(b[:]), func(n int) string {
		to[13], to[14], to[15] = byte(n>>16), byte(n>>8), byte(n)
		return netip.AddrFrom16(to).String()
	})
	return netip.MustParseAddr(put)
}

// digits is the fake of a number in hexadecimal, in lower case: its first digits, which tell the maker, and a count.
func (f *fakes) digits(hex string, keep int) string {
	return f.one("digits ", "digits "+hex[:keep]+strconv.Itoa(len(hex)), hex, func(n int) string {
		return hex[:keep] + fmt.Sprintf("%0*x", len(hex)-keep, n)
	})
}

// mac keeps the maker's half. An address that somebody made up has no maker in it, and what is there instead can be
// the machine's IP address, as Docker makes them.
func (f *fakes) mac(hex string) string {
	if v, _ := strconv.ParseUint(hex[:2], 16, 8); v&2 != 0 {
		head := hex[:2] + "0000"
		return f.one("digits ", "digits "+head, hex, func(n int) string { return head + fmt.Sprintf("%06x", n) })
	}
	return f.digits(hex, 6)
}

func (f *fakes) uuid(hex string) string {
	return f.one("digits ", "uuid", hex, func(n int) string { return "000000000000400080000000" + fmt.Sprintf("%08x", n) })
}

// fitted is a fake name in as many characters, for a place whose length has a meaning.
func fitted(name string, long int) string {
	if len(name) == long {
		return name
	}
	stem, n, _ := strings.Cut(name, "-")
	switch {
	case long > len(name):
		return stem + "-" + strings.Repeat("0", long-len(name)) + n
	case long > len(n):
		return (stem + strings.Repeat("x", long))[:long-len(n)] + n
	}
	return n[len(n)-long:]
}

// pour writes hexadecimal digits in the place of those that a text has, with its separators and its letters large
// where they were.
func pour(like, hex string) string {
	b := []byte(like)
	i, large := 0, like != strings.ToLower(like)
	for at, c := range b {
		if !hexDigit(c) || i >= len(hex) {
			continue
		}
		if b[at] = hex[i]; large && hex[i] >= 'a' {
			b[at] -= 'a' - 'A'
		}
		i++
	}
	return string(b)
}

func digit(c byte) bool    { return c >= '0' && c <= '9' }
func letter(c byte) bool   { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func alnum(c byte) bool    { return digit(c) || letter(c) }
func hexDigit(c byte) bool { return digit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
