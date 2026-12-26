package collect

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Settings the manager reads, with their defaults. They are read again at every use, so a
// change on the settings page takes effect without a restart.
const (
	// SettingSSHInterval is the minutes between SSH collections of a device that does not set
	// its own collect_interval_min.
	SettingSSHInterval = "collect.ssh_interval_min"
	// SettingSSHStatusInterval is the minutes between short SSH reads of how the machine is
	// doing; 0 is none.
	SettingSSHStatusInterval = "collect.ssh_status_interval_min"
	// SettingBMCStatusInterval is the minutes between reads of BMC power state and sensors.
	SettingBMCStatusInterval = "collect.bmc_status_interval_min"
	// SettingBMCFullInterval is the minutes between full BMC reads (inventory, firmware, log).
	SettingBMCFullInterval = "collect.bmc_full_interval_min"
	// SettingSSHKeep is the minutes that an SSH connection is used again after its sign-in; 0 signs in for each read.
	SettingSSHKeep = "collect.ssh_keep_min"
	// SettingSSHConcurrency and SettingBMCConcurrency are how many devices are collected from
	// at once, over all jobs and the schedule.
	SettingSSHConcurrency = "collect.ssh_concurrency"
	SettingBMCConcurrency = "collect.bmc_concurrency"
	// SettingSNMPStatusInterval is the minutes between short SNMP reads of the ports, the traffic,
	// the sensors and what a PDU gives; 0 is none. SettingSNMPFullInterval is those between reads
	// of everything, for a device that does not set its own collect_interval_min.
	SettingSNMPStatusInterval = "collect.snmp_status_interval_min"
	SettingSNMPFullInterval   = "collect.snmp_full_interval_min"
	SettingSNMPConcurrency    = "collect.snmp_concurrency"
	// SettingTimeout is the seconds one device's run may take, all of it.
	SettingTimeout = "collect.timeout_sec"
	// SettingEnabled turns the schedule on (1) or off (0); collecting by hand works either way.
	SettingEnabled = "collect.enabled"
)

// Defaults of the settings.
const (
	DefaultSSHInterval        = 360
	DefaultSSHStatusInterval  = 5
	DefaultSSHKeep            = 60
	DefaultBMCStatusInterval  = 5
	DefaultBMCFullInterval    = 1440
	DefaultSNMPStatusInterval = 5
	DefaultSNMPFullInterval   = 360
	DefaultSSHConcurrency     = 32
	DefaultBMCConcurrency     = 32
	DefaultSNMPConcurrency    = 32
	DefaultTimeout            = 90
)

// StopWait is how long Stop waits for the runs it started to end. Every step of a run gives
// up when the run is stopped, so they end at once; this is the bound for a step that does not,
// so that stopping the server never waits for a device.
const StopWait = 10 * time.Second

// fullRetry is how soon a full read that could not reach the device is tried again. Counting it
// as done left a new device whose first full read met a BMC that was away for a moment without an
// inventory for a whole interval (a day by default).
const fullRetry = 30 * time.Minute

// The time between two readings of a machine's counters that makes a rate worth showing. Closer
// together, one busy second is the whole answer; further apart, the answer is of another day.
const (
	minRateSpan = 20 * time.Second
	maxRateSpan = time.Hour
)

// AuthStrikes is how many auth failures in a row pause a device and credential. A device that
// keeps refusing a credential would otherwise be asked every few minutes for ever, and the
// account locked by the device's own rules (pam_faillock, a BMC's lockout).
const AuthStrikes = 3

// Outcomes of a run as the store keeps them, and "skipped" for a run that was not started.
const (
	OutcomeOK      = "ok"
	OutcomePartial = "partial"
	OutcomeFailed  = "failed"
	OutcomeSkipped = "skipped"
)

// Sources a run can be asked for.
const (
	SourceSSH  = "ssh"
	SourceBMC  = "bmc"
	SourceSNMP = "snmp"
)

// Sources are all of them, in the order a person's request reads them.
var Sources = []string{SourceSSH, SourceBMC, SourceSNMP}

// Manager decides what to collect when, runs it, and stores what it saw.
type Manager struct {
	store   *store.Store
	vault   *vault.Vault
	jobs    *jobs.Manager
	events  *events.Broker
	ssh     SSHCollector
	bmc     BMCReader
	snmp    SNMPReader
	setting func(key string, def int) int
	keys    *HostKeyStore
	pins    *TLSPinStore
	log     *slog.Logger
	// standin answers for the example's machines; nil where there are none.
	standin Standin
	// workload takes nodes out of work in their clusters before an order switches them off; nil
	// where there are no clusters.
	workload Workload
	// stores read the secrets that are not kept here; nil where none are read.
	stores Secrets
	// gateways are those that ways begin at; nil where there are none.
	gateways Gateways

	sshLimit  *limiter
	bmcLimit  *limiter
	snmpLimit *limiter
	// left are the ends of runs that could not be written, kept for closeLeft.
	left []func(tx *sql.Tx) error
	// tick is how often the schedule is looked at; now is the clock. Tests change both.
	tick time.Duration
	now  func() time.Time

	mu sync.Mutex
	// looks are what people ask devices over SNMP, one at a time (explore.go).
	looks explored
	// running are the runs going on, by device and source; the channel closes when it ends.
	running map[runKey]chan struct{}
	// started is when the schedule last started a run, so that a device whose runs fail before
	// they are stored is not started again at every tick.
	started map[runKey]time.Time
	// startedFull is the same for full reads.
	startedFull map[runKey]time.Time
	// apart is the time over which the runs of one look at the schedule are started, zero for all at once and for no turns
	// of their own (hadTurn). first is the look from which those are counted (firstLook).
	apart time.Duration
	first time.Time
	// begun is when each side was last begun to be read, by the schedule or by hand.
	begun map[runKey]time.Time
	// counters are each device's as the last run by SSH or SNMP read them, for the rates of the
	// next. After a start there are none: the first run over SSH works with the second it takes
	// itself, and the first over SNMP has no rates.
	counters map[runKey]*Counters
	// countedAt is when those were read, by the clock here, and finished whether the last run came to its end:
	// one that did not may have left a command hanging on the device, and the next one looks for it.
	countedAt map[runKey]time.Time
	finished  map[runKey]bool
	// took is how long the last short read of each took, and woken when a read of one side last had the other
	// read at once. wakes are the times of those over all devices.
	took map[runKey]time.Duration
	// silent is how many times in a row a side did not answer, and queued ends the wait of a scheduled run for a place.
	silent map[runKey]int
	queued map[runKey]context.CancelFunc
	// wentSilent are when sides that had answered before did not, those of the last minute.
	wentSilent []time.Time
	woken      map[int64]time.Time
	wakes      []time.Time
	// base is the context of the schedule, for what is read at once; nil while there is no schedule.
	base context.Context
	// nextStart is when the next machine may be turned on or restarted.
	nextStart time.Time
	// ended counts the runs since the start by source and outcome, for /metrics.
	ended map[[2]string]int64

	cancel context.CancelFunc
	wg     sync.WaitGroup
	// stopWait is StopWait; tests shorten it.
	stopWait time.Duration
	// powerTimes are the waits of orders; tests shorten them.
	powerTimes powerTimes
}

// runKey is a device and a source: never two runs of the same at once.
type runKey struct {
	device int64
	source string
}

