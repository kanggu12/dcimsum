package collect

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// plant is a set of BMCs, by address, that do what they are told after a moment.
type plant struct {
	fakeBMC
	mu    sync.Mutex
	boxes map[string]*box
	// when are the times orders went out, over all of them.
	when []time.Time
	// signIns are the targets sessions were opened to.
	signIns []BMCTarget
}

// box is one BMC and its machine.
type box struct {
	power     string
	lastReset string
	boot      string
	always    bool
	light     string
	actions   []string
	// openErr and sendErr are what it answers a sign-in and an order with; stuck has the
	// machine ignore every order, and gone has the BMC stop answering once it got one.
	openErr, sendErr error
	stuck, gone      bool
	// deaf does the order and loses the answer.
	deaf bool
	// takes is how long the machine needs.
	takes time.Duration
	at    time.Time
	next  string
	sent  []string
	opens int
	open  int
	away  time.Time
	back  time.Time
}

// now is the machine's power at this moment.
func (b *box) now() string {
	if b.next != "" && time.Now().After(b.at) {
		b.power, b.next = b.next, ""
	}
	return b.power
}

func (p *plant) Open(_ context.Context, t BMCTarget, _ Order) (BMCSession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signIns = append(p.signIns, t)
	b := p.boxes[t.Address]
	if b == nil {
		return nil, Errorf(Unreachable, "nothing at %s", t.Address)
	}
	b.opens++
	if b.openErr != nil {
		return nil, b.openErr
	}
	if b.gone && len(b.sent) > 0 {
		return nil, Errorf(Unreachable, "no answer")
	}
	b.open++
	return &line{p: p, b: b}, nil
}

func (p *plant) Answers(_ context.Context, t BMCTarget, _ string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, now := p.boxes[t.Address], time.Now()
	return now.Before(b.away) || now.After(b.back)
}

// line is a session with a box.
type line struct {
	p *plant
	b *box
}

func (l *line) Source() string { return "redfish" }

func (l *line) Close(context.Context) {
	l.p.mu.Lock()
	defer l.p.mu.Unlock()
	l.b.open--
}

func (l *line) State(context.Context, bool) (*BMCState, error) {
	l.p.mu.Lock()
	defer l.p.mu.Unlock()
	if l.b.gone && len(l.b.sent) > 0 {
		return nil, Errorf(Unreachable, "no answer")
	}
	return &BMCState{Power: l.b.now(), LastReset: l.b.lastReset, BootDevice: l.b.boot, BootAlways: l.b.always, BootDevices: []string{BootNone, BootNetwork},
		Identify: l.b.light, Actions: l.b.actions}, nil
}

func (l *line) Send(_ context.Context, o Order) error {
	l.p.mu.Lock()
	defer l.p.mu.Unlock()
	b := l.b
	b.sent = append(b.sent, o.Action)
	l.p.when = append(l.p.when, time.Now())
	if b.sendErr != nil {
		return b.sendErr
	}
	if !b.stuck {
		b.now()
		b.at = time.Now().Add(b.takes)
		switch o.Action {
		case OrderOn:
			b.next = PowerOn
		case OrderShutdown, OrderForceOff:
			b.next = PowerOff
		case OrderRestart, OrderForceRestart:
			if b.lastReset != "" {
				b.lastReset += "+"
			}
		case OrderBoot:
			b.boot, b.always = o.Device, o.Always
		case OrderIdentifyOn:
			b.light = "on"
		case OrderBMCRestart:
			b.away, b.back = time.Now().Add(20*time.Millisecond), time.Now().Add(600*time.Millisecond)
		}
	}
	if b.deaf {
		return &Error{Class: Timeout, Detail: "no answer", Err: ErrUnanswered}
	}
	return nil
}

// all are the orders a Redfish BMC takes.
func allOrders() []string { return slices.Clone(Orders) }

// powerEnv is a manager with devices whose BMCs are boxes, at the speed of a test.
type powerEnv struct {
	*env
	p    *plant
	cred int64
}

