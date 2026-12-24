package collect

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// PowerJob is the kind of the jobs that give orders to BMCs.
const PowerJob = "power"

// Settings of orders, with their defaults.
const (
	// SettingPowerStagger is the seconds between two machines that start.
	SettingPowerStagger = "power.stagger_sec"
	// SettingPowerWait is the seconds an operating system may take to shut down.
	SettingPowerWait = "power.wait_sec"

	DefaultPowerStagger = 2
	DefaultPowerWait    = 300
)

// How an order on one device ended.
const (
	PowerAlready     = "already"
	PowerConfirmed   = "confirmed"
	PowerSent        = "sent"
	PowerFailed      = "failed"
	PowerCanceled    = "canceled"
	PowerInterrupted = "interrupted"
)

// powerTimes are how long the steps of an order may take. Tests shorten them.
type powerTimes struct {
	// poll is the time between two looks at a machine that changes, and slowPoll the same once
	// it has taken longer than slowAfter.
	poll, slowPoll, slowAfter time.Duration
	// switching is how long a BMC may take to turn the power on or off, which asks nobody.
	switching time.Duration
	// blind is how long a restart is watched on a BMC that keeps no time of the last reset: a
	// power that never went off shows nothing then, however long one looks.
	blind time.Duration
	// setting is how long a boot device or a light may take to show.
	setting time.Duration
	// bmcGone and bmcBack are how long a restarting BMC may take to go, and to come back.
	bmcGone, bmcBack time.Duration
	// shutdown and stagger take the place of the settings when they are not 0: a setting is in
	// whole seconds.
	shutdown, stagger time.Duration
	// idle is the longest a session is held without a question, while a machine waits for its
	// turn: IPMI ends one after a minute, and BMCs have few of them.
	idle time.Duration
	// drainPoll is the time between two looks at nodes that are being emptied: each look signs in
	// to a machine of the cluster or asks its API.
	drainPoll time.Duration
	// answerWait is how long a machine that was turned on may take until its nodes answer their
	// clusters, before they are left out of work; answerPoll is the time between two looks.
	answerWait, answerPoll time.Duration
	// drainUnit is what one of an order's drain_wait counts: a second, and less in tests.
	drainUnit time.Duration
}

var defaultPowerTimes = powerTimes{
	poll: 2 * time.Second, slowPoll: 5 * time.Second, slowAfter: 30 * time.Second,
	switching: 90 * time.Second, blind: time.Minute, setting: 15 * time.Second,
	bmcGone: time.Minute, bmcBack: 10 * time.Minute, idle: 5 * time.Second,
	drainPoll: 15 * time.Second, answerWait: 20 * time.Minute, answerPoll: 15 * time.Second, drainUnit: time.Second,
}

