// Package agent is a pretend SNMP device, for the tests and the lab: a list of values it answers
// from, over version 2c and version 3, and the ways in which real ones go wrong. It is in no
// build of dcimsum.
package agent

import (
	"bytes"
	"crypto/hmac"
	"encoding/binary"
	"maps"
	"net"
	"slices"
	"sort"
	"sync"
	"time"
)

// Values are what a device answers: by name, in order.
type Values struct {
	// mu keeps a SET (set.go) from changing a value while an answer is made.
	mu     sync.Mutex
	names  []oid
	cells  map[string][]byte
	sorted bool
}

// NewValues makes an empty list.
func NewValues() *Values { return &Values{cells: map[string][]byte{}} }

func (v *Values) put(name string, cell []byte) *Values {
	v.mu.Lock()
	defer v.mu.Unlock()
	o := parse(name)
	if _, ok := v.cells[o.String()]; !ok {
		v.names, v.sorted = append(v.names, o), false
	}
	v.cells[o.String()] = cell
	return v
}

// Int, Gauge, Counter, Counter64, Ticks, Text, OID and IP set a value of each type SNMP has.
func (v *Values) Int(name string, n int64) *Values      { return v.put(name, integer(tagInteger, n)) }
func (v *Values) Gauge(name string, n uint64) *Values   { return v.put(name, unsigned(tagGauge, n)) }
func (v *Values) Counter(name string, n uint64) *Values { return v.put(name, unsigned(tagCounter, n)) }
func (v *Values) Counter64(name string, n uint64) *Values {
	return v.put(name, unsigned(tagCounter64, n))
}
func (v *Values) Ticks(name string, n uint64) *Values { return v.put(name, unsigned(tagTicks, n)) }
func (v *Values) Text(name, s string) *Values         { return v.put(name, tlv(tagString, []byte(s))) }
func (v *Values) OID(name, o string) *Values          { return v.put(name, parse(o).encode()) }
func (v *Values) IP(name string, a [4]byte) *Values   { return v.put(name, tlv(tagIP, a[:])) }
func (v *Values) order() {
	if !v.sorted {
		sort.Slice(v.names, func(i, j int) bool { return slices.Compare(v.names[i], v.names[j]) < 0 })
		v.sorted = true
	}
}

// after is the first name after o.
func (v *Values) after(o oid) (oid, bool) {
	i := sort.Search(len(v.names), func(i int) bool { return slices.Compare(v.names[i], o) > 0 })
	if i == len(v.names) {
		return nil, false
	}
	return v.names[i], true
}

// Fault is what the device does with one question instead of answering it as it should.
type Fault int

const (
	// Fine answers as it should.
	Fine Fault = iota
	// Silent does not answer.
	Silent
	// Repeat answers with the row that was asked from, as a broken agent does for ever.
	Repeat
	// Garbage answers with something that is not SNMP.
	Garbage
	// Refuse answers with the error genErr.
	Refuse
	// TooBig answers with the error tooBig.
	TooBig
)

// Agent is a device. Change nothing in it once it runs, but for what Fault looks at.
type Agent struct {
	// Values are what it answers. Contexts are what it answers in other contexts: to the community
	// "name@10" of version 2c and in the context "vlan-10" of version 3, as Cisco's switches do.
	Values   *Values
	Contexts map[string]*Values
	// Community is who may read with version 2c; empty for nobody. Users are those of version 3.
	// WriteCommunity may read and set (set.go), as may a user with Write.
	Community      string
	WriteCommunity string
	Users          []User
	// Set does what a SET of one value asks, and gives the error status of SNMP; nil refuses
	// every SET as notWritable (set.go).
	Set func(v *Values, name string, cell Cell) int
	// Size is the longest message it sends; 1400 when it is 0. Lag is how long it takes over an answer, as a
	// card with a weak processor does.
	Size int
	Lag  time.Duration
	// Fault decides what it does with the question n (counted from 1) that asks from name; nil is
	// Fine for all.
	Fault func(n int, name string, rows int) Fault

	mu      sync.Mutex
	asked   int
	started time.Time
	salt    uint64
}

// engine is the agent's name of itself in version 3.
var engine = []byte{0x80, 0, 0x1f, 0x88, 4, 'l', 'a', 'b'}

// Asked is how many questions it has got.
func (a *Agent) Asked() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

// Serve answers on c until it is closed.
func (a *Agent) Serve(c net.PacketConn) {
	a.mu.Lock()
	a.started = time.Now()
	for _, v := range append([]*Values{a.Values}, slices.Collect(maps.Values(a.Contexts))...) {
		v.mu.Lock()
		v.order()
		v.mu.Unlock()
	}
	a.mu.Unlock()
	b := make([]byte, 65536)
	for {
		n, from, err := c.ReadFrom(b)
		if err != nil {
			return
		}
		if out := a.answer(bytes.Clone(b[:n])); out != nil {
			_, _ = c.WriteTo(out, from)
		}
	}
}