func newPowerEnv(t *testing.T) *powerEnv {
	t.Helper()
	e := newEnv(t)
	p := &plant{boxes: map[string]*box{}}
	p.source = "redfish"
	// The reading after an order says what the machine is then.
	p.fn = func(t BMCTarget, _ Scope) (*Result, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		b := p.boxes[t.Address]
		if b == nil || b.gone {
			return nil, Errorf(Unreachable, "no answer")
		}
		state := b.now()
		if state != PowerOff {
			state = PowerOn
		}
		return &Result{Facts: map[string]any{"bmc.power_state": state}, Missing: map[string]string{}}, nil
	}
	e.m.bmc = p
	e.m.powerTimes = powerTimes{poll: 5 * time.Millisecond, slowPoll: 5 * time.Millisecond, slowAfter: time.Minute, switching: 300 * time.Millisecond,
		blind: 60 * time.Millisecond, setting: 60 * time.Millisecond, bmcGone: 500 * time.Millisecond, bmcBack: 2 * time.Second, shutdown: 300 * time.Millisecond,
		idle: 10 * time.Millisecond, stagger: time.Nanosecond}
	return &powerEnv{env: e, p: p, cred: e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})}
}

// box adds a device with a BMC.
func (e *powerEnv) box(name, power string) (int64, *box) {
	e.t.Helper()
	addr := name + ".bmc.example"
	b := &box{power: power, actions: allOrders(), boot: BootNone, light: "off", lastReset: "t0"}
	e.p.mu.Lock()
	e.p.boxes[addr] = b
	e.p.mu.Unlock()
	dev := e.device(name, func(d *model.DeviceInput) { d.BMCAddress, d.BMCProtocol = ptr(addr), "auto" })
	e.give(dev, "bmc", e.cred)
	return dev, b
}

