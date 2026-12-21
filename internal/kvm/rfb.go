// Package kvm relays a BMC's graphical console to a browser. A BMC serves its screen, keyboard and
// mouse with RFB, the protocol of VNC (RFC 6143): as plain VNC on a TCP port, or inside a websocket
// as OpenBMC does at /kvm/0. dcimsum signs in to the BMC itself, with the device's credential, and
// tells the browser that no password is needed: the password never reaches the page. After the
// sign-in both sides speak the same messages whatever version each began with, so from there on the
// bytes are passed through as they are.
package kvm

import (
	"crypto/des"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Security types of RFB that dcimsum speaks with a BMC.
const (
	secNone = 1
	secVNC  = 2
)

// maxReason is the longest reason for a refusal that is read: a server sends what it likes.
const maxReason = 4096

// version is the line a server begins with.
var version = regexp.MustCompile(`^RFB (\d{3})\.(\d{3})\n$`)

// SignIn signs in to the VNC server of a BMC on rw, with password when it asks for one. On success
// the server waits for the ClientInit message, which the browser sends. Its errors are
// *collect.Error.
func SignIn(rw io.ReadWriter, password string) error {
	var line [12]byte
	if _, err := io.ReadFull(rw, line[:]); err != nil {
		return collect.Errorf(collect.Protocol, "the BMC said nothing that VNC begins with: %v", err)
	}
	m := version.FindSubmatch(line[:])
	if m == nil || string(m[1]) != "003" {
		// What it said is not repeated: the port may be any service's, and its first bytes are not
		// for whoever asked to open the console.
		return collect.Errorf(collect.Protocol, "what answers on that port is no VNC server")
	}
	// 3.3 and 3.7 are answered in their own version, all later ones in 3.8; 3.5 is 3.3, as RFC 6143
	// says of versions that were never published.
	minor := 8
	switch string(m[2]) {
	case "003", "004", "005", "006":
		minor = 3
	case "007":
		minor = 7
	}
	if _, err := fmt.Fprintf(rw, "RFB 003.%03d\n", minor); err != nil {
		return lostErr(err)
	}
	var chosen byte
	if minor == 3 {
		// The server chooses, with a number of four bytes.
		var t uint32
		if err := binary.Read(rw, binary.BigEndian, &t); err != nil {
			return lostErr(err)
		}
		if t == 0 {
			return collect.Errorf(collect.Refused, "the BMC's VNC server refused the connection: %s", reason(rw))
		}
		chosen = byte(t)
	} else {
		var n [1]byte
		if _, err := io.ReadFull(rw, n[:]); err != nil {
			return lostErr(err)
		}
		if n[0] == 0 {
			return collect.Errorf(collect.Refused, "the BMC's VNC server refused the connection: %s", reason(rw))
		}
		types := make([]byte, n[0])
		if _, err := io.ReadFull(rw, types); err != nil {
			return lostErr(err)
		}
		switch {
		case strings.IndexByte(string(types), secNone) >= 0:
			chosen = secNone
		case strings.IndexByte(string(types), secVNC) >= 0:
			chosen = secVNC
		default:
			return collect.Errorf(collect.Unsupported, "the BMC's VNC server wants a way of signing in that dcimsum does not speak (types %v)", types)
		}
		if _, err := rw.Write([]byte{chosen}); err != nil {
			return lostErr(err)
		}
	}
	switch chosen {
	case secNone:
		if minor != 8 {
			// Before 3.8 no result follows when nothing was asked.
			return nil
		}
	case secVNC:
		var challenge [16]byte
		if _, err := io.ReadFull(rw, challenge[:]); err != nil {
			return lostErr(err)
		}
		if _, err := rw.Write(answer(challenge, password)); err != nil {
			return lostErr(err)
		}
	default:
		return collect.Errorf(collect.Unsupported, "the BMC's VNC server wants a way of signing in that dcimsum does not speak (type %d)", chosen)
	}
	var result uint32
	if err := binary.Read(rw, binary.BigEndian, &result); err != nil {
		return lostErr(err)
	}
	if result != 0 {
		why := "the password was refused"
		if minor == 8 {
			why += ": " + reason(rw)
		}
		return collect.Errorf(collect.AuthFailed, "the BMC's VNC server: %s", why)
	}
	return nil
}

// answer is VNC's answer to a challenge: the challenge enciphered with DES, keyed by the first eight
// characters of the password with the bits of each byte in the other order (RFC 6143, 7.2.2).
func answer(challenge [16]byte, password string) []byte {
	var key [8]byte
	copy(key[:], password)
	for i, b := range key {
		var r byte
		for bit := range 8 {
			if b&(1<<bit) != 0 {
				r |= 0x80 >> bit
			}
		}
		key[i] = r
	}
	// A key of eight bytes is always one that DES takes.
	block, _ := des.NewCipher(key[:])
	out := make([]byte, 16)
	block.Encrypt(out[:8], challenge[:8])
	block.Encrypt(out[8:], challenge[8:])
	return out
}

// reason reads a reason a server gives: its length and its words.
func reason(r io.Reader) string {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil || n > maxReason {
		return "it gave no reason"
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "it gave no reason"
	}
	return strings.ToValidUTF8(string(b), "?")
}

// lostErr is a connection that ended in the middle of the sign-in.
func lostErr(err error) error {
	return &collect.Error{Class: collect.Unreachable, Detail: "the BMC's VNC server closed the connection while signing in", Err: err}
}

// ErrPassword is a viewer that answered the challenge with another password.
var ErrPassword = errors.New("the viewer gave another password")

// Ask is a server's side of the sign-in that asks for a password with VNC's challenge (security type
// 2, RFC 6143 7.2.2), which every VNC viewer speaks: dcimsum screen asks the viewer on this machine
// for the password of one run, so that nobody else who can reach the port has the console. On
// success the viewer's next message is its ClientInit; a wrong password is ErrPassword.
func Ask(rw io.ReadWriter, password string) error {
	if _, err := io.WriteString(rw, "RFB 003.008\n"); err != nil {
		return err
	}
	var line [12]byte
	if _, err := io.ReadFull(rw, line[:]); err != nil {
		return err
	}
	m := version.FindSubmatch(line[:])
	if m == nil {
		return errors.New("what connected does not speak VNC")
	}
	minor := string(m[2])
	if minor < "007" {
		// A viewer of 3.3 is told the type.
		if err := binary.Write(rw, binary.BigEndian, uint32(secVNC)); err != nil {
			return err
		}
	} else {
		if _, err := rw.Write([]byte{1, secVNC}); err != nil {
			return err
		}
		var chosen [1]byte
		if _, err := io.ReadFull(rw, chosen[:]); err != nil {
			return err
		}
		if chosen[0] != secVNC {
			return fmt.Errorf("the viewer chose the security type %d, which was not offered", chosen[0])
		}
	}
	// A challenge of chance, so that an answer seen once is no good again.
	var challenge [16]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return err
	}
	if _, err := rw.Write(challenge[:]); err != nil {
		return err
	}
	got := make([]byte, 16)
	if _, err := io.ReadFull(rw, got); err != nil {
		return err
	}
	// In a time that does not tell how much of it was right.
	if subtle.ConstantTimeCompare(got, answer(challenge, password)) != 1 {
		if err := binary.Write(rw, binary.BigEndian, uint32(1)); err != nil {
			return err
		}
		if minor >= "008" {
			// Only 3.8 has a reason after a refusal.
			why := "the password is wrong"
			_ = binary.Write(rw, binary.BigEndian, uint32(len(why)))
			_, _ = io.WriteString(rw, why)
		}
		return ErrPassword
	}
	return binary.Write(rw, binary.BigEndian, uint32(0))
}

// Offer is the browser's side of the sign-in: a server of version 3.8 that asks for no password,
// as dcimsum has signed in already. On success the browser's next message is its ClientInit.
func Offer(rw io.ReadWriter) error {
	if _, err := io.WriteString(rw, "RFB 003.008\n"); err != nil {
		return err
	}
	var line [12]byte
	if _, err := io.ReadFull(rw, line[:]); err != nil {
		return err
	}
	m := version.FindSubmatch(line[:])
	if m == nil {
		return errors.New("the browser does not speak VNC")
	}
	if string(m[2]) < "007" {
		// A viewer of 3.3 is told the type, and no result follows.
		return binary.Write(rw, binary.BigEndian, uint32(secNone))
	}
	if _, err := rw.Write([]byte{1, secNone}); err != nil {
		return err
	}
	var chosen [1]byte
	if _, err := io.ReadFull(rw, chosen[:]); err != nil {
		return err
	}
	if chosen[0] != secNone {
		return fmt.Errorf("the browser chose the security type %d, which was not offered", chosen[0])
	}
	if string(m[2]) == "007" {
		return nil
	}
	return binary.Write(rw, binary.BigEndian, uint32(0))
}
