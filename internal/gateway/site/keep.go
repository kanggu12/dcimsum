package site

import (
	"bytes"
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"runtime/debug"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/store"
)

// keeper makes the readings: those that the server asks for while it is connected, and those that it goes on with while
// it is not. What it goes on with, and the secrets for it, are in memory alone: started again, it reads nothing until the
// server has told it anew.
type keeper struct {
	policy *Policy
	kept   *keptLog
	log    *slog.Logger
	snmp   *snmp.Reader
	bmcs   *hw.Reader
	ssh    *sshx.Collector
	// look is how often it is looked what is due, and atOnce how many readings go on at the same time.
	look   time.Duration
	atOnce chan struct{}

	mu    sync.Mutex
	items map[collect.Side]*item
	plan  *collect.KeepPlan
	// last are when each side was read last, by the server or from here.
	last map[collect.Side]time.Time
	// cut is since when the line is, zero while it is not.
	cut time.Time
	// made and failed count the readings of this cut.
	made, failed int
	busy         sync.WaitGroup
	// going ends with halt, and with it the readings of a plan that is let go of.
	going context.Context
	halt  context.CancelFunc
}

// item is one side of a device that is gone on with.
type item struct {
	collect.KeepItem
	busy bool
	// once is set when the counters of an SSH reading before it are known, and strikes counts the sign-ins refused in a
	// row.
	once    bool
	strikes int
}

func newKeeper(p *Policy, kept *keptLog, log *slog.Logger) *keeper {
	going, halt := context.WithCancel(context.Background())
	return &keeper{going: going, halt: halt, policy: p, kept: kept, log: log, snmp: snmp.New(), bmcs: hw.NewReader(log), ssh: sshx.New(), look: time.Second, atOnce: make(chan struct{}, 32),
		items: map[collect.Side]*item{}, plan: &collect.KeepPlan{}, last: map[collect.Side]time.Time{}, cut: time.Now()}
}

// close waits for the readings that go on, which end with the context of run.
func (k *keeper) close() {
	k.busy.Wait()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.halt()
	k.ssh.Close()
}

// forget lets go of what is to be gone on with, of the secrets for it and of the connections that were made with them.
func (k *keeper) forget(why string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.items) == 0 {
		return
	}
	k.log.Warn("the devices are read on no more, and their secrets are let go of", "why", why, "devices", len(k.items))
	k.items, k.plan = map[collect.Side]*item{}, &collect.KeepPlan{}
	k.halt()
	k.going, k.halt = context.WithCancel(context.Background())
	go k.ssh.Close()
	k.ssh = sshx.New()
}

// here is the gateway as the start of a way that begins at it. An address that it does not go to is told with the class
// that the server has for it.
func (k *keeper) here(id int64) *collect.Gateway {
	return &collect.Gateway{ID: id, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := k.policy.Dial(ctx, network, address)
		var denied *DeniedError
		if errors.As(err, &denied) {
			class := collect.GatewayRefused
			if denied.Itself {
				class = collect.GatewayItself
			}
			return nil, collect.Errorf(class, "the gateway does not go to %s: %s", denied.Address, denied.Why)
		}
		return c, err
	}}
}

// once makes a reading that the server asks for.
func (k *keeper) once(ctx context.Context, q *gateway.ReadRequest) (res *collect.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			k.log.Error("a reading stopped on an internal fault", "panic", p, "stack", string(debug.Stack()))
			res, err = nil, collect.Errorf(collect.Internal, "the reading stopped on an internal fault of the gateway")
		}
	}()
	switch {
	case q.SNMP != nil:
		q.SNMP.Gateway = k.here(0)
		k.did(collect.Side{Device: q.SNMP.DeviceID, Source: collect.SourceSNMP}, time.Now())
		return k.snmp.Read(ctx, *q.SNMP)
	case q.IPMI != nil:
		q.IPMI.Gateway = k.here(0)
		q.IPMI.Dial = q.IPMI.Gateway.Dial
		k.did(collect.Side{Device: q.IPMI.DeviceID, Source: collect.SourceBMC}, time.Now())
		return k.bmcs.IPMI().Read(ctx, *q.IPMI, q.Scope)
	}
	return nil, collect.Errorf(collect.Unsupported, "this version of the gateway does not make such a reading")
}

