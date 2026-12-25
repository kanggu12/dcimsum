package snmp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// SNMPv2-MIB and SNMP-FRAMEWORK-MIB: what the device is.
const (
	sysDescr    = ".1.3.6.1.2.1.1.1.0"
	sysObjectID = ".1.3.6.1.2.1.1.2.0"
	sysUpTime   = ".1.3.6.1.2.1.1.3.0"
	sysName     = ".1.3.6.1.2.1.1.5.0"
	sysLocation = ".1.3.6.1.2.1.1.6.0"
	// engineTime is how long the agent has run in seconds. sysUpTime counts hundredths in 32 bits
	// and starts again after 497 days.
	engineTime = ".1.3.6.1.6.3.10.2.1.3.0"
)

// Why a fact could not be read, as the other ways of collecting say it.
const (
	unsupported = "unsupported"
	failed      = "error"
)

// Reader reads devices over SNMP.
type Reader struct {
	// now is the clock, for the tests.
	now func() time.Time
	// Times are the waits of switching outlets; nil is those of real PDUs. Tests of the whole
	// server make them shorter.
	Times *OutletTimes
	// known is what the last full reading found of each device that is read lightly (light.go), by the
	// device's id.
	mu    sync.Mutex
	known map[int64]*memory
}

// New makes a reader.
func New() *Reader { return &Reader{now: time.Now} }

// run is one reading of one device.
type run struct {
	*client
	t   collect.SNMPTarget
	res *collect.Result
	now time.Time
	// uptime is how long the device has run, in seconds.
	uptime float64
	// enterprise is the number of the maker in sysObjectID, 0 when it gives none.
	enterprise uint32
	// ports are the device's interfaces by ifIndex, and order their indexes as the device counts.
	ports map[uint32]*port
	order []uint32
	// base is the interface of each port as the bridge numbers them (dot1dBasePort).
	base map[uint32]uint32
	// parts are the device's parts by entPhysicalIndex.
	parts map[uint32]*part
	// readings are the sensors, the standard ones and the maker's own.
	readings []reading
	// probes are the readings of the sensors in the room, those in a PDU and those of units of their own.
	probes []probe
	// memory is what is known of a device that is read lightly, and what this reading adds to it; nil for the
	// others. recalling is a short reading that goes by it, with the answers it asked for by name.
	memory    *memory
	recalling bool
	answers   map[string]gosnmp.SnmpPDU
	// passing is that a part is being read which no short reading has, so that nothing of it is remembered.
	passing bool
	// found is that a list of its maker or a definition said how it is doing.
	found bool
	// none are the places that the device has nothing under.
	none map[string]bool
	// trouble is the first table that could not be read, for the run's error.
	trouble error
}

// Read reads a device. A device that falls silent halfway gives what it said before, with the
// error; the facts it did not get to are kept as they were.
func (rd *Reader) Read(ctx context.Context, t collect.SNMPTarget) (*collect.Result, error) {
	if t.Gateway != nil && t.Gateway.Reader != nil {
		// A switch is asked some hundred questions, one after the other, and the gateway stands beside it.
		return t.Gateway.Reader.ReadSNMP(ctx, t)
	}
	c, end, err := dial(ctx, t)
	if err != nil {
		return nil, err
	}
	defer end()
	r := &run{client: c, t: t, now: rd.now(), ports: map[uint32]*port{}, res: &collect.Result{Facts: map[string]any{}, Missing: map[string]string{}}}
	if err := r.system(); err != nil {
		return nil, failure(err, c.conn)
	}
	if r.light() {
		c.gentle()
		if err := r.known(rd); err != nil {
			r.trouble = err
		}
	}
	for _, step := range r.steps() {
		if r.memory != nil && r.trouble != nil && r.t.Scope == collect.Status && !r.recalling {
			// What is known of it could not be asked for, and the rest is not tried either.
			break
		}
		if err := step(); err != nil {
			// A table that could not be read leaves the run partial. Only a device that no longer
			// answers, or no time left, ends it.
			r.trouble = cmp.Or(r.trouble, err)
			if errors.Is(err, errSilent) || ctx.Err() != nil {
				break
			}
		}
	}
	// What sensors of the room said is stored in the end, wherever they were found.
	r.setProbes()
	r.res.Raw = c.raw.Bytes()
	// What was found is kept even when some of it could not be read: the next short reading asks for the rest,
	// and a device that loses answers is not asked for everything again.
	if r.recalling && r.trouble == nil {
		r.memory.settle()
	}
	rd.remember(t, r.memory)
	if r.trouble == nil {
		return r.res, nil
	}
	r.res.Partial = true
	if errors.Is(r.trouble, errSilent) || lost(r.trouble) {
		// It answered before: it is there, and the sign-in is right.
		return r.res, collect.Errorf(collect.Timeout, "the device stopped answering before everything was read")
	}
	if errors.Is(r.trouble, errLoop) || errors.Is(r.trouble, errTooMany) {
		return r.res, &collect.Error{Class: collect.Protocol, Err: r.trouble}
	}
	return r.res, failure(r.trouble, c.conn)
}

