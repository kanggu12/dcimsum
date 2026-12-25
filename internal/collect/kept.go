package collect

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What a gateway goes on with while the line to it is cut: the short readings of the devices behind it. It is given them
// while it is connected, with the secrets that they take, and hands over what it read once it is back. SNMP and IPMI it
// goes on with in any case, as it makes those readings when it is connected too; SSH and Redfish, whose secrets it never
// has otherwise, where an admin turned that on for it (model.GatewayInput.KeepReading).

// KeepPlan is all that a gateway goes on with. It is held in memory and never written down.
type KeepPlan struct {
	// Gateway is the id that the keys behind this gateway are kept under (Chain).
	Gateway int64
	// TimeoutSec is how long one reading may take.
	TimeoutSec int
	Items      []KeepItem
	// Definitions are those that people wrote for devices that no maker's list fits, once for all that are read by them.
	Definitions []model.SNMPDefinition `json:",omitempty"`
	// Keys and Pins are the host keys and certificates that are trusted on the ways to what is read over SSH and
	// Redfish. Nothing else is trusted there: a machine that is seen for the first time waits for the server.
	Keys []KnownKey
	Pins []KnownPin
}

// KnownKey is a host key that is trusted at an address behind a path (Chain).
type KnownKey struct {
	Via, Address string
	Port         int64
	KeyType      string
	Key          []byte
}

// KnownPin is the same of a BMC's certificate, by its fingerprint.
type KnownPin struct {
	Via, Address string
	Port         int64
	Fingerprint  string
}

// KeepItem is one side of a device, with how it is reached and how often. One of SNMP, SSH and BMC is set, whose way
// begins at the gateway that reads it.
type KeepItem struct {
	Side
	EverySec int
	SNMP     *SNMPTarget `json:",omitempty"`
	// Definitions are the ids of the plan's that the device may be read by, which its target has here without them.
	Definitions []int64    `json:",omitempty"`
	SSH         *SSHTarget `json:",omitempty"`
	// Hops are the jump hosts to a BMC; the target of SSH has its own.
	BMC  *BMCTarget `json:",omitempty"`
	Hops []Hop      `json:",omitempty"`
	// OverIPMI is a BMC that is read over IPMI and not asked for Redfish first.
	OverIPMI bool `json:",omitempty"`
}

// Kept is a reading that a gateway made while it was cut off.
type Kept struct {
	// N is its number in the gateway's log, and grows with every reading.
	N int64
	Side
	// Run is what the run is kept under: ssh, redfish, ipmi or snmp.
	Run string
	// From is when it began, in milliseconds by the clock of the gateway until the hub has put it right, and TookMS how
	// long it took.
	From   int64
	TookMS int64
	Result *Result `json:",omitempty"`
	// Class and Detail are of a reading that failed, and Hop the jump host that it failed at, from 1, 0 for none.
	Class  string `json:",omitempty"`
	Detail string `json:",omitempty"`
	Hop    int    `json:",omitempty"`
}

// PlanFor is what a gateway goes on with. ssh says that it does over SSH and Redfish too.
func (m *Manager) PlanFor(ctx context.Context, gateway int64, ssh bool) (*KeepPlan, error) {
	plan := &KeepPlan{Gateway: gateway, TimeoutSec: max(m.setting(SettingTimeout, DefaultTimeout), 1), Items: []KeepItem{}}
	if m.setting(SettingEnabled, 1) == 0 {
		return plan, nil
	}
	begins, err := m.store.PathGateways(ctx, m.store.Read())
	if err != nil {
		return nil, err
	}
	behind, err := m.store.DevicesBehind(ctx, m.store.Read(), gateway)
	if err != nil {
		return nil, err
	}
	var devs []model.Device
	for ids := range slices.Chunk(behind, 500) {
		some, _, err := m.store.ListDevices(ctx, m.store.Read(), store.DeviceFilter{IDs: ids, NoFields: true})
		if err != nil {
			return nil, err
		}
		devs = append(devs, some...)
	}
	slices.SortFunc(devs, func(a, b model.Device) int { return cmp.Compare(a.ID, b.ID) })
	news := m.newSecrets()
	vias, defined := map[string]bool{}, map[int64]bool{}
	for i := range devs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		d := &devs[i]
		if !d.CollectEnabled || d.Status == "planned" || d.ReachUnconfirmed || m.standin != nil && m.standin.Covers(ctx, d) {
			continue
		}
		for _, source := range Sources {
			it, err := m.keepItem(ctx, d, source, gateway, begins, ssh, news)
			if err != nil {
				return nil, err
			}
			if it == nil {
				continue
			}
			switch {
			case it.SSH != nil:
				for i := range it.SSH.Hops {
					vias[Chain(it.SSH.Path().Part(i))] = true
				}
				vias[Chain(it.SSH.Path())] = true
			case it.BMC != nil && !it.OverIPMI:
				p := Path{Gateway: &Gateway{ID: gateway}, Hops: it.Hops}
				for i := range it.Hops {
					vias[Chain(p.Part(i))] = true
				}
				vias[Chain(p)] = true
			}
			if it.SNMP != nil {
				for _, d := range it.SNMP.Definitions {
					it.Definitions = append(it.Definitions, d.ID)
					if !defined[d.ID] {
						defined[d.ID] = true
						// Which devices it was picked for is of no use there.
						d.DeviceIDs, d.Devices = nil, nil
						plan.Definitions = append(plan.Definitions, d)
					}
				}
				it.SNMP.Definitions = nil
			}
			plan.Items = append(plan.Items, *it)
		}
	}
	if len(vias) == 0 {
		return plan, nil
	}
	keys, err := m.store.ListHostKeys(ctx, m.store.Read())
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if vias[k.Via] {
			plan.Keys = append(plan.Keys, KnownKey{k.Via, k.Address, k.Port, k.KeyType, k.PublicKey})
		}
	}
	pins, err := m.store.ListTLSPins(ctx, m.store.Read())
	if err != nil {
		return nil, err
	}
	for _, p := range pins {
		if vias[p.Via] {
			plan.Pins = append(plan.Pins, KnownPin{p.Via, p.Address, p.Port, p.Fingerprint})
		}
	}
	return plan, nil
}

