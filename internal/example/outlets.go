package example

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The outlets of the example's PDUs, switched in memory: each PDU has 24, all on at first. A machine
// goes off when the last of its power cords does, and starts when one comes back. After a restart of
// the server they are all on again.

// outletCycleWait is how long an outlet of the example stays off in a cycle, in paces: APC's least.
const outletCycleWait = 5

// exampleOutlets is how many outlets a PDU of the example has, as its agent counts them.
const exampleOutlets = 24

// outletName is an outlet's name as the example's PDUs say it, from any spelling of it: 7 for
// outlet 7 and Outlet-07. Empty for one that is no outlet of theirs.
func outletName(s string) string {
	s = strings.TrimLeft(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "outlet"), " #_-0")
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > exampleOutlets {
		return ""
	}
	return strconv.Itoa(n)
}

// outletOff tells whether an outlet of a PDU was off at a time, after what it was told.
func (w *World) outletOff(pdu, outlet string, at time.Time) bool {
	w.orders.mu.Lock()
	defer w.orders.mu.Unlock()
	return offAt(w.orders.outlets[pdu+"/"+outlet], at)
}

// offAt is whether a list of changes leaves a thing off at a time.
func offAt(changes []change, at time.Time) bool {
	off := false
	for _, c := range changes {
		if c.at.After(at) {
			break
		}
		off = c.off
	}
	return off
}

// SwitchOutlets switches outlets of a PDU of the example, and the machines in them with them. A
// cycle takes its wait off, as a real PDU's does.
func (w *World) SwitchOutlets(ctx context.Context, pdu *model.Device, outlets []string, order string) ([]collect.OutletResult, error) {
	ord := &w.orders
	now := time.Now()
	wait := time.Duration(outletCycleWait) * ord.pace
	res := make([]collect.OutletResult, len(outlets))
	var touched []string
	ord.mu.Lock()
	if ord.outlets == nil {
		ord.outlets = map[string][]change{}
	}
	for i, asked := range outlets {
		res[i].Outlet = asked
		name := outletName(asked)
		if name == "" {
			res[i].Err = collect.Errorf(collect.NotConfigured, "the PDU has no outlet %s that it switches", asked)
			continue
		}
		key := pdu.Name + "/" + name
		was := offAt(ord.outlets[key], now)
		res[i].Before = map[bool]string{true: collect.OutletOff, false: collect.OutletOn}[was]
		switch {
		case order == collect.OutletOn && !was, order == collect.OutletOff && was:
			res[i].After = res[i].Before
			continue
		case order == collect.OutletOn:
			ord.outlets[key] = append(ord.outlets[key], change{now, false})
		case order == collect.OutletOff:
			ord.outlets[key] = append(ord.outlets[key], change{now, true})
		case order == collect.OutletCycle:
			ord.outlets[key] = append(ord.outlets[key], change{now, true}, change{now.Add(wait), false})
			res[i].Wait = wait
		}
		res[i].Sent = true
		res[i].After = map[bool]string{true: collect.OutletOff, false: collect.OutletOn}[order == collect.OutletOff]
		touched = append(touched, name)
	}
	ord.mu.Unlock()
	w.followOutlets(ctx, pdu, touched, now, wait, order)
	if order == collect.OutletCycle && len(touched) > 0 {
		// Read back after the wait, as the order to a real PDU is.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	return res, nil
}

// followOutlets turns the machines in switched outlets off when none of their cords has power any
// more, and on again when one has it back.
func (w *World) followOutlets(ctx context.Context, pdu *model.Device, touched []string, now time.Time, wait time.Duration, order string) {
	if w.st == nil || len(touched) == 0 {
		return
	}
	load, err := w.st.PDULoad(ctx, w.st.Read(), pdu.ID)
	if err != nil {
		return
	}
	for _, o := range load.Outlets {
		if !slices.Contains(touched, outletName(o.Port)) {
			continue
		}
		cords, err := w.st.PowerOutlets(ctx, w.st.Read(), []int64{o.DeviceID})
		if err != nil {
			continue
		}
		// powered is whether any cord of the machine has power at a time.
		powered := func(at time.Time) bool {
			for _, c := range cords {
				if n := outletName(c.Outlet); n != "" && !w.outletOff(c.PDUName, n, at) {
					return true
				}
			}
			return false
		}
		ord := &w.orders
		ord.mu.Lock()
		t := ord.told[o.DeviceID]
		if t == nil {
			t = &told{}
			ord.told[o.DeviceID] = t
		}
		ord.mu.Unlock()
		// The machine follows its power at once; one that comes back starts as after a cut.
		mark := func(at time.Time, off bool) {
			ord.mu.Lock()
			t.changes = append(t.changes, change{at, off})
			ord.mu.Unlock()
		}
		switch order {
		case collect.OutletOff:
			if !powered(now) {
				mark(now, true)
			}
		case collect.OutletOn:
			mark(now, false)
		case collect.OutletCycle:
			if !powered(now) {
				mark(now, true)
				mark(now.Add(wait), false)
			}
		}
	}
}
