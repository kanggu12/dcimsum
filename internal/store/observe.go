package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/firmware"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Jobs

// CreateJob starts a job record.
func (s *Store) CreateJob(ctx context.Context, tx *sql.Tx, kind string, userID *int64, actor string, total int64, params any) (int64, error) {
	p, err := json.Marshal(params)
	if err != nil {
		return 0, err
	}
	return insertID(ctx, tx, `INSERT INTO jobs (kind, state, created_by, actor, created_at, total, params) VALUES (?, 'queued', ?, ?, ?, ?, ?)`,
		kind, userID, actor, model.Now(), total, string(p))
}

// StartJob marks a job running.
func (s *Store) StartJob(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE jobs SET state = 'running', started_at = ? WHERE id = ? AND state = 'queued'", model.Now(), id)
	return err
}

// ProgressJob counts one more item done, and failed when it failed.
func (s *Store) ProgressJob(ctx context.Context, tx *sql.Tx, id int64, failed bool) error {
	f := 0
	if failed {
		f = 1
	}
	_, err := tx.ExecContext(ctx, "UPDATE jobs SET done = done + 1, failed = failed + ? WHERE id = ?", f, id)
	return err
}

// FinishJob ends a job in a state with a summary.
func (s *Store) FinishJob(ctx context.Context, tx *sql.Tx, id int64, state string, summary any) error {
	b, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE jobs SET state = ?, finished_at = ?, summary = ? WHERE id = ?", state, model.Now(), string(b), id)
	return err
}

// InterruptJobs marks the jobs that were running when the server stopped, at start: nothing is
// working on them any more, and "running" forever would be a lie.
func (s *Store) InterruptJobs(ctx context.Context, tx *sql.Tx) (int64, error) {
	res, err := tx.ExecContext(ctx, "UPDATE jobs SET state = 'interrupted', finished_at = ? WHERE state IN ('queued', 'running')", model.Now())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if err := interruptPowerActions(ctx, tx); err != nil {
		return 0, err
	}
	// Runs that had started and not ended belong to those jobs; they end as failed.
	_, err = tx.ExecContext(ctx, `UPDATE runs SET finished_at = ?, outcome = 'failed', error_class = 'interrupted', error_detail = 'the server stopped during the run'
		WHERE finished_at IS NULL`, model.Now())
	return n, err
}

// ListJobs lists the newest jobs first.
func (s *Store) ListJobs(ctx context.Context, q querier, before int64, limit int) ([]model.Job, error) {
	// Paged by "older than this one", as the audit log is: new jobs come in at the top while
	// someone reads further down, and an offset would show some twice.
	where, args := "", []any{}
	if before > 0 {
		where, args = " WHERE id < ?", []any{before}
	}
	jobs, err := queryAll[model.Job](ctx, q, selectFrom[model.Job]("jobs")+where+" ORDER BY id DESC LIMIT "+itoa(pageLimit(limit, 50)), args...)
	if err != nil {
		return nil, err
	}
	ps := make([]*model.Job, len(jobs))
	for i := range jobs {
		ps[i] = &jobs[i]
	}
	if err := fillDevice(ctx, q, ps...); err != nil {
		return nil, err
	}
	return jobs, fillHeld(ctx, q, ps...)
}

