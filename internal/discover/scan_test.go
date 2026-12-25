package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/pretend"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// The ports the pretended machines listen on: any account may take these.
const (
	sshPort     = 20022
	redfishPort = 20443
	ipmiPort    = 20623
)

// lab is a server's parts with a scan manager that looks at the ports above.
type lab struct {
	t   *testing.T
	ctx context.Context
	s   *store.Store
	v   *vault.Vault
	j   *jobs.Manager
	m   *Manager
	// access is what the scans have their credentials and paths from.
	access *collect.Manager
}

func newLab(t *testing.T) *lab {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dir := t.TempDir()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	ev := events.New()
	j, err := jobs.New(ctx, s, ev, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Shutdown(context.Background()) })
	reader := hw.NewReader(quiet)
	access := collect.New(s, v, j, ev, sshx.New(), reader, func(_ string, def int) int { return def })
	l := &lab{t: t, ctx: ctx, s: s, v: v, j: j, m: New(s, j, ev, access, reader, quiet), access: access}
	l.m.redfishPort, l.m.ipmiPort = redfishPort, ipmiPort
	l.m.reverse = func(context.Context, string) ([]string, error) { return nil, nil }
	l.m.lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Name: name, IsNotFound: true}
	}
	return l
}

func (l *lab) write(fn func(tx *sql.Tx) error) {
	l.t.Helper()
	if err := l.s.Write(store.AsSystem(l.ctx, "test"), fn); err != nil {
		l.t.Fatal(err)
	}
}

// cred makes a credential.
func (l *lab) cred(name, kind, user, secret string) *int64 {
	l.t.Helper()
	var id int64
	l.write(func(tx *sql.Tx) (err error) {
		if id, err = l.s.CreateCredential(l.ctx, tx, &model.CredentialInput{Name: name, Kind: kind, Username: user, Sudo: "none"}); err != nil {
			return err
		}
		sealed, err := l.v.SealSecret(id, vault.Secret{Secret: secret})
		if err != nil {
			return err
		}
		return l.s.SetCredentialSecret(l.ctx, tx, id, sealed)
	})
	return &id
}

// up closes a pretended machine with the test.
func (l *lab) up(s *pretend.Listening, err error) *pretend.Listening {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(s.Close)
	return s
}

func (l *lab) ssh(host string, m pretend.Machine) *pretend.Listening {
	return l.up(pretend.SSH(net.JoinHostPort(host, "20022"), m))
}
func (l *lab) redfish(host string, m pretend.Machine) *pretend.Listening {
	return l.up(pretend.Redfish(net.JoinHostPort(host, "20443"), m))
}

// scan runs a scan to its end and reads it.
func (l *lab) scan(in model.ScanInput) *Report {
	l.t.Helper()
	l.start(in)
	return l.wait()
}

func (l *lab) start(in model.ScanInput) *model.Scan {
	l.t.Helper()
	in.SSHPort = sshPort
	p, err := l.m.Plan(l.ctx, in)
	if err != nil {
		l.t.Fatal(err)
	}
	v, err := l.m.Start(l.ctx, p, nil, "test", nil)
	if err != nil {
		l.t.Fatal(err)
	}
	return v
}

func (l *lab) wait() *Report {
	l.t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		r := l.read()
		if r.Scan.State != "running" && r.Scan.State != "queued" {
			return r
		}
	}
	l.t.Fatal("the scan did not end")
	return nil
}

func (l *lab) read() *Report {
	l.t.Helper()
	r, err := Read(l.ctx, l.s, l.s.Read())
	if err != nil {
		l.t.Fatal(err)
	}
	return r
}

// at is the find at an address.
func at(t *testing.T, r *Report, address string) *model.ScanFind {
	t.Helper()
	for _, m := range r.Machines {
		for _, f := range []*model.ScanFind{m.SSH, m.BMC} {
			if f != nil && f.Address == address {
				return f
			}
		}
	}
	t.Fatalf("nothing was found at %s", address)
	return nil
}

