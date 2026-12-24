package agent

import (
	"fmt"
	"strconv"
)

// The devices of the tests and the lab. Their names, addresses and numbers are made up; the lists
// are laid out as real devices of the kind do it.

// Switch is a switch of one unit: ports 1 to n of 25 Gbps, two port channels, a management port
// and an interface of VLAN 10.
type Switch struct {
	Name   string
	Serial string
	Ports  int
	// MAC is the first three bytes of the switch's own addresses, as "02:10:01".
	MAC string
	// Learned are the addresses behind each port, by ifIndex: 12 hexadecimal digits each, in VLAN
	// 10 for even ports and 20 for odd ones.
	Learned map[int][]string
	// Neighbors are what LLDP heard at each port.
	Neighbors map[int]Neighbor
	// Seconds is how long it has run; the traffic follows from it.
	Seconds uint64
	// PoE gives power over the first four ports.
	PoE bool
}

// Neighbor is another device as LLDP names it.
type Neighbor struct {
	Name, Port, PortDescr string
	MAC                   string
	Address               [4]byte
}

// The interfaces besides the ports.
const (
	ChannelA = 1001
	ChannelB = 1002
	Mgmt     = 2001
	VLANIf   = 3010
)

// unhex reads the digits of a MAC address, with or without colons.
func unhex(s string) []byte {
	var out []byte
	var hi int
	half := false
	for _, c := range s {
		n, err := strconv.ParseUint(string(c), 16, 8)
		if err != nil {
			continue
		}
		if half {
			out = append(out, byte(hi<<4|int(n)))
		}
		hi, half = int(n), !half
	}
	return out
}

// numbers writes bytes as the last numbers of a name.
func numbers(b []byte) string {
	s := ""
	for _, c := range b {
		s += "." + strconv.Itoa(int(c))
	}
	return s
}

// portList is the bits of ports.
func portList(size int, in func(port int) bool) string {
	b := make([]byte, size)
	for p := 1; p <= size*8; p++ {
		if in(p) {
			b[(p-1)/8] |= 0x80 >> ((p - 1) % 8)
		}
	}
	return string(b)
}