// Power gives an order to devices' BMCs, as a job, and returns the job's id. A device that has
// an order going on refuses them all with a *store.PowerBusyError. with, when there is one, is
// written together with the job: without the one there is not the other.
func (m *Manager) Power(ctx context.Context, deviceIDs []int64, o Order, userID *int64, actor string, with func(tx *sql.Tx, jobID int64) error) (int64, error) {
	var ids []int64
	for _, id := range deviceIDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, errors.New("collect: no devices")
	}
	if !slices.Contains(Orders, o.Action) {
		return 0, errors.New("collect: unknown order " + o.Action)
	}
	row := model.PowerAction{Action: o.Action, Actor: actor}
	params := map[string]any{"device_ids": ids, "action": o.Action}
	// Through outlets, an order switches them on, off, or off and on; one outlet is of one PDU.
	switch o.Options.Via {
	case "", model.ViaBMC:
		row.Via = model.ViaBMC
	case model.ViaOutlets, model.ViaOutlet:
		if !slices.Contains(OutletOrders, o.Action) {
			return 0, errors.New("collect: outlets take no order " + o.Action)
		}
		if o.Options.Via == model.ViaOutlet && (len(ids) != 1 || o.Options.Outlet == "") {
			return 0, errors.New("collect: one outlet is of one PDU")
		}
		row.Via, row.Outlet = o.Options.Via, o.Options.Outlet
		params["via"] = row.Via
		if row.Outlet != "" {
			params["outlet"] = row.Outlet
		}
	default:
		return 0, errors.New("collect: no way " + o.Options.Via)
	}
	if o.Action == OrderBoot {
		row.BootDevice, row.BootAlways = o.Device, o.Always
		params["boot_device"], params["boot_always"] = o.Device, o.Always
	}
	// Taking nodes out of work goes with orders that end what runs, and putting them back with
	// those that leave the machine on; elsewhere the options mean nothing and are not kept.
	if o.Options.Drain && endsWork(o.Action) {
		row.Drain, row.DrainWait = true, min(max(o.Options.DrainWait, 60), maxDrainWait)
		params["drain"], params["drain_wait"] = true, row.DrainWait
	}
	if o.Options.PutBack && startsAgain(o.Action) {
		row.PutBack = true
		params["put_back"] = true
	}
	spec := jobs.Spec{Kind: PowerJob, UserID: userID, Actor: actor, Total: int64(len(ids)), Params: params,
		// The orders are there as soon as the job is: whoever looks next sees that the devices
		// are busy, and an order that overlaps is refused before anything is sent.
		With: func(tx *sql.Tx, id int64) error {
			if with != nil {
				if err := with(tx, id); err != nil {
					return err
				}
			}
			return m.store.OpenPowerActions(ctx, tx, id, ids, row)
		}}
	return m.jobs.Start(ctx, spec, func(ctx context.Context, j *jobs.Job) (any, error) {
		// Read also when the job was stopped already: each order still has to be ended.
		list, err := m.store.JobPowerActions(context.WithoutCancel(ctx), m.store.Read(), j.ID)
		if err != nil {
			return nil, err
		}
		var mu sync.Mutex
		counts := map[string]int{}
		var wg sync.WaitGroup
		for i := range list {
			a := &list[i]
			wg.Add(1)
			go func() {
				defer wg.Done()
				m.carryOut(ctx, a)
				mu.Lock()
				counts[a.State]++
				mu.Unlock()
				j.Step(a.State == PowerFailed || a.State == PowerInterrupted)
			}()
		}
		wg.Wait()
		return counts, nil
	})
}

// BMCNow signs in to a device's BMC and reads what orders act on, as it is now.
func (m *Manager) BMCNow(ctx context.Context, d *model.Device) (string, *BMCState, error) {
	h, err := m.hand(ctx, d.ID, Order{})
	if err != nil {
		return "", nil, err
	}
	defer h.rest(ctx)
	st, err := h.state(ctx, true)
	if err != nil {
		return "", nil, err
	}
	return h.source, withRestart(st), nil
}

// withRestart adds the restart that is made of a shutdown and a start, for a BMC that has none
// of its own.
func withRestart(st *BMCState) *BMCState {
	if !slices.Contains(st.Actions, OrderRestart) && slices.Contains(st.Actions, OrderShutdown) && slices.Contains(st.Actions, OrderOn) {
		st.Actions = append(slices.Clip(st.Actions), OrderRestart)
	}
	return st
}

// hand is the work of one order on one device: the session, opened when it is needed and again
// when it was lost.
type hand struct {
	m      *Manager
	d      *model.Device
	target *bmcTarget
	order  Order
	open   func(ctx context.Context) (BMCSession, error)
	s      BMCSession
	source string
}

// hand prepares an order for a device: where its BMC is and with what to sign in, read at one
// moment and under the same rules as collection.
func (m *Manager) hand(ctx context.Context, id int64, o Order) (*hand, error) {
	w, err := m.wayTo(ctx, id, SourceBMC)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			err = &Error{Class: Internal, Detail: "reading the device", Err: err}
		}
		return nil, err
	}
	d, t := w.d, w.bmc
	h := &hand{m: m, d: d, order: o}
	if m.standin != nil && m.standin.Covers(ctx, d) {
		sc, ok := m.standin.(StandinController)
		if !ok {
			return nil, Errorf(Unsupported, "%s is a machine of the example, which takes no orders", d.Name)
		}
		h.open = func(context.Context) (BMCSession, error) { return sc.Control(d), nil }
		return h, nil
	}
	if d.ReachUnconfirmed {
		return nil, unconfirmed(d)
	}
	if d.BMCProtocol == "none" {
		return nil, Errorf(NotConfigured, "%s is set to have no BMC", d.Name)
	}
	ctl, ok := m.bmc.(BMCController)
	if !ok {
		return nil, Errorf(Unsupported, "this server cannot give orders to BMCs")
	}
	if w.err != nil {
		return nil, w.err
	}
	if m.isPaused(d.ID, t.credential, t.hopCredentials) {
		// Collecting by hand forgives the refusals, as someone has looked at them then. An
		// order does not: it is sent to many devices at once, and each would add one more.
		return nil, Errorf(Paused, "%s refused the credential %d times in a row; collect from it once the credential is right", d.Name, AuthStrikes)
	}
	h.target = t
	h.open = func(ctx context.Context) (BMCSession, error) {
		s, err := ctl.Open(ctx, t.target, o)
		m.countAuth(d.ID, err, err == nil, t.credential, t.hopCredentials)
		return s, err
	}
	return h, nil
}