func TestLookWithoutCredentials(t *testing.T) {
	l := newLab(t)
	node := l.ssh("127.0.1.1", pretend.Machine{Hostname: "cn01", Serial: "S1"})
	// A BMC with a shell of its own, as most have.
	board := l.redfish("127.0.1.2", pretend.Machine{Hostname: "cn01", Manufacturer: "Example", Serial: "S1"})
	shell := l.ssh("127.0.1.2", pretend.Machine{Banner: "SSH-2.0-bmc"})
	l.up(pretend.IPMI("127.0.1.3:20623"))
	// A web server that is no BMC and a port that never speaks.
	mute, err := net.Listen("tcp", "127.0.1.4:20022")
	if err != nil {
		t.Fatal(err)
	}
	defer mute.Close()
	r := l.scan(model.ScanInput{Targets: "127.0.1.1-6"})
	if r.Scan.State != "done" || r.Scan.Done != 6 || r.Scan.Addresses != 6 || len(r.Machines) != 3 {
		t.Fatalf("%+v, %d machines", r.Scan, len(r.Machines))
	}
	if f := at(t, r, "127.0.1.1"); f.Side != "ssh" || f.Banner != "SSH-2.0-OpenSSH_9.6" || !strings.HasPrefix(f.Fingerprint, "SHA256:") || f.KeyType == "" || f.SignIn != "" || f.Hostname != "" {
		t.Errorf("an SSH server: %+v", f)
	}
	if f := at(t, r, "127.0.1.2"); f.Side != "bmc" || f.Redfish != "1.15.0" || f.Banner != "SSH-2.0-bmc" || f.Manufacturer != "Example" || f.Fingerprint == "" || f.Serial != "" {
		t.Errorf("a BMC with Redfish: %+v", f)
	}
	if f := at(t, r, "127.0.1.3"); f.Side != "bmc" || !f.IPMI || f.Redfish != "" {
		t.Errorf("a BMC with IPMI: %+v", f)
	}
	for _, s := range []*pretend.Listening{node, board, shell} {
		if n := s.Tries(); len(n) != 0 {
			t.Errorf("a password was offered: %v", n)
		}
	}
	// Nothing is trusted by looking: an address nobody records is nobody's business.
	if keys, _ := l.s.HostKeysFor(l.ctx, l.s.Read(), "", "127.0.1.1", sshPort); len(keys) != 0 {
		t.Errorf("a key is trusted: %+v", keys)
	}
}

func TestSignInOnce(t *testing.T) {
	l := newLab(t)
	who := pretend.Machine{Hostname: "cn01.example.com", Manufacturer: "Example", Model: "R1", Serial: "S1", UUID: "4c4c4544-0000-1000-8000-000000000001", MAC: "00:11:22:33:44:55", User: "root", Password: "right"}
	board := who
	board.User, board.MAC = "admin", "00:11:22:33:44:66"
	asks := pretend.Machine{User: "root", Password: "other", Asks: true}
	node, bmc, stranger := l.ssh("127.0.1.1", who), l.redfish("127.0.1.2", board), l.ssh("127.0.1.3", asks)
	r := l.scan(model.ScanInput{Targets: "127.0.1.1-3", SSHCredentialID: l.cred("os", "ssh_password", "root", "right"), BMCCredentialID: l.cred("board", "bmc", "admin", "right")})
	if len(r.Machines) != 2 || r.Scan.State != "done" || r.Waiting != 0 {
		t.Fatalf("%+v %+v", r.Scan, r.Machines)
	}
	m := r.Machines[0]
	if m.SSH == nil || m.BMC == nil || m.Name != "cn01" || m.Serial != "S1" || m.Model != "R1" || m.SSH.OS != "Example Linux 9" ||
		!slices.Equal([]string(m.SSH.MACs), []string{who.MAC}) || !slices.Equal([]string(m.BMC.MACs), []string{board.MAC}) {
		t.Errorf("the machine: %+v ssh %+v bmc %+v", m, m.SSH, m.BMC)
	}
	if f := at(t, r, "127.0.1.3"); f.SignIn != model.SignInRefused {
		t.Errorf("a refusal: %+v", f)
	}
	// The job ends with how many machines there are: two, of three addresses that answered.
	job, err := l.s.GetJob(l.ctx, l.s.Read(), r.Scan.JobID)
	var end Summary
	if err != nil || json.Unmarshal([]byte(job.Summary), &end) != nil || end != (Summary{Machines: 2, New: 2, Found: 3, SSH: 2, BMC: 1, SignedIn: 2, Refused: 1}) {
		t.Errorf("the summary: %+v, %v", end, err)
	}
	// Once each: not as a password and again as an answer.
	for name, s := range map[string]*pretend.Listening{"the node": node, "the BMC": bmc, "the stranger": stranger} {
		if n := s.Tries(); len(n) != 1 {
			t.Errorf("%s was offered %d passwords", name, len(n))
		}
	}
}