// Values makes what the switch answers.
func (s *Switch) Values() *Values {
	v := NewValues()
	own := func(i int) string { return string(append(unhex(s.MAC), 0, byte(i>>8), byte(i))) }
	v.Text("1.3.6.1.2.1.1.1.0", "Example Networks EX-48Y8C, EXOS Version 7.4(2), RELEASE").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.99999.1.48")
	v.Ticks("1.3.6.1.2.1.1.3.0", s.Seconds*100).Text("1.3.6.1.2.1.1.4.0", "").Text("1.3.6.1.2.1.1.5.0", s.Name).Text("1.3.6.1.2.1.1.6.0", "Row A")
	v.Int("1.3.6.1.6.3.10.2.1.3.0", int64(s.Seconds))
	iface := func(i int, name, alias string, typ, speed, admin, oper int, changed uint64) {
		in := func(col string) string { return "1.3.6.1.2.1.2.2.1." + col + "." + strconv.Itoa(i) }
		x := func(col string) string { return "1.3.6.1.2.1.31.1.1.1." + col + "." + strconv.Itoa(i) }
		v.Int(in("1"), int64(i)).Text(in("2"), name).Int(in("3"), int64(typ)).Int(in("4"), 9216).Text(in("6"), own(i))
		v.Int(in("7"), int64(admin)).Int(in("8"), int64(oper)).Ticks(in("9"), changed)
		// As of any port faster than 4.2 Gbps, ifSpeed is at its end.
		v.Gauge(in("5"), min(uint64(speed)*1e6, 4294967295))
		v.Counter(in("13"), 0).Counter(in("14"), uint64(i%7)).Counter(in("19"), uint64(i)).Counter(in("20"), 0)
		v.Text(x("1"), name).Gauge(x("15"), uint64(speed)).Text(x("18"), alias)
		traffic := uint64(0)
		if oper == 1 {
			traffic = s.Seconds * uint64(i) * 1000
		}
		v.Counter64(x("6"), traffic).Counter64(x("10"), traffic*2)
	}
	for i := 1; i <= s.Ports; i++ {
		admin, oper, alias := 1, 2, ""
		_, heard := s.Neighbors[i]
		switch {
		case len(s.Learned[i]) > 0 || heard:
			oper, alias = 1, fmt.Sprintf("port %d", i)
		case i == s.Ports:
			// The last one is turned off.
			admin = 2
		}
		iface(i, fmt.Sprintf("Ethernet1/%d", i), alias, 6, 25000, admin, oper, 100*uint64(i))
		v.Int(fmt.Sprintf("1.3.6.1.2.1.10.7.2.1.19.%d", i), 3)
		v.Int(fmt.Sprintf("1.3.6.1.2.1.17.1.4.1.2.%d", i), int64(i))
		v.Gauge(fmt.Sprintf("1.3.6.1.2.1.17.7.1.4.5.1.1.%d", i), uint64(10+10*(i%2)))
	}
	iface(ChannelA, "Port-Channel1", "to the core", 161, 50000, 1, 1, 0)
	iface(ChannelB, "Port-Channel2", "", 161, 0, 1, 2, 0)
	iface(Mgmt, "Management0", "", 6, 1000, 1, 1, 0)
	iface(VLANIf, "Vlan10", "servers", 53, 0, 1, 1, 0)
	for n, i := range []int{ChannelA, ChannelB} {
		// The bridge has numbers of its own for the port channels.
		v.Int(fmt.Sprintf("1.3.6.1.2.1.17.1.4.1.2.%d", s.Ports+1+n), int64(i))
	}
	// The last two ports but one are the first port channel.
	for _, i := range []int{s.Ports - 2, s.Ports - 1} {
		v.Int(fmt.Sprintf("1.2.840.10006.300.43.1.2.1.1.13.%d", i), ChannelA)
	}
	v.IP("1.3.6.1.2.1.4.20.1.1.192.0.2.10", [4]byte{192, 0, 2, 10}).Int("1.3.6.1.2.1.4.20.1.2.192.0.2.10", Mgmt).IP("1.3.6.1.2.1.4.20.1.3.192.0.2.10", [4]byte{255, 255, 255, 0})
	v.IP("1.3.6.1.2.1.4.20.1.1.198.51.100.1", [4]byte{198, 51, 100, 1}).Int("1.3.6.1.2.1.4.20.1.2.198.51.100.1", VLANIf).IP("1.3.6.1.2.1.4.20.1.3.198.51.100.1", [4]byte{255, 255, 255, 128})

	// VLANs: every port is in one without a tag, and the port channel carries both.
	size := (s.Ports + 9) / 8
	for _, id := range []int{10, 20} {
		in := func(tagged bool) string {
			return portList(size, func(p int) bool {
				return p <= s.Ports && 10+10*(p%2) == id || tagged && p == s.Ports+1
			})
		}
		v.Gauge(fmt.Sprintf("1.3.6.1.2.1.17.7.1.4.2.1.3.0.%d", id), uint64(id))
		v.Text(fmt.Sprintf("1.3.6.1.2.1.17.7.1.4.2.1.4.0.%d", id), in(true)).Text(fmt.Sprintf("1.3.6.1.2.1.17.7.1.4.2.1.5.0.%d", id), in(false))
		v.Text(fmt.Sprintf("1.3.6.1.2.1.17.7.1.4.3.1.1.%d", id), map[int]string{10: "servers", 20: "storage"}[id])
	}
	for i, list := range s.Learned {
		port := i
		if i == ChannelA {
			port = s.Ports + 1
		}
		for _, m := range list {
			v.Int(fmt.Sprintf("1.3.6.1.2.1.17.7.1.2.2.1.2.%d%s", 10+10*(i%2), numbers(unhex(m))), int64(port))
		}
	}

	// LLDP numbers the ports as it likes; here from 101.
	for i := 1; i <= s.Ports; i++ {
		v.Int(fmt.Sprintf("1.0.8802.1.1.2.1.3.7.1.2.%d", 100+i), 5).Text(fmt.Sprintf("1.0.8802.1.1.2.1.3.7.1.3.%d", 100+i), fmt.Sprintf("Ethernet1/%d", i))
	}
	for i, n := range s.Neighbors {
		at := fmt.Sprintf("0.%d.1", 100+i)
		rem := func(col int) string { return fmt.Sprintf("1.0.8802.1.1.2.1.4.1.1.%d.%s", col, at) }
		v.Int(rem(4), 4).Text(rem(5), string(unhex(n.MAC))).Int(rem(6), 5).Text(rem(7), n.Port).Text(rem(8), n.PortDescr).Text(rem(9), n.Name).Text(rem(10), "Example OS")
		if n.Address != [4]byte{} {
			v.Int("1.0.8802.1.1.2.1.4.2.1.3."+at+".1.4"+numbers(n.Address[:]), 2)
		}
	}

	// The parts: the chassis, two power supplies, a fan and a transceiver, with their sensors.
	part := func(i, in, class int, name, model, serial, software string) {
		e := func(col int) string { return fmt.Sprintf("1.3.6.1.2.1.47.1.1.1.1.%d.%d", col, i) }
		v.Text(e(2), name).Int(e(4), int64(in)).Int(e(5), int64(class)).Text(e(7), name).Text(e(9), "").Text(e(10), software).Text(e(11), serial).Text(e(12), "Example Networks").Text(e(13), model)
	}
	part(1, 0, 3, "Chassis", "EX-48Y8C", s.Serial, "7.4(2)")
	part(2, 1, 6, "PowerSupply1", "PS-650", s.Serial+"P1", "")
	part(3, 1, 6, "PowerSupply2", "PS-650", s.Serial+"P2", "")
	part(4, 1, 7, "Fan1", "", "", "")
	part(10, 1, 8, "Inlet Temp", "", "", "")
	part(11, 4, 8, "Speed", "", "", "")
	part(12, 2, 8, "Output Power", "", "", "")
	part(13, 1, 8, "Ethernet1/1 Rx Power", "", "", "")
	part(14, 1, 8, "Spare Temp", "", "", "")
	sensor := func(i, typ, scale, digits, value, oper int, unit string) {
		e := func(col int) string { return fmt.Sprintf("1.3.6.1.2.1.99.1.1.1.%d.%d", col, i) }
		v.Int(e(1), int64(typ)).Int(e(2), int64(scale)).Int(e(3), int64(digits)).Int(e(4), int64(value)).Int(e(5), int64(oper)).Text(e(6), unit)
	}
	sensor(10, 8, 9, 1, 243, 1, "celsius")
	sensor(11, 10, 9, 0, 7200, 1, "rpm")
	sensor(12, 6, 8, 0, 184500, 1, "W")
	sensor(13, 1, 9, 2, -312, 1, "dBm")
	sensor(14, 8, 9, 1, 0, 2, "celsius")

	if s.PoE {
		for i := 1; i <= 4; i++ {
			v.Int(fmt.Sprintf("1.3.6.1.2.1.105.1.1.1.6.1.%d", i), int64(map[bool]int{true: 3, false: 2}[i < 3])).Int(fmt.Sprintf("1.3.6.1.2.1.105.1.1.1.10.1.%d", i), 5)
		}
		v.Gauge("1.3.6.1.2.1.105.1.3.1.1.2.1", 370).Gauge("1.3.6.1.2.1.105.1.3.1.1.4.1", 31)
	}
	return v
}

