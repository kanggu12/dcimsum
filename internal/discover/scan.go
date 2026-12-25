package discover

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// JobKind is the kind of a scan's job.
const JobKind = "scan"

// MaxRefusals is how many machines may refuse a password before one has taken it. After them it
// is kept from the rest: a directory (LDAP, Active Directory) counts the refusals of all the
// machines that ask it together, and locks the account at five or so.
const MaxRefusals = 3

// The sizes and times of a scan.
const (
	// atOnce is how many addresses are looked at at once, straight from the server. A silent
	// one takes its full wait, so a /24 takes ten seconds and a /20 two minutes.
	atOnce = 96
	// slotsThrough is how many connections go through the jump hosts at once, two an address.
	// With waitThrough it keeps the connections sshd still tries after the scan gave up on them
	// below its 1024 open files.
	slotsThrough = 24
	// atOnceFrom is how many addresses are looked at at once from a gateway, which has no such limit: three connections
	// an address, that all go over its one line.
	atOnceFrom = 32
	// wait is how long an address may take to accept a connection. On a server room's network
	// the answer takes a millisecond; a second try of a lost packet goes out after one second.
	wait        = 3 * time.Second
	waitThrough = 4 * time.Second
	// signInsAtOnce is how many machines are signed in to at once, once one took the credential.
	signInsAtOnce = 16
	sshTime       = 45 * time.Second
	bmcTime       = 60 * time.Second
	// nameTime is how long DNS may take for one name.
	nameTime = 3 * time.Second
)

// Access is what a scan needs of collection: the credentials and the jump hosts a person picked.
type Access interface {
	OpenCredential(ctx context.Context, id int64, kinds ...string) (*model.Credential, collect.Auth, error)
	OpenPath(ctx context.Context, id int64) (collect.Path, error)
}