// New makes a manager. settings gives a setting's value, or def when it is not set; nil uses
// the defaults. ssh or bmc may be nil when this build cannot collect that way.
func New(s *store.Store, v *vault.Vault, j *jobs.Manager, ev *events.Broker, ssh SSHCollector, bmc BMCReader, settings func(key string, def int) int) *Manager {
	if settings == nil {
		settings = func(_ string, def int) int { return def }
	}
	return &Manager{
		store: s, vault: v, jobs: j, events: ev, ssh: ssh, bmc: bmc, setting: settings,
		keys: NewHostKeys(s), pins: NewTLSPins(s), log: slog.Default(),
		sshLimit: newLimiter(), bmcLimit: newLimiter(), snmpLimit: newLimiter(),
		// Once a minute: the shortest interval is the BMC status read's five minutes.
		tick: time.Minute, now: time.Now, stopWait: StopWait, powerTimes: defaultPowerTimes,
		running: map[runKey]chan struct{}{}, started: map[runKey]time.Time{}, startedFull: map[runKey]time.Time{}, begun: map[runKey]time.Time{}, counters: map[runKey]*Counters{}, countedAt: map[runKey]time.Time{}, finished: map[runKey]bool{}, took: map[runKey]time.Duration{}, silent: map[runKey]int{}, queued: map[runKey]context.CancelFunc{}, woken: map[int64]time.Time{}, ended: map[[2]string]int64{},
	}
}

// HostKeys is the host key check the manager uses, for the SSH side's other users.
func (m *Manager) HostKeys() *HostKeyStore { return m.keys }

// TLSPins is the certificate check the manager uses.
func (m *Manager) TLSPins() *TLSPinStore { return m.pins }

// SetLog sends the manager's log lines to l (the server's log) instead of the default one. Call
// it before Start.
func (m *Manager) SetLog(l *slog.Logger) {
	if l != nil {
		m.log = l
	}
}

// SetSNMP has r read the devices that answer SNMP; without it none are. Call it before Start.
func (m *Manager) SetSNMP(r SNMPReader) { m.snmp = r }

// Secrets reads the secrets of credentials that are not kept here. Its errors are *Error.
type Secrets interface {
	// Secret is what is known of one already, or why it cannot be had. It waits for nothing: known is
	// false when Fetch has to be called first.
	Secret(ctx context.Context, q store.Querier, c *model.Credential) (s vault.Secret, known bool, err error)
	// Fetch reads it from where it is, so that Secret knows it.
	Fetch(ctx context.Context, c *model.Credential)
}

// SetSecrets gives the manager what reads those secrets. Call it before Start.
func (m *Manager) SetSecrets(s Secrets) { m.stores = s }

// SetStandin has s answer for the devices it covers. Call it before Start.
func (m *Manager) SetStandin(s Standin) { m.standin = s }

// SetPace has the schedule looked at more or less often than once a minute, before Start.
func (m *Manager) SetPace(every time.Duration) { m.tick = every }