// GetJob is one job.
func (s *Store) GetJob(ctx context.Context, q querier, id int64) (*model.Job, error) {
	j, err := queryOne[model.Job](ctx, q, selectFrom[model.Job]("jobs")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	if err := fillDevice(ctx, q, j); err != nil {
		return nil, err
	}
	return j, fillHeld(ctx, q, j)
}

// Runs

// StartRun opens a run of one source on one device.
// scope is full, or status for a short read of how the device is doing.
func (s *Store) StartRun(ctx context.Context, tx *sql.Tx, deviceID int64, source, scope string, jobID *int64) (int64, error) {
	return insertID(ctx, tx, "INSERT INTO runs (device_id, source, scope, job_id, started_at) VALUES (?, ?, ?, ?, ?)", deviceID, source, scope, jobID, model.Now())
}

// wayOf is the SQL for the way a run was made by: ssh, snmp, or bmc for Redfish and IPMI both.
const wayOf = "CASE source WHEN 'ssh' THEN 'ssh' WHEN 'snmp' THEN 'snmp' ELSE 'bmc' END"

// DropRun takes back a run that was never made, as the way to the device was cut.
func (s *Store) DropRun(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM runs WHERE id = ? AND finished_at IS NULL", id)
	return err
}

// runsOf is the SQL that keeps the runs of one way, empty for a word that is none. It names the
// sources, so that the index of runs by source answers it.
func runsOf(way string) string {
	switch way {
	case "ssh", "snmp":
		return "source = '" + way + "'"
	case "bmc":
		return "source IN ('redfish', 'ipmi')"
	}
	return ""
}

// RunFilter selects runs of a device. Source is ssh, snmp, or bmc for Redfish and IPMI both.
type RunFilter struct {
	DeviceID int64
	Source   string
	Scope    string
	Outcome  string
	// Before pages by "older than this one".
	Before int64
	// Last keeps only the last finished run of each way: the short reads of a few hours push an
	// older failure of the other way off any page.
	Last  bool
	Limit int
}

// ListRuns lists a device's newest runs first.
func (s *Store) ListRuns(ctx context.Context, q querier, f RunFilter) ([]model.Run, error) {
	where, args := " WHERE device_id = ?", []any{f.DeviceID}
	if only := runsOf(f.Source); only != "" {
		where += " AND " + only
	}
	if f.Scope != "" {
		where, args = where+" AND scope = ?", append(args, f.Scope)
	}
	if f.Outcome != "" {
		where, args = where+" AND outcome = ?", append(args, f.Outcome)
	}
	if f.Before > 0 {
		where, args = where+" AND id < ?", append(args, f.Before)
	}
	if f.Last {
		where, args = where+" AND id IN (SELECT max(id) FROM runs WHERE device_id = ? AND finished_at IS NOT NULL GROUP BY "+wayOf+")", append(args, f.DeviceID)
	}
	return queryAll[model.Run](ctx, q, selectFrom[model.Run]("runs")+where+" ORDER BY id DESC LIMIT "+itoa(pageLimit(f.Limit, 50)), args...)
}

// Observation is what one run saw.
type Observation struct {
	// Facts are values by key; each is stored as JSON.
	Facts map[string]any
	// Missing are the facts that could not be read, with why.
	Missing map[string]string
	// Partial says that some of what this source covers was not read: a run that saw some
	// facts and missed some is partial, not ok, and the keys it did not see are kept as they
	// were (they are not deleted, they were not looked at).
	Partial bool
	// Owned are the keys this source is responsible for: a key it owns and did not report this
	// time (an interface that is gone) is deleted. Only for runs that are not partial.
	Owned func(key string) bool
	// Addresses and Neighbors replace this source's rows in the index tables.
	Addresses []model.ObservedAddress
	Neighbors []model.ObservedNeighbor
	// IBNeighbors are those of the InfiniBand ports, which are read apart from the others; nil for a
	// run that did not read them.
	IBNeighbors []model.ObservedNeighbor
	// MACs are the addresses a switch learned at its ports; nil for a run that did not read them.
	MACs []model.ObservedMAC
	// Raw is the raw output, kept gzip'ed for parsing again later.
	Raw []byte
	// RawScope is "status" for the raw output of a BMC status read, kept beside the full
	// read's so that the read every few minutes does not replace what the inventory read saw;
	// empty for a full read.
	RawScope string
	// SudoUsed says sudo worked for the run.
	SudoUsed bool
	// Events are entries of the BMC's log, those read already among them. Storing the observation says in News
	// what of all this was not known before.
	Events []LogEntry
	News   News
	// BootID is the id a Linux gives each of its starts, empty where it was not read.
	BootID string
}

// FinishRun stores what a run saw and closes it, all in one write: the facts that changed get a
// line in the history, missing facts are noted with why, the indexes are replaced, and the drift
// of the device is worked out again. A run that failed outright passes no observation and leaves
// the facts as they were.
func (s *Store) FinishRun(ctx context.Context, tx *sql.Tx, runID, deviceID int64, source string, obs *Observation, outcome, errClass, errDetail string, durationMS int64) error {
	return s.finishRun(ctx, tx, runID, deviceID, source, obs, outcome, errClass, errDetail, durationMS, model.Now())
}

// endRun closes the row of a run.
func endRun(ctx context.Context, tx *sql.Tx, runID int64, sudo bool, outcome, errClass, errDetail string, durationMS int64, now model.Millis) error {
	_, err := tx.ExecContext(ctx, `UPDATE runs SET finished_at = ?, outcome = ?, error_class = ?, error_detail = ?, sudo_used = ?, duration_ms = ? WHERE id = ?`,
		now, outcome, errClass, truncate(errDetail, 2000), sudo, durationMS, runID)
	return err
}

// finishRun is FinishRun of a run that ended at a time.
func (s *Store) finishRun(ctx context.Context, tx *sql.Tx, runID, deviceID int64, source string, obs *Observation, outcome, errClass, errDetail string, durationMS int64, now model.Millis) error {
	if obs != nil {
		if err := s.saveObservation(ctx, tx, runID, deviceID, source, obs, now); err != nil {
			return err
		}
	}
	if err := endRun(ctx, tx, runID, obs != nil && obs.SudoUsed, outcome, errClass, errDetail, durationMS, now); err != nil {
		return err
	}
	if obs == nil && errClass == "gateway_offline" {
		// The way to the device begins at a gateway that is away: how it was read last stays.
		return nil
	}
	// When this side answered last before now, which its being up is held against.
	var seen sql.NullInt64
	if facts.SourceOf(source) == "ssh" {
		if err := tx.QueryRowContext(ctx, "SELECT ssh_seen_at FROM device_now WHERE device_id = ?", deviceID).Scan(&seen); err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	if err := s.noteSeen(ctx, tx, deviceID, source, outcome != "failed" && obs != nil, obs, now); err != nil {
		return err
	}
	if obs == nil {
		return recheck(ctx, tx, deviceID)
	}
	if err := notePower(ctx, tx, runID, deviceID, obs, now); err != nil {
		return err
	}
	if err := noteEvents(ctx, tx, deviceID, source, obs, model.Millis(seen.Int64), now); err != nil {
		return err
	}
	// The issues that are open, before and after: the newest of them, how many there are, how many are critical, and how many
	// somebody has acknowledged, which one that got worse is no more.
	type issues struct{ newest, open, critical, acked int64 }
	state := [2]issues{}
	for i := range state {
		if i == 1 {
			if err := recheck(ctx, tx, deviceID); err != nil {
				return err
			}
		}
		n := &state[i]
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0), COUNT(*), COUNT(CASE WHEN level = 'critical' THEN 1 END), COUNT(acked_at) FROM issues WHERE device_id = ? AND closed_at IS NULL", deviceID).Scan(&n.newest, &n.open, &n.critical, &n.acked); err != nil {
			return err
		}
	}
	obs.News.Else = obs.News.Else || obs.News.Any() || state[0] != state[1]
	return nil
}