// mostSides is of how many sides of devices it is known when they were read: more than any gateway has.
const mostSides = 100_000

// did notes when a side of a device was read.
func (k *keeper) did(s collect.Side, at time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, known := k.last[s]; known || len(k.last) < mostSides {
		k.last[s] = at
	}
}

// give takes what is to be gone on with, in place of what there was.
func (k *keeper) give(p *collect.KeepPlan) {
	k.mu.Lock()
	defer k.mu.Unlock()
	items := make(map[collect.Side]*item, len(p.Items))
	for _, one := range p.Items {
		it := &item{KeepItem: one}
		if had := k.items[one.Side]; had != nil {
			it.busy, it.once = had.busy, had.once
		}
		items[one.Side] = it
	}
	for s := range k.last {
		// A device that is not behind this gateway any more, with what was known of it.
		if items[s] == nil && time.Since(k.last[s]) > time.Hour {
			delete(k.last, s)
		}
	}
	k.items, k.plan = items, p
}

// linked says whether the server is there. While it is, it reads the devices itself.
func (k *keeper) linked(yes bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !yes {
		k.cut, k.made, k.failed = time.Now(), 0, 0
		return
	}
	if k.made > 0 {
		k.log.Info("read on while the line was cut", "since", k.cut.Format(time.RFC3339), "readings", k.made, "failed", k.failed)
	}
	k.cut = time.Time{}
}

// run goes on reading while the line is cut, until ctx ends.
func (k *keeper) run(ctx context.Context) {
	t := time.NewTicker(k.look)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, it := range k.due(time.Now()) {
			k.busy.Add(1)
			go func() {
				defer k.busy.Done()
				select {
				case k.atOnce <- struct{}{}:
					defer func() { <-k.atOnce }()
				case <-ctx.Done():
					return
				}
				k.keep(ctx, it)
			}()
		}
	}
}

// refusals is after how many sign-ins that were refused in a row a side is left alone, as the server does it
// (collect.AuthStrikes).
const refusals = collect.AuthStrikes

// due are the sides whose turn it is, which are busy from then on.
func (k *keeper) due(now time.Time) []*item {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cut.IsZero() {
		return nil
	}
	if now.Sub(k.cut) > store.KeptFor && len(k.items) > 0 {
		// What it read first is let go of by now, and nobody knows whether it is to go on at all.
		k.mu.Unlock()
		k.forget("the server has not been there for a day")
		k.mu.Lock()
		return nil
	}
	var out []*item
	for s, it := range k.items {
		every := time.Duration(it.EverySec) * time.Second
		if it.busy || every <= 0 || it.strikes >= refusals {
			continue
		}
		next := k.last[s].Add(every)
		if k.last[s].IsZero() {
			// Nobody knows when it was read: each has its own turn within the time.
			next = k.cut.Add(s.Turn(every))
		}
		if now.Before(next) {
			continue
		}
		it.busy = true
		// From when it was due, as it is always looked for a little later: counted from then the readings came later and
		// later. One that is far behind begins anew.
		if k.last[s] = next; now.Sub(next) >= every {
			k.last[s] = now
		}
		out = append(out, it)
	}
	return out
}

// keep makes one reading and keeps it.
func (k *keeper) keep(ctx context.Context, it *item) {
	k.mu.Lock()
	plan, once, over := k.plan, it.once, k.ssh
	going := k.going
	k.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(going, cancel)()
	from := time.Now()
	run, res, err := k.reading(ctx, it, plan, once, over)
	took := time.Since(from)
	k.mu.Lock()
	if now := k.items[it.Side]; now != nil {
		now.busy = false
		now.once = err == nil
		if res == nil && collect.ClassOf(err) == collect.AuthFailed {
			now.strikes++
		} else if res != nil {
			now.strikes = 0
		}
	}
	k.made++
	if res == nil {
		k.failed++
	}
	k.mu.Unlock()
	if ctx.Err() != nil {
		// It is being stopped, and a reading that broke off with that says nothing.
		return
	}
	r := collect.Kept{Side: it.Side, Run: run, From: from.UnixMilli(), TookMS: took.Milliseconds(), Result: res}
	if err != nil {
		var ce *collect.Error
		r.Class, r.Detail = collect.ClassOf(err), err.Error()
		var hop *collect.HopError
		if errors.As(err, &hop) {
			r.Hop = hop.Hop + 1
		}
		if errors.As(err, &ce) && hop == nil && ce.Detail != "" {
			r.Detail = ce.Detail
		}
	}
	if err := k.kept.add(r); err != nil {
		k.log.Error("a reading could not be kept", "device", it.Device, "error", err)
	}
}