// Knock asks a device how long it has run, once.
func (rd *Reader) Knock(ctx context.Context, t collect.SNMPTarget) error {
	if t.Community == "" && t.User == nil {
		// A user nobody has. A device that speaks version 3 says that it does not know it.
		t.User = &collect.SNMPUser{Name: "dcimsum"}
	}
	c, end, err := dial(ctx, t)
	if err != nil {
		return err
	}
	defer end()
	if _, err := c.get(sysUpTime); err != nil {
		return failure(err, c.conn)
	}
	return nil
}

// light tells whether the device is one that is read lightly.
func (r *run) light() bool {
	return slices.Contains(lightKinds, r.t.Kind) || slices.Contains(lightMakers, r.enterprise) && !slices.Contains([]string{"switch", "server", "storage"}, r.t.Kind)
}

// known gets what is known of the device for a short reading, and asks for what moves of it. A full
// reading, and a short one of a device that nothing is known of, finds it out.
func (r *run) known(rd *Reader) error {
	r.memory = rd.remembered(r.t, r.now)
	if r.t.Scope == collect.Status {
		ok, err := r.recall()
		if err != nil {
			// It is still known for the next time: finding all of it out anew is no help to a device in trouble.
			return err
		}
		if ok {
			r.recalling = true
			for _, list := range []map[string]*recalled{r.memory.columns, r.memory.values} {
				for _, c := range list {
					c.used = false
				}
			}
			r.memory.uptime = r.uptime
			return nil
		}
	}
	r.memory = newMemory(targetOf(r.t), r.now)
	r.memory.uptime = r.uptime
	return nil
}

// steps are the parts of a reading in their order: how the device is doing first, then what it is,
// and the largest tables last, so that a device cut short has told the most.
func (r *run) steps() []func() error {
	if r.memory != nil {
		plant := []func() error{r.pdu, r.ups, r.cooling, r.room, r.defined, r.others}
		if r.t.Scope == collect.Status {
			return plant
		}
		// Its one port and what is on the other end of it are read with what it is, and what only a switch has
		// is not asked.
		return append(plant, r.once(r.interfaces), r.once(r.neighbors))
	}
	often := []func() error{r.interfaces, r.traffic}
	if r.t.Scope == collect.Status {
		return append(often, r.sensors, r.pdu, r.ups, r.cooling, r.room, r.defined)
	}
	return append(often, r.inventory, r.sensors, r.pdu, r.ups, r.cooling, r.room, r.defined, r.neighbors, r.vlans, r.poe, r.macs)
}

// miss notes why a fact is not there. A table the device does not have is no trouble.
func (r *run) miss(err error, keys ...string) error {
	why := unsupported
	if err != nil {
		why = failed
	}
	for _, k := range keys {
		if _, ok := r.res.Facts[k]; !ok {
			r.res.Missing[k] = why
		}
	}
	return err
}

// system reads what every agent has. It is the first question: with no answer to it there is no
// reading at all.
func (r *run) system() error {
	got, err := r.get(sysDescr, sysObjectID, sysUpTime, sysName, sysLocation, engineTime)
	if err != nil {
		return err
	}
	if len(got) == 0 {
		return collect.Errorf(collect.Permission, "the device answers, and lets this credential see nothing")
	}
	r.uptime = float64(number(got[sysUpTime])) / 100
	if v, ok := got[engineTime]; ok {
		r.uptime = max(r.uptime, float64(number(v)))
	}
	f := r.res.Facts
	f["uptime.seconds"] = int64(r.uptime)
	if s := text(got[sysName]); s != "" {
		f["os.hostname"] = s
	}
	if s := text(got[sysDescr]); s != "" {
		f["snmp.description"] = s
	}
	if s := text(got[sysLocation]); s != "" {
		f["snmp.location"] = s
	}
	if id, _ := got[sysObjectID].Value.(string); id != "" {
		f["snmp.object_id"] = strings.TrimPrefix(id, ".")
		if ix, ok := under(".1.3.6.1.4.1", id); ok {
			r.enterprise = ix[0]
		}
	}
	return nil
}