// keepItem is a side of a device as a gateway goes on with it, nil when it does not.
func (m *Manager) keepItem(ctx context.Context, d *model.Device, source string, gateway int64, begins map[int64]model.GatewayRef, ssh bool, news *newSecrets) (*KeepItem, error) {
	path := d.AccessPathID
	every, class, at := m.setting(SettingSSHStatusInterval, DefaultSSHStatusInterval), d.Observed.LastSSHError, d.Observed.LastSSHAt
	switch source {
	case SourceBMC:
		path = d.BMCAccessPathID
		every, class, at = max(m.setting(SettingBMCStatusInterval, DefaultBMCStatusInterval), 1), d.Observed.LastBMCError, d.Observed.LastBMCAt
	case SourceSNMP:
		every, class, at = m.setting(SettingSNMPStatusInterval, DefaultSNMPStatusInterval), d.Observed.LastSNMPError, d.Observed.LastSNMPAt
	}
	if path == nil || begins[*path].ID != gateway || !hasWay(d, source) || every <= 0 || needsPerson(class) && !NotAllowed(class) || news.since(ctx, d, class, at, source) == AuthFailed {
		return nil, nil
	}
	it := &KeepItem{Side: Side{d.ID, source}, EverySec: every * 60}
	if source == SourceBMC {
		it.OverIPMI = d.BMCProtocol == "ipmi"
		if d.BMCProtocol == "auto" {
			// It speaks what answered the last time.
			last, err := m.store.LastRunSource(ctx, m.store.Read(), d.ID)
			if err != nil {
				return nil, err
			}
			it.OverIPMI = last == "ipmi"
		}
	}
	if source != SourceSNMP && !it.OverIPMI && !ssh {
		return nil, nil
	}
	w, err := m.wayTo(ctx, d.ID, source)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Moved to another path since, or not set up: the schedule says what is wrong with it.
	if w.err != nil || w.gateway == nil || w.gateway.ID != gateway || w.onlySNMP {
		return nil, nil
	}
	switch source {
	case SourceSNMP:
		if m.isPaused(d.ID, w.snmpCredential, nil) {
			return nil, nil
		}
		t := w.snmp
		t.Scope = Status
		it.SNMP = &t
	case SourceBMC:
		if m.isPaused(d.ID, w.bmc.credential, w.bmc.hopCredentials) || it.OverIPMI && w.bmc.target.Gateway == nil {
			return nil, nil
		}
		t := w.bmc.target
		it.BMC, it.Hops = &t, w.bmc.path.Hops
	default:
		if m.isPaused(d.ID, w.ssh.credential, w.ssh.hopCredentials) {
			return nil, nil
		}
		t := w.ssh.target
		t.Scope = Status
		t.OwnBMC = !hasWay(d, SourceBMC) || d.Observed.LastBMC == OutcomeFailed
		t.NoWatts = m.noWatts(ctx, d, Status)
		it.SSH = &t
	}
	return it, nil
}

// DefinitionsOf are the definitions that a device of the plan may be read by.
func (p *KeepPlan) DefinitionsOf(it *KeepItem) (out []model.SNMPDefinition) {
	for _, id := range it.Definitions {
		if i := slices.IndexFunc(p.Definitions, func(d model.SNMPDefinition) bool { return d.ID == id }); i >= 0 {
			out = append(out, p.Definitions[i])
		}
	}
	return out
}