// with does one thing over a session, inside the limit on BMCs talked to at once and the time a
// device may take.
func (h *hand) with(ctx context.Context, do func(ctx context.Context, s BMCSession) error) error {
	m := h.m
	leave, err := m.bmcLimit.acquire(ctx, asked, func() int { return m.setting(SettingBMCConcurrency, DefaultBMCConcurrency) })
	if err != nil {
		return &Error{Class: Timeout, Detail: "stopped while waiting for a turn", Err: err}
	}
	defer leave()
	ctx, cancel := m.budget(ctx)
	defer cancel()
	return m.guard(h.d.ID, func() error {
		if h.s == nil {
			s, err := h.open(ctx)
			if err != nil {
				return err
			}
			h.s, h.source = s, s.Source()
		}
		return do(ctx, h.s)
	})
}

// rest signs out. The next use signs in again.
func (h *hand) rest(ctx context.Context) {
	if h.s == nil {
		return
	}
	s := h.s
	h.s = nil
	// Its own panic must not keep the order from being written down.
	_ = h.m.guard(h.d.ID, func() error { s.Close(ctx); return nil })
}

// state reads the machine's state, with a new session if the one there was is gone.
func (h *hand) state(ctx context.Context, full bool) (*BMCState, error) {
	var st *BMCState
	err := h.with(ctx, func(ctx context.Context, s BMCSession) (err error) {
		st, err = s.State(ctx, full)
		return err
	})
	if err != nil {
		h.rest(ctx)
		return nil, err
	}
	return st, nil
}

// outcome is how an order ended.
type outcome struct {
	state  string
	before string
	after  string
	class  string
	detail string
}

// fail is an order that did not work, for the reason of err.
func fail(err error) outcome {
	return outcome{state: PowerFailed, class: ClassOf(err), detail: err.Error()}
}

// carryOut does one order and writes how it went.
func (m *Manager) carryOut(ctx context.Context, a *model.PowerAction) {
	if a.Via == model.ViaOutlets || a.Via == model.ViaOutlet {
		m.carryOutOutlets(ctx, a)
		return
	}
	o := Order{Action: a.Action, Device: a.BootDevice, Always: a.BootAlways}
	var out outcome
	var h *hand
	err := m.guard(a.DeviceID, func() (err error) {
		if h, err = m.hand(ctx, a.DeviceID, o); err != nil {
			return err
		}
		defer h.rest(ctx)
		w := &work{hand: h, a: a}
		out = w.do(ctx)
		// Nodes it took out for a switch that did not come go back into work.
		out = w.giveBack(ctx, out)
		if a.PutBack && startsAgain(a.Action) && (out.state == PowerConfirmed || out.state == PowerAlready) && ctx.Err() == nil {
			// An order that went out and was done started the machine; one that found it on did not.
			w.putBack(ctx, w.took, a.SentAt != nil && out.state == PowerConfirmed)
		}
		return nil
	})
	if err != nil {
		// Nothing a guard catches says how far the order had got; sent_at does.
		before := out.before
		out = fail(err)
		out.before = before
	}
	if ctx.Err() != nil {
		out = stopped(ctx, a, out)
	}
	a.State, a.PowerBefore, a.PowerAfter, a.ErrorClass, a.ErrorDetail = out.state, out.before, out.after, out.class, out.detail
	if h != nil {
		a.Source = h.source
	}
	m.endPower(a)
	// What the machine is now goes into its facts at once, the way every reading does: without
	// it the lists said "on" of a machine that was just turned off until the next round. A BMC
	// that restarts, or that could not be talked to, has nothing to say yet.
	if a.SentAt != nil && ctx.Err() == nil && a.Action != OrderBMCRestart && a.Action != OrderBoot && a.Action != OrderIdentifyOn && a.Action != OrderIdentifyOff {
		m.collectOne(ctx, a.DeviceID, SourceBMC, Status, a.JobID, true, true)
	}
}