// A password that the first machines refuse is kept from the rest, and the first are those there
// are most of.
func TestPasswordIsHeldBack(t *testing.T) {
	l := newLab(t)
	var all []*pretend.Listening
	for _, h := range []string{"1", "2", "3", "4", "5", "6"} {
		all = append(all, l.ssh("127.0.1."+h, pretend.Machine{User: "root", Password: "other"}))
	}
	cred := l.cred("os", "ssh_password", "root", "right")
	r := l.scan(model.ScanInput{Targets: "127.0.1.1-6", SSH: true, SSHCredentialID: cred})
	count := map[string]int{}
	for _, m := range r.Machines {
		count[m.SSH.SignIn]++
	}
	tries := 0
	for _, s := range all {
		tries += len(s.Tries())
	}
	if count[model.SignInRefused] != MaxRefusals || count[model.SignInHeld] != 3 || tries != MaxRefusals {
		t.Errorf("%v after %d tries", count, tries)
	}

	// Three switches that refuse it stand before four servers that take it.
	for _, h := range []string{"11", "12", "13"} {
		l.ssh("127.0.1."+h, pretend.Machine{Banner: "SSH-2.0-switch", User: "root", Password: "other"})
	}
	for _, h := range []string{"14", "15", "16", "17"} {
		l.ssh("127.0.1."+h, pretend.Machine{Hostname: "cn" + h, User: "root", Password: "right"})
	}
	r = l.scan(model.ScanInput{Targets: "127.0.1.11-17", SSH: true, SSHCredentialID: cred})
	for _, h := range []string{"14", "15", "16", "17"} {
		if f := at(t, r, "127.0.1."+h); f.SignIn != model.SignInOK {
			t.Errorf("%s: %s", h, f.SignIn)
		}
	}
}

// The secret does not go to an address where another key is trusted, nor to a recorded device.
func TestNoSignInWhereItIsNotDue(t *testing.T) {
	l := newLab(t)
	who := pretend.Machine{User: "root", Password: "right"}
	changed, recorded := l.ssh("127.0.1.1", who), l.ssh("127.0.1.2", who)
	here := "127.0.1.2"
	l.write(func(tx *sql.Tx) error {
		if _, err := l.s.CreateDevice(store.AsSystem(l.ctx, "test"), tx, &model.DeviceInput{Name: "cn02", Kind: "server", Status: "active", Face: "front", HeightU: 1, Bays: 1, Bay: 1, HostIP: &here, SSHPort: sshPort, BMCProtocol: "auto", BMCTLS: "pin", PDUPhases: 1}, false); err != nil {
			return err
		}
		return l.s.TrustHostKey(l.ctx, tx, "", "127.0.1.1", sshPort, "ecdsa-sha2-nistp256", "SHA256:another", []byte("another"))
	})
	r := l.scan(model.ScanInput{Targets: "127.0.1.1-2", SSH: true, SSHCredentialID: l.cred("os", "ssh_password", "root", "right")})
	if f := at(t, r, "127.0.1.1"); f.SignIn != model.SignInChanged {
		t.Errorf("another key: %+v", f)
	}
	if f := at(t, r, "127.0.1.2"); f.SignIn != model.SignInKnown {
		t.Errorf("a recorded device: %+v", f)
	}
	if m := r.Machines[1]; m.State != StateRecorded || m.Device == nil || m.Device.Name != "cn02" {
		t.Errorf("%+v", m)
	}
	if len(changed.Tries())+len(recorded.Tries()) != 0 {
		t.Error("a password was offered")
	}
}