// Start starts the schedule. Stop ends it and waits for the runs it started.
func (m *Manager) Start(ctx context.Context) {
	ctx, m.cancel = context.WithCancel(ctx)
	m.mu.Lock()
	m.base = ctx
	m.apart, m.first = m.tick, firstLook(m.now(), m.tick)
	m.mu.Unlock()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		t := time.NewTicker(m.tick)
		defer t.Stop()
		for {
			m.closeLeft(ctx)
			m.schedule(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Stop ends the schedule and waits for its runs to be stored, at most stopWait.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.base = nil
	m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(m.stopWait):
		m.mu.Lock()
		n := len(m.running)
		m.mu.Unlock()
		m.log.Warn("runs did not end when collection stopped; they are left behind", "runs", n, "waited", m.stopWait)
	}
}

// minutes is a setting in minutes as a duration, at least one minute.
func (m *Manager) minutes(key string, def int) time.Duration {
	return time.Duration(max(m.setting(key, def), 1)) * time.Minute
}

// maxInterval is the longest time between runs, in minutes: a week, as the API takes it. A
// number past what a Duration holds came out negative, and collected every minute.
const maxInterval = 7 * 24 * 60

// healthSettles is the least time between two full reads of a BMC whose word for the whole machine
// goes back and forth.
const healthSettles = 10 * time.Minute

// interval is a device's time between full runs over SSH or SNMP: its own, or the setting's.
func (m *Manager) interval(d *model.Device, key string, def int) time.Duration {
	if d.CollectIntervalMin != nil && *d.CollectIntervalMin > 0 {
		return time.Duration(min(*d.CollectIntervalMin, maxInterval)) * time.Minute
	}
	return m.minutes(key, def)
}

// schedule starts the runs that are due.
func (m *Manager) schedule(ctx context.Context) {
	if m.setting(SettingEnabled, 1) == 0 {
		return
	}
	devs, _, err := m.store.ListDevices(ctx, m.store.Read(), store.DeviceFilter{NoFields: true})
	if err != nil {
		if ctx.Err() == nil {
			m.log.Error("listing devices to collect", "error", err)
		}
		return
	}
	// What the BMCs say of the whole machine changed since the parts were read: they are read again
	// now, and not at the next full read a day later. A power supply that was replaced stayed a
	// fault until then, and a new fault had no name.
	turned, err := m.store.BMCHealthChanged(ctx)
	if err != nil && ctx.Err() == nil {
		m.log.Error("reading when the BMCs' health changed", "error", err)
	}
	// Those that start because of an order from here, and that did not answer yet, are asked at each look: one
	// that was up after twenty seconds was said not to answer until its turn five minutes later.
	starting, err := m.store.Starting(ctx)
	if err != nil && ctx.Err() == nil {
		m.log.Error("reading which devices are starting", "error", err)
	}
	soon := func(d *model.Device, last string, minutes int) time.Duration {
		every := time.Duration(minutes) * time.Minute
		if starting[d.ID] && last == OutcomeFailed {
			return min(every, m.tick)
		}
		return every
	}
	// Somebody waits for what was confirmed or has changed: it starts at once, and not at its time in the minute.
	at := func(waited bool, every time.Duration) time.Duration {
		if waited {
			return 0
		}
		return every
	}
	now := m.now()
	news := m.newSecrets()
	ways, err := m.waysOut(ctx)
	if err != nil {
		if ctx.Err() == nil {
			m.log.Error("reading which access paths begin at a gateway", "error", err)
		}
		return
	}
	for i := range devs {
		d := &devs[i]
		// A planned device is not there yet; a device with collection off is left alone.
		if !d.CollectEnabled || d.Status == "planned" {
			continue
		}
		o := &d.Observed
		if hasWay(d, SourceSSH) && ways.open(d, SourceSSH) {
			k := runKey{d.ID, SourceSSH}
			// A refused sign-in is not tried again every few minutes: three of them pause the
			// credential on the device until a person asks, and a sign-in server that was away
			// for a quarter of an hour would have paused every device.
			// Unless the password was changed since: then it is another one that is tried.
			last, full := news.since(ctx, d, o.LastSSHError, o.LastSSHAt, "ssh"), news.since(ctx, d, o.LastSSHFullError, o.LastSSHFullAt, "ssh")
			if every := m.interval(d, SettingSSHInterval, DefaultSSHInterval); ways.turn(d, k, true, every, now) && (m.fullDue(k, o.LastSSHFull, o.LastSSHFullAt, full, every, now) || m.confirmed(d, k, full, o.LastSSHFullAt)) {
				m.launch(ctx, d.ID, SourceSSH, Full, at(m.confirmed(d, k, full, o.LastSSHFullAt), every), now)
			} else if every := m.setting(SettingSSHStatusInterval, DefaultSSHStatusInterval); every > 0 && ways.turn(d, k, false, time.Duration(every)*time.Minute, now) && !ways.stays(d, SourceSSH, last, o.LastSSHAt, now) && last != AuthFailed &&
				(m.due(k, o.LastSSHAt, soon(d, o.LastSSH, every), now) || m.confirmed(d, k, last, o.LastSSHAt)) {
				m.launch(ctx, d.ID, SourceSSH, Status, at(m.confirmed(d, k, last, o.LastSSHAt), soon(d, o.LastSSH, every)), now)
			}
		}
		if hasWay(d, SourceBMC) && m.bmc != nil && ways.open(d, SourceBMC) {
			k := runKey{d.ID, SourceBMC}
			class := o.LastBMCFullError
			if o.LastBMC != OutcomeFailed && class == AuthFailed {
				// Its short reads sign in again, so the refusal was a passing one: a BMC with all
				// its sessions taken refuses everybody.
				class = ""
			}
			every := m.minutes(SettingBMCFullInterval, DefaultBMCFullInterval)
			changed := o.LastBMCFullAt != nil && turned[d.ID] > *o.LastBMCFullAt
			if changed {
				every = min(every, healthSettles)
			}
			if ways.turn(d, k, true, every, now) && (m.fullDue(k, o.LastBMCFull, o.LastBMCFullAt, class, every, now) || m.confirmed(d, k, class, o.LastBMCFullAt)) {
				m.launch(ctx, d.ID, SourceBMC, Full, at(changed || m.confirmed(d, k, class, o.LastBMCFullAt), every), now)
			} else if every := m.minutes(SettingBMCStatusInterval, DefaultBMCStatusInterval); ways.turn(d, k, false, every, now) && !ways.stays(d, SourceBMC, o.LastBMCError, o.LastBMCAt, now) &&
				(m.due(k, o.LastBMCAt, every, now) || m.confirmed(d, k, o.LastBMCError, o.LastBMCAt)) {
				m.launch(ctx, d.ID, SourceBMC, Status, at(m.confirmed(d, k, o.LastBMCError, o.LastBMCAt), every), now)
			}
		}
		if hasWay(d, SourceSNMP) && m.snmp != nil && ways.open(d, SourceSNMP) {
			k := runKey{d.ID, SourceSNMP}
			last, full := news.since(ctx, d, o.LastSNMPError, o.LastSNMPAt, "snmp"), news.since(ctx, d, o.LastSNMPFullError, o.LastSNMPFullAt, "snmp")
			if every := m.interval(d, SettingSNMPFullInterval, DefaultSNMPFullInterval); ways.turn(d, k, true, every, now) && (m.fullDue(k, o.LastSNMPFull, o.LastSNMPFullAt, full, every, now) || m.confirmed(d, k, full, o.LastSNMPFullAt)) {
				m.launch(ctx, d.ID, SourceSNMP, Full, at(m.confirmed(d, k, full, o.LastSNMPFullAt), every), now)
			} else if every := m.setting(SettingSNMPStatusInterval, DefaultSNMPStatusInterval); every > 0 && ways.turn(d, k, false, time.Duration(every)*time.Minute, now) && !ways.stays(d, SourceSNMP, last, o.LastSNMPAt, now) && last != AuthFailed &&
				(m.due(k, o.LastSNMPAt, soon(d, o.LastSNMP, every), now) || m.confirmed(d, k, last, o.LastSNMPAt)) {
				m.launch(ctx, d.ID, SourceSNMP, Status, at(m.confirmed(d, k, last, o.LastSNMPAt), soon(d, o.LastSNMP, every)), now)
			}
		}
	}
}

// newSecrets tells for one look at the schedule whose credential was changed. It reads nothing before a
// device is asked for that refused one.
type newSecrets struct {
	m *Manager
	// at is when the secret of each credential was last changed, by its id.
	at map[int64]model.Millis
}

func (m *Manager) newSecrets() *newSecrets { return &newSecrets{m: m} }

// since is the class of a device's last failure, or none when it was a refusal of a credential that has
// another secret since: that one was never refused.
func (n *newSecrets) since(ctx context.Context, d *model.Device, class string, at *model.Millis, purpose string) string {
	if class != AuthFailed || at == nil {
		return class
	}
	q := n.m.store.Read()
	if n.at == nil {
		n.at = map[int64]model.Millis{}
		all, err := n.m.store.ListCredentials(ctx, q)
		if err != nil {
			return class
		}
		for _, c := range all {
			if c.SecretAt != nil {
				n.at[c.ID] = *c.SecretAt
			}
		}
	}
	creds, err := n.m.store.ResolveCredentials(ctx, q, d.ID)
	if err != nil {
		return class
	}
	if c, ok := creds[purpose]; ok && n.at[c.CredentialID] > *at {
		return ""
	}
	if d.AccessPathID != nil && purpose == "ssh" {
		// It may have been a host on the way that refused its own.
		if p, err := n.m.store.GetAccessPath(ctx, q, *d.AccessPathID); err == nil {
			for _, h := range p.Hops {
				if n.at[h.CredentialID] > *at {
					return ""
				}
			}
		}
	}
	return class
}

// needsPerson tells whether a failure stays until someone does something about it: a credential
// to set, a key to accept, a change to confirm. Asking the device again every few minutes would
// only write the same failure again; it is asked every half hour (waysOut.stays).
func needsPerson(class string) bool {
	switch class {
	case NotConfigured, ReachUnconfirmed, HostKeyChanged, TLSPinChanged, Unsupported, NoUDP, GatewayRefused, GatewayItself:
		return true
	}
	return false
}

// due tells whether a run is due: none is going on, and the last one (stored, or started by the
// schedule) is an interval ago.
func (m *Manager) due(k runKey, lastStored *model.Millis, interval time.Duration, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.running[k]; busy {
		return false
	}
	// A time still to come is from before the clock was set back, and says nothing about when the
	// last run was: waiting for it, a server whose clock had been a month ahead collected nothing
	// for that month.
	var last time.Time
	if at := m.started[k]; !at.After(now) {
		last = at
	}
	// From when the last run started, where the schedule started it: counted from its end, a read
	// every five minutes came every six, as the schedule is looked at once a minute, and every
	// sixth step of the graphs was empty.
	if lastStored != nil {
		if at := lastStored.Time(); at.After(last) && !at.After(now) && (last.IsZero() || at.Sub(last) >= interval) {
			last = at
		}
	}
	if last.IsZero() {
		return true
	}
	// Half a look early is on time: a look that came a moment sooner than the last one put the run
	// off by a whole one.
	return (now.Sub(last) >= interval-m.tick/2 || m.hadTurn(k, "", last, interval, now)) && now.Sub(last) >= spared(m.took[k])-m.tick/2
}

// hadTurn tells whether a device's turn in the round of such an interval came since its last run. Everything is read as the
// server starts, and what was read together stayed so: all of it at the same minute, and nothing in the four after. A turn
// is a look at the schedule and always the same one of so many, so that a run comes sooner than an interval after one that
// was out of turn, and an interval after the last otherwise. The full reads have others than the short ones.
func (m *Manager) hadTurn(k runKey, full string, last time.Time, interval time.Duration, now time.Time) bool {
	looks := int64((interval + m.tick/2) / m.tick)
	if m.apart <= 0 || looks < 2 {
		return false
	}
	at := func(t time.Time) float64 { return float64(t.Sub(m.first)) / float64(m.tick) }
	round := func(n float64) float64 { return math.Floor(n / float64(looks)) }
	turn := float64(Side{k.device, k.source + full}.Turn(time.Duration(looks)))
	// The looks are counted to the nearest one, as none comes to the moment. A run is of the one that it began after, which
	// it is by up to a whole one, and of a server before this one, which looked at another second of the minute.
	return round(math.Round(at(now))-turn) > round(math.Ceil(at(last)-0.25)-turn)
}

// firstLook is the look of 1970 at the second of the minute that a server looks at: counted from there, the turns are the
// same ones after a restart and on the server that takes over, where all of the full reads since would else be due at once.
func firstLook(now time.Time, tick time.Duration) time.Time {
	return time.UnixMilli(0).Add(time.Duration(now.UnixNano()) % tick)
}

// spared is the least time between two short reads of a device that took so long the last time: a read is a tenth of
// what goes on there at most. A BMC that needs a minute to answer has little left for its own work when it is
// asked every five, and a machine that is that slow is in trouble already.
func spared(took time.Duration) time.Duration {
	return min(10*took, maxSpared)
}

// maxSpared is the most that is waited for a slow device: how it is has to be known at some time.
const maxSpared = 20 * time.Minute

// fullDue tells whether a device is due a full read by a way: it never had one, or the last one
// is an interval ago. One that failed is tried again after fullRetry, unless the sign-in was
// refused.
func (m *Manager) fullDue(k runKey, outcome string, at *model.Millis, class string, interval time.Duration, now time.Time) bool {
	if outcome == OutcomeFailed && class != AuthFailed {
		interval = min(fullRetry, interval)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.running[k]; busy {
		return false
	}
	// A run started and not stored (the store had no room) counts as of when it started, so
	// that it is not started again at every tick. As in due, a time still to come is from before
	// the clock was set back.
	var last time.Time
	if t := m.startedFull[k]; !t.After(now) {
		last = t
	}
	if at != nil {
		if t := at.Time(); t.After(last) && !t.After(now) {
			last = t
		}
	}
	// What is waited for less than fullRetry is wanted soon, and has no turns.
	return last.IsZero() || now.Sub(last) >= interval || interval >= fullRetry && m.hadTurn(k, "full", last, interval, now)
}

// wait is how long a run that comes round every so often waits after the look at the schedule that found it due: always
// the same for a device, so that its reads stay as far apart as they are to be. The first one waits for nothing, and
// neither does one that would not be done by the time it is due again.
func (m *Manager) wait(k runKey, every time.Duration) time.Duration {
	over := m.apart
	if every <= m.tick {
		over = over * 3 / 4
	}
	if over <= 0 || every <= 0 || m.started[k].IsZero() || m.took[k] >= every-over {
		return 0
	}
	return Side{k.device, k.source}.Turn(over)
}

// launch starts a scheduled run in the background, one of those that come round every so often. With zero it is one out
// of turn, which starts at once.
func (m *Manager) launch(ctx context.Context, id int64, source string, scope Scope, every time.Duration, now time.Time) {
	k := runKey{id, source}
	m.mu.Lock()
	wait := m.wait(k, every)
	m.started[k] = now
	if scope == Full {
		m.startedFull[k] = now
	}
	m.mu.Unlock()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			// The collector's own panics are the run's failure (see guard); this is for any
			// other, which must not end the server either.
			if r := recover(); r != nil {
				m.log.Error("a scheduled run stopped on an internal fault", "device", id, "source", source, "panic", r, "stack", string(debug.Stack()))
			}
		}()
		if wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			// Meanwhile somebody may have had it read by hand, or turned collection off.
			m.mu.Lock()
			read := scope == Status && m.begun[k].After(now)
			m.mu.Unlock()
			if read || m.setting(SettingEnabled, 1) == 0 {
				return
			}
		}
		m.collectOne(ctx, id, source, scope, nil, false, true)
	}()
}