// TakeKept stores readings of one side of a device that a gateway made while it was cut off, the oldest first, as of
// when they were made. stream names the gateway's log, by which those that were stored already are known. last says that
// no more of this side follow.
func (m *Manager) TakeKept(ctx context.Context, gateway int64, stream string, side Side, list []Kept, last bool) error {
	upto, err := m.store.KeptUpto(ctx, m.store.Read(), stream, side.Device, side.Source)
	if err != nil {
		return err
	}
	// Whoever has the token of a gateway may say things of the devices behind it, and of no others.
	d, err := m.store.GetDevice(ctx, m.store.Read(), side.Device)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	begins, err := m.store.PathGateways(ctx, m.store.Read())
	if err != nil {
		return err
	}
	path := d.AccessPathID
	if side.Source == SourceBMC {
		path = d.BMCAccessPathID
	}
	if path == nil || begins[*path].ID != gateway || !hasWay(d, side.Source) {
		m.log.Info("a gateway read a device that is not behind it any more; the readings are left out", "gateway", gateway, "device", side.Device, "readings", len(list))
		return nil
	}
	k := runKey{side.Device, side.Source}
	// As in a run from here: what was not asked for is not gone.
	unasked := side.Source == SourceSSH && m.noWatts(ctx, d, Status)
	var late []store.LateRun
	var strikes []error
	signedIn := false
	now := model.Now()
	for _, r := range list {
		if r.N <= upto {
			continue
		}
		if !slices.Contains([]string{SourceSSH, SourceSNMP, "redfish", "ipmi"}, r.Run) || facts.SourceOf(r.Run) != side.Source || r.TookMS < 0 || r.TookMS > time.Hour.Milliseconds() || r.Result == nil && r.Class == "" {
			// It says nothing. What came before and after it does, and is not to wait for it.
			m.log.Warn("a reading that a gateway handed over is none, and is left out", "gateway", gateway, "device", side.Device, "source", side.Source, "run", r.Run)
			continue
		}
		if r.Result != nil {
			if r.Result.From(side.Source); unasked {
				delete(r.Result.Missing, "system.power_watts")
			}
		}
		// A clock that was put right in between can say of a reading that it is still to come.
		from := min(model.Millis(r.From), now-model.Millis(r.TookMS))
		if from < now-model.Millis((2*store.KeptFor).Milliseconds()) {
			// No gateway keeps one that long, unless its clock was wrong: every hour since would be added up again for it.
			continue
		}
		var err error
		if r.Class != "" {
			var e error = &Error{Class: r.Class, Detail: r.Detail}
			if r.Hop > 0 {
				e = &HopError{Hop: r.Hop - 1, Address: "jump host", Err: e}
			}
			err = e
		}
		m.ratesAt(k, r.Result, (from + model.Millis(r.TookMS)).Time())
		outcome, obs := Judge(r.Result, err, side.Source, true)
		if r.Result != nil && side.Source == SourceSNMP && r.Result.Counters != nil && r.Result.Facts["net.traffic"] == nil {
			obs.Owned = func(k string) bool { return k != "net.traffic" && facts.OwnedBy(SourceSNMP, k) }
		}
		if r.Result != nil {
			strikes, signedIn = nil, true
		} else if ClassOf(err) == AuthFailed {
			strikes = append(strikes, err)
		}
		late = append(late, store.LateRun{N: r.N, Source: r.Run, From: from, TookMS: r.TookMS, Obs: obs, Outcome: outcome, Class: r.Class, Detail: r.Detail})
	}
	if len(late) == 0 && !last {
		return nil
	}
	if err := m.store.Write(ctx, func(tx *sql.Tx) error {
		return m.store.StoreLate(ctx, tx, stream, side.Device, side.Source, late, last)
	}); err != nil {
		return err
	}
	m.countKept(ctx, side, strikes, signedIn)
	m.mu.Lock()
	for _, r := range late {
		m.ended[[2]string{r.Source, r.Outcome}]++
	}
	if n := len(late); n > 0 {
		// The schedule goes on from the last of them.
		m.started[k] = late[n-1].From.Time()
		m.finished[k] = late[n-1].Outcome == OutcomeOK
		m.silent[k] = 0
		for i := n - 1; i >= 0 && late[i].Outcome == OutcomeFailed && noAnswer(late[i].Class); i-- {
			m.silent[k]++
		}
	}
	m.mu.Unlock()
	if m.events != nil && len(late) > 0 {
		m.events.Changed("device", side.Device)
	}
	return nil
}

// countKept counts the sign-ins that were refused while the gateway was cut off as those of a run are.
func (m *Manager) countKept(ctx context.Context, side Side, strikes []error, signedIn bool) {
	if len(strikes) == 0 && !signedIn {
		return
	}
	w, err := m.wayTo(ctx, side.Device, side.Source)
	if err != nil || w.err != nil {
		return
	}
	cred, hops := w.snmpCredential, []int64(nil)
	if w.ssh != nil {
		cred, hops = w.ssh.credential, w.ssh.hopCredentials
	} else if w.bmc != nil {
		cred, hops = w.bmc.credential, w.bmc.hopCredentials
	}
	if signedIn {
		m.countAuth(side.Device, nil, true, cred, hops)
	}
	for _, err := range strikes {
		m.countAuth(side.Device, err, false, cred, hops)
	}
}

// Encode writes a reading for the log of a gateway, without what is of use only for a look at a single one.
func (k *Kept) Encode() ([]byte, error) {
	out := *k
	if out.Result != nil {
		r := *out.Result
		r.Raw = nil
		out.Result = &r
	}
	return json.Marshal(out)
}
