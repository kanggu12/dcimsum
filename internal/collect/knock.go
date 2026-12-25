package collect

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/store"
)

// How a connection came out. They are finer than the classes of a failed run, because what a
// person does next differs: a refused port is a service that is off, no answer is a machine, a
// cable or a firewall.
const (
	KnockOpen = "open"
	// KnockRefused: the machine is there and nothing listens on the port.
	KnockRefused = "refused"
	// KnockNoAnswer: nothing came back in time.
	KnockNoAnswer = "no_answer"
	// KnockNoRoute: the network on the way says that the address cannot be reached.
	KnockNoRoute = "no_route"
	// KnockNoName: the name has no address.
	KnockNoName = "no_name"
	// KnockJumpHost: a host on the way failed, so the device was not tried.
	KnockJumpHost = "jump_host"
	// KnockNoWay: IPMI and SNMP are UDP, which no SSH host forwards.
	KnockNoWay = NoUDP
	// KnockGatewayOffline: the way begins at a gateway that is not connected. KnockGatewayRefused: it is, and does not go
	// to the address. KnockGatewayItself: that is the address of its own machine.
	KnockGatewayOffline = GatewayOffline
	KnockGatewayRefused = GatewayRefused
	KnockGatewayItself  = GatewayItself
)

// knockTime is how long one connection may take. A jump host has to be signed in to first.
const (
	knockTime        = 5 * time.Second
	knockThroughTime = 20 * time.Second
)

// Way is one way into a BMC: a protocol and where it listens.
type Way struct {
	Source  string
	Network string
	Host    string
	Port    int
}

// WayFinder is what a BMCReader may also do: say where each protocol of a recorded BMC address
// listens, best first.
type WayFinder interface {
	Ways(address, protocol string) ([]Way, error)
}

// ConnCheck is one connection tried to a device.
type ConnCheck struct {
	Source  string   `json:"source" enum:"ssh,redfish,ipmi,snmp" doc:"What the connection is for."`
	Address string   `json:"address" doc:"The address and port tried."`
	Gateway string   `json:"gateway" doc:"The gateway it was opened from, or would have been, empty for this server. A name was looked up there."`
	Via     []string `json:"via" nullable:"false" doc:"The jump hosts it went through, in order."`
	State   string   `json:"state" enum:"open,refused,no_answer,no_route,no_name,jump_host,udp_through_jump_host,gateway_offline,gateway_refused,gateway_itself" doc:"How it came out."`
	TookMS  int64    `json:"took_ms" doc:"How long it took, in milliseconds."`
	Says    string   `json:"says,omitempty" doc:"What an SSH server calls itself."`
	Detail  string   `json:"detail,omitempty" doc:"The failure in the words of the system or the jump host."`
}