// APC is a rack PDU of three phases with eight outlets, as APC's newer units answer.
func APC(name, serial string, watts, tenthAmps int64) *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "APC Web/SNMP Management Card (MB:v4.1.0 PF:v7.1.2 PN:apc_hw21_aos_712.bin MN:AP8853)").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.318.1.3.4.6")
	v.Ticks("1.3.6.1.2.1.1.3.0", 864000*100).Text("1.3.6.1.2.1.1.5.0", name).Text("1.3.6.1.2.1.1.6.0", "Rack 1")
	v.Int("1.3.6.1.2.1.2.2.1.1.1", 1).Text("1.3.6.1.2.1.2.2.1.2.1", "eth0").Int("1.3.6.1.2.1.2.2.1.3.1", 6).Text("1.3.6.1.2.1.2.2.1.6.1", "\x02\x20\x01\x00\x00\x01").Int("1.3.6.1.2.1.2.2.1.7.1", 1).Int("1.3.6.1.2.1.2.2.1.8.1", 1)
	a := func(s string, col, i int) string { return fmt.Sprintf("1.3.6.1.4.1.318.1.1.26.%s.%d.%d", s, col, i) }
	v.Int(a("2.2.1", 2, 1), 1).Text(a("2.2.1", 3, 1), name).Text(a("2.2.1", 6, 1), "v7.1.2").Text(a("2.2.1", 8, 1), "AP8853").Text(a("2.2.1", 9, 1), serial)
	v.Int(a("4.3.1", 2, 1), 1).Int(a("4.3.1", 4, 1), 2).Int(a("4.3.1", 5, 1), watts/10)
	// What it may carry: 16 A a phase and 8.6 kW, and 10 A a bank.
	v.Int(a("4.2.1", 2, 1), 1).Int(a("4.2.1", 12, 1), 16).Int(a("4.2.1", 13, 1), 86)
	for p := 1; p <= 3; p++ {
		state := int64(2)
		if p == 3 {
			state = 3
		}
		v.Int(a("6.3.1", 2, p), 1).Int(a("6.3.1", 3, p), int64(p)).Int(a("6.3.1", 4, p), state).Int(a("6.3.1", 5, p), tenthAmps+int64(p)).Int(a("6.3.1", 6, p), 230)
	}
	for b := 1; b <= 2; b++ {
		v.Int(a("8.3.1", 2, b), 1).Int(a("8.3.1", 3, b), int64(b)).Int(a("8.3.1", 4, b), 1).Int(a("8.3.1", 5, b), tenthAmps/2)
		v.Int(a("8.2.1", 2, b), 1).Int(a("8.2.1", 3, b), int64(b)).Int(a("8.2.1", 5, b), 10)
	}
	for o := 1; o <= 8; o++ {
		state := int64(2)
		if o == 8 {
			state = 1
		}
		v.Int(a("9.2.3.1", 2, o), 1).Text(a("9.2.3.1", 3, o), fmt.Sprintf("Outlet %d", o)).Int(a("9.2.3.1", 4, o), int64(o)).Int(a("9.2.3.1", 5, o), state)
		v.Int(a("9.4.3.1", 2, o), 1).Text(a("9.4.3.1", 3, o), fmt.Sprintf("Outlet %d", o)).Int(a("9.4.3.1", 4, o), int64(o)).Int(a("9.4.3.1", 6, o), int64(o-1)*5).Int(a("9.4.3.1", 7, o), int64(o-1)*110)
	}
	// One probe, and an empty socket.
	v.Text(a("10.2.2.1", 3, 1), "Cold aisle").Int(a("10.2.2.1", 6, 1), 2).Int(a("10.2.2.1", 8, 1), 231).Int(a("10.2.2.1", 9, 1), 4).Int(a("10.2.2.1", 10, 1), 41).Int(a("10.2.2.1", 11, 1), 4)
	v.Text(a("10.2.2.1", 3, 2), "").Int(a("10.2.2.1", 6, 2), 1).Int(a("10.2.2.1", 8, 2), -1).Int(a("10.2.2.1", 9, 2), 1).Int(a("10.2.2.1", 10, 2), -1).Int(a("10.2.2.1", 11, 2), 1)
	return v
}