// start gives an order without waiting for it.
func (e *powerEnv) start(o Order, ids ...int64) int64 {
	e.t.Helper()
	id, err := e.m.Power(e.ctx, ids, o, nil, "kim", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// order gives one and returns what became of each device, by name.
func (e *powerEnv) order(o Order, ids ...int64) map[string]model.PowerAction {
	e.t.Helper()
	job := e.start(o, ids...)
	if j := e.wait(job); j.State != "done" || j.Done != int64(len(ids)) {
		e.t.Fatalf("the job: %+v", j)
	}
	return e.actions(job)
}

// reached waits until a BMC has got an order. That it goes out is written down before it does, so
// a job that is stopped as soon as that is written may be stopped before anything was sent.
func (e *powerEnv) reached(b *box) {
	e.t.Helper()
	eventually(e.t, func() bool {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		return len(b.sent) > 0
	})
}

func (e *powerEnv) actions(job int64) map[string]model.PowerAction {
	e.t.Helper()
	list, _, err := e.s.ListPowerActions(e.ctx, e.s.Read(), store.PowerActionFilter{JobID: job})
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]model.PowerAction{}
	for _, a := range list {
		out[a.DeviceName] = a
	}
	return out
}

// Every end an order can have, and what is kept of it.
func TestPowerOutcomes(t *testing.T) {
	refused := Errorf(Refused, "the BMC refused it (409)")
	for _, c := range []struct {
		name  string
		power string
		order Order
		set   func(b *box)
		state string
		class string
		// sent are the orders the BMC got.
		sent  string
		after string
	}{
		{"turned on", PowerOff, Order{Action: OrderOn}, nil, PowerConfirmed, "", "on", PowerOn},
		{"on already", PowerOn, Order{Action: OrderOn}, nil, PowerAlready, "", "", PowerOn},
		{"off already", PowerOff, Order{Action: OrderShutdown}, nil, PowerAlready, "", "", PowerOff},
		{"shut down", PowerOn, Order{Action: OrderShutdown}, func(b *box) { b.takes = 50 * time.Millisecond }, PowerConfirmed, "", "shutdown", PowerOff},
		{"does not go off", PowerOn, Order{Action: OrderShutdown}, func(b *box) { b.stuck = true }, PowerSent, NotSeen, "shutdown", PowerOn},
		{"refused", PowerOn, Order{Action: OrderForceOff}, func(b *box) { b.sendErr = refused }, PowerFailed, Refused, "force_off", ""},
		{"cannot", PowerOn, Order{Action: OrderForceOff}, func(b *box) { b.actions = []string{OrderOn} }, PowerFailed, Unsupported, "", ""},
		{"no answer, and done", PowerOn, Order{Action: OrderForceOff}, func(b *box) { b.deaf = true }, PowerConfirmed, "", "force_off", PowerOff},
		{"no answer, and nothing", PowerOn, Order{Action: OrderForceOff}, func(b *box) { b.deaf, b.stuck = true, true }, PowerFailed, Timeout, "force_off", PowerOn},
		{"the BMC goes too", PowerOn, Order{Action: OrderForceOff}, func(b *box) { b.gone = true }, PowerSent, Unreachable, "force_off", ""},
		{"restarted, by its clock", PowerOn, Order{Action: OrderForceRestart}, nil, PowerConfirmed, "", "force_restart", PowerOn},
		{"restarted, nothing shows it", PowerOn, Order{Action: OrderForceRestart}, func(b *box) { b.lastReset = "" }, PowerSent, NotSeen, "force_restart", PowerOn},
		{"restart of one that is off", PowerOff, Order{Action: OrderForceRestart}, nil, PowerFailed, IsOff, "", PowerOff},
		{"restart by hand", PowerOn, Order{Action: OrderRestart}, func(b *box) { b.actions = []string{OrderOn, OrderShutdown} }, PowerConfirmed, "", "shutdown on", PowerOn},
		{"restart of one that stays on", PowerOn, Order{Action: OrderRestart}, func(b *box) { b.actions, b.stuck = []string{OrderOn, OrderShutdown}, true }, PowerSent, NotSeen, "shutdown", PowerOn},
		{"boot device", PowerOn, Order{Action: OrderBoot, Device: BootNetwork, Always: true}, nil, PowerConfirmed, "", "boot", PowerOn},
		{"boot device as it is", PowerOn, Order{Action: OrderBoot, Device: BootNone}, nil, PowerAlready, "", "", PowerOn},
		{"boot device it has not", PowerOn, Order{Action: OrderBoot, Device: BootBIOS}, nil, PowerFailed, Unsupported, "", ""},
		{"light that says nothing", PowerOn, Order{Action: OrderIdentifyOff}, func(b *box) { b.light = "" }, PowerSent, NotSeen, "identify_off", PowerOn},
		{"BMC restarted", PowerOn, Order{Action: OrderBMCRestart}, nil, PowerConfirmed, "", "bmc_restart", PowerOn},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newPowerEnv(t)
			dev, b := e.box("node", c.power)
			if c.set != nil {
				c.set(b)
			}
			a := e.order(c.order, dev)["node"]
			if a.State != c.state || a.ErrorClass != c.class || a.PowerAfter != c.after {
				t.Errorf("ended as %s %q %q (%s), want %s %q %q", a.State, a.ErrorClass, a.PowerAfter, a.ErrorDetail, c.state, c.class, c.after)
			}
			e.p.mu.Lock()
			defer e.p.mu.Unlock()
			if got := strings.Join(b.sent, " "); got != c.sent {
				t.Errorf("the BMC got %q, want %q", got, c.sent)
			}
			// When an order went out is kept, and only then: a BMC that said no took nothing.
			if went := c.sent != "" && c.class != Refused; (a.SentAt != nil) != went || a.FinishedAt == nil || a.Actor != "kim" {
				t.Errorf("kept %+v", a)
			}
			if b.open != 0 {
				t.Errorf("%d sessions left open", b.open)
			}
		})
	}
}

// A device that cannot be reached, or whose reach or credential waits for someone, gets nothing.
func TestPowerRefusedBeforeSending(t *testing.T) {
	e := newPowerEnv(t)
	dead := e.device("dead", func(d *model.DeviceInput) { d.BMCAddress, d.BMCProtocol = ptr("dead.bmc.example"), "auto" })
	e.give(dead, "bmc", e.cred)
	none := e.device("none", nil)
	wrong, wb := e.box("wrong", PowerOn)
	wb.openErr = Errorf(AuthFailed, "refused")
	held, hb := e.box("held", PowerOn)
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = 'lee' WHERE id = ?", held)
		return err
	})
	got := e.order(Order{Action: OrderForceOff}, dead, none, wrong, held)
	for name, class := range map[string]string{"dead": Unreachable, "none": NotConfigured, "wrong": AuthFailed, "held": ReachUnconfirmed} {
		if a := got[name]; a.State != PowerFailed || a.ErrorClass != class || a.SentAt != nil {
			t.Errorf("%s: %s %s, want failed %s", name, a.State, a.ErrorClass, class)
		}
	}
	if hb.opens != 0 {
		t.Error("the credential went to a device whose address waits for an admin")
	}
	// The refusals count with those of collection, and the third one pauses the credential.
	for range AuthStrikes - 1 {
		e.order(Order{Action: OrderForceOff}, wrong)
	}
	opens := wb.opens
	if a := e.order(Order{Action: OrderForceOff}, wrong)["wrong"]; a.ErrorClass != Paused || wb.opens != opens {
		t.Errorf("after %d refusals: %s, and %d more sign-ins", AuthStrikes, a.ErrorClass, wb.opens-opens)
	}
}