// stopped is the end of an order whose job was stopped, by someone or with the server.
func stopped(ctx context.Context, a *model.PowerAction, out outcome) outcome {
	if out.state == PowerConfirmed || out.state == PowerAlready {
		// It was over before that.
		return out
	}
	byHand := errors.Is(context.Cause(ctx), jobs.ErrCanceled)
	switch {
	case !byHand && a.SentAt == nil:
		return outcome{state: PowerInterrupted, before: out.before, class: PowerInterrupted, detail: "the server stopped before anything was sent"}
	case !byHand:
		return outcome{state: PowerInterrupted, before: out.before, after: out.after, class: PowerInterrupted, detail: "the server stopped before it was over; nothing was sent again"}
	case a.SentAt == nil:
		return outcome{state: PowerCanceled, before: out.before}
	}
	return outcome{state: PowerSent, before: out.before, after: out.after, class: Stopped, detail: "the job was canceled after the order had gone out"}
}

// endPower writes an order's end, now or when the disk has room again: an order left open would
// refuse every later one for its device.
func (m *Manager) endPower(a *model.PowerAction) {
	ctx := context.Background()
	end := func(tx *sql.Tx) error { return m.store.FinishPowerAction(ctx, tx, a) }
	if err := m.store.Write(ctx, end); err != nil {
		m.log.Error("storing the end of an order", "device", a.DeviceID, "action", a.Action, "error", err)
		m.mu.Lock()
		m.left = append(m.left, end)
		m.mu.Unlock()
	}
	m.changed(a)
}

// changed tells the pages that show the device.
func (m *Manager) changed(a *model.PowerAction) {
	if m.events != nil {
		m.events.Changed("device", a.DeviceID)
	}
}

// work is an order being carried out.
type work struct {
	*hand
	a *model.PowerAction
	// took are the nodes this order took out of work itself: not those that took no new work
	// before it.
	took []ClusterNode
	// before is how the nodes to put back looked to their clusters just before the order went
	// out, by nodeKey; nil until lookBefore ran.
	before map[string]NodeSeen
}

// drainFirst takes the device's nodes out of work before an order that ends what runs on it, when
// the order says so, and reads the machine again after the wait: someone may have pressed its
// button meanwhile. An error is a failure, with nothing switched.
func (w *work) drainFirst(ctx context.Context, st *BMCState) (*BMCState, error) {
	if !w.a.Drain || !endsWork(w.order.Action) {
		return st, nil
	}
	// takeOut keeps in took the nodes it took out, also those before one that failed.
	if err := w.takeOut(ctx); err != nil {
		return nil, err
	}
	return w.state(ctx, true)
}

// do carries the order out: the state first, then the order, then the state again until it is
// what was asked for.
func (w *work) do(ctx context.Context) outcome {
	if err := w.m.store.Write(ctx, func(tx *sql.Tx) error { return w.m.store.RunPowerAction(ctx, tx, w.a.ID) }); err != nil {
		return fail(&Error{Class: Internal, Detail: "writing the order down", Err: err})
	}
	w.m.changed(w.a)
	st, err := w.state(ctx, true)
	if err != nil {
		return fail(err)
	}
	var out outcome
	switch w.order.Action {
	case OrderOn, OrderShutdown, OrderForceOff:
		out = w.switchPower(ctx, st)
	case OrderRestart, OrderForceRestart:
		out = w.restart(ctx, st)
	case OrderBoot:
		out = w.setting(ctx, st, func(s *BMCState) (bool, bool) {
			return s.BootDevice == w.order.Device && (s.BootAlways == w.order.Always || s.BootDevice == BootNone), s.BootDevice != ""
		})
	case OrderIdentifyOn, OrderIdentifyOff:
		want := "on"
		if w.order.Action == OrderIdentifyOff {
			want = "off"
		}
		out = w.setting(ctx, st, func(s *BMCState) (bool, bool) { return s.Identify == want, s.Identify != "" })
	case OrderBMCRestart:
		out = w.restartBMC(ctx, st)
	}
	out.before = st.Power
	return out
}

// takes tells whether the BMC takes an order, and the failure when it does not: an order that
// cannot work is not sent to see what happens.
func (w *work) takes(st *BMCState, action string) error {
	if slices.Contains(st.Actions, action) {
		return nil
	}
	return Errorf(Unsupported, "the BMC of %s does not offer this", w.d.Name)
}

