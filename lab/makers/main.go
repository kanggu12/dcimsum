// The PDUs, UPSes, cooling units and room sensors of the makers that dcimsum has lists for, and one PDU of a
// maker that it has none for: pretend devices that answer over SNMP version 2c and version 3 from one container, each
// at a UDP port of its own (agent.Lab). They are the devices of the unit tests (internal/snmp/agent, makers.go), and
// lab/README.md lists them.
//
// With the argument "check" it asks the first of them, for Docker's health check.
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
		if err := check(agent.Lab[0].Port); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	for _, d := range agent.Lab {
		c, err := net.ListenPacket("udp", fmt.Sprintf(":%d", d.Port))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		a := &agent.Agent{
			Values:    d.Values(d.Name, d.Serial()),
			Community: os.Getenv("LAB_COMMUNITY"),
			Users: []agent.User{{
				Name: os.Getenv("LAB_USER"), Auth: "sha256", AuthPassword: os.Getenv("LAB_AUTH_PASSWORD"),
				Priv: "aes", PrivPassword: os.Getenv("LAB_PRIV_PASSWORD"),
			}},
			// A management card takes its time over an answer.
			Lag: 20 * time.Millisecond,
		}
		if d.Kind == "pdu" {
			// The outlets are switched for a community of their own.
			a.WriteCommunity = os.Getenv("LAB_WRITE_COMMUNITY")
			a.Set = (&agent.Switched{Second: time.Second, Lag: 300 * time.Millisecond}).Set
		}
		go a.Serve(c)
	}
	select {}
}

// check sends the question every agent answers in version 3 without a sign-in, who it is, and
// waits for anything to come back.
func check(port int) error {
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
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