// BMCs is the BMC side: what a BMC says to anyone, and who it is once signed in to.
type BMCs interface {
	Look(ctx context.Context, address string, dial collect.Dialer) (*redfish.Service, error)
	Read(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (string, *collect.Result, error)
}

// Manager runs scans, one at a time.
type Manager struct {
	store  *store.Store
	jobs   *jobs.Manager
	events *events.Broker
	access Access
	bmcs   BMCs
	log    *slog.Logger
	busy   atomic.Bool

	// What tests replace: the ports of BMCs, which are the same everywhere else, and DNS.
	redfishPort int
	ipmiPort    int
	lookup      func(ctx context.Context, name string) ([]netip.Addr, error)
	reverse     func(ctx context.Context, address string) ([]string, error)
}

// New makes a manager.
func New(s *store.Store, j *jobs.Manager, ev *events.Broker, access Access, bmcs BMCs, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Manager{
		store: s, jobs: j, events: ev, access: access, bmcs: bmcs, log: log, redfishPort: 443, ipmiPort: 623,
		lookup: func(ctx context.Context, name string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
		},
		reverse: net.DefaultResolver.LookupAddr,
	}
}

// ErrRunning is for a scan asked for while one is at work.
var ErrRunning = errors.New("a scan is running")

// FieldError is something in the request that cannot be used, with the field it is in.
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

// credential is one a person picked for this scan, opened.
type credential struct {
	id   int64
	auth collect.Auth
	sudo string
	gate *gate
}

// Plan is a scan that can be started: the addresses read, the credentials and the path opened.
type Plan struct {
	in      model.ScanInput
	targets []target
	path    collect.Path
	ssh     *credential
	bmc     *credential
}

// Addresses is how many addresses the plan looks at; a name counts as one.
func (p *Plan) Addresses() int { return len(p.targets) }

// Plan reads what is asked for and opens what it needs. Nothing is sent to anywhere.
func (m *Manager) Plan(ctx context.Context, in model.ScanInput) (*Plan, error) {
	in.Targets = strings.TrimSpace(in.Targets)
	if !in.SSH && !in.BMC {
		in.SSH, in.BMC = true, true
	}
	if in.SSHPort == 0 {
		in.SSHPort = 22
	}
	p := &Plan{in: in}
	limit := MaxAddresses
	var err error
	if in.AccessPathID != nil {
		if p.path, err = m.access.OpenPath(ctx, *in.AccessPathID); err != nil {
			return nil, &FieldError{"access_path_id", err}
		}
		if len(p.path.Hops) > 0 {
			limit = MaxThrough
		}
	}
	if p.targets, err = parse(in.Targets, limit); err != nil {
		return nil, &FieldError{"targets", err}
	}
	// A credential for a side that is not looked for is dropped, not refused: a page keeps the
	// choice while its switch is off.
	if !in.SSH {
		p.in.SSHCredentialID = nil
	}
	if !in.BMC {
		p.in.BMCCredentialID = nil
	}
	if id := p.in.SSHCredentialID; id != nil {
		c, a, err := m.access.OpenCredential(ctx, *id, "ssh_password", "ssh_key")
		if err != nil {
			return nil, &FieldError{"ssh_credential_id", err}
		}
		p.ssh = &credential{id: *id, auth: a, sudo: c.Sudo, gate: newGate(a.Password != "")}
	}
	if id := p.in.BMCCredentialID; id != nil {
		_, a, err := m.access.OpenCredential(ctx, *id, "bmc")
		if err != nil {
			return nil, &FieldError{"bmc_credential_id", err}
		}
		p.bmc = &credential{id: *id, auth: a, gate: newGate(true)}
	}
	return p, nil
}

// Start starts a plan as a job. save is run with a function that stores the scan, so that the
// caller can write it and who asked for it in one; without it the scan is stored by itself.
func (m *Manager) Start(ctx context.Context, p *Plan, userID *int64, actor string, save func(write func(tx *sql.Tx) (*model.Scan, error)) error) (*model.Scan, error) {
	if !m.busy.CompareAndSwap(false, true) {
		return nil, ErrRunning
	}
	// The job starts at once and waits for the scan it belongs to.
	ready := make(chan int64, 1)
	job, err := m.jobs.Start(ctx, jobs.Spec{Kind: JobKind, UserID: userID, Actor: actor, Total: int64(len(p.targets)), Params: map[string]any{"targets": Shortened(p.in.Targets)}},
		func(ctx context.Context, j *jobs.Job) (any, error) {
			defer m.busy.Store(false)
			id, ok := <-ready
			if !ok {
				return nil, errors.New("the scan could not be stored")
			}
			return m.run(ctx, j, id, p)
		})
	if err != nil {
		m.busy.Store(false)
		return nil, err
	}
	v := &model.Scan{JobID: job, ScanInput: p.in, Via: collect.Chain(p.path), Addresses: int64(len(p.targets))}
	write := func(tx *sql.Tx) (*model.Scan, error) {
		id, err := m.store.CreateScan(ctx, tx, v)
		if err != nil {
			return nil, err
		}
		v.ID = id
		return m.store.LastScan(ctx, tx)
	}
	var out *model.Scan
	if save == nil {
		save = func(write func(tx *sql.Tx) (*model.Scan, error)) error {
			return m.store.Write(ctx, func(tx *sql.Tx) error { _, err := write(tx); return err })
		}
	}
	err = save(func(tx *sql.Tx) (s *model.Scan, err error) {
		out, err = write(tx)
		return out, err
	})
	if err != nil {
		close(ready)
		return nil, err
	}
	ready <- v.ID
	return out, nil
}

// Shortened is the targets for the list of jobs and the audit log, where a pasted list of a
// thousand names would fill the page.
func Shortened(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "..."
	}
	return s
}