// CollectNow collects from devices now, as a job, and returns the job's id. sources are some of
// Sources. When none is named, each device is read the ways it has: over SSH when it has a host
// address, from its BMC when it has a BMC address, over SNMP when that is turned on for it; a way
// named is tried on every device, and one that is not set up fails with the reason. Asking again is
// how a person says a credential was fixed: the device's paused credentials and the SSH side's
// remembered failures are forgotten first. A device that does not exist is store.ErrNotFound, and
// then nothing is collected.
func (m *Manager) CollectNow(ctx context.Context, deviceIDs []int64, sources []string, userID *int64, actor string) (int64, error) {
	named := len(sources) > 0
	if !named {
		sources = Sources
	}
	seenSource := map[string]bool{}
	var srcs []string
	for _, s := range sources {
		if !slices.Contains(Sources, s) {
			return 0, fmt.Errorf("collect: unknown source %q", s)
		}
		if !seenSource[s] {
			seenSource[s] = true
			srcs = append(srcs, s)
		}
	}
	seen := map[int64]bool{}
	var ids []int64
	for _, id := range deviceIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, errors.New("collect: no devices")
	}
	// One that does not exist refuses them all, as it does for the other orders to many devices.
	// Asked of a reader before anything is written, so that a list of made-up numbers is no job of
	// as many failures and keeps no writer waiting.
	if _, err := m.store.DeviceNames(ctx, m.store.Read(), ids); err != nil {
		return 0, err
	}
	// Asking now forgets the devices' sign-in failures, kept in the store across restarts.
	if err := m.store.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if err := m.store.ClearAuthStrikes(ctx, tx, id, nil); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return 0, err
	}
	if f, ok := m.ssh.(FailureForgetter); ok && seenSource[SourceSSH] {
		f.ForgetFailures()
	}
	spec := jobs.Spec{Kind: "collect", UserID: userID, Actor: actor, Total: int64(len(ids)),
		Params: map[string]any{"devices": ids, "sources": srcs}}
	return m.jobs.Start(ctx, spec, func(ctx context.Context, j *jobs.Job) (any, error) {
		var mu sync.Mutex
		counts := map[string]int{OutcomeOK: 0, OutcomePartial: 0, OutcomeFailed: 0, OutcomeSkipped: 0}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				failed := false
				for _, s := range srcs {
					// In full: a person asking wants everything.
					out := m.collectOne(ctx, id, s, Full, &j.ID, true, !named)
					failed = failed || out == OutcomeFailed
					mu.Lock()
					counts[out]++
					mu.Unlock()
				}
				j.Step(failed)
			}()
		}
		wg.Wait()
		return counts, nil
	})
}

// inLine waits for a place for a run.
func (m *Manager) inLine(ctx context.Context, lim *limiter, k runKey, manual bool, limit func() int) (func(), error) {
	if manual {
		return lim.acquire(ctx, asked, limit)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	in := usual
	m.mu.Lock()
	m.queued[k] = stop
	if m.silent[k] > 0 {
		in = silent
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.queued, k)
		m.mu.Unlock()
	}()
	return lim.acquire(ctx, in, limit)
}

