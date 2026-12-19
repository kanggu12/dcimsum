package collect

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// doors is a BMC side that only says where a BMC listens.
type doors struct {
	*fakeBMC
	ways []Way
}

func (d doors) Ways(string, string) ([]Way, error) { return d.ways, nil }

// listen opens a local port that says greeting to who connects.
func listen(t *testing.T, greeting string) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte(greeting))
			time.AfterFunc(5*time.Second, func() { c.Close() })
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// closedPort is a local port that nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestKnock(t *testing.T) {
	e := newEnv(t)
	here := "127.0.0.1"
	// A BMC that answers the one question before signing in.
	bmc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer bmc.Close()
	go func() {
		buf := make([]byte, 256)
		for {
			_, from, err := bmc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = bmc.WriteTo([]byte{0x06, 0x00, 0xff, 0x07, 0x00}, from)
		}
	}()
	e.m.bmc = doors{e.bmc, []Way{
		{Source: "redfish", Network: "tcp", Host: here, Port: closedPort(t)},
		{Source: "ipmi", Network: "udp", Host: here, Port: bmc.LocalAddr().(*net.UDPAddr).Port},
	}}
	d := e.device("node1", func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol = &here, &here, "auto"
		d.SSHPort = int64(listen(t, "welcome\r\nSSH-2.0-OpenSSH_9.6\r\n"))
	})
	got, err := e.m.Knock(e.ctx, d)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %v", got, err)
	}
	if c := got[0]; c.State != KnockOpen || c.Says != "SSH-2.0-OpenSSH_9.6" || c.Source != "ssh" {
		t.Errorf("an open SSH port: %+v", c)
	}
	if c := got[1]; c.State != KnockRefused {
		t.Errorf("a port nothing listens on: %+v", c)
	}
	if c := got[2]; c.State != KnockOpen {
		t.Errorf("a BMC that answers IPMI: %+v", c)
	}
	// Nothing was signed in to, so nothing was collected.
	if n := len(e.ssh.calls()); n != 0 {
		t.Errorf("%d runs", n)
	}
}

// How each failure is told, for the words on the page depend on it.
func TestKnockFailure(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, KnockNoAnswer},
		{&net.DNSError{Err: "no such host", Name: "node"}, KnockNoName},
		{&HopError{Hop: 0, Address: "gw", Err: Errorf(AuthFailed, "refused the credential")}, KnockJumpHost},
		{&Error{Class: Unreachable, Err: &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "Connection refused"}}, KnockRefused},
		{&Error{Class: Unreachable, Err: &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "Connection timed out"}}, KnockNoAnswer},
		{&ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "No route to host"}, KnockNoRoute},
		{&ssh.OpenChannelError{Reason: ssh.Prohibited, Message: "open failed"}, KnockJumpHost},
		{Errorf(Busy, "every connection was in use"), KnockJumpHost},
		{errors.New("network is unreachable"), KnockNoRoute},
	} {
		if got, _ := knockFailure(c.err); got != c.want {
			t.Errorf("%v: %s, want %s", c.err, got, c.want)
		}
	}
}

// A device with no address, and one whose address no admin has confirmed, are not tried.
func TestKnockNothing(t *testing.T) {
	e := newEnv(t)
	if _, err := e.m.Knock(e.ctx, e.device("bare", nil)); ClassOf(err) != NotConfigured {
		t.Errorf("no address: %v", err)
	}
	// As an operator would make it: not confirmed yet.
	var id int64
	e.write(func(tx *sql.Tx) (err error) {
		in := model.DeviceInput{Name: "new", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
			HostIP: ptr("192.0.2.9"), SSHPort: 22, BMCProtocol: "none", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
		id, err = e.s.CreateDevice(e.ctx, tx, &in, false)
		return err
	})
	if _, err := e.m.Knock(e.ctx, id); ClassOf(err) != ReachUnconfirmed {
		t.Errorf("an address nobody confirmed: %v", err)
	}
}

// refusing is an SSH side whose jump host turns the credential down.
type refusing struct{ *fakeSSH }

func (refusing) Dialer([]Hop, HostKeys) Dialer {
	return func(context.Context, string, string) (net.Conn, error) {
		return nil, &HopError{Hop: 0, Address: "jump.example", Err: Errorf(AuthFailed, "refused the credential")}
	}
}

// Asking again and again must not lock the account on the jump host: the refusals count, and
// after the last one allowed the host is left alone.
func TestKnockStopsAtRefusals(t *testing.T) {
	e := newEnv(t)
	e.m.ssh = refusing{e.ssh}
	cred := e.cred("jump", "ssh_password", "jumper", "none", vault.Secret{Secret: "pw"})
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "lab", Hops: []model.Hop{{Host: "jump.example", CredentialID: cred}}})
		return err
	})
	d := e.device("inner", func(d *model.DeviceInput) { d.HostIP, d.AccessPathID = ptr("192.0.2.7"), &path })
	for n := range AuthStrikes + 2 {
		got, err := e.m.Knock(e.ctx, d)
		if err != nil || len(got) != 1 || got[0].State != KnockJumpHost || len(got[0].Via) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		if held := strings.Contains(got[0].Detail, "too often"); held != (n >= AuthStrikes) {
			t.Fatalf("try %d: %s", n+1, got[0].Detail)
		}
	}
}
