package agent

import (
	"errors"
	"strconv"
	"strings"
)

// The little of ASN.1's Basic Encoding Rules that SNMP uses.
const (
	tagInteger   = 0x02
	tagString    = 0x04
	tagNull      = 0x05
	tagOID       = 0x06
	tagSequence  = 0x30
	tagIP        = 0x40
	tagCounter   = 0x41
	tagGauge     = 0x42
	tagTicks     = 0x43
	tagCounter64 = 0x46
	tagNoObject  = 0x80
	tagNoRow     = 0x81
	tagEnd       = 0x82

	pduGet      = 0xa0
	pduNext     = 0xa1
	pduResponse = 0xa2
	pduSet      = 0xa3
	pduBulk     = 0xa5
	pduReport   = 0xa8
)

var errShort = errors.New("the message is cut short")

// tlv wraps content into a tag and a length.
func tlv(tag byte, parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := []byte{tag}
	switch {
	case n < 0x80:
		out = append(out, byte(n))
	case n < 0x100:
		out = append(out, 0x81, byte(n))
	case n < 0x10000:
		out = append(out, 0x82, byte(n>>8), byte(n))
	default:
		out = append(out, 0x83, byte(n>>16), byte(n>>8), byte(n))
	}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// next takes the first element off b.
func next(b []byte) (tag byte, content, rest []byte, err error) {
	if len(b) < 2 {
		return 0, nil, nil, errShort
	}
	tag, n, at := b[0], int(b[1]), 2
	if n >= 0x80 {
		k := n & 0x7f
		if k > 3 || len(b) < 2+k {
			return 0, nil, nil, errShort
		}
		n = 0
		for _, c := range b[2 : 2+k] {
			n = n<<8 | int(c)
		}
		at += k
	}
	if len(b) < at+n {
		return 0, nil, nil, errShort
	}
	return tag, b[at : at+n], b[at+n:], nil
}

// integer is a signed number in as few bytes as it takes.
func integer(tag byte, v int64) []byte {
	b := []byte{byte(v)}
	for v >>= 8; v != 0 && v != -1; v >>= 8 {
		b = append([]byte{byte(v)}, b...)
	}
	// The first bit is the sign.
	if v == 0 && b[0]&0x80 != 0 {
		b = append([]byte{0}, b...)
	}
	if v == -1 && b[0]&0x80 == 0 {
		b = append([]byte{0xff}, b...)
	}
	return tlv(tag, b)
}

// unsigned is a counter: a number of up to 64 bits that is never below 0.
func unsigned(tag byte, v uint64) []byte {
	var b []byte
	for ; v > 0 || len(b) == 0; v >>= 8 {
		b = append([]byte{byte(v)}, b...)
	}
	if b[0]&0x80 != 0 {
		b = append([]byte{0}, b...)
	}
	return tlv(tag, b)
}

func readInt(b []byte) int64 {
	var v int64
	if len(b) > 0 && b[0]&0x80 != 0 {
		v = -1
	}
	for _, c := range b {
		v = v<<8 | int64(c)
	}
	return v
}

// oid is the name of a value, as numbers.
type oid []uint32

// parse reads 1.3.6.1, with or without a dot before it.
func parse(s string) oid {
	var out oid
	for p := range strings.SplitSeq(strings.Trim(s, "."), ".") {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			panic("bad OID " + s)
		}
		out = append(out, uint32(n))
	}
	return out
}

func (o oid) String() string {
	var b strings.Builder
	for i, n := range o {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.FormatUint(uint64(n), 10))
	}
	return b.String()
}

func (o oid) encode() []byte {
	if len(o) < 2 {
		return tlv(tagOID, []byte{0})
	}
	b := []byte{byte(o[0]*40 + o[1])}
	for _, n := range o[2:] {
		var p []byte
		for p = []byte{byte(n & 0x7f)}; n >= 0x80; p = append([]byte{byte(n&0x7f) | 0x80}, p...) {
			n >>= 7
		}
		b = append(b, p...)
	}
	return tlv(tagOID, b)
}

func readOID(b []byte) oid {
	if len(b) == 0 {
		return nil
	}
	out := oid{uint32(b[0]) / 40, uint32(b[0]) % 40}
	var n uint32
	for _, c := range b[1:] {
		n = n<<7 | uint32(c&0x7f)
		if c&0x80 == 0 {
			out, n = append(out, n), 0
		}
	}
	return out
}