// What a device may have stored, whatever it answers. The largest facts of real machines, the
// processes of a busy server or the addresses a core switch has learned, are a few hundred KB.
const (
	// maxFact is the most one fact may take, as JSON.
	maxFact = 4 << 20
	// maxChange is the most the two sides of a change in the history may take together.
	maxChange = 1 << 20
	// maxSeen is the most addresses, and the most neighbors, of one run.
	maxSeen = 10000
)

// saveObservation writes the facts, history, missing list, indexes and raw output of a run.
// source is the run's (ssh, redfish, ipmi or snmp); what it saw is kept under facts.SourceOf it, and
// the raw output, whose form differs by protocol, under the run's own.
func (s *Store) saveObservation(ctx context.Context, tx *sql.Tx, runID, deviceID int64, runSource string, obs *Observation, now model.Millis) error {
	source := facts.SourceOf(runSource)
	obs.Addresses = obs.Addresses[:min(len(obs.Addresses), maxSeen)]
	obs.Neighbors = obs.Neighbors[:min(len(obs.Neighbors), maxSeen)]
	obs.IBNeighbors = obs.IBNeighbors[:min(len(obs.IBNeighbors), maxSeen)]
	// What is stored now, to compare with: this source's facts, and those that another source may
	// have told before it.
	old := map[string]string{}
	mine := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "SELECT key, value, source FROM facts WHERE device_id = ? AND (source = ? OR key IN ("+sharedKeys()+"))", deviceID, source)
	if err != nil {
		return err
	}
	others := map[string]bool{}
	for rows.Next() {
		var k, v, from string
		if err := rows.Scan(&k, &v, &from); err != nil {
			rows.Close()
			return err
		}
		old[k] = v
		mine[k] = from == source
		others[k] = from != source
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// What another way has told is not missing because this one could not read it.
	maps.DeleteFunc(obs.Missing, func(k, _ string) bool { return others[k] })
	if source == "snmp" {
		if err := leaveToSSH(ctx, tx, deviceID, obs, others); err != nil {
			return err
		}
	}
	keys := make([]string, 0, len(obs.Facts))
	for k := range obs.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// What is written of the facts, by what is known of them: same are those seen again as they
	// were, of which only the time they were seen moves; moved are new readings of something that
	// moves all the time, of which neither the history nor the time they last changed hears.
	const into = "INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at)"
	const seen = " ON CONFLICT (device_id, key) DO UPDATE SET value = excluded.value, source = excluded.source, run_id = excluded.run_id, observed_at = excluded.observed_at"
	same := []any{source, runID, now, deviceID}
	moved := batch{tx: tx, into: into, after: seen}
	changed := batch{tx: tx, into: into, after: seen + ", changed_at = excluded.changed_at"}
	// Whether a fact changed that the firmware of the parts is found in.
	flashed := false
	history := batch{tx: tx, into: "INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at)"}
	for _, k := range keys {
		b, err := json.Marshal(sanitize(obs.Facts[k]))
		if err != nil {
			return err
		}
		if len(b) > maxFact {
			// What was known stays, and the fact is said to be unread.
			if obs.Missing == nil {
				obs.Missing = map[string]string{}
			}
			obs.Missing[k] = "error"
			continue
		}
		v := string(b)
		prev, had := old[k]
		if had && sameJSON(prev, v) {
			same = append(same, k)
			continue
		}
		if had && sameJSON(facts.Steady(k, prev), facts.Steady(k, v)) {
			if err := moved.add(ctx, deviceID, k, v, source, runID, now, now); err != nil {
				return err
			}
			continue
		}
		var oldV any
		obs.News.Else = true
		if had {
			oldV = prev
			if k == "bmc.power_state" {
				obs.News.Power, _ = obs.Facts[k].(string)
			}
		}
		// The history keeps both sides of a change, for a year. A large table that is another at
		// every run would fill the disk with them.
		if len(prev)+len(v) <= maxChange {
			if err := history.add(ctx, deviceID, k, oldV, v, runID, now); err != nil {
				return err
			}
		}
		if err := changed.add(ctx, deviceID, k, v, source, runID, now, now); err != nil {
			return err
		}
		flashed = flashed || slices.Contains(firmware.Keys, k)
	}
	if n := len(same) - 4; n > 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE facts SET source = ?, run_id = ?, observed_at = ? WHERE device_id = ? AND key IN ("+marks(n)+")", same...); err != nil {
			return err
		}
	}
	for _, b := range []*batch{&moved, &history, &changed} {
		if err := b.write(ctx); err != nil {
			return err
		}
	}
	// drop takes keys of this device out of a table.
	drop := func(table string, keys []any) error {
		if len(keys) == 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE device_id = ? AND key IN ("+marks(len(keys))+")", append([]any{deviceID}, keys...)...)
		return err
	}
	var gone []any
	// Keys this source owns that it did not report are gone (a disk was taken out), but only
	// after a full run, and not when the key is missing for a reason (a fact needing root on a
	// run without sudo is not gone, it was not looked at).
	if !obs.Partial && obs.Owned != nil {
		for k, prev := range old {
			if _, seen := obs.Facts[k]; seen || !mine[k] || !obs.Owned(k) {
				continue
			}
			if _, missing := obs.Missing[k]; missing {
				continue
			}
			if err := history.add(ctx, deviceID, k, prev, nil, runID, now); err != nil {
				return err
			}
			gone = append(gone, k)
			flashed = flashed || slices.Contains(firmware.Keys, k)
			obs.News.Else = true
		}
		if err := history.write(ctx); err != nil {
			return err
		}
	}
	// A reading of the moment that was looked for and not found is not known any more. Kept, the
	// watts of a machine that was turned off since stood there as what it draws.
	for k := range obs.Missing {
		if _, had := old[k]; had && facts.Momentary(k) {
			gone = append(gone, k)
		}
	}
	if err := drop("facts", gone); err != nil {
		return err
	}
	// With a full run also when nothing changed: which of two ways goes first depends on when each was read last.
	if flashed || !obs.Partial {
		if err := keepFirmware(ctx, tx, deviceID); err != nil {
			return err
		}
	}
	// The missing list of this source: a complete run's replaces it. A partial run (a BMC status
	// read, or a run cut short) changes only the keys it reported, so that why the full read
	// could not read the others stays.
	if obs.Partial {
		var told []any
		for _, k := range keys {
			told = append(told, k)
		}
		for k := range obs.Missing {
			told = append(told, k)
		}
		if err := drop("fact_missing", told); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, "DELETE FROM fact_missing WHERE device_id = ? AND source = ?", deviceID, source); err != nil {
		return err
	}
	// And what this way told is no longer missing for another.
	if _, err := tx.ExecContext(ctx, `DELETE FROM fact_missing WHERE device_id = ? AND key IN (`+sharedKeys()+`)
		AND key IN (SELECT key FROM facts WHERE device_id = ? AND source = ?)`, deviceID, deviceID, source); err != nil {
		return err
	}
	missing := batch{tx: tx, into: "INSERT INTO fact_missing (device_id, key, reason, source, run_id)", after: " ON CONFLICT DO NOTHING"}
	for k, why := range obs.Missing {
		if err := missing.add(ctx, deviceID, k, why, source, runID); err != nil {
			return err
		}
	}
	if err := missing.write(ctx); err != nil {
		return err
	}
	// The indexes: this source's rows are replaced when it reported any (a partial run that did
	// not get to the network keeps the old ones).
	if obs.Addresses != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM observed_addresses WHERE device_id = ? AND source = ?", deviceID, source); err != nil {
			return err
		}
		b := batch{tx: tx, into: "INSERT INTO observed_addresses (device_id, interface, address, mac, source)"}
		for _, a := range obs.Addresses {
			if err := b.add(ctx, deviceID, a.Interface, a.Address, strings.ToLower(a.MAC), source); err != nil {
				return err
			}
		}
		if err := b.write(ctx); err != nil {
			return err
		}
	}
	for medium, seen := range map[string][]model.ObservedNeighbor{model.Ethernet: obs.Neighbors, model.InfiniBand: obs.IBNeighbors} {
		if seen == nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM observed_neighbors WHERE device_id = ? AND source = ? AND medium = ?", deviceID, source, medium); err != nil {
			return err
		}
		b := batch{tx: tx, into: "INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, port_descr, mgmt_address, source, medium, local_alias)"}
		for _, n := range seen {
			if err := b.add(ctx, deviceID, n.LocalPort, n.ChassisID, n.SystemName, n.PortID, n.PortDescr, n.MgmtAddress, source, medium, n.LocalAlias); err != nil {
				return err
			}
		}
		if err := b.write(ctx); err != nil {
			return err
		}
	}
	if obs.MACs != nil {
		if err := saveMACs(ctx, tx, deviceID, obs.MACs); err != nil {
			return err
		}
	}
	if len(obs.Raw) > 0 {
		scope := obs.RawScope
		if scope == "" {
			scope = "full"
		}
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(obs.Raw); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO raw_outputs (device_id, source, scope, run_id, at, data) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (device_id, source, scope) DO UPDATE SET run_id = excluded.run_id, at = excluded.at, data = excluded.data`,
			deviceID, runSource, scope, runID, now, buf.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// sharedKeys are the facts that SSH and SNMP both tell, as a list for SQL. They are the
// catalog's, never input.
var sharedKeys = sync.OnceValue(func() string { return "'" + strings.Join(facts.Shared(), "', '") + "'" })

// leaveToSSH takes out of what an SNMP run saw the facts that the device's operating system told
// over SSH, where that was not long ago: the two name ports and count errors each in their own
// way, and a value that went back and forth between them would fill the history. others are the
// facts another source holds.
func leaveToSSH(ctx context.Context, tx *sql.Tx, deviceID int64, obs *Observation, others map[string]bool) error {
	var fresh bool
	err := tx.QueryRowContext(ctx, "SELECT ssh_ok = 1 AND ifnull(ssh_seen_at, 0) >= ? FROM device_now WHERE device_id = ?", seenSince(), deviceID).Scan(&fresh)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if !fresh {
		// SSH no longer reads the device: what it told is old, and SNMP takes over.
		return nil
	}
	maps.DeleteFunc(obs.Facts, func(k string, _ any) bool { return others[k] })
	// The indexes follow the facts they are made of. An empty list takes this source's rows out.
	if others["net.interfaces"] && obs.Addresses != nil {
		obs.Addresses = []model.ObservedAddress{}
	}
	if others["lldp.neighbors"] && obs.Neighbors != nil {
		obs.Neighbors = []model.ObservedNeighbor{}
	}
	return nil
}

// sameJSON compares two JSON texts by value, so that a different key order is not a change.
func sameJSON(a, b string) bool {
	if a == b {
		return true
	}
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

// sanitize replaces bytes that are not UTF-8 in every string of a value: devices print what
// they like, and a value that is not valid text would be refused by the JSON column (the earlier
// tool lost whole runs to one bad byte from a device). A zero byte goes, also where JSON writes it
// as an escape: PostgreSQL reads no JSON with one in it.
func sanitize(v any) any {
	switch t := v.(type) {
	case string:
		if utf8.ValidString(t) && strings.IndexByte(t, 0) < 0 {
			return t
		}
		return strings.ReplaceAll(strings.ToValidUTF8(t, "\uFFFD"), "\x00", "")
	case float64:
		// No JSON can hold what is none, and one of them would cost everything else the run read.
		if !metrics.Is(t) {
			return nil
		}
		return t
	case []any:
		for i := range t {
			t[i] = sanitize(t[i])
		}
		return t
	case map[string]any:
		for k := range t {
			t[k] = sanitize(t[k])
		}
		return t
	}
	return v
}

// truncate cuts text to n bytes at a character boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Facts

// ListFacts lists a device's facts by key.
func (s *Store) ListFacts(ctx context.Context, q querier, deviceID int64) ([]model.Fact, error) {
	return queryAll[model.Fact](ctx, q, selectFrom[model.Fact]("facts")+" WHERE device_id = ? ORDER BY key", deviceID)
}

// Tells is whether a device told of a fact, and why it could not where it did not.
func (s *Store) Tells(ctx context.Context, q querier, deviceID int64, key string) (told bool, missing string, err error) {
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM facts WHERE device_id = ? AND key = ?),
		ifnull((SELECT reason FROM fact_missing WHERE device_id = ? AND key = ?), '')`, deviceID, key, deviceID, key).Scan(&told, &missing)
	return told, missing, err
}

