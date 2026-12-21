package example

import (
	"context"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// orders are what the machines of the example were told since the server started: they go off and
// come back as real ones do, only faster. After a restart of the server they are as they were in
// the beginning.
type orders struct {
	mu   sync.Mutex
	told map[int64]*told
	// outlets are the times the outlets of PDUs went off or on, by PDU/outlet (outlets.go).
	outlets map[string][]change
	// pace is the second of these machines; tests make it shorter.
	pace time.Duration
}

// SetPace makes the machines take their time in other units than the second, for tests. Call it
// before anything is asked of them.
func (w *World) SetPace(d time.Duration) { w.orders.pace = d }

// told is what one machine was told.
type told struct {
	// changes are the times its power went off or on, in order.
	changes []change
	// boot and always are what its next start is set to, and light whether its light is lit.
	boot   string
	always bool
	light  bool
	// bmcBack is when its BMC answers again after a restart.
	bmcAway, bmcBack time.Time
}

type change struct {
	at  time.Time
	off bool
}

// How long the machines take, in paces.
const (
	toShutDown = 6
	toSwitch   = 1
	toStart    = 3
	toAnswer   = 20
	bmcLeaves  = 2
	bmcReturns = 8
)

// machineAt is a device's machine as it is at a time, after what it was told.
func (w *World) machineAt(d *model.Device, at time.Time) machine {
	m := machineOf(d.Name, d.Kind, d.RecordedModel)
	w.orders.mu.Lock()
	defer w.orders.mu.Unlock()
	t := w.orders.told[d.ID]
	if t == nil {
		return m
	}
	for _, c := range t.changes {
		if c.at.After(at) {
			break
		}
		m.isOff = c.off
		if !c.off {
			// It starts afresh: one that hung works again.
			m.started = c.at
			m.hangs = false
		}
	}
	m.starting = !m.started.IsZero() && at.Before(m.started.Add(toAnswer*w.orders.pace))
	m.bmcAway = !at.Before(t.bmcAway) && at.Before(t.bmcBack)
	return m
}

// Control is a machine's BMC, for orders.
func (w *World) Control(d *model.Device) collect.BMCSession { return &session{w: w, d: d} }

// session is the BMC of a machine of the example. There is nothing to sign in to.
type session struct {
	w *World
	d *model.Device
}

func (s *session) Source() string        { return "redfish" }
func (s *session) Close(context.Context) {}

// State is the machine as it is now.
func (s *session) State(context.Context, bool) (*collect.BMCState, error) {
	m := s.w.machineAt(s.d, time.Now())
	if m.bmcAway {
		return nil, collect.Errorf(collect.Unreachable, "%s", noAnswer(s.d.BMCAddress))
	}
	st := &collect.BMCState{Power: collect.PowerOn, LastReset: m.booted(time.Now()).UTC().Format(time.RFC3339Nano), Actions: collect.Orders,
		BootDevice: collect.BootNone, BootDevices: collect.BootDevices, Identify: "off"}
	if m.off() {
		st.Power = collect.PowerOff
	}
	s.w.orders.mu.Lock()
	defer s.w.orders.mu.Unlock()
	if t := s.w.orders.told[s.d.ID]; t != nil {
		if t.boot != "" {
			st.BootDevice, st.BootAlways = t.boot, t.always
		}
		if t.light {
			st.Identify = "on"
		}
	}
	return st, nil
}

// Send has the machine do what it is told, after the time that takes.
func (s *session) Send(_ context.Context, o collect.Order) error {
	ord := &s.w.orders
	ord.mu.Lock()
	defer ord.mu.Unlock()
	t := ord.told[s.d.ID]
	if t == nil {
		t = &told{}
		ord.told[s.d.ID] = t
	}
	now := time.Now()
	after := func(paces int, off bool) {
		t.changes = append(t.changes, change{now.Add(time.Duration(paces) * ord.pace), off})
		if !off && !t.always {
			// For the next start only, and this is it.
			t.boot = ""
		}
	}
	switch o.Action {
	case collect.OrderOn:
		after(toSwitch, false)
	case collect.OrderShutdown:
		after(toShutDown, true)
	case collect.OrderForceOff:
		after(toSwitch, true)
	case collect.OrderRestart:
		after(toShutDown, true)
		after(toShutDown+toStart, false)
	case collect.OrderForceRestart:
		after(toSwitch, true)
		after(toSwitch+toStart, false)
	case collect.OrderBoot:
		t.boot, t.always = o.Device, o.Always
		if o.Device == collect.BootNone {
			t.boot, t.always = "", false
		}
	case collect.OrderIdentifyOn, collect.OrderIdentifyOff:
		t.light = o.Action == collect.OrderIdentifyOn
	case collect.OrderBMCRestart:
		t.bmcAway, t.bmcBack = now.Add(bmcLeaves*ord.pace), now.Add(bmcReturns*ord.pace)
	}
	return nil
}