func TestThroughAJumpHost(t *testing.T) {
	l := newLab(t)
	jump := l.up(pretend.SSH("127.0.2.1:20022", pretend.Machine{User: "jump", Password: "pass"}))
	l.ssh("127.0.1.1", pretend.Machine{Hostname: "cn01", Serial: "S1", User: "root", Password: "right"})
	l.redfish("127.0.1.2", pretend.Machine{Serial: "S1", User: "admin", Password: "right"})
	l.up(pretend.IPMI("127.0.1.3:20623"))
	path := func(secret string) *int64 {
		cred := l.cred("jump "+secret, "ssh_password", "jump", secret)
		var id int64
		l.write(func(tx *sql.Tx) (err error) {
			id, err = l.s.CreateAccessPath(l.ctx, tx, &model.AccessPathInput{Name: "via " + secret, Hops: []model.Hop{{Host: "127.0.2.1", Port: sshPort, CredentialID: *cred}}})
			return err
		})
		return &id
	}
	in := model.ScanInput{Targets: "127.0.1.1-4", AccessPathID: path("pass"),
		SSHCredentialID: l.cred("os", "ssh_password", "root", "right"), BMCCredentialID: l.cred("board", "bmc", "admin", "right")}
	r := l.scan(in)
	// IPMI is UDP, which no SSH host forwards.
	if len(r.Machines) != 1 || r.Machines[0].SSH == nil || r.Machines[0].BMC == nil || r.Machines[0].SSH.SignIn != model.SignInOK || r.Machines[0].BMC.SignIn != model.SignInOK {
		t.Fatalf("%+v %+v", r.Scan, r.Machines)
	}
	if n := jump.Tries(); len(n) != 1 {
		t.Errorf("the jump host was signed in to %d times", len(n))
	}
	// A jump host that refuses ends the scan at once, and says so.
	in.AccessPathID = path("wrong")
	r = l.scan(in)
	if r.Scan.State != "failed" || !strings.Contains(r.Scan.Error, "jump host 1 (127.0.2.1)") || len(r.Machines) != 0 {
		t.Errorf("a jump host that refuses: %+v", r.Scan)
	}
	if n := jump.Tries(); len(n) > 3 {
		t.Errorf("the jump host was offered %d passwords", len(n))
	}
}

// gateway is one that stands on this machine, and goes to all addresses but one.
type gateway struct {
	mu    sync.Mutex
	dials map[string]int
	only  string
	gone  bool
}

