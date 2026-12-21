// The SNMP side of the lab: a pretend switch or PDU that answers from its memory, over version 2c
// and version 3. It is the device of the unit tests (internal/snmp/agent) with a port to ask at.
//
// LAB_DEVICE says which of the two it is. With the argument "check" it asks the one that runs in
// the same container, for Docker's health check.
package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check" {
		if err := check(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	name := os.Getenv("LAB_DEVICE")
	var values *agent.Values
	switch name {
	case "sw1":
		// Two devices behind ports of their own, by their addresses, and one that LLDP names.
		values = (&agent.Switch{
			Name: name, Serial: "LSX24000301", Ports: 24, MAC: "02:10:01", Seconds: 900_000, PoE: true,
			Learned:   map[int][]string{1: {"020000000101"}, 2: {"020000000102"}},
			Neighbors: map[int]agent.Neighbor{3: {Name: "cn03", Port: "02:00:00:00:01:03", PortDescr: "eth0", MAC: "020000000103", Address: [4]byte{192, 0, 2, 13}}},
		}).Values()
	case "pdu1":
		values = agent.APC(name, "LSX24000302", 1840, 27)
	default:
		fmt.Fprintf(os.Stderr, "LAB_DEVICE is %q, not sw1 or pdu1\n", name)
		os.Exit(2)
	}
	c, err := net.ListenPacket("udp", ":161")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a := &agent.Agent{
		Values:    values,
		Community: os.Getenv("LAB_COMMUNITY"),
		Users: []agent.User{{
			Name: os.Getenv("LAB_USER"), Auth: "sha256", AuthPassword: os.Getenv("LAB_AUTH_PASSWORD"),
			Priv: "aes", PrivPassword: os.Getenv("LAB_PRIV_PASSWORD"),
		}},
	}
	// The PDU switches its outlets for a community and a user of their own, as a real one is set
	// up: the read ones get noAccess.
	if w := os.Getenv("LAB_WRITE_COMMUNITY"); w != "" && name == "pdu1" {
		a.WriteCommunity = w
		a.Users = append(a.Users, agent.User{
			Name: os.Getenv("LAB_WRITE_USER"), Auth: "sha256", AuthPassword: os.Getenv("LAB_WRITE_AUTH_PASSWORD"),
			Priv: "aes", PrivPassword: os.Getenv("LAB_WRITE_PRIV_PASSWORD"), Write: true,
		})
		a.Set = (&agent.Switched{Second: time.Second, Lag: 300 * time.Millisecond}).Set
	}
	a.Serve(c)
}

// check sends the question every agent answers in version 3 without a sign-in, who it is, and
// waits for anything to come back.
func check() error {
	c, err := net.Dial("udp", "127.0.0.1:161")
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	// An SNMPv3 message with an empty engine and an empty user, asking for nothing (RFC 3414, 4).
	ask := []byte{
		0x30, 0x3e, 0x02, 0x01, 0x03,
		0x30, 0x11, 0x02, 0x04, 0x01, 0x02, 0x03, 0x04, 0x02, 0x03, 0x00, 0xff, 0xe3, 0x04, 0x01, 0x04, 0x02, 0x01, 0x03,
		0x04, 0x10, 0x30, 0x0e, 0x04, 0x00, 0x02, 0x01, 0x00, 0x02, 0x01, 0x00, 0x04, 0x00, 0x04, 0x00, 0x04, 0x00,
		0x30, 0x14, 0x04, 0x00, 0x04, 0x00, 0xa0, 0x0e, 0x02, 0x04, 0x01, 0x02, 0x03, 0x04, 0x02, 0x01, 0x00, 0x02, 0x01, 0x00, 0x30, 0x00,
	}
	if _, err := c.Write(ask); err != nil {
		return err
	}
	_, err = c.Read(make([]byte, 1500))
	return err
}