// noWatts tells whether a read leaves out what the machine says that it draws: a short one where its BMC says so, or
// where it never said, and any where its firmware was asked and could not tell.
func (m *Manager) noWatts(ctx context.Context, d *model.Device, scope Scope) bool {
	told, missing, err := m.store.Tells(ctx, m.store.Read(), d.ID, "system.power_watts")
	if err != nil || missing == "error" {
		return err == nil
	}
	return scope == Status && (!told || d.Observed.PowerFrom == "bmc")
}

// keepFor is how long the connection of a device may be used by the runs after this one: not at all where the next one
// comes when it would be closed again.
func (m *Manager) keepFor(k runKey) time.Duration {
	keep := time.Duration(m.setting(SettingSSHKeep, DefaultSSHKeep)) * time.Minute
	every := time.Duration(m.setting(SettingSSHStatusInterval, DefaultSSHStatusInterval)) * time.Minute
	m.mu.Lock()
	defer m.mu.Unlock()
	if every <= 0 || max(every, spared(m.took[k]))+m.tick > KeepIdle {
		return 0
	}
	return keep
}

// lastOf is how the last run of a side of a device ended, and why it failed.
func lastOf(o *model.Glance, source string) (outcome, class string) {
	switch source {
	case SourceBMC:
		return o.LastBMC, o.LastBMCError
	case SourceSNMP:
		return o.LastSNMP, o.LastSNMPError
	}
	return o.LastSSH, o.LastSSHError
}

// noAnswer tells whether a failure is that nothing came back at all.
func noAnswer(class string) bool { return class == Unreachable || class == Timeout }

// shortPatience is how long a machine that did not answer the last time is waited for. TCP asks again after a second
// and after three; every fourth time it has as long as any, for one that is only slow.
const shortPatience = 3500 * time.Millisecond

// outage is how many that went silent within a minute say that something larger is dark.
const outage = 8

// patience is how long a scheduled run waits for a side to answer, 0 for as long as any. While a room goes dark that
// is short for every machine: the first round over a thousand dead ones kept those that are well waiting for ten
// minutes.
func (m *Manager) patience(k runKey) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := m.silent[k]; n > 0 && n%4 != 0 || n == 0 && len(m.lately()) >= outage {
		return shortPatience
	}
	return 0
}

// lately are the times at which sides went silent within the last minute. Called with mu held.
func (m *Manager) lately() []time.Time {
	now := m.now()
	m.wentSilent = slices.DeleteFunc(m.wentSilent, func(at time.Time) bool { return now.Sub(at) > time.Minute })
	return m.wentSilent
}

// claim marks a run of a device and source as going on. wait says to wait for one going on to
// end (a person asked); otherwise a busy device is skipped (the schedule will come back).
func (m *Manager) claim(ctx context.Context, k runKey, wait bool) (func(), bool) {
	for {
		m.mu.Lock()
		busy, ok := m.running[k]
		if !ok {
			done := make(chan struct{})
			m.running[k] = done
			m.begun[k] = m.now()
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				delete(m.running, k)
				m.mu.Unlock()
				close(done)
			}, true
		}
		m.mu.Unlock()
		if !wait {
			return nil, false
		}
		m.mu.Lock()
		if stop := m.queued[k]; stop != nil {
			// It only waits for its turn, and this one is before it.
			stop()
		}
		m.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// collectOne runs one source on one device and stores what it saw. onlyIfSet skips a source
// the device has no address for, without a run: a BMC-only device was not failed by its SSH side.
func (m *Manager) collectOne(ctx context.Context, id int64, source string, scope Scope, jobID *int64, manual, onlyIfSet bool) string {
	release, ok := m.claim(ctx, runKey{id, source}, manual)
	if !ok {
		return OutcomeSkipped
	}
	defer release()
	lim, def, key := m.sshLimit, DefaultSSHConcurrency, SettingSSHConcurrency
	switch source {
	case SourceBMC:
		lim, def, key = m.bmcLimit, DefaultBMCConcurrency, SettingBMCConcurrency
	case SourceSNMP:
		lim, def, key = m.snmpLimit, DefaultSNMPConcurrency, SettingSNMPConcurrency
	}
	leave, err := m.inLine(ctx, lim, runKey{id, source}, manual, func() int { return m.setting(key, def) })
	if err != nil {
		if scope == Full && !manual {
			// One that a person asked for went before it, which may be the short one: the full one is due as it was.
			m.mu.Lock()
			delete(m.startedFull, runKey{id, source})
			m.mu.Unlock()
		}
		return OutcomeSkipped
	}
	defer leave()
	w, err := m.wayTo(ctx, id, source)
	if err != nil {
		// Deleted since it was asked for: nothing to run, nowhere to store a run.
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			m.log.Error("reading a device to collect", "device", id, "error", err)
		}
		return OutcomeFailed
	}
	d := w.d
	if onlyIfSet && !hasWay(d, source) {
		return OutcomeSkipped
	}
	if m.standin != nil && m.standin.Covers(ctx, d) {
		return m.runStandin(ctx, d, source, scope, jobID)
	}
	began := time.Now()
	k := runKey{id, source}
	m.mu.Lock()
	if _, known := m.silent[k]; !known {
		// The first run since this server started: as it was stored before.
		if last, class := lastOf(&d.Observed, source); last == OutcomeFailed && noAnswer(class) {
			m.silent[k] = 1
		}
	}
	m.mu.Unlock()
	_, careful := m.known(k)
	var out string
	switch source {
	case SourceSSH:
		if onlyIfSet && w.onlySNMP {
			return OutcomeSkipped
		}
		out = m.runSSH(ctx, w, scope, jobID, manual)
	case SourceSNMP:
		out = m.runSNMP(ctx, w, scope, jobID, manual)
	default:
		out = m.runBMC(ctx, w, scope, jobID, manual)
	}
	if w.gateway != nil && m.gateways != nil && out != OutcomeSkipped {
		m.gateways.Did(w.gateway.ID, Side{id, source})
	}
	if scope == Status && (out == OutcomeOK || out == OutcomePartial) {
		// Of one that did not answer it says how long was waited, and not how hard it works.
		took := time.Since(began)
		m.mu.Lock()
		if source == SourceSSH && !careful && !m.finished[k] {
			// Something on it hangs, and the next read leaves that out: it is short, and says what hangs.
			took = 0
		}
		m.took[k] = took
		m.mu.Unlock()
	}
	return out
}

// onlySNMP tells whether a device with a host address is read over SNMP and not over SSH.
func (m *Manager) onlySNMP(ctx context.Context, q store.Querier, d *model.Device) bool {
	only, err := store.OnlySNMP(ctx, q, d)
	return err == nil && only
}

// runStandin keeps what a machine of the example says, as a run like any other.
func (m *Manager) runStandin(ctx context.Context, d *model.Device, source string, scope Scope, jobID *int64) string {
	start := time.Now()
	runID, err := m.startRun(ctx, d.ID, RunSource(source), scope, jobID)
	if err != nil {
		m.log.Error("opening a run", "device", d.ID, "error", err)
		return OutcomeFailed
	}
	res, rerr := m.standin.Read(d, source, scope, start)
	outcome, obs := Judge(res, rerr, source, scope == Status)
	return m.finish(ctx, runID, d.ID, RunSource(source), obs, outcome, rerr, start, nil)
}