// OldAPC is an APC PDU from before rPDU2: two banks, and outlets that are switched and not
// measured.
func OldAPC(name, serial string) *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "APC Web/SNMP Management Card").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.318.1.3.4.5").Ticks("1.3.6.1.2.1.1.3.0", 360000).Text("1.3.6.1.2.1.1.5.0", name)
	p := "1.3.6.1.4.1.318.1.1.12."
	v.Text(p+"1.1.0", name).Text(p+"1.3.0", "v3.7.3").Text(p+"1.5.0", "AP7922").Text(p+"1.6.0", serial).Int(p+"1.8.0", 16).Int(p+"1.16.0", 1840)
	for i, r := range [][4]int64{{82, 1, 1, 0}, {41, 1, 1, 1}, {124, 3, 1, 2}} {
		for c, n := range r {
			v.Gauge(fmt.Sprintf("%s2.3.1.1.%d.%d", p, c+2, i+1), uint64(n))
		}
	}
	for o := 1; o <= 2; o++ {
		v.Text(fmt.Sprintf("%s3.5.1.1.2.%d", p, o), "srv-"+strconv.Itoa(o)).Int(fmt.Sprintf("%s3.5.1.1.4.%d", p, o), int64(o)).Gauge(fmt.Sprintf("%s3.5.1.1.7.%d", p, o), 0)
	}
	return v
}

