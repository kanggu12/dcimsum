// Package snmp reads devices over SNMP: switches with their ports, the traffic through them, their
// neighbors and the MAC addresses they learned; PDUs, UPSes, cooling units and the sensors of a room, by the
// lists of their makers (makers.go) or as a person described them (define.go). It sets nothing but the
// outlets of a PDU, on an order.
//
// The answers come from devices of every age and quality, over a protocol that loses packets and
// says nothing when it refuses. So each table is read with a bound on its rows, an answer that
// does not go forward ends the table instead of being asked for ever, and a device that falls
// silent halfway gives what it said before that.
package snmp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

const (
	// wait is how long one answer may take, and tries how often a question is asked: UDP loses
	// packets, and a busy switch answers SNMP last.
	wait  = 2 * time.Second
	tries = 3
	// manyRows is how many rows one question asks for. A device cuts its answer where its packet
	// is full. fewRows is for one whose long answers get lost, as where a firewall drops the
	// pieces of a split packet.
	manyRows = 40
	fewRows  = 8
	// maxRaw is how much of the answers is kept to look at, as of the other ways of collecting.
	maxRaw = 8 << 20
)

// Failures of one table. The run goes on with the next.
var (
	// errLoop: the device answered with a row that does not come after the one asked for. An agent
	// that repeats itself would be asked for ever.
	errLoop = errors.New("the device repeats itself: a row came back that is not after the last one")
	// errTooMany: the table has more rows than are read.
	errTooMany = errors.New("the table has more rows than are read")
	// errSilent: the device has stopped answering, so nothing more is asked.
	errSilent = errors.New("the device stopped answering")
)

// gosnmp would keep every password it has seen, to work out its key faster the next time. A key takes
// a few milliseconds, and passwords are not to stay in memory.
func init() { gosnmp.PasswordCaching(false) }

// client asks one device.
type client struct {
	ctx  context.Context
	g    *gosnmp.GoSNMP
	conn *listener
	rows uint32
	// raw is the answers as text, a line each, as snmpwalk prints them.
	raw bytes.Buffer
	// silent is set once the device no longer answers the plainest question.
	silent bool
	// answered says that the device has answered anything.
	answered bool
	// weak is a device that is asked gently (light.go): rested is when it may be asked again, and lost how
	// many answers did not come. expect is how many rows the column being read should have, 0 when that is
	// not known.
	weak   bool
	rested time.Time
	lost   int
	expect uint32
	// asked counts the questions. play answers them for a device of the example, which has no address.
	asked int
	play  *player
}

// Reports with which a device refuses a version 3 message (RFC 3414): the last number of
// usmStats, whose other ones are part of every first exchange.
const (
	refusedLevel   = 1
	refusedUser    = 3
	refusedDigest  = 5
	refusedPrivacy = 6
)

// usmStats is the start of those reports' names as they are in a packet: 1.3.6.1.6.3.15.1.1.
var usmStats = []byte{0x2b, 0x06, 0x01, 0x06, 0x03, 0x0f, 0x01, 0x01}

// listener is the connection, with an ear for refusals. A device that does not take a user or a
// password says so in a report it cannot sign, and gosnmp drops a report that is not signed:
// rightly, as anyone could have sent it, but then a wrong password looks like a broken device. The
// report is used for nothing but the words of the failure.
type listener struct {
	net.Conn
	refused atomic.Int32
}

func (l *listener) Read(b []byte) (int, error) {
	n, err := l.Conn.Read(b)
	if i := bytes.Index(b[:max(n, 0)], usmStats); i >= 0 && i+len(usmStats) < n {
		switch c := b[i+len(usmStats)]; c {
		case refusedLevel, refusedUser, refusedDigest, refusedPrivacy:
			l.refused.Store(int32(c))
		}
	}
	return n, err
}

var authProtocols = map[string]gosnmp.SnmpV3AuthProtocol{
	"": gosnmp.NoAuth, "md5": gosnmp.MD5, "sha": gosnmp.SHA, "sha224": gosnmp.SHA224, "sha256": gosnmp.SHA256, "sha384": gosnmp.SHA384, "sha512": gosnmp.SHA512,
}

var privProtocols = map[string]gosnmp.SnmpV3PrivProtocol{
	"": gosnmp.NoPriv, "des": gosnmp.DES, "aes": gosnmp.AES, "aes192": gosnmp.AES192, "aes256": gosnmp.AES256, "aes192c": gosnmp.AES192C, "aes256c": gosnmp.AES256C,
}

// dial makes a client for a device. Nothing is sent yet: UDP has no connection. The second return
// value ends it.
func dial(ctx context.Context, t collect.SNMPTarget) (*client, func(), error) {
	return dialAs(ctx, t, "")
}