// RunSource is the name a run of a source is kept under, for a BMC that was not asked which
// protocol it speaks.
func RunSource(source string) string {
	if source == SourceBMC {
		return "redfish"
	}
	return source
}

// hasWay tells whether a device has what a source needs to start: a host address for SSH, a
// BMC address and a protocol for the BMC, SNMP turned on and an address for it. The schedule asks
// the same before it runs one.
func hasWay(d *model.Device, source string) bool {
	switch source {
	case SourceSSH:
		return d.HostIP != nil && *d.HostIP != ""
	case SourceSNMP:
		return d.SNMPEnabled && snmpAddress(d) != ""
	}
	return d.BMCAddress != nil && *d.BMCAddress != "" && d.BMCProtocol != "none"
}

// budget is the context one device's run gets.
func (m *Manager) budget(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, time.Duration(max(m.setting(SettingTimeout, DefaultTimeout), 1))*time.Second)
}

// isPaused tells whether a device signs in with a paused credential: its own, or a jump host's
// on the way. The count is in the store, so a restart does not start it again. If the store
// cannot say, the run is not started: a guess the other way could lock an account.
func (m *Manager) isPaused(device, cred int64, hops []int64) bool {
	creds := append([]int64{cred}, hops...)
	paused, err := m.store.AuthPaused(context.Background(), m.store.Read(), device, creds, AuthStrikes)
	if err != nil {
		m.log.Error("reading sign-in failures", "device", device, "error", err)
		return true
	}
	return paused
}

// countAuth keeps the auth failures in a row. A run that signed in clears them; a device that
// could not be reached says nothing about its credential, so it neither counts nor clears.
func (m *Manager) countAuth(device int64, err error, signedIn bool, cred int64, hops []int64) {
	ctx := context.Background()
	if signedIn {
		werr := m.store.Write(store.MayBeLost(ctx), func(tx *sql.Tx) error {
			return m.store.ClearAuthStrikes(ctx, tx, device, append([]int64{cred}, hops...))
		})
		if werr != nil {
			m.log.Error("clearing sign-in failures", "device", device, "error", werr)
		}
		return
	}
	if ClassOf(err) != AuthFailed {
		return
	}
	// The credential that was refused: a jump host's, or the device's own.
	who := cred
	var he *HopError
	if errors.As(err, &he) && he.Hop >= 0 && he.Hop < len(hops) {
		who = hops[he.Hop]
	}
	var n int
	werr := m.store.Write(ctx, func(tx *sql.Tx) (err error) {
		n, err = m.store.AddAuthStrike(ctx, tx, device, who)
		return err
	})
	if werr != nil {
		m.log.Error("counting a sign-in failure", "device", device, "error", werr)
		return
	}
	if n == AuthStrikes {
		m.log.Warn("a credential is paused for a device after repeated auth failures", "device", device, "credential", who, "failures", n)
	}
}

// Judge turns what a run returned into its outcome and what to store. A run that returned
// facts and an error (a timeout halfway) is partial: its facts are stored, and those it did not
// get to are kept as they were.
func Judge(res *Result, err error, source string, keepOthers bool) (string, *store.Observation) {
	if res == nil {
		return OutcomeFailed, nil
	}
	outcome := OutcomeOK
	if err != nil || res.Partial {
		outcome = OutcomePartial
	}
	obs := &store.Observation{
		Facts: res.Facts, Missing: res.Missing,
		// A status read does not read the inventory; marking it partial keeps the inventory's
		// facts, which a complete run would delete as not seen.
		Partial:   res.Partial || err != nil || keepOthers,
		Owned:     func(k string) bool { return facts.OwnedBy(source, k) },
		Addresses: res.Addresses, Neighbors: res.Neighbors, IBNeighbors: res.IBNeighbors, MACs: res.MACs, Raw: res.Raw, SudoUsed: res.SudoUsed,
		BootID: res.BootID,
	}
	for _, e := range append(slices.Clone(res.Events), res.BMCEvents...) {
		obs.Events = append(obs.Events, store.LogEntry{At: e.At, Severity: e.Severity, Sensor: e.Sensor, Message: e.Message, Ref: e.Ref})
	}
	if keepOthers {
		// Kept beside the full read's raw output, not over it.
		obs.RawScope = "status"
	}
	return outcome, obs
}

// startRun opens a run.
func (m *Manager) startRun(ctx context.Context, device int64, source string, scope Scope, jobID *int64) (int64, error) {
	var id int64
	err := m.store.Write(store.MayBeLost(ctx), func(tx *sql.Tx) (err error) {
		id, err = m.store.StartRun(ctx, tx, device, source, scope.String(), jobID)
		return err
	})
	return id, err
}

// finish stores a run's end, notes the credentials as used when the run signed in, and tells
// the pages. It is written even when the run's context was canceled: a run is never left open.
// It returns the outcome as stored: a run whose reading could not be kept has failed.
func (m *Manager) finish(ctx context.Context, runID, device int64, source string, obs *store.Observation, outcome string, err error, start time.Time, used []int64) string {
	ctx = context.WithoutCancel(ctx)
	class, detail := "", ""
	if err != nil {
		class, detail = ClassOf(err), err.Error()
	}
	werr := m.store.Write(store.MayBeLost(ctx), func(tx *sql.Tx) error {
		if err := m.store.FinishRun(ctx, tx, runID, device, source, obs, outcome, class, detail, time.Since(start).Milliseconds()); err != nil {
			return err
		}
		for _, c := range used {
			if err := m.store.TouchCredential(ctx, tx, c); err != nil {
				return err
			}
		}
		return nil
	})
	if werr != nil {
		m.log.Error("storing a run", "device", device, "source", source, "error", werr)
		// What was read is lost, and the run says so. It is closed without it now, or when the
		// disk has room again: left open, it showed as going on until the server was restarted.
		outcome = OutcomeFailed
		ms := time.Since(start).Milliseconds()
		end := func(tx *sql.Tx) error {
			return m.store.FinishRun(ctx, tx, runID, device, source, nil, OutcomeFailed, Internal, "what was read could not be stored: "+werr.Error(), ms)
		}
		if err := m.store.Write(ctx, end); err != nil {
			m.mu.Lock()
			m.left = append(m.left, end)
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	m.ended[[2]string{source, outcome}]++
	m.mu.Unlock()
	if m.events != nil {
		if outcome == OutcomeFailed {
			// It did not answer, or what it said is lost: that is what changed of it.
			m.events.Changed("device", device)
		} else {
			m.events.ReadDevice(device, obs != nil && !obs.News.Else)
		}
	}
	if werr == nil && class != GatewayOffline {
		m.wake(ctx, device, source, obs, outcome, class)
	}
	return outcome
}

// Counts is how many runs ended since the start, by source and outcome.
func (m *Manager) Counts() map[[2]string]int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.ended)
}

// closeLeft closes the runs whose end could not be written when they ended.
func (m *Manager) closeLeft(ctx context.Context) {
	m.mu.Lock()
	left := m.left
	m.left = nil
	m.mu.Unlock()
	for i, end := range left {
		if ctx.Err() != nil || m.store.Write(ctx, end) != nil {
			// Still no room: this one and those after it wait for the next time.
			m.mu.Lock()
			m.left = append(m.left, left[i:]...)
			m.mu.Unlock()
			return
		}
	}
}