// send writes that the order goes out and gives it. unanswered says that it went out and that
// nothing came back.
func (w *work) send(ctx context.Context, o Order, before string) (unanswered bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	first := w.a.SentAt == nil
	if first {
		w.a.Source, w.a.PowerBefore = w.source, before
		// The nodes to put back are looked at before the machine is told anything.
		w.lookBefore(ctx)
	}
	if err := w.m.store.Write(ctx, func(tx *sql.Tx) error { return w.m.store.SendPowerAction(ctx, tx, w.a) }); err != nil {
		// Not written down, not sent: an order nobody can see is worse than none.
		return false, &Error{Class: Internal, Detail: "writing the order down", Err: err}
	}
	err = w.with(ctx, func(ctx context.Context, s BMCSession) error { return s.Send(ctx, o) })
	w.m.changed(w.a)
	if errors.Is(err, ErrUnanswered) {
		// The session may have gone with the answer.
		w.rest(ctx)
		return true, err
	}
	if err != nil && first {
		// The BMC said no, or was never reached: the order did not go out after all.
		w.a.SentAt = nil
	}
	return false, err
}

// wait lets time pass, false when the job was stopped meanwhile.
func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// watch looks at the machine until seen says so or the time is up. It returns the last state
// that could be read, and the failure when the last look had one. A look that fails is tried
// again: a BMC is slow to answer while its machine starts.
func (w *work) watch(ctx context.Context, limit time.Duration, full bool, seen func(*BMCState) bool) (bool, *BMCState, error) {
	t := w.m.powerTimes
	start := time.Now()
	var last *BMCState
	var lastErr error
	for {
		every := t.poll
		if time.Since(start) > t.slowAfter {
			every = t.slowPoll
		}
		if time.Since(start)+every > limit || !wait(ctx, every) {
			return false, last, lastErr
		}
		st, err := w.state(ctx, full)
		lastErr = err
		if err != nil {
			switch ClassOf(err) {
			case AuthFailed, Permission, TLSPinChanged, HostKeyChanged:
				// Asking again would only lock the account.
				return false, last, err
			}
			continue
		}
		last = st
		if seen(st) {
			return true, st, nil
		}
	}
}

// seconds is a time as the details of an order say it.
func seconds(d time.Duration) string {
	return strconv.Itoa(int(d.Round(time.Second)/time.Second)) + " seconds"
}

// waitTime is how long an operating system may take to shut down.
func (w *work) waitTime() time.Duration {
	if t := w.m.powerTimes.shutdown; t > 0 {
		return t
	}
	return time.Duration(max(w.m.setting(SettingPowerWait, DefaultPowerWait), 1)) * time.Second
}

// result is the outcome of an order that went out and was watched.
func result(seen, unanswered bool, st *BMCState, err, sendErr error, notSeen string) outcome {
	out := outcome{state: PowerConfirmed}
	if st != nil {
		out.after = st.Power
	}
	switch {
	case seen:
	case unanswered:
		// No answer and no change: it is not known to have arrived, and it may have.
		out.state, out.class, out.detail = PowerFailed, ClassOf(sendErr), sendErr.Error()
	case err != nil:
		out.state, out.class, out.detail = PowerSent, ClassOf(err), "the BMC took the order, and then: "+err.Error()
	default:
		out.state, out.class, out.detail = PowerSent, NotSeen, notSeen
	}
	return out
}

// switchPower turns a machine on or off.
func (w *work) switchPower(ctx context.Context, st *BMCState) outcome {
	want, limit := PowerOff, w.m.powerTimes.switching
	if w.order.Action == OrderOn {
		want = PowerOn
	}
	if st.Power == want {
		return outcome{state: PowerAlready, after: st.Power}
	}
	if err := w.takes(st, w.order.Action); err != nil {
		return fail(err)
	}
	if w.order.Action == OrderOn {
		var err error
		if st, err = w.turn(ctx, st); err != nil {
			return fail(err)
		}
		if st.Power == want {
			return outcome{state: PowerAlready, after: st.Power}
		}
	}
	if w.order.Action != OrderOn {
		// What runs on it ends first, where the order says so.
		var err error
		if st, err = w.drainFirst(ctx, st); err != nil {
			return fail(err)
		}
		if st.Power == want {
			return outcome{state: PowerAlready, after: st.Power}
		}
	}
	if w.order.Action == OrderShutdown {
		limit = w.waitTime()
	}
	unanswered, err := w.send(ctx, w.order, st.Power)
	if err != nil && !unanswered {
		return fail(err)
	}
	seen, last, werr := w.watch(ctx, limit, false, func(s *BMCState) bool { return s.Power == want })
	return result(seen, unanswered, last, werr, err, "the BMC took the order, and the machine was not seen "+want+" within "+seconds(limit))
}