// question is a message taken apart.
type question struct {
	kind  byte
	id    int64
	a, b  int64
	names []oid
	// cells are the values of a SET, as they came.
	cells [][]byte
}

// pdu reads the question itself.
func readPDU(b []byte) (q question, ok bool) {
	kind, body, _, err := next(b)
	if err != nil {
		return q, false
	}
	q.kind = kind
	for _, at := range []*int64{&q.id, &q.a, &q.b} {
		_, c, rest, err := next(body)
		if err != nil {
			return q, false
		}
		*at, body = readInt(c), rest
	}
	_, list, _, err := next(body)
	for err == nil && len(list) > 0 {
		var one, name, cell []byte
		if _, one, list, err = next(list); err == nil {
			if _, name, cell, err = next(one); err == nil {
				q.names = append(q.names, readOID(name))
				q.cells = append(q.cells, cell)
			}
		}
	}
	return q, err == nil
}

// answer makes the answer to a message; nil to stay silent.
func (a *Agent) answer(msg []byte) []byte {
	_, body, _, err := next(msg)
	if err != nil {
		return nil
	}
	_, version, body, err := next(body)
	if err != nil {
		return nil
	}
	if readInt(version) == 3 {
		return a.answer3(msg, body)
	}
	_, community, body, err := next(body)
	if err != nil || a.Community == "" && a.WriteCommunity == "" {
		return nil
	}
	name, context, _ := bytes.Cut(community, []byte("@"))
	values := a.in(string(context))
	write := a.WriteCommunity != "" && string(name) == a.WriteCommunity
	if (a.Community == "" || string(name) != a.Community) && !write || values == nil {
		// A wrong community gets no answer: that is how SNMP says no.
		return nil
	}
	q, ok := readPDU(body)
	if !ok {
		return nil
	}
	head := func(pdu []byte) []byte {
		return tlv(tagSequence, integer(tagInteger, readInt(version)), tlv(tagString, community), pdu)
	}
	return a.reply(q, values, head, write)
}

// in is the values of a context.
func (a *Agent) in(context string) *Values {
	if context == "" {
		return a.Values
	}
	return a.Contexts[context]
}

// reply works out the answer, and wraps it as head does. write is that who asks may set.
func (a *Agent) reply(q question, values *Values, head func(pdu []byte) []byte, write bool) []byte {
	a.mu.Lock()
	a.asked++
	n := a.asked
	a.mu.Unlock()
	rows := 1
	if q.kind == pduBulk {
		rows = int(q.b)
	}
	if a.Lag > 0 {
		time.Sleep(a.Lag)
	}
	fault := Fine
	if a.Fault != nil && len(q.names) > 0 {
		fault = a.Fault(n, q.names[0].String(), rows)
	}
	var list [][]byte
	size := a.Size
	if size == 0 {
		size = 1400
	}
	add := func(o oid, cell []byte) bool {
		b := tlv(tagSequence, o.encode(), cell)
		// What is around the list takes about a hundred bytes.
		if size -= len(b); size < 100 && len(list) > 0 {
			return false
		}
		list = append(list, b)
		return true
	}
	status, index := int64(0), int64(0)
	if q.kind == pduSet && fault == Fine {
		// Before the lock: what a SET does changes the values, which takes it.
		status, index = a.set(q, values, write, add)
	}
	values.mu.Lock()
	defer values.mu.Unlock()
	// A SET may have added a name.
	values.order()
	switch {
	case fault == Silent:
		return nil
	case fault == Garbage:
		return []byte("this is no SNMP")
	case fault == Refuse:
		status = 5
	case fault == TooBig:
		status = 1
	case q.kind == pduSet:
		// Done above.
	case fault == Repeat:
		// The row that was asked from, or the first of the column.
		o := q.names[0]
		if _, ok := values.cells[o.String()]; !ok {
			o, _ = values.after(o)
		}
		add(o, values.cells[o.String()])
	case q.kind == pduGet:
		for _, o := range q.names {
			cell, ok := values.cells[o.String()]
			if !ok {
				cell = tlv(tagNoObject)
			}
			add(o, cell)
		}
	default:
		for _, o := range q.names {
			for range rows {
				at, ok := values.after(o)
				if !ok {
					add(o, tlv(tagEnd))
					break
				}
				if !add(at, values.cells[at.String()]) {
					break
				}
				o = at
			}
		}
	}
	return head(tlv(pduResponse, integer(tagInteger, q.id), integer(tagInteger, status), integer(tagInteger, index), tlv(tagSequence, list...)))
}