// ListMissing lists the facts a device's last runs could not read.
func (s *Store) ListMissing(ctx context.Context, q querier, deviceID int64) ([]model.FactMissing, error) {
	return queryAll[model.FactMissing](ctx, q, selectFrom[model.FactMissing]("fact_missing")+" WHERE device_id = ? ORDER BY key", deviceID)
}

// ListFactChanges lists a device's history, the newest first, before id when it is not 0.
func (s *Store) ListFactChanges(ctx context.Context, q querier, deviceID int64, key string, before int64, limit int) ([]model.FactChange, error) {
	limit = pageLimit(limit, 200)
	query := selectFrom[model.FactChange]("fact_changes") + " WHERE device_id = ?"
	args := []any{deviceID}
	if key != "" {
		query, args = query+" AND key = ?", append(args, key)
	}
	if before != 0 {
		query, args = query+" AND id < ?", append(args, before)
	}
	return queryAll[model.FactChange](ctx, q, query+" ORDER BY id DESC LIMIT "+itoa(limit), args...)
}

// RawOutput is the last raw output of a source on a device, unzipped: of the full read or of the
// status read (scope full or status), or with no scope the full read's when there is one, as it
// holds the most.
func (s *Store) RawOutput(ctx context.Context, q querier, deviceID int64, source, scope string) ([]byte, model.Millis, error) {
	var data []byte
	var at model.Millis
	err := q.QueryRowContext(ctx, `SELECT data, at FROM raw_outputs WHERE device_id = ? AND source = ? AND (? = '' OR scope = ?)
		ORDER BY scope = 'full' DESC LIMIT 1`, deviceID, source, scope, scope).Scan(&data, &at)
	if err == sql.ErrNoRows {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	// The raw output was cut at 8 MiB when it was taken; reading more would be a broken row.
	out, err := io.ReadAll(io.LimitReader(zr, 64<<20))
	return out, at, err
}

// ListNeighbors lists what was seen at a device's ports.
func (s *Store) ListNeighbors(ctx context.Context, q querier, deviceID int64) ([]model.ObservedNeighbor, error) {
	return queryAll[model.ObservedNeighbor](ctx, q, selectFrom[model.ObservedNeighbor]("observed_neighbors")+" WHERE device_id = ? ORDER BY local_port", deviceID)
}

// Drift

// ListDrift lists the disagreements, of one device when deviceID is not 0.
func (s *Store) ListDrift(ctx context.Context, q querier, deviceID int64) ([]model.DriftItem, error) {
	items, _, err := s.ListDriftPage(ctx, q, DriftFilter{DeviceID: deviceID})
	return items, err
}

// DriftFilter narrows the disagreements. Zero values do not filter.
type DriftFilter struct {
	DeviceID int64
	Kind     string
	RoomID   int64
	// Limit and Offset count devices, not disagreements: a device's are never split over two
	// pages. Limit 0 is every device.
	Limit  int
	Offset int
}

// ListDriftPage lists the disagreements that match f, device by device in the order of their
// names as people number them, and how many devices match. The page filters here, on the
// server: it filtered a list of devices cut at 5000 instead, and a room whose devices were not
// among the first 5000 by name showed no disagreement at all.
func (s *Store) ListDriftPage(ctx context.Context, q querier, f DriftFilter) ([]model.DriftItem, int64, error) {
	var conds []string
	var args []any
	if f.DeviceID != 0 {
		conds, args = append(conds, "x.device_id = ?"), append(args, f.DeviceID)
	}
	if f.Kind != "" {
		conds, args = append(conds, "x.kind = ?"), append(args, f.Kind)
	}
	if f.RoomID != 0 {
		conds, args = append(conds, roomOf+" = ?"), append(args, f.RoomID)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	// The devices that match, by name; only their own disagreements are read after.
	type dev struct {
		id   int64
		name string
		// key is the name in lower case, made once: comparing makes it otherwise, twice for
		// each of the 200,000 comparisons of 16,000 devices.
		key string
	}
	var devs []dev
	rows, err := q.QueryContext(ctx, "SELECT DISTINCT x.device_id, d.name FROM drift_items x JOIN devices d ON d.id = x.device_id LEFT JOIN racks r ON r.id = d.rack_id"+where, args...)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var d dev
		if err := rows.Scan(&d.id, &d.name); err != nil {
			rows.Close()
			return nil, 0, err
		}
		d.key = strings.ToLower(d.name)
		devs = append(devs, d)
	}
	if err := closeRows(rows); err != nil {
		return nil, 0, err
	}
	// node-9 before node-10, as the page has always shown them; SQL orders by letters only.
	sort.Slice(devs, func(i, j int) bool {
		if model.NaturalLess(devs[i].key, devs[j].key) {
			return true
		}
		if model.NaturalLess(devs[j].key, devs[i].key) {
			return false
		}
		return devs[i].id < devs[j].id
	})
	total := int64(len(devs))
	devs = devs[min(max(f.Offset, 0), len(devs)):]
	if f.Limit > 0 && len(devs) > f.Limit {
		devs = devs[:f.Limit]
	}
	order := make(map[int64]int, len(devs))
	names := make(map[int64]string, len(devs))
	for i, d := range devs {
		order[d.id], names[d.id] = i, d.name
	}
	out := []model.DriftItem{}
	if f.Limit <= 0 && f.Offset <= 0 {
		// Every device that matches: their disagreements in one read, not one for each thousand
		// devices with a list of a thousand to look up.
		cols := columnsOf(typeFor[model.DriftItem]())
		sel := make([]string, len(cols))
		for i, c := range cols {
			sel[i] = "x." + c.name
		}
		// The devices are joined only to find a room's; the names are known already.
		from := " FROM drift_items x"
		if f.RoomID != 0 {
			from += " JOIN devices d ON d.id = x.device_id LEFT JOIN racks r ON r.id = d.rack_id"
		}
		items, err := queryAll[model.DriftItem](ctx, q, "SELECT "+strings.Join(sel, ", ")+from+where+" ORDER BY x.device_id, x.kind, x.field", args...)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, items...)
		devs = nil
	}
	// fillChunk devices per query: each is a variable, and SQLite takes at most 32766.
	for start := 0; start < len(devs); start += fillChunk {
		chunk := devs[start:min(start+fillChunk, len(devs))]
		ids := make([]any, len(chunk))
		for i, d := range chunk {
			ids[i] = d.id
		}
		query := selectFrom[model.DriftItem]("drift_items") + " WHERE device_id IN (" + marks(len(ids)) + ")"
		if f.Kind != "" {
			query, ids = query+" AND kind = ?", append(ids, f.Kind)
		}
		items, err := queryAll[model.DriftItem](ctx, q, query+" ORDER BY device_id, kind, field", ids...)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, items...)
	}
	// In the order of the devices; within a device as read, by kind and field.
	sort.SliceStable(out, func(i, j int) bool { return order[out[i].DeviceID] < order[out[j].DeviceID] })
	for i := range out {
		out[i].DeviceName = names[out[i].DeviceID]
	}
	return out, total, nil
}