// turn waits until it is this machine's turn to start, so that several do not start at once. The
// state is read again after a long wait: someone may have pressed the button meanwhile.
func (w *work) turn(ctx context.Context, st *BMCState) (*BMCState, error) {
	gap := time.Duration(max(w.m.setting(SettingPowerStagger, DefaultPowerStagger), 0)) * time.Second
	if w.m.powerTimes.stagger > 0 {
		gap = w.m.powerTimes.stagger
	}
	w.m.mu.Lock()
	at := time.Now()
	if w.m.nextStart.After(at) {
		at = w.m.nextStart
	}
	w.m.nextStart = at.Add(gap)
	w.m.mu.Unlock()
	d := time.Until(at)
	if d <= 0 {
		return st, nil
	}
	long := d > w.m.powerTimes.idle
	if long {
		w.rest(ctx)
	}
	if !wait(ctx, d) {
		return nil, ctx.Err()
	}
	if !long {
		return st, nil
	}
	return w.state(ctx, true)
}

// restart restarts a machine, by the BMC's own restart or, where it has none that asks the
// operating system, by a shutdown and a start.
func (w *work) restart(ctx context.Context, st *BMCState) outcome {
	if st.Power == PowerOff {
		return outcome{state: PowerFailed, after: st.Power, class: IsOff, detail: w.d.Name + " is off; turn it on instead"}
	}
	// Only an order that can be carried out takes the nodes out of work: its own restart, or one
	// made of a shutdown and a start.
	if w.takes(st, w.order.Action) == nil || w.order.Action == OrderRestart && slices.Contains(st.Actions, OrderShutdown) && slices.Contains(st.Actions, OrderOn) {
		var err error
		if st, err = w.drainFirst(ctx, st); err != nil {
			return fail(err)
		}
		if st.Power == PowerOff {
			// It went off while its nodes emptied.
			return outcome{state: PowerFailed, after: st.Power, class: IsOff, detail: w.d.Name + " is off; turn it on instead"}
		}
	}
	if w.order.Action == OrderRestart && !slices.Contains(st.Actions, OrderRestart) {
		return w.offAndOn(ctx, st)
	}
	if err := w.takes(st, w.order.Action); err != nil {
		return fail(err)
	}
	st, err := w.turn(ctx, st)
	if err != nil {
		return fail(err)
	}
	if st.Power == PowerOff {
		// It went off while it waited for its turn.
		return outcome{state: PowerFailed, after: st.Power, class: IsOff, detail: w.d.Name + " is off; turn it on instead"}
	}
	before := st.LastReset
	unanswered, err := w.send(ctx, w.order, st.Power)
	if err != nil && !unanswered {
		if w.order.Action == OrderRestart && ClassOf(err) == Unsupported && slices.Contains(st.Actions, OrderShutdown) {
			// Offered, and then not taken.
			return w.offAndOn(ctx, st)
		}
		return fail(err)
	}
	limit := w.m.powerTimes.switching
	if w.order.Action == OrderRestart {
		limit = w.waitTime() + limit
	}
	if before == "" {
		limit = min(limit, w.m.powerTimes.blind)
	}
	// Two things show a restart: the power went off and came back, or the BMC's time of the last
	// reset is another one.
	wentOff := false
	look := func(s *BMCState) bool {
		wentOff = wentOff || s.Power != PowerOn && s.Power != ""
		return s.Power == PowerOn && (wentOff || s.LastReset != before && before != "" && s.LastReset != "")
	}
	seen, last, werr := w.watch(ctx, limit, false, look)
	if !seen && wentOff && ctx.Err() == nil {
		// Off and not back yet when the time for a blind look was up.
		seen, last, werr = w.watch(ctx, w.m.powerTimes.switching, false, look)
	}
	return result(seen, unanswered, last, werr, err, "the BMC took the order; it does not show whether the machine restarted")
}

