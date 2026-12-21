// The UPS and the cooling unit of the lab: a pretend UPS that answers UPS-MIB and a pretend APC
// in-row cooling unit, over SNMP version 2c and version 3. They are the devices of the unit tests
// (internal/snmp/agent, plant.go) with a port to ask at, in a program of their own beside the
// switch and the PDU of lab/snmp.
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
	case "ups1":
		// On the utility, its battery full, carrying 12 kW on each of its three lines.
		values = agent.UPS{Name: name, Charge: 100, Minutes: 38, Watts: 12000}.Values()
	case "cooling1":
		// Running, dry, with one alarm waiting for someone.
		values = agent.InRow{Name: name, Serial: "LSX24000303", Alarms: []string{"Air filter clogged"}}.Values()
	default:
		fmt.Fprintf(os.Stderr, "LAB_DEVICE is %q, not ups1 or cooling1\n", name)
		os.Exit(2)
	}
	c, err := net.ListenPacket("udp", ":161")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	(&agent.Agent{
		Values:    values,
		Community: os.Getenv("LAB_COMMUNITY"),
		Users: []agent.User{{
			Name: os.Getenv("LAB_USER"), Auth: "sha256", AuthPassword: os.Getenv("LAB_AUTH_PASSWORD"),
			Priv: "aes", PrivPassword: os.Getenv("LAB_PRIV_PASSWORD"),
		}},
	}).Serve(c)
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
