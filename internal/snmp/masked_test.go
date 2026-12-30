package snmp

import (
	"encoding/hex"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/masking/maskingtest"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// private are the facts of a device read over SNMP that are of that device and not of its kind.
var private = []string{
	"os.hostname", "system.serial", "snmp.location", "bmc.ip", "bmc.mac",
	"serial", "mac", "chassis_id", "system_name", "mgmt_address", "addresses", "port_id", "port_description", "address",
	// What people call the things on a PDU and in a room.
	"pdu.outlets.name", "switch.vlans.name", "switch.ports.description",
}

// answers makes a pretend device out of what the raw output of another says.
func answers(t *testing.T, raw string) *agent.Values {
	t.Helper()
	v := agent.NewValues()
	for _, l := range strings.Split(strings.TrimSpace(raw), "\n") {
		name, rest, ok := strings.Cut(strings.TrimPrefix(l, "."), " = ")
		kind, value, _ := strings.Cut(rest, ": ")
		if !ok {
			t.Fatalf("no object: %q", l)
		}
		n, _ := strconv.ParseInt(value, 10, 64)
		switch strings.TrimSuffix(kind, ":") {
		case "OctetString":
			if s, err := strconv.Unquote(value); err == nil {
				v.Text(name, s)
				continue
			}
			b, err := hex.DecodeString(strings.ReplaceAll(value, " ", ""))
			if err != nil {
				t.Fatalf("%q: %v", l, err)
			}
			v.Text(name, string(b))
		case "Integer":
			v.Int(name, n)
		case "Gauge32":
			v.Gauge(name, uint64(n))
		case "Counter32":
			v.Counter(name, uint64(n))
		case "Counter64":
			v.Counter64(name, uint64(n))
		case "TimeTicks":
			v.Ticks(name, uint64(n))
		case "ObjectIdentifier":
			v.OID(name, strings.TrimPrefix(value, "."))
		case "IPAddress":
			v.IP(name, netip.MustParseAddr(value).As4())
		case "EndOfMibView", "NoSuchObject", "NoSuchInstance":
		default:
			t.Fatalf("no such type: %q", l)
		}
	}
	return v
}

// A device that gives the masked answers is read as the one that gave them.
func TestMaskedAnswersReadTheSame(t *testing.T) {
	check := func(name, kind string, values *agent.Values, more ...string) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before, err := read(t, recorded(t, kind, values, nil))
			if err != nil {
				t.Fatal(err)
			}
			masked, said := maskingtest.Mask(masking.SNMP, before.Raw, before.Facts)
			after, err := read(t, recorded(t, kind, answers(t, masked), nil))
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range maskingtest.Differences(before.Facts, after.Facts, append(more, private...)...) {
				t.Error(d)
			}
			// What the file says was read is what is read of the file.
			for _, d := range maskingtest.Differences(said, after.Facts) {
				t.Errorf("facts and answer: %s", d)
			}
			for _, l := range maskingtest.Left(before.Facts, masked, append(more, private...)...) {
				t.Errorf("still there: %s", l)
			}
			if t.Failed() && os.Getenv("SHOW") != "" {
				t.Log(masked)
			}
		})
	}
	for _, d := range makerDevices {
		check(d.name, d.kind, d.values())
	}
	check("APC PDU", "pdu", agent.APC("pdu-a", "ZA1234567890", 1840, 27))
	check("old APC PDU", "pdu", agent.OldAPC("pdu-b", "ZA0987654321"))
	check("Raritan PDU", "pdu", agent.Raritan("pdu-c", "PX3000001"))
	check("plain PDU", "pdu", agent.PlainPDU("pdu-d"))
	check("switch", "switch", (&agent.Switch{Name: "leaf-01", Serial: "EXL0001", Ports: 8, MAC: "02:10:01", Seconds: 900_000, Learned: map[int][]string{1: {"020000000101"}, 2: {"0c42a1b2c3d4", "0c42a1b2c3d5"}}}).Values())
}