// DriftCounts counts every disagreement, whatever a filter says: what the page's title and its
// filter of kinds show.
type DriftCounts struct {
	Items   int64            `json:"items"`
	Devices int64            `json:"devices"`
	Kinds   map[string]int64 `json:"kinds"`
}

// CountDrift counts the disagreements, by kind, and the devices that have any.
func (s *Store) CountDrift(ctx context.Context, q querier) (*DriftCounts, error) {
	c := &DriftCounts{Kinds: map[string]int64{"identity": 0, "hostname": 0, "address": 0, "cable": 0, "neighbor": 0}}
	if err := groupCount(ctx, q, "SELECT kind, count(*) FROM drift_items GROUP BY kind", c.Kinds); err != nil {
		return nil, err
	}
	for _, n := range c.Kinds {
		c.Items += n
	}
	err := q.QueryRowContext(ctx, "SELECT count(DISTINCT device_id) FROM drift_items").Scan(&c.Devices)
	return c, err
}

// RecomputeDrift works out a device's disagreements again from what is stored now, keeping the
// time each one was first seen.
func RecomputeDrift(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	var r drift.Recorded
	var host sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT name, recorded_hostname, recorded_manufacturer, recorded_model, recorded_serial, host_ip FROM devices WHERE id = ?`, deviceID).
		Scan(&r.Name, &r.Hostname, &r.Manufacturer, &r.Model, &r.Serial, &host)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	r.HostIP = host.String
	facts := map[string]json.RawMessage{}
	rows, err := tx.QueryContext(ctx, `SELECT key, value FROM facts WHERE device_id = ? AND key IN
		('os.hostname','os.fqdn','system.manufacturer','system.product','system.serial','bmc.system.manufacturer','bmc.system.model','bmc.system.serial')`, deviceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return err
		}
		facts[k] = json.RawMessage(v)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if err := renameFirmware(ctx, tx, deviceID, r.Manufacturer, r.Model, facts); err != nil {
		return err
	}
	o := drift.Observed{
		Hostname:     factString(facts, "os.hostname"),
		FQDN:         factString(facts, "os.fqdn"),
		Manufacturer: firstOf(factString(facts, "system.manufacturer"), factString(facts, "bmc.system.manufacturer")),
		Model:        firstOf(factString(facts, "system.product"), factString(facts, "bmc.system.model")),
		Serial:       firstOf(factString(facts, "system.serial"), factString(facts, "bmc.system.serial")),
	}
	// Addresses and neighbors count only when the newest run that gives them worked.
	worked := func(way string) (bool, error) {
		var outcome sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT outcome FROM runs WHERE device_id = ? AND "+runsOf(way)+" AND finished_at IS NOT NULL ORDER BY id DESC LIMIT 1", deviceID).Scan(&outcome)
		if err != nil && err != sql.ErrNoRows {
			return false, err
		}
		return outcome.String == "ok" || outcome.String == "partial", nil
	}
	if o.SSHOK, err = worked("ssh"); err != nil {
		return err
	}
	if o.SNMPOK, err = worked("snmp"); err != nil {
		return err
	}
	if o.SSHOK {
		rows, err := tx.QueryContext(ctx, "SELECT address FROM observed_addresses WHERE device_id = ? AND source = 'ssh' AND address <> ''", deviceID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				rows.Close()
				return err
			}
			o.Addresses = append(o.Addresses, a)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	if o.SSHOK || o.SNMPOK {
		// Those of the way whose last run failed are of before it.
		seen, err := queryAll[model.ObservedNeighbor](ctx, tx, selectFrom[model.ObservedNeighbor]("observed_neighbors")+
			" WHERE device_id = ? AND (source = 'ssh' AND ? = 1 OR source <> 'ssh' AND ? = 1)", deviceID, o.SSHOK, o.SNMPOK)
		if err != nil {
			return err
		}
		if err := nameAsCabled(ctx, tx, func(yield func(*model.ObservedNeighbor) bool) {
			for i := range seen {
				if !yield(&seen[i]) {
					return
				}
			}
		}); err != nil {
			return err
		}
		// Which device each neighbor is by its hardware, once the rows are read.
		for i := range seen {
			peer, err := peerOf(ctx, tx, seen[i].ChassisID, seen[i].MgmtAddress)
			if err != nil {
				return err
			}
			o.Neighbors = append(o.Neighbors, lldp(&seen[i], peer))
		}
	}
	// The recorded cables at this device's ports, with every name the peer goes by.
	// A cable into a patch panel with paired ports is held against the device at the far end of
	// its way instead (patch.go), once these rows are read.
	type throughPanel struct {
		at    int
		cable int64
	}
	var panels []throughPanel
	rows, err = tx.QueryContext(ctx, `SELECT e.cable_id, p.kind, ifnull(p.panel_ports, 0), e.port, o.port, p.id, p.name, p.recorded_hostname,
		ifnull((SELECT json_extract(value, '$') FROM facts f WHERE f.device_id = p.id AND f.key = 'os.hostname'), ''),
		ifnull((SELECT n.local_alias FROM observed_neighbors n WHERE n.device_id = p.id AND n.local_port = o.port AND n.local_alias <> '' ORDER BY n.id LIMIT 1), '')
		FROM cable_ends e JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side JOIN devices p ON p.id = o.device_id
		WHERE e.device_id = ?`, deviceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c drift.Cable
		var cable, pairs int64
		var kind, name, rec, seen string
		if err := rows.Scan(&cable, &kind, &pairs, &c.LocalPort, &c.PeerPort, &c.PeerID, &name, &rec, &seen, &c.PeerAlias); err != nil {
			rows.Close()
			return err
		}
		c.PeerNames = []string{name}
		for _, n := range []string{rec, seen} {
			if n != "" {
				c.PeerNames = append(c.PeerNames, n)
			}
		}
		if kind == "patch_panel" && pairs > 0 {
			panels = append(panels, throughPanel{len(r.Cables), cable})
		}
		r.Cables = append(r.Cables, c)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, p := range panels {
		c := &r.Cables[p.at]
		far, err := farEnd(ctx, tx, p.cable, deviceID, c.LocalPort)
		if err != nil {
			return err
		}
		// A way that stops before a device has nothing to hold LLDP against: the panel stays.
		if far == nil {
			continue
		}
		var rec, seen, alias string
		if err := tx.QueryRowContext(ctx, `SELECT p.recorded_hostname,
			ifnull((SELECT json_extract(value, '$') FROM facts f WHERE f.device_id = p.id AND f.key = 'os.hostname'), ''),
			ifnull((SELECT n.local_alias FROM observed_neighbors n WHERE n.device_id = p.id AND n.local_port = ? AND n.local_alias <> '' ORDER BY n.id LIMIT 1), '')
			FROM devices p WHERE p.id = ?`, far.Port, far.DeviceID).Scan(&rec, &seen, &alias); err != nil {
			return err
		}
		c.PeerID, c.PeerPort, c.PeerAlias, c.PeerNames = far.DeviceID, far.Port, alias, []string{far.DeviceName}
		for _, n := range []string{rec, seen} {
			if n != "" {
				c.PeerNames = append(c.PeerNames, n)
			}
		}
	}
	items := drift.Compute(r, o)
	// Which device what is on record names, for who is told of it.
	peers := map[string]int64{}
	for i := range r.Cables {
		peers[r.Cables[i].LocalPort] = r.Cables[i].PeerID
	}
	// Keep when each disagreement was first seen: an item that stays keeps its since.
	since := map[[2]string]model.Millis{}
	rows, err = tx.QueryContext(ctx, "SELECT kind, field, since FROM drift_items WHERE device_id = ?", deviceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, f string
		var at model.Millis
		if err := rows.Scan(&k, &f, &at); err != nil {
			rows.Close()
			return err
		}
		since[[2]string{k, f}] = at
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM drift_items WHERE device_id = ?", deviceID); err != nil {
		return err
	}
	now := asOf(ctx)
	b := batch{tx: tx, into: "INSERT INTO drift_items (device_id, kind, field, recorded, observed, peer_id, since)", after: " ON CONFLICT DO NOTHING"}
	for _, it := range items {
		at, ok := since[[2]string{it.Kind, it.Field}]
		if !ok {
			at = now
		}
		var peer any
		if it.Kind == "cable" {
			peer = placeID(peers[it.Field])
		}
		if err := b.add(ctx, deviceID, it.Kind, it.Field, it.Recorded, it.Observed, peer, at); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// Retention

// LastActivity is when something was last stored in the histories: the end of a run or an entry
// of the audit log. It is zero when there is neither.
func (s *Store) LastActivity(ctx context.Context) (time.Time, error) {
	var at int64
	err := s.Read().QueryRowContext(ctx, "SELECT max(coalesce((SELECT max(finished_at) FROM runs), 0), coalesce((SELECT max(at) FROM audit), 0))").Scan(&at)
	if err != nil || at == 0 {
		return time.Time{}, err
	}
	return model.Millis(at).Time(), nil
}