// offAndOn is a restart made of a shutdown and, once the machine is off, a start. A machine that
// does not go off is left as it is.
func (w *work) offAndOn(ctx context.Context, st *BMCState) outcome {
	for _, o := range []string{OrderShutdown, OrderOn} {
		if err := w.takes(st, o); err != nil {
			return fail(err)
		}
	}
	unanswered, err := w.send(ctx, Order{Action: OrderShutdown}, st.Power)
	if err != nil && !unanswered {
		return fail(err)
	}
	limit := w.waitTime()
	off, last, werr := w.watch(ctx, limit, false, func(s *BMCState) bool { return s.Power == PowerOff })
	if !off {
		return result(false, unanswered, last, werr, err, "the machine was asked to shut down and was not seen off within "+seconds(limit)+", so it was not turned on again")
	}
	if last, err = w.turn(ctx, last); err != nil {
		return outcome{state: PowerFailed, after: PowerOff, class: ClassOf(err), detail: "the machine shut down, and was not turned on again: " + err.Error()}
	}
	if last.Power == PowerOn {
		// Someone was faster.
		return outcome{state: PowerConfirmed, after: last.Power}
	}
	if unanswered, err = w.send(ctx, Order{Action: OrderOn}, st.Power); err != nil && !unanswered {
		return outcome{state: PowerFailed, after: PowerOff, class: ClassOf(err), detail: "the machine shut down, and turning it on again failed: " + err.Error()}
	}
	on, last, werr := w.watch(ctx, w.m.powerTimes.switching, false, func(s *BMCState) bool { return s.Power == PowerOn })
	return result(on, unanswered, last, werr, err, "the machine shut down and was told to turn on, and was not seen on within "+seconds(w.m.powerTimes.switching))
}

// setting changes what a BMC keeps: the boot device or the light. has tells whether a state has
// it already, and whether the BMC says at all.
func (w *work) setting(ctx context.Context, st *BMCState, has func(*BMCState) (is, says bool)) outcome {
	is, says := has(st)
	if is && says {
		return outcome{state: PowerAlready, after: st.Power}
	}
	if err := w.takes(st, w.order.Action); err != nil {
		return fail(err)
	}
	if w.order.Action == OrderBoot && !slices.Contains(st.BootDevices, w.order.Device) {
		return fail(Errorf(Unsupported, "the BMC of %s does not offer to start from %s", w.d.Name, w.order.Device))
	}
	unanswered, err := w.send(ctx, w.order, st.Power)
	if err != nil && !unanswered {
		return fail(err)
	}
	seen, last, werr := w.watch(ctx, w.m.powerTimes.setting, true, func(s *BMCState) bool {
		is, says := has(s)
		return is && says
	})
	if last == nil {
		last = st
	}
	return result(seen, unanswered, last, werr, err, "the BMC took the order and does not show the change")
}

// restartBMC restarts the BMC and waits for it to go and to come back.
func (w *work) restartBMC(ctx context.Context, st *BMCState) outcome {
	if err := w.takes(st, OrderBMCRestart); err != nil {
		return fail(err)
	}
	unanswered, err := w.send(ctx, w.order, st.Power)
	if err != nil && !unanswered {
		return fail(err)
	}
	if w.s != nil {
		w.rest(ctx)
	}
	until := func(limit time.Duration, want bool) bool {
		for start := time.Now(); time.Since(start) < limit; {
			if !wait(ctx, w.m.powerTimes.poll) {
				return false
			}
			if w.answers(ctx) == want {
				return true
			}
		}
		return false
	}
	if !until(w.m.powerTimes.bmcGone, false) {
		return result(false, unanswered, st, nil, err, "the BMC took the order and went on answering; whether it restarted is not known")
	}
	if !until(w.m.powerTimes.bmcBack, true) {
		return outcome{state: PowerSent, class: Unreachable, detail: "the BMC went away and has not answered again within " + seconds(w.m.powerTimes.bmcBack)}
	}
	return outcome{state: PowerConfirmed, after: st.Power}
}

// answers tells whether the BMC answers at all, without signing in.
func (w *work) answers(ctx context.Context) bool {
	if w.target == nil {
		// A machine of the example: its session is the only thing there is to ask.
		_, err := w.state(ctx, false)
		w.rest(ctx)
		return err == nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ok := false
	_ = w.m.guard(w.d.ID, func() error {
		ok = w.m.bmc.(BMCController).Answers(ctx, w.target.target, w.source)
		return nil
	})
	return ok
}
