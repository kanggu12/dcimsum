package kvm

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// vncServer is the server side of a sign-in as RFC 6143 lays it out, of one version, with the
// security types it offers; it checks a VNC answer against password. It gives what it got.
type vncServer struct {
	version  string
	types    []byte
	password string
	// cut ends the connection after this many bytes were read, 0 for never.
	cut int
}

func (s vncServer) serve(t *testing.T, c net.Conn) (chosen byte, ok bool) {
	t.Helper()
	defer c.Close()
	if _, err := io.WriteString(c, s.version); err != nil {
		return 0, false
	}
	var line [12]byte
	if _, err := io.ReadFull(c, line[:]); err != nil {
		return 0, false
	}
	if s.cut == 12 {
		return 0, false
	}
	minor := string(line[8:11])
	if minor == "003" {
		_ = binary.Write(c, binary.BigEndian, uint32(s.types[0]))
		chosen = s.types[0]
	} else {
		c.Write(append([]byte{byte(len(s.types))}, s.types...))
		if len(s.types) == 0 {
			_ = binary.Write(c, binary.BigEndian, uint32(len("too many connections")))
			io.WriteString(c, "too many connections")
			return 0, false
		}
		var b [1]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return 0, false
		}
		chosen = b[0]
	}
	result := uint32(0)
	if chosen == secVNC {
		challenge := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
		c.Write(challenge[:])
		got := make([]byte, 16)
		if _, err := io.ReadFull(c, got); err != nil {
			return chosen, false
		}
		if !bytes.Equal(got, answer(challenge, s.password)) {
			result = 1
		}
	} else if minor != "008" {
		return chosen, true
	}
	_ = binary.Write(c, binary.BigEndian, result)
	if result != 0 && minor == "008" {
		_ = binary.Write(c, binary.BigEndian, uint32(len("authentication failed")))
		io.WriteString(c, "authentication failed")
	}
	return chosen, result == 0
}

func TestSignIn(t *testing.T) {
	for _, c := range []struct {
		name      string
		server    vncServer
		password  string
		class     string
		chosen    byte
		reasonHas string
	}{
		{"3.8 with a password", vncServer{version: "RFB 003.008\n", types: []byte{secVNC}, password: "Lab-Kvm-"}, "Lab-Kvm-Pass1", "", secVNC, ""},
		{"3.8 without", vncServer{version: "RFB 003.008\n", types: []byte{5, secNone, secVNC}}, "x", "", secNone, ""},
		{"3.7", vncServer{version: "RFB 003.007\n", types: []byte{secNone}}, "", "", secNone, ""},
		{"3.3 with a password", vncServer{version: "RFB 003.003\n", types: []byte{secVNC}, password: "short"}, "short", "", secVNC, ""},
		{"a later version is answered in 3.8", vncServer{version: "RFB 003.889\n", types: []byte{secVNC}, password: "pw"}, "pw", "", secVNC, ""},
		{"a wrong password", vncServer{version: "RFB 003.008\n", types: []byte{secVNC}, password: "right"}, "wrong", collect.AuthFailed, secVNC, "authentication failed"},
		{"no way it speaks", vncServer{version: "RFB 003.008\n", types: []byte{19, 30}}, "", collect.Unsupported, 0, ""},
		{"refused", vncServer{version: "RFB 003.008\n", types: []byte{}}, "", collect.Refused, 0, "too many connections"},
		{"no VNC", vncServer{version: "SSH-2.0-Op\n\n"}, "", collect.Protocol, 0, ""},
		{"cut", vncServer{version: "RFB 003.008\n", types: []byte{secVNC}, cut: 12}, "", collect.Unreachable, 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, b := net.Pipe()
			done := make(chan byte, 1)
			go func() {
				chosen, _ := c.server.serve(t, b)
				done <- chosen
			}()
			err := SignIn(a, c.password)
			a.Close()
			chosen := <-done
			if collect.ClassOf(err) != c.class && (c.class != "" || err != nil) {
				t.Fatalf("%v, want %q", err, c.class)
			}
			if c.class == "" && chosen != c.chosen {
				t.Errorf("chose %d", chosen)
			}
			if c.reasonHas != "" && !strings.Contains(err.Error(), c.reasonHas) {
				t.Errorf("%v", err)
			}
			// What another service said first is not repeated to whoever asked for the console.
			if c.name == "no VNC" && strings.Contains(err.Error(), "SSH") {
				t.Errorf("the banner is in the error: %v", err)
			}
		})
	}
}