// makers are the makers of the devices read here by their number in sysObjectID, for those that do
// not write their name into a list of parts.
var makers = map[uint32]string{
	2: "IBM", 9: "Cisco", 11: "HP", 171: "D-Link", 259: "Accton", 318: "APC", 534: "Eaton", 674: "Dell", 789: "NetApp", 890: "Zyxel",
	476: "Vertiv", 850: "Tripp Lite", 1588: "Brocade", 1718: "Server Technology", 1916: "Extreme Networks", 2011: "Huawei", 2606: "Rittal", 2636: "Juniper Networks", 3375: "F5",
	3808: "CyberPower", 3854: "AKCP",
	4526: "Netgear", 6027: "Dell", 6574: "Synology", 11863: "TP-Link", 12356: "Fortinet", 13742: "Raritan", 14988: "MikroTik",
	21239: "Vertiv", 24681: "QNAP", 25461: "Palo Alto Networks", 25506: "H3C", 30065: "Arista Networks", 33049: "Mellanox",
	41112: "Ubiquiti", 47196: "HPE Aruba", 5528: "APC", 19536: "Panduit", 29462: "Stulz", 38446: "Enlogic", 52674: "APC",
}

// number reads any of the number types SNMP has. Those that do not fit are cut to the largest.
func number(v gosnmp.SnmpPDU) int64 {
	n := gosnmp.ToBigInt(v.Value)
	if !n.IsInt64() {
		return math.MaxInt64
	}
	return n.Int64()
}

// text reads a string: what a device writes, without the zero bytes and blanks some end it with.
func text(v gosnmp.SnmpPDU) string {
	b, ok := v.Value.([]byte)
	if !ok {
		return ""
	}
	// The standard's texts have 255 characters at most; some devices go a little over that.
	if len(b) > maxText {
		b = b[:maxText]
	}
	s := strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return s
}

// mac writes a MAC address as the other ways of collecting do; empty for anything that is not one,
// and for the zeros of a port that has none.
func mac(b []byte) string {
	if len(b) != 6 || slices.Equal(b, make([]byte, 6)) {
		return ""
	}
	return net.HardwareAddr(b).String()
}

// macOf is the MAC address in the last six numbers of a row's index.
func macOf(ix []uint32) string {
	if len(ix) < 6 {
		return ""
	}
	b := make([]byte, 6)
	for i, n := range ix[len(ix)-6:] {
		if n > 255 {
			return ""
		}
		b[i] = byte(n)
	}
	return mac(b)
}

// uniq makes a name that a table has had already tell its row apart: the second is "name #2".
func uniq(seen map[string]int, name string) string {
	seen[name]++
	if n := seen[name]; n > 1 {
		return uniq(seen, fmt.Sprintf("%s #%d", name, n))
	}
	return name
}

// round keeps d decimals of a reading.
func round(v float64, d int) float64 {
	k := math.Pow10(d)
	return math.Round(v*k) / k
}

// ranges writes numbers the way switches do: 10,20-29.
func ranges(list []int64) string {
	slices.Sort(list)
	list = slices.Compact(list)
	var out []string
	for i := 0; i < len(list); {
		j := i
		for j+1 < len(list) && list[j+1] == list[j]+1 {
			j++
		}
		switch {
		case j == i:
			out = append(out, strconv.FormatInt(list[i], 10))
		case j == i+1:
			out = append(out, strconv.FormatInt(list[i], 10), strconv.FormatInt(list[j], 10))
		default:
			out = append(out, fmt.Sprintf("%d-%d", list[i], list[j]))
		}
		i = j + 1
	}
	return strings.Join(out, ",")
}

// maxText is the most of a text that is kept.
const maxText = 1024

// portSet are the ports in a PortList: eight to a byte, the first port in the highest bit. Ports
// past the most a device is read with are left out, however long the list is.
func portSet(b []byte, f func(port uint32)) {
	for i, o := range b[:min(len(b), maxPorts/8)] {
		for bit := range 8 {
			if o&(0x80>>bit) != 0 {
				f(uint32(i*8 + bit + 1))
			}
		}
	}
}

// row is a row of a table fact.
type row = map[string]any

// setRows stores a table when the device has any of it.
func (r *run) setRows(key string, rows []any) {
	if len(rows) > 0 {
		r.res.Facts[key] = rows
	}
}

// addressRow is an address of an interface for the index of addresses.
func addressRow(iface, address, mac string) model.ObservedAddress {
	return model.ObservedAddress{Interface: iface, Address: address, MAC: mac}
}