// Raritan is a PDU with Raritan's list: one inlet of three phases, two breakers, four outlets that
// are measured and switched, and two probes.
func Raritan(name, serial string) *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "Raritan PX3-5902V").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.13742.6").Ticks("1.3.6.1.2.1.1.3.0", 864000*100).Text("1.3.6.1.2.1.1.5.0", name)
	r := "1.3.6.1.4.1.13742.6."
	v.Text(r+"3.2.1.1.2.1", "Raritan").Text(r+"3.2.1.1.3.1", "PX3-5902V").Text(r+"3.2.1.1.4.1", serial).Text(r+"3.2.3.1.6.1.1.1", "4.2.0.5-50274")
	// read is one reading: the settings' decimals, and the measurement's state and value.
	read := func(settings, measured, at string, kind, digits, state, value int64) {
		i := fmt.Sprintf(".%s.%d", at, kind)
		v.Gauge(r+settings+".7"+i, uint64(digits)).Int(r+measured+".2"+i, 1).Int(r+measured+".3"+i, state).Gauge(r+measured+".4"+i, uint64(value))
	}
	v.Text(r+"3.3.3.1.7.1.1", "32A")
	read("3.3.4.1", "5.2.3.1", "1.1", 5, 0, 4, 4310)
	read("3.3.4.1", "5.2.3.1", "1.1", 1, 3, 4, 7402)
	// The energy is there too, and is not read.
	read("3.3.4.1", "5.2.3.1", "1.1", 8, 0, 4, 991234)
	for p := int64(1); p <= 3; p++ {
		at := fmt.Sprintf("1.1.%d", p)
		read("3.3.6.1", "5.2.4.1", at, 1, 3, 4, 6000+p*100)
		read("3.3.6.1", "5.2.4.1", at, 4, 0, 4, 231)
	}
	for b := int64(1); b <= 2; b++ {
		v.Text(fmt.Sprintf("%s3.4.3.1.2.1.%d", r, b), fmt.Sprintf("C%d", b)).Text(fmt.Sprintf("%s3.4.3.1.5.1.%d", r, b), "20A")
		read("3.4.4.1", "5.3.3.1", fmt.Sprintf("1.%d", b), 1, 3, 3+b, 7000+b*6000)
	}
	for o := int64(1); o <= 4; o++ {
		v.Text(fmt.Sprintf("%s3.5.3.1.2.1.%d", r, o), strconv.FormatInt(o, 10)).Text(fmt.Sprintf("%s3.5.3.1.3.1.%d", r, o), "")
		v.Int(fmt.Sprintf("%s4.1.2.1.3.1.%d", r, o), 7+o/4)
		read("3.5.4.1", "5.4.3.1", fmt.Sprintf("1.%d", o), 1, 3, 4, 500*o)
		read("3.5.4.1", "5.4.3.1", fmt.Sprintf("1.%d", o), 5, 0, 4, 115*o)
	}
	probe := func(i, kind, digits, state, value int64, name string) {
		v.Int(fmt.Sprintf("%s3.6.3.1.2.1.%d", r, i), kind).Text(fmt.Sprintf("%s3.6.3.1.4.1.%d", r, i), name).Gauge(fmt.Sprintf("%s3.6.3.1.17.1.%d", r, i), uint64(digits))
		v.Int(fmt.Sprintf("%s5.5.3.1.3.1.%d", r, i), state).Int(fmt.Sprintf("%s5.5.3.1.4.1.%d", r, i), value)
	}
	probe(1, 10, 1, 5, 284, "Hot aisle")
	probe(2, 17, 0, 10, 0, "Floor")
	probe(3, 11, 0, -1, 0, "Unplugged")
	return v
}

// PlainPDU is a PDU that only the standard lists know: the whole unit's power, and that of two
// breakers in it.
func PlainPDU(name string) *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "Example rack PDU").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.99999.7").Ticks("1.3.6.1.2.1.1.3.0", 8640000).Text("1.3.6.1.2.1.1.5.0", name)
	for i, p := range []struct {
		in, class int64
		name      string
		typ       int64
		value     int64
	}{
		{0, 3, "PDU", 0, 0}, {1, 9, "Breaker A", 0, 0}, {1, 9, "Breaker B", 0, 0},
		{1, 8, "Total power", 6, 2120}, {1, 8, "Total current", 5, 93}, {2, 8, "Power", 6, 1200}, {3, 8, "Power", 6, 920},
	} {
		n := i + 1
		e := func(col int) string { return fmt.Sprintf("1.3.6.1.2.1.47.1.1.1.1.%d.%d", col, n) }
		v.Text(e(2), p.name).Int(e(4), p.in).Int(e(5), p.class).Text(e(7), p.name).Text(e(13), "").Text(e(12), "Example Power")
		if p.typ > 0 {
			s := func(col int) string { return fmt.Sprintf("1.3.6.1.2.1.99.1.1.1.%d.%d", col, n) }
			digits := int64(0)
			if p.typ == 5 {
				digits = 1
			}
			v.Int(s(1), p.typ).Int(s(2), 9).Int(s(3), digits).Int(s(4), p.value).Int(s(5), 1)
		}
	}
	return v
}