// Knock opens a connection on every way a device is collected from and closes it again, without
// signing in to the device. It says whether the network is the reason why collection fails. The
// jump hosts are the ones collection uses, so they are signed in to; a refusal there counts
// like any other, so that asking again and again cannot lock an account.
func (m *Manager) Knock(ctx context.Context, id int64) ([]ConnCheck, error) {
	// The device, the jump hosts it is behind and its SNMP credential are read at one moment, as
	// those of a run are.
	var d *model.Device
	paths := map[int64]*route{}
	var snmp way
	err := m.atOnce(ctx, func(q store.Querier) (err error) {
		if d, err = m.store.GetDevice(ctx, q, id); err != nil || d.ReachUnconfirmed {
			return err
		}
		for _, p := range []*int64{d.AccessPathID, d.BMCAccessPathID} {
			if p != nil && paths[*p] == nil {
				r := &route{}
				r.Path, r.credentials, r.err = m.path(ctx, q, *p)
				paths[*p] = r
			}
		}
		if hasWay(d, SourceSNMP) {
			snmp.snmp, snmp.snmpCredential, snmp.err = m.resolveSNMP(ctx, q, d)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	snmp.d = d
	if m.standin != nil && m.standin.Covers(ctx, d) {
		return m.knockStandin(d), nil
	}
	if d.ReachUnconfirmed {
		// Someone who is not an admin named these addresses: nothing is sent there yet.
		return nil, Errorf(ReachUnconfirmed, "an admin has not confirmed how %s is reached", d.Name)
	}
	type door struct {
		Way
		path *int64
		// own is an address that is reached from where the path begins, without its hosts.
		own bool
	}
	var doors []door
	if d.HostIP != nil && strings.TrimSpace(*d.HostIP) != "" {
		port := int(d.SSHPort)
		if port == 0 {
			port = 22
		}
		doors = append(doors, door{Way{Source: SourceSSH, Network: "tcp", Host: strings.TrimSpace(*d.HostIP), Port: port}, d.AccessPathID, false})
	}
	if finder, ok := m.bmc.(WayFinder); ok && d.BMCAddress != nil && strings.TrimSpace(*d.BMCAddress) != "" && d.BMCProtocol != "none" {
		ways, err := finder.Ways(strings.TrimSpace(*d.BMCAddress), d.BMCProtocol)
		if err != nil {
			return nil, &Error{Class: NotConfigured, Detail: err.Error()}
		}
		for _, w := range ways {
			doors = append(doors, door{w, d.BMCAccessPathID, false})
		}
	}
	if hasWay(d, SourceSNMP) && m.snmp != nil {
		host, port, ok := store.SNMPEndpoint(snmpAddress(d))
		if !ok {
			return nil, Errorf(NotConfigured, "the SNMP address of %s is not an address", d.Name)
		}
		w := Way{Source: SourceSNMP, Network: "udp", Host: host, Port: port}
		doors = append(doors, door{w, d.AccessPathID, d.SNMPAddress != nil && strings.TrimSpace(*d.SNMPAddress) != ""})
	}
	if len(doors) == 0 {
		return nil, Errorf(NotConfigured, "%s has no address to connect to", d.Name)
	}
	// All at once: each waits for an answer that may never come.
	out := make([]ConnCheck, len(doors))
	var wg sync.WaitGroup
	for i, w := range doors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var r *route
			if w.path != nil {
				r = paths[*w.path]
			}
			var g *Gateway
			if r != nil {
				g = r.Gateway
			}
			lost := g.Noted()
			// SNMP goes from where the way begins, unless the hosts after that are in between.
			if w.Source == SourceSNMP && (r == nil || w.own || r.err == nil && len(r.Hops) == 0) {
				out[i] = m.knockSNMP(ctx, &snmp, w.Way, r)
			} else {
				out[i] = m.knock(ctx, d.ID, w.Way, r)
			}
			switch out[i].State {
			case KnockNoAnswer, KnockNoRoute, KnockJumpHost:
				// Until a gateway is known to be gone, what is behind it does not answer.
				if lost() {
					out[i].State, out[i].Detail = KnockGatewayOffline, "the connection to the gateway "+g.Name+" was lost"
				}
			}
		}()
	}
	wg.Wait()
	return out, nil
}

// route is an access path as it was read: its gateway and its hosts with their credentials, or why it has none.
type route struct {
	Path
	credentials []int64
	err         error
}

// knock tries one way, through the access path's hosts when there is one.
func (m *Manager) knock(ctx context.Context, device int64, w Way, path *route) (c ConnCheck) {
	c = ConnCheck{Source: w.Source, Address: net.JoinHostPort(w.Host, strconv.Itoa(w.Port)), Via: []string{}}
	start := time.Now()
	defer func() { c.TookMS = time.Since(start).Milliseconds() }()
	limit := knockTime
	dial := outbound.Any(&net.Dialer{}).DialContext
	if path != nil {
		hops, err := path.Hops, path.err
		if path.Gateway != nil {
			c.Gateway = path.Gateway.Name
		}
		for _, h := range hops {
			c.Via = append(c.Via, h.Address)
		}
		if err != nil {
			c.State, c.Detail = knockWay(err)
			return c
		}
		if len(hops) == 0 {
			dial, limit = path.Gateway.Dial, knockThroughTime
		} else if w.Network == "udp" {
			c.State = KnockNoWay
			return c
		}
	}
	if path != nil && len(path.Hops) > 0 {
		creds := path.credentials
		tun, ok := m.ssh.(Tunneler)
		if !ok {
			c.State, c.Detail = KnockJumpHost, "this server has no SSH side to go through jump hosts"
			return c
		}
		if m.isPaused(device, creds[0], creds[1:]) {
			c.State, c.Detail = KnockJumpHost, "a jump host refused its credential too often; collect once by hand to try it again"
			return c
		}
		through := tun.Dialer(path.Path, m.keys)
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := through(ctx, network, address)
			// Only a refusal is counted. A door that opens says nothing about the device's own
			// credential, so it clears nothing either.
			m.countAuth(device, err, false, creds[0], creds)
			return conn, err
		}
		limit = knockThroughTime
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := dial(ctx, w.Network, c.Address)
	if err != nil {
		c.State, c.Detail = knockFailure(err)
		return c
	}
	defer conn.Close()
	// A jump host's connections have no deadlines of their own, so closing is what ends a read.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c.State = KnockOpen
	switch {
	case w.Network == "udp":
		// UDP has no connection: only an answer shows that something is there.
		if err := askIPMI(ctx, conn); err != nil {
			c.State, c.Detail = knockFailure(err)
		}
	case w.Source == SourceSSH:
		c.Says = sshGreeting(ctx, conn)
	}
	return c
}

// knockSNMP asks a device one thing over SNMP. An agent does not answer a community it does not
// know, so the question is asked with the device's own credential; without one it is what version 3
// tells anybody.
func (m *Manager) knockSNMP(ctx context.Context, snmp *way, w Way, path *route) (c ConnCheck) {
	d, t, cred, err := snmp.d, snmp.snmp, snmp.snmpCredential, snmp.err
	c = ConnCheck{Source: w.Source, Address: net.JoinHostPort(w.Host, strconv.Itoa(w.Port)), Via: []string{}, State: KnockOpen}
	start := time.Now()
	defer func() { c.TookMS = time.Since(start).Milliseconds() }()
	var from *Gateway
	if path != nil {
		if from = path.Gateway; from != nil {
			c.Gateway = from.Name
		}
		if ClassOf(path.err) == GatewayOffline {
			c.State, c.Detail = knockWay(path.err)
			return c
		}
	}
	if err != nil || m.isPaused(d.ID, cred, nil) {
		t = SNMPTarget{DeviceID: d.ID, Name: d.Name, Address: w.Host, Port: w.Port, Gateway: from}
	}
	ctx, cancel := context.WithTimeout(ctx, knockTime)
	defer cancel()
	err = m.guard(d.ID, func() error { return m.snmp.Knock(ctx, t) })
	var dns *net.DNSError
	switch {
	case err == nil:
	case ClassOf(err) == AuthFailed, ClassOf(err) == Permission:
		// Something answered and said no: the way there is open. The refusal counts as one of a
		// collection does.
		c.Detail = err.Error()
		if t.User != nil || t.Community != "" {
			m.countAuth(d.ID, err, false, cred, nil)
		}
	case errors.As(err, &dns):
		c.State, c.Detail = KnockNoName, err.Error()
	case errors.Is(err, syscall.ECONNREFUSED):
		c.State = KnockRefused
	case ClassOf(err) == GatewayOffline, NotAllowed(ClassOf(err)):
		c.State, c.Detail = knockWay(err)
	case ClassOf(err) == Unreachable, ClassOf(err) == Timeout:
		c.State = KnockNoAnswer
	default:
		c.State, c.Detail = KnockNoRoute, err.Error()
	}
	return c
}

// knockWay says of a way that could not be begun where it stopped.
func knockWay(err error) (string, string) {
	if class := ClassOf(err); class == GatewayOffline || NotAllowed(class) {
		// The states have the names of the classes.
		return class, err.Error()
	}
	return KnockJumpHost, err.Error()
}

// knockFailure says how a connection failed, and the failure in its own words.
func knockFailure(err error) (string, string) {
	var hop *HopError
	var class *Error
	var dns *net.DNSError
	var open *ssh.OpenChannelError
	detail := err.Error()
	switch {
	case ClassOf(err) == GatewayOffline, NotAllowed(ClassOf(err)):
		return knockWay(err)
	case errors.As(err, &hop):
		return KnockJumpHost, detail
	case errors.As(err, &open):
		// The last jump host's sshd puts the reason in words only.
		switch words := strings.ToLower(open.Message); {
		case strings.Contains(words, "refused"):
			return KnockRefused, open.Message
		case strings.Contains(words, "timed out"):
			return KnockNoAnswer, open.Message
		case strings.Contains(words, "resolv"), strings.Contains(words, "name or service"):
			return KnockNoName, open.Message
		case open.Reason == ssh.Prohibited:
			return KnockJumpHost, open.Message
		}
		return KnockNoRoute, open.Message
	case errors.As(err, &dns):
		return KnockNoName, detail
	case errors.Is(err, syscall.ECONNREFUSED):
		return KnockRefused, ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return KnockNoAnswer, ""
	case errors.As(err, &class) && (class.Class == Busy || class.Class == AuthFailed || class.Class == HostKeyChanged):
		return KnockJumpHost, detail
	}
	// A read that ran out of time has an error of its own.
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return KnockNoAnswer, ""
	}
	return KnockNoRoute, detail
}