// answer3 answers a message of version 3.
func (a *Agent) answer3(msg, body []byte) []byte {
	_, header, body, err := next(body)
	if err != nil {
		return nil
	}
	_, id, rest, err := next(header)
	if err != nil {
		return nil
	}
	_, _, rest, err = next(rest)
	if err != nil {
		return nil
	}
	_, flags, _, err := next(rest)
	if err != nil || len(flags) != 1 {
		return nil
	}
	_, outer, data, err := next(body)
	if err != nil {
		return nil
	}
	_, params, _, err := next(outer)
	if err != nil {
		return nil
	}
	var p [6][]byte
	for i := range p {
		if _, p[i], params, err = next(params); err != nil {
			return nil
		}
	}
	// Seconds since it started, which both sides sign so that a message cannot be sent again
	// later.
	const boots = 3
	now := uint32(time.Since(a.started).Seconds()) + 1
	// wrap makes a message; u is nil for one that is not signed.
	wrap := func(u *User, encrypt bool, scoped []byte) []byte {
		f, name, digest, salt := byte(0), p[3], []byte{}, []byte{}
		if u != nil && u.Auth != "" {
			f, digest = 1, make([]byte, hashes[u.Auth].cut)
			if encrypt {
				f = 3
				a.mu.Lock()
				a.salt++
				salt = binary.BigEndian.AppendUint64(nil, a.salt)
				a.mu.Unlock()
				scoped = tlv(tagString, u.crypt(scoped, engine, boots, now, salt, true))
			}
		}
		build := func() []byte {
			return tlv(tagSequence, integer(tagInteger, 3),
				tlv(tagSequence, integer(tagInteger, readInt(id)), integer(tagInteger, 65507), tlv(tagString, []byte{f}), integer(tagInteger, 3)),
				tlv(tagString, tlv(tagSequence, tlv(tagString, engine), integer(tagInteger, boots), integer(tagInteger, int64(now)), tlv(tagString, name), tlv(tagString, digest), tlv(tagString, salt))),
				scoped)
		}
		if f != 0 {
			digest = u.sign(build(), engine)
		}
		return build()
	}
	// refuse is a report: the count of messages refused for this reason, which nobody signs.
	refuse := func(why uint32) []byte {
		o := append(parse("1.3.6.1.6.3.15.1.1"), why, 0)
		pdu := tlv(pduReport, integer(tagInteger, 0), integer(tagInteger, 0), integer(tagInteger, 0), tlv(tagSequence, tlv(tagSequence, o.encode(), unsigned(tagCounter, 1))))
		return wrap(nil, false, tlv(tagSequence, tlv(tagString, engine), tlv(tagString), pdu))
	}
	if !bytes.Equal(p[0], engine) {
		// Who asks does not know this agent yet. The report tells it.
		return refuse(4)
	}
	i := slices.IndexFunc(a.Users, func(u User) bool { return u.Name == string(p[3]) })
	if i < 0 {
		return refuse(3)
	}
	u := &a.Users[i]
	signed, encrypted := flags[0]&1 != 0, flags[0]&2 != 0
	if signed != (u.Auth != "") || encrypted != (u.Priv != "") {
		return refuse(1)
	}
	if signed {
		// The digest is of the message with zeros in its place. p[4] points into the message.
		at := bytes.Index(msg, outer) + bytes.Index(outer, p[4])
		digest := bytes.Clone(p[4])
		for j := range digest {
			msg[at+j] = 0
		}
		if !hmac.Equal(digest, u.sign(msg, engine)) {
			return refuse(5)
		}
		if sent := uint32(readInt(p[2])); readInt(p[1]) != boots || sent+150 < now || sent > now+150 {
			return refuse(2)
		}
	}
	if encrypted {
		_, cipher, _, err := next(data)
		if err != nil {
			return nil
		}
		data = u.crypt(cipher, engine, uint32(readInt(p[1])), uint32(readInt(p[2])), p[5], false)
	}
	_, scoped, _, err := next(data)
	if err != nil || data[0] != tagSequence {
		return refuse(6)
	}
	_, _, scoped, err = next(scoped)
	if err != nil {
		return refuse(6)
	}
	_, context, scoped, err := next(scoped)
	if err != nil {
		return refuse(6)
	}
	q, ok := readPDU(scoped)
	if !ok {
		return refuse(6)
	}
	name, _ := bytes.CutPrefix(context, []byte("vlan-"))
	values := a.in(string(name))
	if values == nil {
		return nil
	}
	return a.reply(q, values, func(pdu []byte) []byte {
		return wrap(u, encrypted, tlv(tagSequence, tlv(tagString, engine), tlv(tagString, context), pdu))
	}, u.Write)
}