// The password goes into the DES key with the bits of each byte the other way round, and only its
// first eight characters count: VNC servers keep no more.
func TestAnswer(t *testing.T) {
	ch := [16]byte{0xde, 0xad, 0xbe, 0xef}
	if !bytes.Equal(answer(ch, "Lab-Kvm-Pass1"), answer(ch, "Lab-Kvm-")) || bytes.Equal(answer(ch, "Lab-Kvm-"), answer(ch, "Lab-Kvm")) {
		t.Error("the key is not the first eight characters")
	}
}

// A viewer is asked for the password with VNC's challenge, in its own version: the right one signs
// in, another is refused and told so, and a viewer that wants no password is not let in.
func TestAsk(t *testing.T) {
	for _, v := range []string{"RFB 003.008\n", "RFB 003.007\n", "RFB 003.003\n"} {
		for _, password := range []string{"k7mq2xpa", "wrong"} {
			a, b := net.Pipe()
			errs := make(chan error, 1)
			go func() { errs <- Ask(a, "k7mq2xpa") }()
			line := make([]byte, 12)
			io.ReadFull(b, line)
			b.Write([]byte(v))
			if v == "RFB 003.003\n" {
				var t32 uint32
				binary.Read(b, binary.BigEndian, &t32)
				if t32 != secVNC {
					t.Errorf("%q: type %d", v, t32)
				}
			} else {
				types := make([]byte, 2)
				io.ReadFull(b, types)
				if types[0] != 1 || types[1] != secVNC {
					t.Errorf("%q: types %v", v, types)
				}
				b.Write([]byte{secVNC})
			}
			var challenge [16]byte
			io.ReadFull(b, challenge[:])
			b.Write(answer(challenge, password))
			var result uint32
			binary.Read(b, binary.BigEndian, &result)
			why := ""
			if result != 0 && v == "RFB 003.008\n" {
				why = reason(b)
			}
			err := <-errs
			if right := password == "k7mq2xpa"; right != (err == nil && result == 0) || !right && (err != ErrPassword || v == "RFB 003.008\n" && why != "the password is wrong") {
				t.Errorf("%q with %q: result %d %q, %v", v, password, result, why, err)
			}
			a.Close()
			b.Close()
		}
	}
	// SignIn as the viewer: what dcimsum's own VNC client makes of it.
	a, b := net.Pipe()
	errs := make(chan error, 1)
	go func() { errs <- Ask(a, "k7mq2xpa") }()
	if err := SignIn(b, "k7mq2xpa"); err != nil || <-errs != nil {
		t.Errorf("signing in: %v", err)
	}
	a.Close()
	b.Close()
	// A viewer that asks for no password.
	a, b = net.Pipe()
	go func() { errs <- Ask(a, "k7mq2xpa") }()
	io.ReadFull(b, make([]byte, 12))
	b.Write([]byte("RFB 003.008\n"))
	io.ReadFull(b, make([]byte, 2))
	b.Write([]byte{secNone})
	if err := <-errs; err == nil {
		t.Error("let in without a password")
	}
	a.Close()
	b.Close()
}

// The browser is told that it needs no password, in its own version.
func TestOffer(t *testing.T) {
	for _, v := range []struct{ version, want string }{
		{"RFB 003.008\n", "\x01\x01\x00\x00\x00\x00"},
		{"RFB 003.007\n", "\x01\x01"},
		{"RFB 003.003\n", "\x00\x00\x00\x01"},
	} {
		a, b := net.Pipe()
		errs := make(chan error, 1)
		go func() { errs <- Offer(a) }()
		line := make([]byte, 12)
		io.ReadFull(b, line)
		b.Write([]byte(v.version))
		var got bytes.Buffer
		if v.version == "RFB 003.003\n" {
			io.CopyN(&got, b, 4)
		} else {
			io.CopyN(&got, b, 2)
			b.Write([]byte{secNone})
			if v.version == "RFB 003.008\n" {
				io.CopyN(&got, b, 4)
			}
		}
		if err := <-errs; err != nil || string(line) != "RFB 003.008\n" || got.String() != v.want {
			t.Errorf("%q: %q %v", v.version, got.String(), err)
		}
		a.Close()
		b.Close()
	}
}
