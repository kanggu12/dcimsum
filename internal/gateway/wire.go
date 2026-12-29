// Package gateway has the connections of the gateways: programs that run in another site or a management network and
// connect outwards to dcimsum, which then opens the connections to the devices there from where they stand.
//
// A gateway opens one WebSocket to the server, and on it runs one connection of SSH, in which the server is the client.
// It opens a channel for each connection to a device: the TCP ones as an SSH client does through a jump host
// (direct-tcpip), and the UDP ones as a channel of dcimsum's own, which keeps the packets apart. Each has a window, so
// that one that is read slowly holds up no other. What goes through them the gateway only carries: SSH and TLS are
// between the server and the device.
//
// This package is the server's side (Hub) and what both sides speak; site is the program at the other end.
package gateway

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Protocol is what the WebSocket carries, by which a program that speaks another one is told so.
const Protocol = "dcimsum-gateway.1"

// The channels that the server opens.
const (
	// TCP is a TCP connection from the gateway, as RFC 4254 (7.2) has it.
	TCP = "direct-tcpip"
	// UDP is a UDP socket of the gateway that is connected to one address: each frame in it is a packet (Packets).
	UDP = "udp@dcimsum"
	// Lookup asks for the addresses of the name that it is opened with, as the gateway knows them: a list in JSON.
	Lookup = "lookup@dcimsum"
	// Read is one reading of a device that is made at the gateway: a ReadRequest goes in and a ReadAnswer comes out.
	Read = "read@dcimsum"
	// Plan is what the gateway goes on with while it is cut off (a collect.KeepPlan), in place of the one before.
	Plan = "plan@dcimsum"
	// Kept is what it read meanwhile: a KeptHead and then each reading, in frames (WriteFrame), and back come the numbers
	// of those that are stored (Stored), which it lets go.
	Kept = "kept@dcimsum"
)

// The requests of the connection itself.
const (
	// Hello is the gateway's first word: a Greeting, answered with a Welcome.
	Hello = "hello@dcimsum"
	// Ping asks the other end whether it is there. A gateway answers with a State.
	Ping = "ping@dcimsum"
	// Still says nothing and asks for nothing: that it cannot be sent tells that the line is gone.
	Still = "still@dcimsum"
	// Did says to a gateway that a side of a device (collect.Side) was read now: cut off, it goes on from there.
	Did = "did@dcimsum"
	// Bye says that the program is being stopped.
	Bye = "bye@dcimsum"
)

const (
	// PingEvery is how often each end asks the other whether it is there, and SilentAfter how long that one has to
	// answer. A line that was cut says nothing of it, and one over which something still comes was not (Heard).
	PingEvery   = 5 * time.Second
	SilentAfter = 10 * time.Second
)

// Greeting is what a gateway says of itself.
type Greeting struct {
	// Instance is of this run of the program: one that connects again before the server knows that its last connection is
	// gone takes the place of that.
	Instance string `json:"instance"`
	// Version is the program's. Readings are made at the gateway only when it is the server's own.
	Version string `json:"version"`
	Host    string `json:"host"`
	// Networks are those it goes to.
	Networks []string `json:"networks"`
	// Now is the time by its clock, in milliseconds: what it read while it was cut off has the times of that.
	Now int64 `json:"now"`
	// Uptime is that moment by the clock that nobody puts right.
	Uptime
	// Stream names the log of what it kept, and with State says how much is in it.
	Stream string `json:"stream"`
	State
}

// State is how it is with a gateway from one moment to the next.
type State struct {
	// Waiting is how many readings it has kept that are not handed over, and WaitingFrom when the first was made, by its
	// own clock.
	Waiting     int64 `json:"waiting"`
	WaitingFrom int64 `json:"waiting_from,omitempty"`
}

// Welcome is what the server answers.
type Welcome struct {
	// Gateway is what it is called there.
	Gateway string `json:"gateway"`
	Version string `json:"version"`
}

// openTCP is what a channel of TCP is opened with (RFC 4254, 7.2). The one of UDP is opened with the same.
type openTCP struct {
	Host       string
	Port       uint32
	OriginHost string
	OriginPort uint32
}

// OpenTo is what a channel to a host and port is opened with.
func OpenTo(host string, port uint16) []byte {
	return ssh.Marshal(&openTCP{Host: host, Port: uint32(port), OriginHost: "0.0.0.0"})
}

// OpenedTo reads that again.
func OpenedTo(extra []byte) (host string, port uint16, err error) {
	var o openTCP
	if err := ssh.Unmarshal(extra, &o); err != nil || o.Host == "" || o.Port == 0 || o.Port > 65535 {
		return "", 0, errors.New("no host and port to connect to")
	}
	return o.Host, uint16(o.Port), nil
}

// Why a gateway did not open a connection, as the first word of what it answers. The words after it are for people.
const (
	Refused     = "refused"
	NoAnswer    = "timeout"
	Unreachable = "unreachable"
	NoName      = "no_name"
	// Denied is an address that the gateway does not go to.
	Denied = "denied"
	// Itself is an address of the machine that the gateway runs on.
	Itself = "itself"
	Failed = "failed"
)

// ReasonOf is the first word for an error of a connection.
func ReasonOf(err error) string {
	var dns *net.DNSError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		return NoName
	case errors.Is(err, syscall.ECONNREFUSED):
		return Refused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return Unreachable
	case errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return NoAnswer
	}
	return Failed
}

// The frames of a UDP channel: a byte for what it is, the length in two, and that many bytes.
const (
	framePacket = 0
	// frameRefused says that the machine answered that nothing listens on the port, which a socket hears later than it
	// sent.
	frameRefused = 1
)