// reading makes one, and says what its run is kept under.
func (k *keeper) reading(ctx context.Context, it *item, plan *collect.KeepPlan, once bool, over *sshx.Collector) (run string, res *collect.Result, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cmp.Or(plan.TimeoutSec, collect.DefaultTimeout))*time.Second)
	defer cancel()
	// Before it is made, so that one that stumbles is known by it too.
	run = it.Source
	if it.BMC != nil {
		if run = "redfish"; it.OverIPMI {
			run = "ipmi"
		}
	}
	defer func() {
		if p := recover(); p != nil {
			k.log.Error("a reading stopped on an internal fault", "device", it.Device, "panic", p, "stack", string(debug.Stack()))
			res, err = nil, collect.Errorf(collect.Internal, "the reading stopped on an internal fault of the gateway")
		}
	}()
	from := k.here(plan.Gateway)
	switch {
	case it.SNMP != nil:
		t := *it.SNMP
		t.Gateway, t.Scope, t.Definitions = from, collect.Status, plan.DefinitionsOf(&it.KeepItem)
		res, err = k.snmp.Read(ctx, t)
		return run, res, err
	case it.BMC != nil && it.OverIPMI:
		t := *it.BMC
		t.Gateway, t.Dial = from, from.Dial
		res, err = k.bmcs.IPMI().Read(ctx, t, collect.Status)
		return run, res, err
	case it.BMC != nil:
		path := collect.Path{Gateway: from, Hops: it.Hops}
		keys := trusted{plan: plan}
		t := *it.BMC
		t.Dial = over.Dialer(path, keys)
		t.Pins = pins{plan: plan, via: collect.Chain(path)}
		res, err = k.bmcs.Redfish().Read(ctx, t, collect.Status)
		return run, res, err
	case it.SSH != nil:
		t := *it.SSH
		t.Gateway, t.Scope, t.Once = from, collect.Status, once
		res, err = over.Collect(ctx, t, trusted{plan: plan})
		return run, res, err
	}
	return run, nil, collect.Errorf(collect.Unsupported, "this version of the gateway does not make such a reading")
}

// trusted checks host keys against those that the server trusts. There is nobody here to ask about another one.
type trusted struct {
	plan *collect.KeepPlan
	via  string
}

func (t trusted) Via(chain string) collect.HostKeys { return trusted{t.plan, chain} }

func (t trusted) Check(_ context.Context, address string, port int, keyType string, key []byte) error {
	for _, k := range t.plan.Keys {
		if k.Via == t.via && k.Address == address && k.Port == int64(port) && k.KeyType == keyType && bytes.Equal(k.Key, key) {
			return nil
		}
	}
	return collect.Errorf(collect.HostKeyChanged, "the SSH host key of %s port %d is not the one that is trusted", address, port)
}

func (t trusted) Trusted(ctx context.Context, address string, port int, keyType string, key []byte) (bool, error) {
	return t.Check(ctx, address, port, keyType, key) == nil, nil
}

func (t trusted) KnownTypes(_ context.Context, address string, port int) ([]string, error) {
	var out []string
	for _, k := range t.plan.Keys {
		if k.Via == t.via && k.Address == address && k.Port == int64(port) {
			out = append(out, k.KeyType)
		}
	}
	return out, nil
}

// pins checks the certificates of BMCs in the same way.
type pins struct {
	plan *collect.KeepPlan
	via  string
}

func (p pins) Check(_ context.Context, address string, port int, cert *x509.Certificate) error {
	for _, k := range p.plan.Pins {
		if k.Via == p.via && k.Address == address && k.Port == int64(port) && k.Fingerprint == collect.TLSFingerprint(cert) {
			return nil
		}
	}
	return collect.Errorf(collect.TLSPinChanged, "the certificate of %s port %d is not the one that is trusted", address, port)
}