// Two orders for one device do not overlap, and the one refused sends nothing to the others it
// named either.
func TestPowerOverlap(t *testing.T) {
	e := newPowerEnv(t)
	one, b1 := e.box("one", PowerOn)
	two, b2 := e.box("two", PowerOn)
	b1.takes = 100 * time.Millisecond
	job := e.start(Order{Action: OrderShutdown}, one)
	var busy *store.PowerBusyError
	if _, err := e.m.Power(e.ctx, []int64{two, one}, Order{Action: OrderForceRestart}, nil, "lee", nil); !errors.As(err, &busy) || !slices.Equal(busy.Names, []string{"one"}) {
		t.Fatalf("a second order: %v", err)
	}
	e.wait(job)
	if len(b2.sent) != 0 || e.count("SELECT count(*) FROM jobs") != 1 {
		t.Errorf("the refused order left something behind: %v", b2.sent)
	}
	if a := e.order(Order{Action: OrderOn}, one, two); a["one"].State != PowerConfirmed || a["two"].State != PowerAlready {
		t.Errorf("after the first was over: %+v", a)
	}
}

// Machines that start do so one after the other, those that were on already take no turn, and a
// machine that waits long signs in again for it.
func TestPowerStagger(t *testing.T) {
	e := newPowerEnv(t)
	const gap = 300 * time.Millisecond
	e.m.powerTimes.stagger = gap
	var ids []int64
	for _, n := range []string{"a", "b", "c"} {
		id, _ := e.box(n, PowerOff)
		ids = append(ids, id)
	}
	on, _ := e.box("on", PowerOn)
	e.order(Order{Action: OrderOn}, append(ids, on)...)
	if len(e.p.when) != 3 {
		t.Fatalf("%d orders went out, want 3", len(e.p.when))
	}
	for i := 1; i < 3; i++ {
		// The turns are a gap apart; when an order reaches the BMC also depends on how busy this
		// machine is. Half the gap is far from both at once and from that.
		if d := e.p.when[i].Sub(e.p.when[i-1]); d < gap/2 {
			t.Errorf("machine %d started %v after the one before", i+1, d)
		}
	}
}

// A job that is canceled stops sending, and says of each device how far it got.
func TestPowerCanceled(t *testing.T) {
	e := newPowerEnv(t)
	e.m.powerTimes.stagger, e.m.powerTimes.switching = 10*time.Second, 10*time.Second
	first, b1 := e.box("first", PowerOff)
	b1.stuck = true
	job := e.start(Order{Action: OrderOn}, first)
	e.reached(b1)
	second, b2 := e.box("second", PowerOff)
	later := e.start(Order{Action: OrderOn}, second)
	eventually(t, func() bool {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		return b2.opens > 0
	})
	for _, id := range []int64{job, later} {
		if err := e.m.jobs.Cancel(id); err != nil {
			t.Fatal(err)
		}
		if j := e.wait(id); j.State != "canceled" {
			t.Errorf("job %+v", j)
		}
	}
	if a := e.actions(job)["first"]; a.State != PowerSent || a.ErrorClass != Stopped {
		t.Errorf("the one that went out: %+v", a)
	}
	if a := e.actions(later)["second"]; a.State != PowerCanceled || a.SentAt != nil || len(b2.sent) != 0 {
		t.Errorf("the one that waited: %+v, sent %v", a, b2.sent)
	}
}