func (g *gateway) Gateway(id int64, name string) *collect.Gateway {
	return &collect.Gateway{ID: id, Name: name,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, _, _ := net.SplitHostPort(address)
			g.mu.Lock()
			g.dials[network+" "+host]++
			gone, no := g.gone, host == "127.0.1.9" || g.only != "" && host != g.only
			g.mu.Unlock()
			switch {
			case gone:
				return nil, collect.Errorf(collect.GatewayOffline, "the gateway %s is not connected", name)
			case no:
				return nil, collect.Errorf(collect.GatewayRefused, "the gateway %s does not go to %s", name, host)
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
		Lookup: func(_ context.Context, name string) ([]netip.Addr, error) {
			if name == "cn01" {
				return []netip.Addr{netip.MustParseAddr("127.0.1.1")}, nil
			}
			return nil, &net.DNSError{Name: name, IsNotFound: true}
		}}
}
func (g *gateway) Linked(int64) (bool, time.Time, time.Duration) { return !g.gone, time.Time{}, 0 }
func (g *gateway) Since(int64) time.Time                         { return time.Time{} }
func (g *gateway) Filling(int64, collect.Side) bool              { return false }
func (g *gateway) Did(int64, collect.Side)                       {}

// Another network is looked at from the gateway that stands in it: its names, its IPMI, and what the gateway goes to.
func TestFromAGateway(t *testing.T) {
	l := newLab(t)
	g := &gateway{dials: map[string]int{}}
	l.access.SetGateways(g)
	l.ssh("127.0.1.1", pretend.Machine{Hostname: "cn01", Serial: "S1", User: "root", Password: "right"})
	l.redfish("127.0.1.2", pretend.Machine{Serial: "S1", User: "admin", Password: "right"})
	l.up(pretend.IPMI("127.0.1.3:20623"))
	l.ssh("127.0.1.9", pretend.Machine{Hostname: "not-to-be-seen"})
	var id, path int64
	l.write(func(tx *sql.Tx) (err error) {
		if id, err = l.s.CreateGateway(l.ctx, tx, &model.GatewayInput{Name: "Busan"}); err != nil {
			return err
		}
		path, err = l.s.CreateAccessPath(l.ctx, tx, &model.AccessPathInput{Name: "by Busan", GatewayID: &id})
		return err
	})
	in := model.ScanInput{Targets: "cn01 127.0.1.2-9", AccessPathID: &path, BMC: true, SSH: true,
		SSHCredentialID: l.cred("os", "ssh_password", "root", "right"), BMCCredentialID: l.cred("board", "bmc", "admin", "right")}
	r := l.scan(in)
	if r.Scan.State != "done" || r.Scan.Via != model.Chain(id, nil) || len(r.Scan.Unresolved) != 0 {
		t.Fatalf("%+v", r.Scan)
	}
	if one := at(t, r, "127.0.1.1"); one.SignIn != model.SignInOK || one.Hostname != "cn01" {
		t.Errorf("%+v", one)
	}
	if one := at(t, r, "127.0.1.2"); one.SignIn != model.SignInOK {
		t.Errorf("%+v", one)
	}
	if one := at(t, r, "127.0.1.3"); !one.IPMI {
		t.Errorf("%+v", one)
	}
	if len(r.Machines) != 2 {
		t.Errorf("%d machines", len(r.Machines))
	}
	if g.dials["udp 127.0.1.3"] == 0 || g.dials["tcp 127.0.1.1"] < 2 {
		t.Errorf("not from the gateway: %v", g.dials)
	}
	// More addresses than jump hosts carry, as there is no such limit here.
	if _, err := l.m.Plan(l.ctx, model.ScanInput{Targets: "10.0.0.0/20", SSHPort: sshPort, AccessPathID: &path, SSH: true}); err != nil {
		t.Errorf("a network of 4096: %v", err)
	}

	// Nothing found where it does not go is no news of the network, and neither is it while it is away.
	g.only = "127.0.9.9"
	r = l.scan(in)
	if r.Scan.State != "failed" || !strings.Contains(r.Scan.Error, "does not go to") || r.Scan.ErrorClass != collect.GatewayRefused {
		t.Errorf("%+v", r.Scan)
	}
	g.only, g.gone = "", true
	in.Targets = "127.0.1.1-9"
	if r = l.scan(in); r.Scan.State != "failed" || !strings.Contains(r.Scan.Error, "is not connected") || r.Scan.ErrorClass != collect.GatewayOffline {
		t.Errorf("%+v", r.Scan)
	}
}

func TestNames(t *testing.T) {
	l := newLab(t)
	l.ssh("127.0.1.1", pretend.Machine{})
	l.m.lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		if name == "nowhere" {
			return nil, &net.DNSError{Name: name, IsNotFound: true}
		}
		return []netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("127.0.1.1")}, nil
	}
	// Two names of one address and the address itself are one find.
	r := l.scan(model.ScanInput{Targets: "cn01, nowhere alias 127.0.1.1", SSH: true})
	if len(r.Machines) != 1 || r.Machines[0].Name != "cn01" || !slices.Equal([]string(r.Scan.Unresolved), []string{"nowhere"}) || r.Scan.Done != 4 {
		t.Errorf("%+v %+v", r.Scan, r.Machines)
	}
}