// unconfirmed is the failure of a run on a device whose way of being reached, or the credential
// it gets, waits for an admin. It is checked before any credential is opened, and the run is
// stored with it, on the schedule too: a device that is quietly never collected looks like one
// that is.
func unconfirmed(d *model.Device) error {
	who := d.ReachChangedBy
	if who == "" {
		who = "someone who is not an admin"
	}
	return Errorf(ReachUnconfirmed, "%s changed how %s is reached or which credential it gets, and no admin has confirmed it yet; no credential is sent to it until one does", who, d.Name)
}

// runSSH collects from a device over SSH.
func (m *Manager) runSSH(ctx context.Context, w *way, scope Scope, jobID *int64, manual bool) string {
	d, t, rerr := w.d, w.ssh, w.err
	start := time.Now()
	if d.ReachUnconfirmed {
		return m.refuse(ctx, d, SourceSSH, scope, jobID, start)
	}
	if rerr == nil && !manual && m.isPaused(d.ID, t.credential, t.hopCredentials) {
		return OutcomeSkipped
	}
	runID, err := m.startRun(ctx, d.ID, SourceSSH, scope, jobID)
	if err != nil {
		m.log.Error("opening a run", "device", d.ID, "error", err)
		return OutcomeFailed
	}
	if rerr == nil && m.ssh == nil {
		rerr = Errorf(Unsupported, "this server cannot collect over SSH")
	}
	if rerr != nil {
		return m.finish(ctx, runID, d.ID, SourceSSH, nil, OutcomeFailed, rerr, start, nil)
	}
	k := runKey{d.ID, SourceSSH}
	t.target.Scope = scope
	t.target.Once, t.target.Careful = m.known(k)
	// Its own BMC is asked from inside where nothing reads it over the network.
	t.target.OwnBMC = !hasWay(d, SourceBMC) || d.Observed.LastBMC == OutcomeFailed
	if !manual {
		t.target.NoWatts = m.noWatts(ctx, d, scope)
	}
	// Who asks for a device to be read wants to know whether it can be signed in to.
	if !manual {
		t.target.Keep = m.keepFor(k)
		t.target.Patience = m.patience(k)
	}
	rctx, cancel := m.budget(ctx)
	var res *Result
	lost := w.watch()
	cerr := m.guard(d.ID, func() (err error) {
		res, err = m.ssh.Collect(rctx, t.target, m.keys)
		return err
	})
	cancel()
	if cerr = lost(cerr); jobID == nil && res == nil && ClassOf(cerr) == GatewayOffline {
		return m.unmade(ctx, runID, k)
	}
	if res != nil && t.target.NoWatts {
		// Not asked for, and so not gone.
		delete(res.Missing, "system.power_watts")
	}
	m.mu.Lock()
	m.finished[k] = cerr == nil && res != nil && !res.Partial
	m.mu.Unlock()
	m.rates(k, res)
	outcome, obs := Judge(res, cerr, SourceSSH, scope == Status)
	signedIn := res != nil
	var used []int64
	if signedIn {
		used = append([]int64{t.credential}, t.hopCredentials...)
	}
	m.countAuth(d.ID, cerr, signedIn, t.credential, t.hopCredentials)
	return m.finish(ctx, runID, d.ID, SourceSSH, obs, outcome, cerr, start, used)
}

// runSNMP reads a device over SNMP.
func (m *Manager) runSNMP(ctx context.Context, w *way, scope Scope, jobID *int64, manual bool) string {
	d, t, cred, rerr := w.d, w.snmp, w.snmpCredential, w.err
	start := time.Now()
	if d.ReachUnconfirmed {
		return m.refuse(ctx, d, SourceSNMP, scope, jobID, start)
	}
	if rerr == nil && !manual && m.isPaused(d.ID, cred, nil) {
		return OutcomeSkipped
	}
	runID, err := m.startRun(ctx, d.ID, SourceSNMP, scope, jobID)
	if err != nil {
		m.log.Error("opening a run", "device", d.ID, "error", err)
		return OutcomeFailed
	}
	if rerr == nil && m.snmp == nil {
		rerr = Errorf(Unsupported, "this server cannot read over SNMP")
	}
	if rerr != nil {
		return m.finish(ctx, runID, d.ID, SourceSNMP, nil, OutcomeFailed, rerr, start, nil)
	}
	t.Scope = scope
	rctx, cancel := m.budget(ctx)
	var res *Result
	defer func() { res.Stored() }()
	lost := w.watch()
	cerr := m.guard(d.ID, func() (err error) {
		res, err = m.snmp.Read(rctx, t)
		return err
	})
	cancel()
	if cerr = lost(cerr); jobID == nil && res == nil && ClassOf(cerr) == GatewayOffline {
		return m.unmade(ctx, runID, runKey{d.ID, SourceSNMP})
	}
	m.rates(runKey{d.ID, SourceSNMP}, res)
	outcome, obs := Judge(res, cerr, SourceSNMP, scope == Status)
	if res != nil && res.Counters != nil && res.Facts["net.traffic"] == nil {
		// The first reading since the server started has nothing to compare the counters with. The
		// traffic it had is not gone for that.
		obs.Owned = func(k string) bool { return k != "net.traffic" && facts.OwnedBy(SourceSNMP, k) }
	}
	var used []int64
	if res != nil {
		used = []int64{cred}
	}
	m.countAuth(d.ID, cerr, res != nil, cred, nil)
	return m.finish(ctx, runID, d.ID, SourceSNMP, obs, outcome, cerr, start, used)
}

// known tells what is known of a device from its last run: whether its counters are, not too long ago for a
// rate and with time to spare for this run, and whether the run did not come to its end. Of a device not read
// since the start of the server nothing is.
func (m *Manager) known(k runKey) (counters, unfinished bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	age := m.now().Sub(m.countedAt[k])
	return m.counters[k] != nil && age >= minRateSpan && age < maxRateSpan-5*time.Minute, !m.finished[k]
}

// rates works out how busy a device was since the run before this one, in place of the one second
// the run itself could watch, and keeps its counters for the next.
func (m *Manager) rates(device runKey, res *Result) { m.ratesAt(device, res, m.now()) }

// ratesAt is rates for a run that ended at a time.
func (m *Manager) ratesAt(device runKey, res *Result, at time.Time) {
	if res == nil || res.Counters == nil {
		return
	}
	m.mu.Lock()
	last := m.counters[device]
	m.counters[device], m.countedAt[device] = res.Counters, at
	m.mu.Unlock()
	if last == nil {
		return
	}
	// Read a single time, the run itself has no rates: without the ones made here there are none, and what they
	// were before is not what they are.
	defer func() {
		if _, ok := res.Facts["cpu.busy_percent"]; ok || device.source != SourceSSH {
			return
		}
		for _, key := range RateKeys {
			if _, ok := res.Facts[key]; !ok && res.Missing[key] == "" && res.Missing != nil {
				res.Missing[key] = "error"
			}
		}
	}()
	if res.Counters.Uptime < last.Uptime {
		// It started again since. How busy it was from then on is the best there is, while that is not long ago.
		if res.Counters.Uptime >= minRateSpan.Seconds() && res.Counters.Uptime <= maxRateSpan.Seconds() {
			maps.Copy(res.Facts, Rates(res.Counters.atStart(), res.Counters))
		}
		return
	}
	// By the machine's own clock; after a restart of the machine it went back.
	span := time.Duration((res.Counters.Uptime - last.Uptime) * float64(time.Second))
	if span <= 0 {
		return
	}
	if span < minRateSpan || span > maxRateSpan {
		// What was counted is as true over a minute as over a day: a memory error is not to be passed over
		// because the machine was not read for an hour.
		maps.Copy(res.Facts, Counts(last, res.Counters))
		if last.OOM != nil && res.Counters.OOM != nil {
			res.Facts["memory.new_oom_kills"] = since(*last.OOM, *res.Counters.OOM)
		}
		return
	}
	maps.Copy(res.Facts, Rates(last, res.Counters))
}