// dialAs is dial for one VLAN of a switch that keeps a table apart for each (see ciscoMACs), or for
// the whole device with "".
func dialAs(ctx context.Context, t collect.SNMPTarget, vlan string) (*client, func(), error) {
	g := &gosnmp.GoSNMP{
		Target: t.Address, Port: uint16(t.Port), Transport: "udp", Context: ctx,
		Timeout: wait, Retries: tries - 1, MaxOids: gosnmp.MaxOids,
	}
	if t.User == nil {
		g.Version, g.Community = gosnmp.Version2c, t.Community
		if vlan != "" {
			g.Community += "@" + vlan
		}
	} else {
		auth, ok := authProtocols[t.User.AuthProtocol]
		priv, ok2 := privProtocols[t.User.PrivProtocol]
		if !ok || !ok2 {
			return nil, nil, collect.Errorf(collect.NotConfigured, "the credential names a protocol this server does not speak")
		}
		g.Version, g.SecurityModel = gosnmp.Version3, gosnmp.UserSecurityModel
		switch {
		case priv != gosnmp.NoPriv:
			g.MsgFlags = gosnmp.AuthPriv
		case auth != gosnmp.NoAuth:
			g.MsgFlags = gosnmp.AuthNoPriv
		default:
			g.MsgFlags = gosnmp.NoAuthNoPriv
		}
		g.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName: t.User.Name, AuthenticationProtocol: auth, AuthenticationPassphrase: t.User.AuthPassword,
			PrivacyProtocol: priv, PrivacyPassphrase: t.User.PrivPassword,
		}
		if vlan != "" {
			g.ContextName = "vlan-" + vlan
		}
	}
	if t.Gateway != nil {
		// The library makes its own socket and has no other way to begin. One towards this machine sends nothing, and the
		// one that is asked over takes its place.
		conn, err := t.Gateway.Dial(ctx, "udp", net.JoinHostPort(t.Address, strconv.Itoa(t.Port)))
		if err != nil {
			return nil, nil, failure(err, nil)
		}
		g.Target = "127.0.0.1"
		if err := g.Connect(); err != nil {
			conn.Close()
			return nil, nil, failure(err, nil)
		}
		g.Conn.Close()
		g.Target, g.Conn = t.Address, conn
	} else if err := g.Connect(); err != nil {
		return nil, nil, failure(err, nil)
	}
	c := &client{ctx: ctx, g: g, conn: &listener{Conn: g.Conn}, rows: manyRows}
	g.Conn = c.conn
	// A read waits for its own time only. When the run is stopped, closing is what ends it.
	stop := context.AfterFunc(ctx, func() { c.conn.Conn.Close() })
	return c, func() {
		stop()
		c.conn.Conn.Close()
	}, nil
}

// failure puts an error into its class and into words a page can show. l is nil before there is a
// connection.
func failure(err error, l *listener) *collect.Error {
	var dns *net.DNSError
	var class *collect.Error
	switch {
	case errors.As(err, &class):
		return class
	case errors.As(err, &dns):
		return &collect.Error{Class: collect.Unreachable, Detail: "the name has no address", Err: err}
	case l != nil && l.refused.Load() != 0:
		return collect.Errorf(collect.AuthFailed, "%s", map[int32]string{
			refusedLevel:   "the device does not take this user's messages signed or encrypted as they are",
			refusedUser:    "the device does not know this user",
			refusedDigest:  "the device refused the user's authentication password or protocol",
			refusedPrivacy: "the device could not decrypt the messages: the privacy password or protocol is another",
		}[l.refused.Load()])
	case errors.Is(err, context.DeadlineExceeded):
		return collect.Errorf(collect.Timeout, "reading over SNMP did not finish in its time")
	case errors.Is(err, context.Canceled), errors.Is(err, net.ErrClosed):
		return collect.Errorf(collect.Timeout, "reading over SNMP was stopped")
	case errors.Is(err, syscall.ECONNREFUSED), strings.Contains(strings.ToLower(err.Error()), "refused"):
		return &collect.Error{Class: collect.Unreachable, Detail: "nothing answers SNMP at this address and port", Err: syscall.ECONNREFUSED}
	case errors.Is(err, gosnmp.ErrMaxRetriesExceeded), errors.Is(err, errSilent):
		return collect.Errorf(collect.Unreachable, "no answer to SNMP: the device is off, does not take SNMP from this server, or has another community")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return &collect.Error{Class: collect.Unreachable, Detail: "no route to the device", Err: err}
	case strings.Contains(err.Error(), "Stack:"):
		// gosnmp met an answer it could not take apart, and puts where in its code into the error.
		return collect.Errorf(collect.Protocol, "the device answered something that is not SNMP")
	}
	return &collect.Error{Class: collect.Protocol, Detail: "the device's answer could not be read", Err: err}
}

// lost tells whether a question got no answer, as against an answer that was wrong.
func lost(err error) bool {
	return errors.Is(err, gosnmp.ErrMaxRetriesExceeded)
}