// maxQueued is how many packets wait to be read. More are dropped, as a socket does.
const maxQueued = 1024

// maxHeld is how many bytes they may have together: 700 full packets of a network, where the longest answer of a device
// is some ten.
const maxHeld = 1 << 20

// Packets is a UDP socket at the other end of a channel, or that end of it: a Write is one packet and a Read is one.
type Packets struct {
	ch            io.ReadWriteCloser
	local, remote net.Addr

	writing sync.Mutex

	mu sync.Mutex
	// queue are the packets that came and were not read, and refused that the port was.
	queue   [][]byte
	refused bool
	// ended is why there are no more.
	ended error
	// held is how many bytes are in the queue.
	held int
	// changed is closed and replaced when any of these, or the deadline, is another. The deadline is that of the reads: a
	// packet is written at once or the line is gone.
	changed  chan struct{}
	deadline time.Time
	once     sync.Once
}

// address is one whose text is all that is known of it.
type address struct{ network, text string }

func (a address) Network() string { return a.network }
func (a address) String() string  { return a.text }

// NewPackets reads the packets of a channel, which is closed with it.
func NewPackets(ch io.ReadWriteCloser, remote string) *Packets {
	p := &Packets{ch: ch, local: address{"udp", "gateway"}, remote: address{"udp", remote}, changed: make(chan struct{})}
	go p.receive()
	return p
}

// tell wakes those who wait. Called with mu held.
func (p *Packets) tell() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Packets) receive() {
	var head [3]byte
	for {
		_, err := io.ReadFull(p.ch, head[:])
		var b []byte
		if err == nil {
			b = make([]byte, binary.BigEndian.Uint16(head[1:]))
			_, err = io.ReadFull(p.ch, b)
		}
		p.mu.Lock()
		switch {
		case err != nil:
			if p.ended == nil {
				p.ended = err
			}
		case head[0] == frameRefused:
			p.refused = true
		case head[0] == framePacket && len(p.queue) < maxQueued && p.held+len(b) <= maxHeld:
			p.queue, p.held = append(p.queue, b), p.held+len(b)
		}
		p.tell()
		p.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// Read gives the next packet. What of it does not fit into b is lost, as with a socket.
func (p *Packets) Read(b []byte) (int, error) {
	for {
		p.mu.Lock()
		if !p.deadline.IsZero() && !time.Now().Before(p.deadline) {
			p.mu.Unlock()
			return 0, p.failed("read", os.ErrDeadlineExceeded)
		}
		if len(p.queue) > 0 {
			n := copy(b, p.queue[0])
			p.held -= len(p.queue[0])
			p.queue[0], p.queue = nil, p.queue[1:]
			p.mu.Unlock()
			return n, nil
		}
		if p.refused {
			p.refused = false
			p.mu.Unlock()
			return 0, p.failed("read", os.NewSyscallError("read", syscall.ECONNREFUSED))
		}
		if p.ended != nil {
			err := p.ended
			p.mu.Unlock()
			return 0, p.failed("read", err)
		}
		changed, until := p.changed, p.deadline
		p.mu.Unlock()
		if until.IsZero() {
			<-changed
			continue
		}
		t := time.NewTimer(time.Until(until))
		select {
		case <-changed:
		case <-t.C:
		}
		t.Stop()
	}
}

func (p *Packets) failed(op string, err error) error {
	return &net.OpError{Op: op, Net: "udp", Source: p.local, Addr: p.remote, Err: err}
}

// Write sends one packet.
func (p *Packets) Write(b []byte) (int, error) {
	if len(b) > 65507 {
		// What a UDP packet holds over IPv4.
		return 0, p.failed("write", syscall.EMSGSIZE)
	}
	p.mu.Lock()
	ended := p.ended
	p.mu.Unlock()
	if ended != nil {
		return 0, p.failed("write", ended)
	}
	if err := p.frame(framePacket, b); err != nil {
		return 0, p.failed("write", err)
	}
	return len(b), nil
}

// TellRefused says to the other end that the port was refused.
func (p *Packets) TellRefused() error { return p.frame(frameRefused, nil) }

func (p *Packets) frame(kind byte, b []byte) error {
	f := make([]byte, 3+len(b))
	f[0] = kind
	binary.BigEndian.PutUint16(f[1:], uint16(len(b)))
	copy(f[3:], b)
	// A frame at a time, as two that are written at once would be mixed.
	p.writing.Lock()
	defer p.writing.Unlock()
	_, err := p.ch.Write(f)
	return err
}

// Close closes the channel.
func (p *Packets) Close() error {
	var err error
	p.once.Do(func() {
		p.mu.Lock()
		p.ended = net.ErrClosed
		p.queue, p.refused = nil, false
		p.tell()
		p.mu.Unlock()
		err = p.ch.Close()
	})
	return err
}

func (p *Packets) LocalAddr() net.Addr  { return p.local }
func (p *Packets) RemoteAddr() net.Addr { return p.remote }

// SetDeadline is that of the reads, as a write waits for nothing but the window of the channel.
func (p *Packets) SetDeadline(t time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deadline = t
	p.tell()
	return nil
}

func (p *Packets) SetReadDeadline(t time.Time) error { return p.SetDeadline(t) }

// SetWriteDeadline does nothing.
func (p *Packets) SetWriteDeadline(time.Time) error { return nil }

// At is a time as the other end wrote it by the clock of this end, when the other one is ahead of it by ahead milliseconds.
func At(ms, ahead int64) model.Millis { return model.Millis(ms - ahead) }