// runBMC reads a device's BMC. With bmc_protocol auto the reader says which protocol answered,
// and the run is opened under it once it is known.
func (m *Manager) runBMC(ctx context.Context, w *way, scope Scope, jobID *int64, manual bool) string {
	d, t, rerr := w.d, w.bmc, w.err
	if d.BMCProtocol == "none" {
		return OutcomeSkipped
	}
	start := time.Now()
	if d.ReachUnconfirmed {
		// Under the protocol asked for; with auto, under Redfish, which auto tries first.
		source := d.BMCProtocol
		if source != "redfish" && source != "ipmi" {
			source = "redfish"
		}
		return m.refuse(ctx, d, source, scope, jobID, start)
	}
	if rerr == nil && !manual && m.isPaused(d.ID, t.credential, t.hopCredentials) {
		return OutcomeSkipped
	}
	if rerr == nil && m.bmc == nil {
		rerr = Errorf(Unsupported, "this server cannot read BMCs")
	}
	source := ""
	if d.BMCProtocol == "redfish" || d.BMCProtocol == "ipmi" {
		source = d.BMCProtocol
	}
	var runID int64
	open := func(src string) bool {
		id, err := m.startRun(ctx, d.ID, src, scope, jobID)
		if err != nil {
			m.log.Error("opening a run", "device", d.ID, "error", err)
			return false
		}
		runID = id
		return true
	}
	if source != "" && !open(source) {
		return OutcomeFailed
	}
	if rerr != nil {
		// With auto and nothing read, the run goes under Redfish, which auto tries first.
		if source == "" && !open("redfish") {
			return OutcomeFailed
		}
		return m.finish(ctx, runID, d.ID, sourceOr(source), nil, OutcomeFailed, rerr, start, nil)
	}
	rctx, cancel := m.budget(ctx)
	var got string
	var res *Result
	defer func() { res.Stored() }()
	lost := w.watch()
	err := m.guard(d.ID, func() (err error) {
		got, res, err = m.bmc.Read(rctx, t.target, scope)
		return err
	})
	cancel()
	if err = lost(err); jobID == nil && res == nil && ClassOf(err) == GatewayOffline {
		return m.unmade(ctx, runID, runKey{d.ID, SourceBMC})
	}
	if source == "" {
		source = sourceOr(got)
		if !open(source) {
			return OutcomeFailed
		}
	}
	outcome, obs := Judge(res, err, SourceBMC, scope == Status)
	signedIn := res != nil
	var used []int64
	if signedIn {
		used = append([]int64{t.credential}, t.hopCredentials...)
	}
	m.countAuth(d.ID, err, signedIn, t.credential, t.hopCredentials)
	return m.finish(ctx, runID, d.ID, source, obs, outcome, err, start, used)
}

// guard calls a collector and turns a panic in it (a parser meeting output it did not expect)
// into the run's failure: one device's output must not end the server. Runs asked for by a
// person are also guarded by their job, but that would fail the whole job, not the one run.
func (m *Manager) guard(device int64, call func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			m.log.Error("collecting stopped on an internal fault", "device", device, "panic", r, "stack", string(debug.Stack()))
			err = Errorf(Internal, "the run stopped on an internal fault")
		}
	}()
	return call()
}

// refuse stores a failed run on a device whose way of being reached waits for an admin, without
// reaching it.
func (m *Manager) refuse(ctx context.Context, d *model.Device, source string, scope Scope, jobID *int64, start time.Time) string {
	runID, err := m.startRun(ctx, d.ID, source, scope, jobID)
	if err != nil {
		m.log.Error("opening a run", "device", d.ID, "error", err)
		return OutcomeFailed
	}
	return m.finish(ctx, runID, d.ID, source, nil, OutcomeFailed, unconfirmed(d), start, nil)
}

// sourceOr is a BMC run's source: what the reader said, or Redfish.
func sourceOr(s string) string {
	if s == "redfish" || s == "ipmi" {
		return s
	}
	return "redfish"
}

// lane is which of those that wait for a place go first.
type lane int

const (
	// asked is for what a person waits for.
	asked lane = iota
	usual
	// silent is for those that did not answer the last time: each holds its place until the time it has to answer is
	// over, and a room that is dark would keep the rooms that are well from being read.
	silent
	lanes
)

// limiter lets at most a number of runs go at once, those of a lane in the order they came. The number is read at each
// arrival and at each end of a run, so that a changed setting applies to the next one.
type limiter struct {
	mu    sync.Mutex
	limit func() int
	// used are the places taken, and still those of them taken by silent ones.
	used, still int
	// queue are those that wait, the longest first. Only the next one is woken: with all of them woken at each end of a
	// run, twenty thousand of them took seconds of processor time for each second.
	queue [lanes][]chan struct{}
	given int
}

func newLimiter() *limiter { return &limiter{} }

// acquire waits for a place. What it gives back frees it.
func (l *limiter) acquire(ctx context.Context, in lane, limit func() int) (release func(), err error) {
	w := make(chan struct{})
	l.mu.Lock()
	l.limit = limit
	l.queue[in] = append(l.queue[in], w)
	l.next()
	l.mu.Unlock()
	release = func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.used--; in == silent {
			l.still--
		}
		l.next()
	}
	select {
	case <-w:
		return release, nil
	case <-ctx.Done():
	}
	l.mu.Lock()
	if i := slices.Index(l.queue[in], w); i >= 0 {
		l.queue[in] = slices.Delete(l.queue[in], i, i+1)
		l.mu.Unlock()
		return nil, ctx.Err()
	}
	l.mu.Unlock()
	// It was given a place at the same moment.
	release()
	return nil, ctx.Err()
}

// next gives the places that are free to those who are next. Silent ones have a quarter of the places at most, and of
// those that are given each fourth, so that they come to their turn as well where the others never leave one free.
// Called with mu held.
func (l *limiter) next() {
	most := max(l.limit(), 1)
	for l.used < most {
		in, may := asked, l.still < max(most/4, 1) && len(l.queue[silent]) > 0
		switch {
		case len(l.queue[asked]) > 0:
		case may && (l.given%4 == 3 || len(l.queue[usual]) == 0):
			in = silent
			l.still++
		case len(l.queue[usual]) > 0:
			in = usual
		default:
			return
		}
		if in != asked {
			l.given++
		}
		l.used++
		close(l.queue[in][0])
		l.queue[in] = l.queue[in][1:]
	}
}