// The server stops in the middle: what was under way is interrupted, whether the server had
// time to say so or not, and the next start sends nothing again.
func TestPowerInterrupted(t *testing.T) {
	e := newPowerEnv(t)
	e.m.powerTimes.shutdown = 10 * time.Second
	dev, b := e.box("node", PowerOn)
	b.stuck = true
	job := e.start(Order{Action: OrderShutdown}, dev)
	e.reached(b)
	e.m.jobs.Shutdown(e.ctx)
	if a := e.actions(job)["node"]; a.State != PowerInterrupted || a.SentAt == nil {
		t.Errorf("after a stop: %+v", a)
	}
	if j, _ := e.s.GetJob(e.ctx, e.s.Read(), job); j.State != "interrupted" {
		t.Errorf("the job is %s", j.State)
	}
	// A server that was killed leaves the order open; the next one closes it.
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE power_actions SET state = 'running', finished_at = NULL")
		if err == nil {
			_, err = tx.Exec("UPDATE jobs SET state = 'running', finished_at = NULL")
		}
		return err
	})
	if _, err := jobs.New(e.ctx, e.s, e.ev, e.m.log); err != nil {
		t.Fatal(err)
	}
	if a := e.actions(job)["node"]; a.State != PowerInterrupted || a.FinishedAt == nil {
		t.Errorf("after a kill: %+v", a)
	}
	if len(b.sent) != 1 {
		t.Errorf("sent %v", b.sent)
	}
}

// A machine turned off from here is off on purpose: neither that nor its silence is a fault, and
// both are again once it has been on.
func TestTurnedOffIsNoFault(t *testing.T) {
	e := newPowerEnv(t)
	dev, b := e.box("node", PowerOn)
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET host_ip = '192.0.2.10' WHERE id = ?", dev)
		return err
	})
	key := e.cred2("ssh")
	e.give(dev, "ssh", key)
	open := func() string {
		t.Helper()
		list, _, err := e.s.ListIssues(e.ctx, e.s.Read(), store.IssueFilter{DeviceID: dev})
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, i := range list {
			codes = append(codes, i.Code)
		}
		slices.Sort(codes)
		return strings.Join(codes, " ")
	}
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		if b.now() == PowerOff {
			return nil, Errorf(Unreachable, "no answer")
		}
		return okResult("node"), nil
	})
	power := func(s string) {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		b.power = s
	}
	e.order(Order{Action: OrderShutdown}, dev)
	e.collect([]int64{dev}, "ssh", "bmc")
	e.collect([]int64{dev}, "ssh", "bmc")
	if got := open(); got != "" {
		t.Errorf("turned off from here, its faults are %q", got)
	}
	d, err := e.s.GetDevice(e.ctx, e.s.Read(), dev)
	if err != nil || d.Observed.TurnedOffAt == nil || d.Observed.TurnedOffBy != "kim" || d.Observed.PowerState != "off" {
		t.Errorf("the device says %+v, %v", d.Observed, err)
	}
	// Someone presses the button, and later it goes off by itself.
	power(PowerOn)
	e.collect([]int64{dev}, "ssh", "bmc")
	power(PowerOff)
	e.collect([]int64{dev}, "ssh", "bmc")
	if got := open(); got != "power_off ssh" {
		t.Errorf("off by itself, its faults are %q", got)
	}
	// Turned on from here: it is on, and what was a fault of its silence is over once it answers.
	b.takes = 30 * time.Millisecond
	e.order(Order{Action: OrderOn}, dev)
	if got := open(); got != "ssh" {
		t.Errorf("turned on from here, its faults are %q", got)
	}
	e.collect([]int64{dev}, "ssh")
	if got := open(); got != "" {
		t.Errorf("up again, its faults are %q", got)
	}
	// A shutdown the BMC refuses changes nothing of what it is when it goes off.
	e.p.mu.Lock()
	b.sendErr = Errorf(Refused, "no")
	e.p.mu.Unlock()
	e.order(Order{Action: OrderShutdown}, dev)
	if d, _ := e.s.GetDevice(e.ctx, e.s.Read(), dev); d.Observed.TurnedOffAt != nil {
		t.Error("a refused shutdown marked the device as turned off")
	}
}

// cred2 makes an SSH credential.
func (e *powerEnv) cred2(name string) int64 {
	return e.env.cred(name, "ssh_password", "root", "none", vault.Secret{Secret: "pw"})
}

// eventually waits until cond holds.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for range 2000 {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("it did not happen")
}