// Summary is what a scan's job ends with.
type Summary struct {
	// Machines is how many there are: the two sides of one are one. New are those no device is.
	Machines int `json:"machines"`
	New      int `json:"new"`
	// Found is how many addresses answered.
	Found    int `json:"found"`
	SSH      int `json:"ssh"`
	BMC      int `json:"bmc"`
	SignedIn int `json:"signed_in"`
	Refused  int `json:"refused"`
	Held     int `json:"held"`
}

// round is one scan at work.
type round struct {
	*Manager
	p    *Plan
	id   int64
	job  *jobs.Job
	ssh  *sshx.Collector
	keys *collect.HostKeyStore
	// dial goes from the gateway and through the jump hosts; nil without any.
	dial collect.Dialer
	via  string
	// denied is that the gateway does not go to an address, and open whether it went to any.
	denied atomic.Pointer[collect.Error]
	open   atomic.Bool

	mu    sync.Mutex
	finds []*model.ScanFind
	told  time.Time
}

// run looks at every address, then signs in to what answered.
func (m *Manager) run(ctx context.Context, j *jobs.Job, id int64, p *Plan) (any, error) {
	r := &round{Manager: m, p: p, id: id, job: j, keys: collect.NewHostKeys(m.store), via: collect.Chain(p.path)}
	r.ssh = sshx.NewFor(slotsThrough, waitThrough)
	defer r.ssh.Close()
	// Whatever becomes of it, the pages see the last state.
	defer m.events.Changed("scan", id)
	if len(p.path.Hops) > 0 {
		if err := r.ssh.Reach(ctx, p.path, r.keys); err != nil {
			return nil, err
		}
	}
	if r.dial = r.ssh.Dialer(p.path, r.keys); r.dial != nil && len(p.path.Hops) == 0 {
		// Jump hosts bound this by themselves (NewFor).
		from := r.dial
		r.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, waitThrough)
			defer cancel()
			return from(ctx, network, address)
		}
	}
	list, err := r.resolve(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.lookAll(ctx, list); err != nil {
		return nil, err
	}
	if err := r.signInAll(ctx); err != nil {
		return nil, err
	}
	var s Summary
	for _, f := range r.finds {
		s.Found++
		if f.Side == model.SideBMC {
			s.BMC++
		} else {
			s.SSH++
		}
		switch f.SignIn {
		case model.SignInOK:
			s.SignedIn++
		case model.SignInRefused:
			s.Refused++
		case model.SignInHeld:
			s.Held++
		}
	}
	rep, err := Read(ctx, r.store, r.store.Read())
	if err != nil {
		return nil, err
	}
	s.Machines = len(rep.Machines)
	for _, x := range rep.Machines {
		if x.State == StateNew {
			s.New++
		}
	}
	return s, ctx.Err()
}

// resolve finds the addresses of the names. Those without one are kept with the scan; two names
// of one address are one target.
func (r *round) resolve(ctx context.Context) ([]target, error) {
	var lost model.Tags
	var mu sync.Mutex
	if err := each(ctx, 16, len(r.p.targets), func(ctx context.Context, i int) error {
		t := &r.p.targets[i]
		if t.name == "" {
			return nil
		}
		nctx, cancel := context.WithTimeout(ctx, nameTime)
		defer cancel()
		lookup := r.lookup
		if g := r.p.path.Gateway; g != nil && len(r.p.path.Hops) == 0 && g.Lookup != nil {
			// A name of that network is known there.
			lookup = g.Lookup
		}
		got, err := lookup(nctx, t.name)
		if err == nil && len(got) > 0 {
			// IPv4 first: it is what a server room's machines are reached on when they have both.
			t.addr = got[0].Unmap()
			for _, a := range got {
				if a.Unmap().Is4() {
					t.addr = a.Unmap()
					break
				}
			}
		}
		if err != nil || !t.addr.IsValid() || usable(t.addr, t.name) != nil {
			t.addr = netip.Addr{}
			mu.Lock()
			lost = append(lost, t.name)
			mu.Unlock()
			r.job.Step(true)
		}
		return ctx.Err()
	}); err != nil {
		return nil, err
	}
	if len(lost) > 0 {
		sort.Strings(lost)
		if err := r.store.Write(ctx, func(tx *sql.Tx) error { return r.store.SetScanUnresolved(ctx, tx, r.id, lost) }); err != nil {
			return nil, err
		}
	}
	var out []target
	seen := map[netip.Addr]bool{}
	for _, t := range r.p.targets {
		if !t.addr.IsValid() {
			continue
		}
		if seen[t.addr] {
			r.job.Step(false)
			continue
		}
		seen[t.addr] = true
		out = append(out, t)
	}
	return out, nil
}

