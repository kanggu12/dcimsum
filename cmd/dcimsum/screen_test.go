package main

import (
	"encoding/binary"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/kvm"
)

// A graphical console for a VNC viewer on this machine: the example's cn001 shows a text console's
// screen, grey letters on black, and the viewer connects with the password of the run, which is
// said with the address. One that gives another is let go, and the right one still comes in.
func TestScreenCommand(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", exampleServer(t)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "takes one device's name"},
		{[]string{"cn001", "--openbmc", "--password"}, "--password is for VNC"},
		{[]string{"--list", "cn001"}, "stands alone"},
		{[]string{"cn001", "--port", "70000"}, "from 1 to 65535"},
	} {
		if _, errs, code := cli(t, "", append([]string{"screen"}, c.args...)...); code != 1 || !strings.Contains(errs, c.want) {
			t.Errorf("screen %v: %d %s", c.args, code, errs)
		}
	}
	said := &paper{}
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"screen", "cn001", "--listen", "127.0.0.1:0"}, strings.NewReader(""), io.Discard, said)
	}()
	var addr, password string
	for range 2000 {
		said.mu.Lock()
		m := regexp.MustCompile(`a VNC viewer to (\S+) within a minute, with the password ([a-z2-9]{8})\.`).FindStringSubmatch(said.b.String())
		said.mu.Unlock()
		if m != nil {
			addr, password = m[1], m[2]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if addr == "" {
		t.Fatalf("no address and password were said: %q", said.b.String())
	}
	if out, _, code := cli(t, "", "screen", "--list"); code != 0 || !strings.Contains(out, "cn001") || !strings.Contains(out, "vnc") {
		t.Errorf("the list: %d %s", code, out)
	}
	// viewer connects and signs in with a password, as a VNC viewer of 3.8 does.
	viewer := func(password string) (net.Conn, error) {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		return c, kvm.SignIn(c, password)
	}
	// Someone else on the machine, without the password.
	if c, err := viewer("guessed1"); collect.ClassOf(err) != collect.AuthFailed {
		t.Fatalf("a wrong password: %v", err)
	} else {
		c.Close()
	}
	said.wants(t, "gave a wrong password")
	c, err := viewer(password)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte{1})
	head := make([]byte, 24)
	io.ReadFull(c, head)
	w, h := binary.BigEndian.Uint16(head), binary.BigEndian.Uint16(head[2:])
	io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint32(head[20:])))
	if w != 800 || h != 600 {
		t.Fatalf("a screen of %dx%d", w, h)
	}
	// The pixels as the server keeps them, 32 bits with blue at the bottom.
	req := []byte{3, 0, 0, 0, 0, 0}
	req = binary.BigEndian.AppendUint16(req, w)
	req = binary.BigEndian.AppendUint16(req, h)
	c.Write(req)
	io.ReadFull(c, make([]byte, 16))
	px := make([]byte, int(w)*int(h)*4)
	if _, err := io.ReadFull(c, px); err != nil {
		t.Fatal(err)
	}
	at := (12*int(w) + 12) * 4
	if px[at] != 0xaa || px[at+1] != 0xaa || px[at+2] != 0xaa {
		t.Errorf("a letter's pixel is %v", px[at:at+4])
	}
	c.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("it ended with %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not end with the viewer")
	}
	said.wants(t, "the graphical console ended")
}