func TestOneAtATimeAndStopped(t *testing.T) {
	l := newLab(t)
	// A port that never speaks keeps the scan at work.
	mute, err := net.Listen("tcp", "127.0.1.1:20022")
	if err != nil {
		t.Fatal(err)
	}
	defer mute.Close()
	l.ssh("127.0.1.2", pretend.Machine{})
	first := l.start(model.ScanInput{Targets: "127.0.1.1-2", SSH: true})
	p, err := l.m.Plan(l.ctx, model.ScanInput{Targets: "127.0.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.m.Start(l.ctx, p, nil, "test", nil); !errors.Is(err, ErrRunning) {
		t.Errorf("a second scan beside the first: %v", err)
	}
	for len(l.read().Machines) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if err := l.j.Cancel(first.JobID); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	r := l.wait()
	// What was found before the stop stays.
	if r.Scan.State != "canceled" || len(r.Machines) != 1 || time.Since(began) > 3*time.Second {
		t.Errorf("after the stop: %+v, %d machines, %s", r.Scan, len(r.Machines), time.Since(began))
	}
	// The next one takes its place.
	if r := l.scan(model.ScanInput{Targets: "127.0.1.3", SSH: true}); r.Scan.ID == first.ID || len(r.Machines) != 0 {
		t.Errorf("%+v", r)
	}
}

// A server that went down during a scan shows what was found, and that the scan was cut off.
func TestRestartDuringAScan(t *testing.T) {
	l := newLab(t)
	l.write(func(tx *sql.Tx) error {
		job, err := l.s.CreateJob(l.ctx, tx, JobKind, nil, "test", 10, nil)
		if err != nil {
			return err
		}
		id, err := l.s.CreateScan(l.ctx, tx, &model.Scan{JobID: job, ScanInput: model.ScanInput{Targets: "192.0.2.0/28", SSH: true, SSHPort: 22}, Addresses: 10})
		if err != nil {
			return err
		}
		return l.s.AddFind(l.ctx, tx, &model.ScanFind{ScanID: id, Side: "ssh", Address: "192.0.2.1", Port: 22, SignIn: model.SignInWaiting})
	})
	if r := l.read(); r.Waiting != 1 {
		t.Errorf("at work: %+v", r)
	}
	if _, err := jobs.New(l.ctx, l.s, events.New(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if r := l.read(); r.Scan.State != "interrupted" || len(r.Machines) != 1 || r.Waiting != 0 {
		t.Errorf("after the restart: %+v", r.Scan)
	}
}

func TestPlanRefuses(t *testing.T) {
	l := newLab(t)
	bmc := l.cred("board", "bmc", "admin", "x")
	gone := int64(99)
	for _, c := range []struct {
		in    model.ScanInput
		field string
	}{
		{model.ScanInput{Targets: "192.0.2.300"}, "targets"},
		{model.ScanInput{Targets: "10.0.0.0/8"}, "targets"},
		{model.ScanInput{Targets: "192.0.2.1", AccessPathID: &gone}, "access_path_id"},
		{model.ScanInput{Targets: "192.0.2.1", SSHCredentialID: bmc}, "ssh_credential_id"},
		{model.ScanInput{Targets: "192.0.2.1", BMCCredentialID: &gone}, "bmc_credential_id"},
	} {
		_, err := l.m.Plan(l.ctx, c.in)
		var f *FieldError
		if !errors.As(err, &f) || f.Field != c.field {
			t.Errorf("%+v: %v", c.in, err)
		}
	}
	// A credential for a side that is not looked for is let be.
	if p, err := l.m.Plan(l.ctx, model.ScanInput{Targets: "192.0.2.1", SSH: true, BMCCredentialID: bmc}); err != nil || p.bmc != nil || p.in.BMCCredentialID != nil {
		t.Errorf("%v", err)
	}
}