// ask sends one question and keeps the answers as text.
func (c *client) ask(question func() (*gosnmp.SnmpPacket, error)) (*gosnmp.SnmpPacket, error) {
	if c.silent {
		return nil, errSilent
	}
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}
	c.restBefore()
	c.conn.refused.Store(0)
	start := time.Now()
	c.asked++
	res, err := question()
	c.restAfter(time.Since(start), err)
	if err != nil {
		return nil, err
	}
	c.answered = true
	for _, v := range res.Variables {
		c.note(v)
	}
	return res, nil
}

// note adds a value to the raw output. The text is never asked for a secret, and none is in an
// answer: the community is in the packet around it.
func (c *client) note(v gosnmp.SnmpPDU) {
	if c.raw.Len() >= maxRaw {
		return
	}
	c.raw.WriteString(v.Name)
	c.raw.WriteString(" = ")
	c.raw.WriteString(v.Type.String())
	c.raw.WriteString(": ")
	if b, ok := v.Value.([]byte); ok {
		if printable(b) {
			c.raw.WriteString(strconv.Quote(string(b)))
		} else {
			fmt.Fprintf(&c.raw, "% x", b)
		}
	} else if v.Value != nil {
		fmt.Fprint(&c.raw, v.Value)
	}
	c.raw.WriteByte('\n')
}

// printable tells text from bytes: a MAC address or a list of ports is bytes.
func printable(b []byte) bool {
	for _, r := range string(b) {
		if r == '\uFFFD' || r < ' ' && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}

// get asks for single values. Those the device does not have are left out.
func (c *client) get(oids ...string) (map[string]gosnmp.SnmpPDU, error) {
	out := map[string]gosnmp.SnmpPDU{}
	// At most a few at once: an old agent refuses a long question instead of cutting its answer.
	for len(oids) > 0 {
		n := min(len(oids), 20)
		some := oids[:n]
		oids = oids[n:]
		res, err := c.ask(func() (*gosnmp.SnmpPacket, error) {
			if c.play != nil {
				return c.play.get(some), nil
			}
			return c.g.Get(some)
		})
		if err != nil {
			return out, err
		}
		for _, v := range res.Variables {
			switch v.Type {
			case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
				continue
			}
			out["."+strings.TrimPrefix(v.Name, ".")] = v
		}
	}
	return out, nil
}

// column reads one column of a table, row by row: f gets the row's index, the numbers after root,
// and its value. It reads at most most rows.
func (c *client) column(root string, most int, f func(ix []uint32, v gosnmp.SnmpPDU)) error {
	next := root
	var last []uint32
	for n := 0; ; {
		res, err := c.ask(func() (*gosnmp.SnmpPacket, error) {
			if c.rows <= 1 {
				return c.g.GetNext([]string{next})
			}
			many := c.rows
			if c.expect > 0 {
				// The rows of this table are known from its first column, and one more shows the end.
				many = min(c.rows, c.expect+1)
			}
			if c.play != nil {
				return c.play.after(next, int(many)), nil
			}
			return c.g.GetBulk([]string{next}, 0, many)
		})
		if err != nil {
			if lost(err) && c.rows > fewRows {
				// Short answers get through where long ones do not. They are asked for from here on.
				c.rows = fewRows
				continue
			}
			if lost(err) && !c.alive() {
				return errSilent
			}
			return err
		}
		switch res.Error {
		case gosnmp.NoError:
		case gosnmp.TooBig:
			if c.rows > 1 {
				c.rows /= 2
				continue
			}
			return fmt.Errorf("the device answered %s", res.Error)
		default:
			return fmt.Errorf("the device answered %s", res.Error)
		}
		if len(res.Variables) == 0 {
			return nil
		}
		for _, v := range res.Variables {
			ix, ok := under(root, v.Name)
			if !ok || v.Type == gosnmp.EndOfMibView || v.Type == gosnmp.NoSuchObject || v.Type == gosnmp.NoSuchInstance {
				// The next column, or the end of everything.
				return nil
			}
			if !after(last, ix) {
				return errLoop
			}
			last = ix
			f(ix, v)
			if n++; n >= most {
				return errTooMany
			}
		}
		next = res.Variables[len(res.Variables)-1].Name
	}
}

// alive asks the plainest question there is, after one that got no answer: some devices choke on
// one table and answer the rest.
func (c *client) alive() bool {
	if _, err := c.get(sysUpTime); err != nil {
		c.silent = true
	}
	return !c.silent
}

// under is the index of a row in a column: the numbers of name after root.
func under(root, name string) ([]uint32, bool) {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(name, "."), strings.TrimPrefix(root, ".")+".")
	if !ok {
		return nil, false
	}
	out := make([]uint32, 0, strings.Count(rest, ".")+1)
	for p := range strings.SplitSeq(rest, ".") {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil, false
		}
		out = append(out, uint32(n))
	}
	return out, true
}

// after tells whether b comes after a in the order of a table's rows.
func after(a, b []uint32) bool {
	for i := range b {
		if i >= len(a) || b[i] > a[i] {
			return true
		}
		if b[i] < a[i] {
			return false
		}
	}
	return false
}