// safely runs one step of a scan and turns a panic in it into an error. What answers at an
// address may be anything, and a reader that stumbles over it must not end the server.
func safely(step func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("a scan stopped on an internal fault", "panic", r, "stack", string(debug.Stack()))
			err = errors.New("an internal fault; the server's log has it")
		}
	}()
	return step()
}

// each runs fn for 0 to n-1, some at once, and stops at the first error.
func each(ctx context.Context, some, n int, fn func(ctx context.Context, i int) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(some, n) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if err := safely(func() error { return fn(ctx, i) }); err != nil {
					stop(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return nil
}

// lookAll looks at the addresses and stores what answered as it goes.
func (r *round) lookAll(ctx context.Context, list []target) error {
	err := each(ctx, r.some(atOnce, atOnceFrom), len(list), func(ctx context.Context, i int) error {
		f, err := r.look(ctx, list[i])
		if err != nil {
			return err
		}
		if f != nil {
			if err := r.store.Write(ctx, func(tx *sql.Tx) error { return r.store.AddFind(ctx, tx, f) }); err != nil {
				return err
			}
			r.mu.Lock()
			r.finds = append(r.finds, f)
			r.mu.Unlock()
			r.tell()
		}
		r.job.Step(false)
		return nil
	})
	if denied := r.denied.Load(); err == nil && denied != nil && !r.open.Load() {
		// Nothing was found, and that is no news of the network.
		return denied
	}
	return err
}

// some is how many are done at once: straight, from a gateway, or through jump hosts, which carry the fewest.
func (r *round) some(straight, from int) int {
	switch {
	case len(r.p.path.Hops) > 0:
		return slotsThrough / 2
	case r.p.path.Gateway != nil:
		return from
	}
	return straight
}

// tell has the pages read the scan again, once a second at most.
func (r *round) tell() {
	r.mu.Lock()
	due := time.Since(r.told) > time.Second
	if due {
		r.told = time.Now()
	}
	r.mu.Unlock()
	if due {
		r.events.Changed("scan", r.id)
	}
}

// look knocks on one address, on every door at once, and says what is there: nil for nothing.
// Nothing is signed in to. An error is one that ends the scan (a jump host that went away).
func (r *round) look(ctx context.Context, t target) (*model.ScanFind, error) {
	address := t.addr.String()
	var srv *sshx.Server
	var svc *redfish.Service
	var ipmi bool
	var sshErr, bmcErr error
	var wg sync.WaitGroup
	if r.p.in.SSH {
		wg.Go(func() {
			// The type of key that is trusted there, so that the server shows that one.
			types, _ := r.hostKeys().(collect.HostKeyTypes).KnownTypes(ctx, address, int(r.p.in.SSHPort))
			r.door(address, func() { srv, sshErr = sshx.Look(ctx, r.dial, address, int(r.p.in.SSHPort), types, wait) })
		})
	}
	if r.p.in.BMC {
		wg.Go(func() {
			dial := r.dial
			if dial == nil {
				dial = (&net.Dialer{Timeout: wait}).DialContext
			}
			r.door(address, func() { svc, bmcErr = r.bmcs.Look(ctx, r.bmcAddress(address), dial) })
		})
		if len(r.p.path.Hops) == 0 {
			// UDP, which no jump host passes on.
			wg.Go(func() { r.door(address, func() { ipmi = r.askIPMI(ctx, address) }) })
		}
	}
	wg.Wait()
	for _, err := range []*error{&sshErr, &bmcErr} {
		var ce *collect.Error
		if errors.As(*err, &ce) && ce.Class == collect.GatewayRefused {
			// The gateway goes to some networks and not to itself: one address that is left out is no end of the scan.
			r.denied.Store(ce)
			return nil, ctx.Err()
		}
	}
	if err := cmpErr(ctx.Err(), sshErr, bmcErr); err != nil {
		return nil, err
	}
	r.open.Store(true)
	f := &model.ScanFind{ScanID: r.id, Address: address, Name: t.name, MACs: model.Tags{}}
	if srv != nil {
		f.Banner = srv.Banner
	}
	switch {
	case svc != nil || ipmi:
		// A BMC: the SSH server many of them have is the BMC's own shell, not the machine's.
		f.Side, f.IPMI, f.Port = model.SideBMC, ipmi, int64(r.ipmiPort)
		if svc != nil {
			f.Port, f.Redfish = int64(r.redfishPort), "yes"
			if svc.Version != "" {
				f.Redfish = svc.Version
			}
			f.Manufacturer, f.Model = svc.Vendor, svc.Product
			if svc.Cert != nil {
				f.Fingerprint, f.Subject = collect.TLSFingerprint(svc.Cert), svc.Cert.Subject.String()
			}
		}
	case srv != nil:
		f.Side, f.Port = model.SideSSH, r.p.in.SSHPort
		if srv.Key != nil {
			f.KeyType, f.PublicKey, f.Fingerprint = srv.KeyType, srv.Key, collect.SSHFingerprint(srv.Key)
		}
	default:
		return nil, nil
	}
	if f.Name == "" && r.dial == nil {
		// The server's own DNS says nothing of addresses behind a jump host.
		f.Name = r.called(ctx, address)
	}
	return f, nil
}

// door knocks on one door of an address. A fault in reading the answer counts as no answer there,
// and the rest of the scan goes on.
func (r *round) door(address string, knock func()) {
	if err := safely(func() error { knock(); return nil }); err != nil {
		r.log.Warn("the answer of an address could not be read", "address", address)
	}
}

// cmpErr is the first error there is.
func cmpErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// bmcAddress is an address as a BMC's is written: with the port only where it is not the usual.
func (r *round) bmcAddress(address string) string {
	if r.redfishPort == 443 {
		return address
	}
	return net.JoinHostPort(address, strconv.Itoa(r.redfishPort))
}

// askIPMI tells whether a BMC answers IPMI at an address.
func (r *round) askIPMI(ctx context.Context, address string) bool {
	dial := r.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: wait}).DialContext
	}
	conn, err := dial(ctx, "udp", net.JoinHostPort(address, strconv.Itoa(r.ipmiPort)))
	if err != nil {
		return false
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	return collect.AskIPMI(ctx, conn) == nil
}