// sshGreeting reads the line an SSH server opens with, such as SSH-2.0-OpenSSH_9.6. An open port
// that says nothing is still open.
func sshGreeting(ctx context.Context, conn net.Conn) string {
	// RFC 4253 ends the line within 255 characters, after any lines of welcome.
	got := make(chan string, 1)
	go func() {
		r := bufio.NewReaderSize(conn, 256)
		for range 8 {
			line, err := r.ReadSlice('\n')
			if s := strings.TrimSpace(string(line)); strings.HasPrefix(s, "SSH-") {
				got <- s
				return
			}
			if err != nil {
				break
			}
		}
		got <- ""
	}()
	select {
	case s := <-got:
		return s
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
	}
	// The caller closes the connection, which ends the read.
	return ""
}

// ipmiHello asks a BMC which ways of signing in it has (Get Channel Authentication
// Capabilities), the one question that IPMI answers without a session.
var ipmiHello = []byte{
	0x06, 0x00, 0xff, 0x07, // RMCP, IPMI class
	0x00, 0, 0, 0, 0, 0, 0, 0, 0, 0x09, // no session, nine bytes follow
	0x20, 0x18, 0xc8, 0x81, 0x00, 0x38, 0x8e, 0x04, 0xb5,
}

// askIPMI sends the question up to three times, a second apart, for UDP loses packets.
func askIPMI(ctx context.Context, conn net.Conn) error {
	buf := make([]byte, 256)
	for range 3 {
		if _, err := conn.Write(ipmiHello); err != nil {
			return err
		}
		if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}
		n, err := conn.Read(buf)
		if err == nil && n >= 4 && buf[0] == 0x06 && buf[3] == 0x07 {
			return nil
		}
		var late net.Error
		if err != nil && !(errors.As(err, &late) && late.Timeout()) {
			// The machine said that nothing listens there.
			return err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return context.DeadlineExceeded
}

// knockStandin answers for an example machine, whose addresses lead nowhere, with what its
// readings say: a machine that is off answers on its BMC only.
func (m *Manager) knockStandin(d *model.Device) []ConnCheck {
	out := []ConnCheck{}
	add := func(source string, address *string, port int, says string) {
		if address == nil || *address == "" {
			return
		}
		c := ConnCheck{Source: source, Address: net.JoinHostPort(*address, strconv.Itoa(port)), Via: []string{}, State: KnockOpen, TookMS: 1 + d.ID%3, Says: says}
		read := SourceBMC
		if source != "redfish" {
			read = source
		}
		if _, err := m.standin.Read(d, read, Status, m.now()); ClassOf(err) == Unreachable {
			c.State, c.TookMS, c.Says = KnockNoAnswer, knockTime.Milliseconds(), ""
		}
		out = append(out, c)
	}
	port := int(d.SSHPort)
	if port == 0 {
		port = 22
	}
	add(SourceSSH, d.HostIP, port, "SSH-2.0-OpenSSH_9.6")
	if d.BMCProtocol != "none" {
		add("redfish", d.BMCAddress, 443, "")
	}
	if host, port, ok := store.SNMPEndpoint(snmpAddress(d)); ok && hasWay(d, SourceSNMP) {
		add(SourceSNMP, &host, port, "")
	}
	return out
}

// AskIPMI asks over an open UDP connection whether a BMC is there, without signing in: nil when
// one answered.
func AskIPMI(ctx context.Context, conn net.Conn) error { return askIPMI(ctx, conn) }