// called is what DNS calls an address, empty when it calls it nothing.
func (r *round) called(ctx context.Context, address string) string {
	nctx, cancel := context.WithTimeout(ctx, nameTime)
	defer cancel()
	names, err := r.reverse(nctx, address)
	if err != nil || len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(names[0], ".")
}

// hostKeys checks the keys of the hosts looked at, as reached on the path.
func (r *round) hostKeys() collect.HostKeys { return collect.KeysVia(r.keys, r.p.path) }

// signInAll signs in to what was found with the credentials that were picked, each machine once.
func (r *round) signInAll(ctx context.Context) error {
	var list []*model.ScanFind
	known, err := r.knownAddresses(ctx)
	if err != nil {
		return err
	}
	if err := r.store.Write(ctx, func(tx *sql.Tx) error {
		list = nil
		for _, f := range r.finds {
			if r.credential(f) == nil {
				continue
			}
			changed, err := r.keyChanged(ctx, tx, f)
			if err != nil {
				return err
			}
			switch {
			case changed:
				// Another key is trusted there. Who answers now may be anyone.
				f.SignIn = model.SignInChanged
			case f.Side == model.SideSSH && f.Fingerprint == "":
				f.SignIn, f.SignInDetail = model.SignInFailed, "no SSH algorithm in common"
			case known[f.Side+" "+f.Address]:
				f.SignIn = model.SignInKnown
			default:
				f.SignIn = model.SignInWaiting
				list = append(list, f)
			}
			if err := r.store.UpdateFind(ctx, tx, f); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	r.events.Changed("scan", r.id)
	commonFirst(list)
	return each(ctx, r.some(signInsAtOnce, signInsAtOnce), len(list), func(ctx context.Context, i int) error { return r.signIn(ctx, list[i]) })
}

// credential is the one picked for a find, nil when none was.
func (r *round) credential(f *model.ScanFind) *credential {
	if f.Side == model.SideBMC {
		return r.p.bmc
	}
	return r.p.ssh
}

// commonFirst puts the machines there are most of first, told by what they say of themselves:
// the first few decide whether a password is used on the rest, and a switch or a printer at the
// start of the network would refuse it for all the servers after it.
func commonFirst(list []*model.ScanFind) {
	look := func(f *model.ScanFind) string { return f.Side + f.Banner + f.Redfish + f.Manufacturer + f.Model }
	count := map[string]int{}
	for _, f := range list {
		count[look(f)]++
	}
	slices.SortStableFunc(list, func(a, b *model.ScanFind) int { return count[look(b)] - count[look(a)] })
}

// knownAddresses are the sides and addresses of recorded devices reached the way this scan goes.
func (r *round) knownAddresses(ctx context.Context) (map[string]bool, error) {
	list, err := r.store.ListKnown(ctx, r.store.Read())
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, k := range list {
		if k.HostIP != nil && samePath(k.AccessPathID, r.p.in.AccessPathID) {
			out[model.SideSSH+" "+plain(*k.HostIP)] = true
		}
		if k.BMCAddress != nil && samePath(k.BMCAccessPathID, r.p.in.AccessPathID) {
			out[model.SideBMC+" "+bmcHost(*k.BMCAddress)] = true
		}
	}
	return out, nil
}

// samePath tells whether two ways are the same one; nil is straight.
func samePath(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// plain is an address in the one form they are compared in, without a prefix length.
func plain(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "/")
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().String()
	}
	return strings.ToLower(s)
}

// bmcHost is the address within a recorded BMC address, which may have a port or be a URL.
func bmcHost(s string) string {
	a, err := bmc.ParseAddress(s)
	if err != nil {
		return ""
	}
	return plain(a.Host)
}

// keyChanged tells whether another key is trusted at a find's address than the one it showed.
func (r *round) keyChanged(ctx context.Context, q store.Querier, f *model.ScanFind) (bool, error) {
	if f.Fingerprint == "" {
		return false, nil
	}
	if f.Side == model.SideBMC {
		pin, err := r.store.TLSPinFor(ctx, q, r.via, f.Address, f.Port)
		return pin != nil && pin.Fingerprint != f.Fingerprint, err
	}
	keys, err := r.store.HostKeysFor(ctx, q, r.via, f.Address, f.Port)
	if err != nil || len(keys) == 0 {
		return false, err
	}
	for _, k := range keys {
		if k.Fingerprint == f.Fingerprint {
			return false, nil
		}
	}
	return true, nil
}

// signIn signs in to one find once, and stores who it turned out to be. Only a fault of the jump
// hosts or of the store ends the scan.
func (r *round) signIn(ctx context.Context, f *model.ScanFind) error {
	cred := r.credential(f)
	leave := cred.gate.enter(ctx)
	if leave == nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f.SignIn = model.SignInHeld
		return r.keep(ctx, f)
	}
	var res *collect.Result
	// A fault in reading one machine is that machine's failed sign-in, not the scan's end.
	err := safely(func() (err error) {
		if f.Side == model.SideBMC {
			res, err = r.askBMC(ctx, f, cred)
		} else {
			res, err = r.askSSH(ctx, f, cred)
		}
		return err
	})
	class := ""
	if err != nil {
		class = collect.ClassOf(err)
	}
	if ctx.Err() != nil {
		// Stopped on the way: whether it would have worked is not known.
		leave(undecided)
		return ctx.Err()
	}
	var hop *collect.HopError
	if errors.As(err, &hop) {
		leave(undecided)
		return err
	}
	if res != nil && (err == nil || len(res.Facts) > 0) {
		// What was read before a run broke off is as true as the rest.
		leave(taken)
		f.SignIn, f.SignInDetail = model.SignInOK, ""
		r.learn(f, res)
		return r.keep(ctx, f)
	}
	switch class {
	case collect.AuthFailed:
		leave(refused)
		f.SignIn = model.SignInRefused
	case collect.HostKeyChanged, collect.TLSPinChanged:
		leave(undecided)
		f.SignIn = model.SignInChanged
	default:
		leave(undecided)
		f.SignIn, f.SignInDetail = model.SignInFailed, oneLine(err)
	}
	return r.keep(ctx, f)
}

// oneLine is an error for a row of the page.
func oneLine(err error) string {
	if err == nil {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > 300 {
		return string(r[:300])
	}
	return s
}

// keep stores a find again.
func (r *round) keep(ctx context.Context, f *model.ScanFind) error {
	if err := r.store.Write(ctx, func(tx *sql.Tx) error {
		if f.SignIn == model.SignInOK {
			// As collection does: an admin sees which credentials are in use.
			if err := r.store.TouchCredential(ctx, tx, r.credential(f).id); err != nil {
				return err
			}
		}
		return r.store.UpdateFind(ctx, tx, f)
	}); err != nil {
		return err
	}
	r.tell()
	return nil
}

// askSSH signs in over SSH and reads which machine it is.
func (r *round) askSSH(ctx context.Context, f *model.ScanFind, c *credential) (*collect.Result, error) {
	sctx, cancel := context.WithTimeout(ctx, sshTime)
	defer cancel()
	sudo := c.sudo
	if sudo == "" {
		sudo = "none"
	}
	t := collect.SSHTarget{Name: f.Address, Address: f.Address, Port: int(f.Port), Gateway: r.p.path.Gateway, Hops: r.p.path.Hops, Auth: c.auth, Sudo: sudo}
	return r.ssh.Identify(sctx, t, seenKey{keyType: f.KeyType, fingerprint: f.Fingerprint}, r.keys)
}

// askBMC signs in to a BMC and reads which machine it is in: over Redfish where it has it, and
// over the one protocol only, so that a wrong password is refused once.
func (r *round) askBMC(ctx context.Context, f *model.ScanFind, c *credential) (*collect.Result, error) {
	bctx, cancel := context.WithTimeout(ctx, bmcTime)
	defer cancel()
	t := collect.BMCTarget{Name: f.Address, Address: r.bmcAddress(f.Address), Protocol: "redfish", TLS: "pin",
		Username: c.auth.Username, Password: c.auth.Password, Dial: r.dial, Pins: seenCert(f.Fingerprint)}
	if len(r.p.path.Hops) == 0 {
		t.Gateway = r.p.path.Gateway
	}
	if f.Redfish == "" {
		t.Protocol, t.Address = "ipmi", net.JoinHostPort(f.Address, strconv.Itoa(r.ipmiPort))
	}
	_, res, err := r.bmcs.Read(bctx, t, collect.Who)
	return res, err
}

// seenKey takes the host key the machine showed when it was found, and no other: the secret goes
// to the machine on the page, not to one that took its address since. Nothing is trusted for
// later by it; that is done when the machine is added.
type seenKey struct{ keyType, fingerprint string }

func (s seenKey) Check(_ context.Context, address string, _ int, _ string, key []byte) error {
	if s.fingerprint == "" || collect.SSHFingerprint(key) != s.fingerprint {
		return collect.Errorf(collect.HostKeyChanged, "%s showed another host key than a moment ago", address)
	}
	return nil
}

// KnownTypes asks the server for the key it showed.
func (s seenKey) KnownTypes(context.Context, string, int) ([]string, error) {
	return []string{s.keyType}, nil
}

// seenCert is seenKey for a BMC's certificate, by its fingerprint.
type seenCert string

func (s seenCert) Check(_ context.Context, address string, _ int, cert *x509.Certificate) error {
	if s == "" || collect.TLSFingerprint(cert) != string(s) {
		return collect.Errorf(collect.TLSPinChanged, "%s showed another certificate than a moment ago", address)
	}
	return nil
}

// learn takes over what signing in told.
func (r *round) learn(f *model.ScanFind, res *collect.Result) {
	set := func(to *string, keys ...string) {
		for _, k := range keys {
			if v, _ := res.Facts[k].(string); v != "" {
				*to = v
				return
			}
		}
	}
	if f.Side == model.SideBMC {
		set(&f.Manufacturer, "bmc.system.manufacturer")
		set(&f.Model, "bmc.system.model")
		set(&f.Serial, "bmc.system.serial")
		set(&f.UUID, "bmc.system.uuid")
		f.Hostname = res.Hostname
	} else {
		set(&f.Manufacturer, "system.manufacturer")
		set(&f.Model, "system.product")
		set(&f.Serial, "system.serial")
		set(&f.UUID, "system.uuid")
		set(&f.Hostname, "os.hostname")
		set(&f.OS, "os.name")
	}
	f.UUID = strings.ToLower(f.UUID)
	macs := map[string]bool{}
	for _, a := range res.Addresses {
		if mac := bmc.MAC(a.MAC); mac != "" {
			macs[mac] = true
		}
	}
	f.MACs = model.Tags{}
	for mac := range macs {
		f.MACs = append(f.MACs, mac)
	}
	sort.Strings(f.MACs)
}

// How signing in came out, for the gate.
const (
	undecided = iota
	taken
	refused
)

// gate keeps a password from being refused by every machine of a network. Until one machine has
// taken it, it is tried on one machine at a time, and after MaxRefusals it is tried no more. A
// private key goes in freely: nothing locks an account over one.
type gate struct {
	counts bool
	// turn is held by the one machine that is tried while nothing is proven.
	turn   chan struct{}
	mu     sync.Mutex
	proven bool
	no     int
}

func newGate(counts bool) *gate { return &gate{counts: counts, turn: make(chan struct{}, 1)} }

// enter waits for a machine's turn. It gives the function to call with how it came out, or nil
// when the credential may not be tried on it.
func (g *gate) enter(ctx context.Context) func(how int) {
	free := func(int) {}
	if !g.counts || g.open() {
		return free
	}
	select {
	case g.turn <- struct{}{}:
	case <-ctx.Done():
		return nil
	}
	// It may have been decided while this one waited.
	g.mu.Lock()
	proven, over := g.proven, g.no >= MaxRefusals
	g.mu.Unlock()
	if proven || over {
		<-g.turn
		if proven {
			return free
		}
		return nil
	}
	return func(how int) {
		g.mu.Lock()
		switch how {
		case taken:
			g.proven = true
		case refused:
			g.no++
		}
		g.mu.Unlock()
		<-g.turn
	}
}

// open tells whether a machine has taken the credential.
func (g *gate) open() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.proven
}
