package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Faults of devices: found by the health package from what was last seen, opened when one is
// first found and closed when it is gone. The closed ones stay, so that a device's history says
// when its power supply failed and when it was put right.

// recheck works out again everything that follows from what is recorded and seen of a device:
// where the two disagree, and what is wrong with it.
func recheck(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	if r := rearrangingOf(ctx); r != nil {
		r.recheck[deviceID] = true
		return nil
	}
	if later := gatheredOf(ctx); later != nil {
		later[deviceID] = true
		return nil
	}
	return recheckNow(ctx, tx, deviceID)
}

// recheckFaults is recheck for a change after which the record and what was seen agree and disagree as before: of a device of
// many that are looked at later, only what is wrong with it.
func recheckFaults(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	if later := gatheredOf(ctx); later != nil && rearrangingOf(ctx) == nil {
		// One that is to be looked at whole stays so.
		if _, there := later[deviceID]; !there {
			later[deviceID] = false
		}
		return nil
	}
	return recheck(ctx, tx, deviceID)
}

func recheckNow(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	if err := RecomputeDrift(ctx, tx, deviceID); err != nil {
		return err
	}
	return recomputeIssues(ctx, tx, deviceID)
}

type gatheredKey struct{}

// gatheredOf is nil in a write whose devices are looked at again as each is changed. With each device is whether its record
// is to be held against what was seen as well, and not only its faults to be found.
func gatheredOf(ctx context.Context) map[int64]bool {
	later, _ := ctx.Value(gatheredKey{}).(map[int64]bool)
	return later
}

// GatherRechecks is for a write that changes many things, as an import does: with the context it
// gives, the devices to look at again are only noted, and recheck looks at each once. Looked at with
// each cable, a switch of 48 ports was so 48 times, and an import of 20,000 servers with their cables
// took 108 seconds, in which nothing else could be written.
func (s *Store) GatherRechecks(ctx context.Context) (gathering context.Context, recheckAll func(tx *sql.Tx) error) {
	later := map[int64]bool{}
	return context.WithValue(ctx, gatheredKey{}, later), func(tx *sql.Tx) error {
		all := maps.Clone(later)
		clear(later)
		ids := slices.Sorted(maps.Keys(all))
		for _, id := range ids {
			if all[id] {
				if err := RecomputeDrift(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		return recomputeIssuesOf(ctx, tx, ids)
	}
}

// RecheckIssues looks at every device again, as after a change of the limits: waiting for the next
// run of each, a limit just lowered found nothing for hours. It goes on in writes of some hundred
// devices, between which others get their turn, and gives the devices whose faults changed.
func (s *Store) RecheckIssues(ctx context.Context) ([]int64, error) {
	rows, err := s.Read().QueryContext(ctx, "SELECT id FROM devices ORDER BY id")
	if err != nil {
		return nil, err
	}
	var devs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		devs = append(devs, id)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return s.recheckDevices(ctx, devs)
}

// recheckDevices finds the faults of some devices again, in writes of some hundred devices, and
// gives those whose faults changed.
func (s *Store) recheckDevices(ctx context.Context, devs []int64) ([]int64, error) {
	var changed []int64
	for part := range slices.Chunk(devs, inOneGo) {
		err := s.Write(ctx, func(tx *sql.Tx) error {
			before, err := openOf(ctx, tx, part)
			if err != nil {
				return err
			}
			if err := recomputeIssuesOf(ctx, tx, part); err != nil {
				return err
			}
			after, err := openOf(ctx, tx, part)
			if err != nil {
				return err
			}
			for _, id := range part {
				if before[id] != after[id] {
					changed = append(changed, id)
				}
			}
			return nil
		})
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// openOf is which faults each of some devices has, and how bad each is, as a word that is another one when that changes.
func openOf(ctx context.Context, tx *sql.Tx, devs []int64) (map[int64]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT device_id, group_concat(id || level, ',' ORDER BY id) FROM issues WHERE device_id IN ("+inList(slices.Clone(devs))+") AND closed_at IS NULL GROUP BY device_id")
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var open string
		if err := rows.Scan(&id, &open); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = open
	}
	return out, closeRows(rows)
}

// BMCHealthChanged are the times at which what the BMCs say of the whole machine last changed, by
// device: the parts behind it are read in full then.
func (s *Store) BMCHealthChanged(ctx context.Context) (map[int64]model.Millis, error) {
	rows, err := s.Read().QueryContext(ctx, "SELECT device_id, changed_at FROM facts WHERE key = 'bmc.health'")
	if err != nil {
		return nil, err
	}
	out := map[int64]model.Millis{}
	for rows.Next() {
		var id int64
		var at model.Millis
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = at
	}
	return out, closeRows(rows)
}

// openIssue is a fault as it is stored.
type openIssue struct {
	id     int64
	level  string
	value  sql.NullFloat64
	limit  sql.NullFloat64
	unit   string
	detail string
	part   health.Part
	other  health.Part
	// acked is whether someone has said they know of it.
	acked bool
	// What it is and since when: filled in by openPlaced.
	code, subject string
	opened        model.Millis
}

// same is whether an issue is as it is stored.
func (o *openIssue) same(i *health.Issue) bool {
	as := func(was sql.NullFloat64, is *float64) bool {
		return was.Valid == (is != nil) && (is == nil || was.Float64 == *is)
	}
	return o.level == i.Level && o.unit == i.Unit && o.detail == i.Detail && o.part == i.Part && o.other == i.Other && as(o.value, i.Value) && as(o.limit, i.Limit)
}

// recomputeIssues finds a device's faults again, opens the new ones and closes those that are
// gone.
func recomputeIssues(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	f, err := faultsOf(ctx, tx, deviceID)
	if f == nil || err != nil {
		return err
	}
	return saveIssues(ctx, tx, place{device: deviceID}, f.open, health.Check(f.in), asOf(ctx))
}

// faults is what the faults of a device are found from, and those that are open.
type faults struct {
	in   health.Input
	open map[string]openIssue
}

// faultsOf reads that of one device, and gives nil for one that is not there. A run of a device ends with it; that of many
// devices is read by faultsOfMany, which has to read the same.
func faultsOf(ctx context.Context, tx *sql.Tx, deviceID int64) (*faults, error) {
	in := health.Input{Facts: map[string]json.RawMessage{}, Open: map[string]string{}, Silent: map[string]bool{}, Now: asOf(ctx).Time()}
	var host, bmcAddr, snmpAddr sql.NullString
	var bmcProto string
	var snmp bool
	err := tx.QueryRowContext(ctx, "SELECT status, collect_enabled, host_ip, bmc_address, bmc_protocol, snmp_enabled, snmp_address FROM devices WHERE id = ?", deviceID).
		Scan(&in.Status, &in.Collected, &host, &bmcAddr, &bmcProto, &snmp, &snmpAddr)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if in.Limits, err = limitsOf(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	if in.TurnedOff, in.Starting, in.BMCRestarting, err = powerOrders(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	// Its warranty and the support of its model, against the installation's day (life.go).
	if in.Life, err = lifeOf(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	args := []any{deviceID}
	for _, k := range health.Facts {
		args = append(args, k)
	}
	rows, err := tx.QueryContext(ctx, "SELECT key, value FROM facts WHERE device_id = ? AND key IN ("+marks(len(health.Facts))+")", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, err
		}
		in.Facts[k] = json.RawMessage(v)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The last run by each way the device still has: the failure of a way that was taken away
	// says nothing any more. One that could not read the secret from its store, or whose way begins at a
	// gateway that is away, never reached the device, and says nothing of it either. The run before it tells whether a way is silent twice in a row.
	last := func(way, code string) (*health.Run, error) {
		rows, err := tx.QueryContext(ctx, "SELECT outcome, error_class FROM runs WHERE "+heardOf(way)+" ORDER BY id DESC LIMIT 2", deviceID)
		if err != nil {
			return nil, err
		}
		var list []health.Run
		for rows.Next() {
			var r health.Run
			if err := rows.Scan(&r.Outcome, &r.Class); err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, r)
		}
		if err := closeRows(rows); err != nil || len(list) == 0 {
			return nil, err
		}
		in.Silent[code] = len(list) == 2 && list[0].Silent() && list[1].Silent()
		return &list[0], nil
	}
	if host.String != "" {
		if in.SSH, err = last("ssh", health.NoSSH); err != nil {
			return nil, err
		}
		// A device that is read over SNMP alone is not collected from over SSH any more, and a run from
		// before says nothing of how it is now.
		if snmp && in.SSH != nil && in.SSH.Outcome == "failed" {
			only, err := onlySNMP(ctx, tx, deviceID)
			if err != nil {
				return nil, err
			}
			if only {
				in.SSH = nil
			}
		}
	}
	if bmcAddr.String != "" && bmcProto != "none" {
		if in.BMC, err = last("bmc", health.NoBMC); err != nil {
			return nil, err
		}
	}
	if snmp && (host.String != "" || snmpAddr.String != "") {
		if in.SNMP, err = last("snmp", health.NoSNMP); err != nil {
			return nil, err
		}
		// Whether it ever answered tells a device that is down from one that SNMP was never set
		// up on: both are only silent.
		err := tx.QueryRowContext(ctx, "SELECT snmp_seen_at IS NOT NULL FROM device_now WHERE device_id = ?", deviceID).Scan(&in.SNMPAnswered)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
	}
	rows, err = tx.QueryContext(ctx, "SELECT port FROM cable_ends WHERE device_id = ?", deviceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		in.Wired = append(in.Wired, p)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// Only of the clusters whose word is an issue.
	nodes, err := deviceNodes(ctx, tx, "n.device_id = ? AND c.issues = 1", deviceID)
	if err != nil {
		return nil, err
	}
	in.Nodes = nodes[deviceID]
	if in.Log, err = hardwareLog(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	// The firmware that is not the wanted one (firmware.go).
	off, err := firmwareOff(ctx, tx, itoa(int(deviceID)))
	if err != nil {
		return nil, err
	}
	in.Firmware = off[deviceID]
	f := &faults{in, map[string]openIssue{}}
	// The faults of the chain of power are found from all of it at once (RecheckPower), and a disk that will
	// be full from a week of readings (RecheckFilling): they stay as they are here.
	args = []any{deviceID}
	for _, c := range health.ApartCodes {
		args = append(args, c)
	}
	var gpusGone model.Millis
	rows, err = tx.QueryContext(ctx, "SELECT "+openColumns+" FROM issues WHERE device_id = ? AND closed_at IS NULL AND code NOT IN ("+marks(len(health.ApartCodes))+")", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		o, i, opened, err := scanOpen(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		f.put(o, i)
		if i.Code == health.GPULost {
			gpusGone = opened
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if gpusGone > 0 {
		if f.in.GPUsGone, err = readSince(ctx, tx, deviceID, gpusGone); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// heardOf is the SQL for the runs by a way, of the device ?, that say something of it.
func heardOf(way string) string {
	return "device_id = ? AND " + runsOf(way) + " AND finished_at IS NOT NULL AND error_class NOT IN ('secret_store', 'gateway_offline')"
}

// openColumns are those of an open issue, in the order that scanOpen reads them, after what comes before them in the row.
const openColumns = "id, code, subject, level, value, limit_value, unit, detail, opened_at, acked_at IS NOT NULL"

func scanOpen(rows *sql.Rows, first ...any) (o openIssue, i health.Issue, opened model.Millis, err error) {
	err = rows.Scan(append(first, &o.id, &i.Code, &i.Subject, &o.level, &o.value, &o.limit, &o.unit, &o.detail, &opened, &o.acked)...)
	return o, i, opened, err
}

func (f *faults) put(o openIssue, i health.Issue) {
	f.open[i.Key()] = o
	f.in.Open[i.Key()] = o.level
}

// readSince is whether another run over SSH read something of a device since a time.
func readSince(ctx context.Context, tx *sql.Tx, deviceID int64, since model.Millis) (yes bool, err error) {
	err = tx.QueryRowContext(ctx, "SELECT count(*) > 0 FROM runs WHERE device_id = ? AND "+runsOf("ssh")+" AND outcome IN ('ok', 'partial') AND finished_at > ?", deviceID, since).Scan(&yes)
	return yes, err
}

// place is what an issue is of: one of the three, or with none of them the installation.
type place struct{ device, rack, room int64 }

// id is one of them as it is stored.
func placeID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// saveIssues opens the issues of one place that are new, changes those that are worse or better and closes
// those of open, by their keys, that are not found any more.
func saveIssues(ctx context.Context, tx *sql.Tx, at place, open map[string]openIssue, found []health.Issue, now model.Millis) error {
	for _, i := range found {
		i.Subject = health.Short(i.Subject)
		o, was := open[i.Key()]
		delete(open, i.Key())
		if was {
			if o.same(&i) {
				continue
			}
			// A fault that got worse is news again, also to someone who had said they knew.
			worse := ""
			if o.level == health.Warning && i.Level == health.Critical {
				worse = ", acked_at = NULL, acked_by = '', ack_note = ''"
			}
			if _, err := tx.ExecContext(ctx, "UPDATE issues SET level = ?, value = ?, limit_value = ?, unit = ?, detail = ?, part_level = ?, part_id = ?, other_level = ?, other_id = ?"+worse+" WHERE id = ?",
				i.Level, i.Value, i.Limit, i.Unit, i.Detail, i.Part.Level, placeID(i.Part.ID), i.Other.Level, placeID(i.Other.ID), o.id); err != nil {
				return err
			}
			if worse != "" && o.acked {
				// Whoever has not heard of it by then does in the time from when this is told, and not from when
				// the one that somebody knew of was.
				if _, err := tx.ExecContext(ctx, "UPDATE alert_told SET first_at = NULL WHERE issue_id = ?", o.id); err != nil {
					return err
				}
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO issues (device_id, rack_id, room_id, code, subject, level, value, limit_value, unit, detail, part_level, part_id, other_level, other_id, opened_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			placeID(at.device), placeID(at.rack), placeID(at.room), i.Code, i.Subject, i.Level, i.Value, i.Limit, i.Unit, i.Detail, i.Part.Level, placeID(i.Part.ID), i.Other.Level, placeID(i.Other.ID), now); err != nil {
			return err
		}
	}
	for _, o := range open {
		if _, err := tx.ExecContext(ctx, "UPDATE issues SET closed_at = ? WHERE id = ?", now, o.id); err != nil {
			return err
		}
	}
	return nil
}

// DateIssues gives every open fault another time to have begun, by the name of its device and its
// code, as the example does for the faults it makes up: all of them are found at once.
func (s *Store) DateIssues(ctx context.Context, tx *sql.Tx, began func(device, code string) model.Millis) error {
	rows, err := tx.QueryContext(ctx, "SELECT i.id, d.name, i.code FROM issues i JOIN devices d ON d.id = i.device_id WHERE i.closed_at IS NULL")
	if err != nil {
		return err
	}
	at := map[int64]model.Millis{}
	for rows.Next() {
		var id int64
		var name, code string
		if err := rows.Scan(&id, &name, &code); err != nil {
			rows.Close()
			return err
		}
		at[id] = began(name, code)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for id, began := range at {
		if _, err := tx.ExecContext(ctx, "UPDATE issues SET opened_at = ? WHERE id = ?", began, id); err != nil {
			return err
		}
	}
	return nil
}

// PastIssue adds a fault that is over, for the example too.
func (s *Store) PastIssue(ctx context.Context, tx *sql.Tx, deviceID int64, i health.Issue, opened, closed model.Millis) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO issues (device_id, code, subject, level, value, limit_value, unit, detail, opened_at, closed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		deviceID, i.Code, i.Subject, i.Level, i.Value, i.Limit, i.Unit, i.Detail, opened, closed)
	return err
}

// PastRead adds a read of a device at another time than now, for the example too: one that failed by class, or one that
// went well where that is empty. The last one that is added is the device's last read, whatever its time.
func (s *Store) PastRead(ctx context.Context, tx *sql.Tx, deviceID int64, source, class string, at model.Millis) error {
	outcome, took := "failed", model.Millis(10_000)
	if class == "" {
		outcome, took = "ok", 400
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO runs (device_id, source, scope, started_at, finished_at, outcome, error_class, duration_ms) VALUES (?, ?, 'status', ?, ?, ?, ?, ?)", deviceID, source, at-took, at, outcome, class, took)
	return err
}

// IssueFilter selects faults.
type IssueFilter struct {
	DeviceID int64
	RoomID   int64
	RackID   int64
	// TeamID is faults of what is a team's: its devices and its racks.
	TeamID int64
	Level  string
	Code   string
	// IDs are these faults alone, and Told those that a message to a channel told of, by its key.
	IDs  []int64
	Told string
	// Group is the group that the kind of fault is in, and Site keeps those of a room or of the installation alone.
	Group string
	Site  bool
	// State is open (the default), closed or all. Acked, when set, keeps only those someone said
	// they know of, or only the others.
	State string
	Acked *bool
	// From and To keep those that began or ended in a time.
	From, To *model.Millis
	Q        string
	Limit    int
	// Before pages by "older than this one", for the closed ones.
	Offset int
}

func (f IssueFilter) where() (string, []any) {
	var conds []string
	var args []any
	// The condition of a list has put its values into args itself by then.
	add := func(c string, a ...any) { conds, args = append(conds, c), append(args, a...) }
	switch f.State {
	case "closed":
		add("i.closed_at IS NOT NULL")
	case "all":
	default:
		add("i.closed_at IS NULL")
	}
	if f.DeviceID != 0 {
		add("i.device_id = ?", f.DeviceID)
	}
	if f.RoomID != 0 {
		add("m.id = ?", f.RoomID)
	}
	if f.RackID != 0 {
		// The faults of its devices and its own.
		add("r.id = ?", f.RackID)
	}
	if f.TeamID != 0 {
		add(teamOf+" = ?", f.TeamID)
	}
	if f.Level != "" {
		add("i.level = ?", f.Level)
	}
	if f.Code != "" {
		add("i.code = ?", f.Code)
	}
	if f.Group != "" {
		add(oneOf("i.code", health.InGroup(f.Group), &args))
	}
	if f.Site {
		add("i.device_id IS NULL AND i.rack_id IS NULL")
	}
	if len(f.IDs) > 0 || f.Told != "" {
		add(oneOf("i.id", f.IDs, &args))
	}
	if f.Acked != nil {
		if *f.Acked {
			add("i.acked_at IS NOT NULL")
		} else {
			add("i.acked_at IS NULL")
		}
	}
	if f.From != nil || f.To != nil {
		from, to := model.Millis(0), model.Millis(math.MaxInt64)
		if f.From != nil {
			from = *f.From
		}
		if f.To != nil {
			to = *f.To
		}
		add("(i.opened_at >= ? AND i.opened_at <= ? OR i.closed_at >= ? AND i.closed_at <= ?)", from, to, from, to)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		like := "%" + likeEscape(q) + "%"
		add(`(d.name LIKE ? ESCAPE '\' OR r.name LIKE ? ESCAPE '\' OR m.name LIKE ? ESCAPE '\' OR i.subject LIKE ? ESCAPE '\' OR i.detail LIKE ? ESCAPE '\')`, like, like, like, like, like)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListIssues lists faults, the open critical ones first and the newest first among the same, and after
// them those that are over in the order they ended, the last first: how bad one was that is over says
// less than when it was. With how many there are before the page is cut.
func (s *Store) ListIssues(ctx context.Context, q querier, f IssueFilter) ([]model.Issue, int64, error) {
	if f.Told != "" {
		// Which they are is in the log of the channels, which is not for everybody; of those the person sees theirs.
		ids, err := s.toldOf(Everything(ctx), q, f.Told)
		if err != nil {
			return nil, 0, err
		}
		if f.IDs = ids; len(ids) == 0 {
			return []model.Issue{}, 0, nil
		}
	}
	where, args := f.where()
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*)"+issueFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := issueQuery + where + " ORDER BY i.closed_at IS NOT NULL, i.closed_at IS NULL AND i.acked_at IS NOT NULL, i.closed_at IS NULL AND i.level = 'warning', ifnull(i.closed_at, i.opened_at) DESC, i.id DESC"
	if f.Limit > 0 {
		query += " LIMIT " + itoa(f.Limit) + " OFFSET " + itoa(max(f.Offset, 0))
	}
	now := model.Now()
	out, err := scanIssues(ctx, q, query, append([]any{now, now}, args...)...)
	return out, total, err
}

// toldOf are the faults that a message told of, by its key: those that it has, the first thousand. A message that is not
// in the log any more has none.
func (s *Store) toldOf(ctx context.Context, q querier, key string) ([]int64, error) {
	var content string
	err := q.QueryRowContext(ctx, "SELECT content FROM alert_sends WHERE key = ? ORDER BY id LIMIT 1", key).Scan(&content)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type fault struct{ ID int64 }
	var m struct{ Opened, Again, Acked, Ended []fault }
	if err := json.Unmarshal([]byte(content), &m); err != nil {
		return nil, err
	}
	var ids []int64
	for _, list := range [][]fault{m.Opened, m.Again, m.Acked, m.Ended} {
		for _, f := range list {
			if f.ID > 0 {
				ids = append(ids, f.ID)
			}
		}
	}
	return ids, nil
}

// issueFrom is where a fault's place comes from: its device's rack, or the rack it is of (one
// that was not checked at the rack in time has no device), and the room (roomOf), or the room it is of.
const issueFrom = " FROM issues i LEFT JOIN devices d ON d.id = i.device_id LEFT JOIN racks r ON r.id = coalesce(d.rack_id, i.rack_id) LEFT JOIN rooms m ON m.id = coalesce(" + roomOf + ", i.room_id)"

// issueQuery selects faults for scanIssues. Its first two arguments are the present time, for
// the quiet time the device may be in. A fault of a rack has device 0 and no device name, one of a room no rack
// either, and one of the installation nothing but its code and subject.
const issueQuery = `SELECT i.id, ifnull(i.device_id, 0), ifnull(d.name, ''), ifnull(r.name, ''), r.id, d.position_u, ifnull(m.name, ''), m.id, i.code, i.subject, i.level, i.value, i.limit_value, i.unit, i.detail,
		i.opened_at, i.closed_at, i.acked_at, i.acked_by, i.ack_note, (SELECT max(q.ends_at) ` + quietNow + `)` + issueFrom

// scanIssues reads what issueQuery selects.
func scanIssues(ctx context.Context, q querier, query string, args ...any) ([]model.Issue, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := []model.Issue{}
	for rows.Next() {
		var i model.Issue
		if err := rows.Scan(&i.ID, &i.DeviceID, &i.DeviceName, &i.RackName, &i.RackID, &i.PositionU, &i.RoomName, &i.RoomID, &i.Code, &i.Subject, &i.Level, &i.Value, &i.Limit, &i.Unit, &i.Detail,
			&i.OpenedAt, &i.ClosedAt, &i.AckedAt, &i.AckedBy, &i.AckNote, &i.QuietUntil); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, i)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return out, fillIssueTickets(ctx, q, out)
}

// AckIssue notes that someone knows of an open fault, or with ack false takes that back. The
// device then no longer counts as unwell for it.
func (s *Store) AckIssue(ctx context.Context, tx *sql.Tx, id int64, ack bool, by, note string) error {
	if err := mayChange(ctx, tx, "issues", id); err != nil {
		return err
	}
	var at any
	if ack {
		at = model.Now()
	} else {
		by, note = "", ""
	}
	res, err := tx.ExecContext(ctx, "UPDATE issues SET acked_at = ?, acked_by = ?, ack_note = ? WHERE id = ? AND closed_at IS NULL", at, by, note, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetIssue is one fault.
func (s *Store) GetIssue(ctx context.Context, q querier, id int64) (*model.Issue, error) {
	// By its id alone: a fault of a rack has no device to list it by.
	now := model.Now()
	all, err := scanIssues(ctx, q, issueQuery+" WHERE i.id = ?", now, now, id)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNotFound
	}
	return &all[0], nil
}

// unwell is the SQL for the ids of devices with an open fault of a level that nobody has said
// they know of.
func unwell(level string) string {
	// Of devices only: a null among the ids would make every "NOT IN" of them unknown, and false.
	return "SELECT device_id FROM issues WHERE closed_at IS NULL AND acked_at IS NULL AND level = '" + level + "' AND device_id IS NOT NULL"
}

// isCritical and isWarning are the SQL for the devices, as d, in those states of health: by the
// worst fault nobody has said they know of, and critical also when recorded as failed (health.Worst
// says the same of one device).
var (
	isCritical = "(d.status = 'failed' OR d.id IN (" + unwell("critical") + "))"
	isWarning  = "(d.status <> 'failed' AND d.id IN (" + unwell("warning") + ") AND d.id NOT IN (" + unwell("critical") + "))"
)

// staleAfter is how old the newest reading of a device may be before nothing is known of how it
// is now: a device that is no longer collected was well the last time anyone looked, and that is
// all there is to say.
const staleAfter = 24 * hourMS

// failing is the SQL for the ids of devices that collection could not read the last time. By the
// open faults, and not by the last run of each source: a device that answers over IPMI again
// after a failure recorded under Redfish stayed on the list for ever.
const failing = "SELECT DISTINCT device_id FROM issues WHERE closed_at IS NULL AND code IN ('ssh', 'bmc', 'snmp')"

// known is the SQL for the ids of devices something was read of since a time.
const known = "SELECT device_id FROM device_now WHERE max(ifnull(ssh_seen_at, 0), ifnull(bmc_seen_at, 0), ifnull(snmp_seen_at, 0)) >= ?"

// powerKnown is the SQL for the ids of devices whose BMC answered the last time it was asked,
// and not too long ago. What an older answer said of the power is not what it is now.
const powerKnown = "SELECT device_id FROM device_now WHERE bmc_ok = 1 AND bmc_seen_at >= ?"

// seenSince is the time for known and powerKnown.
func seenSince() model.Millis { return model.Now() - staleAfter }

// noteSeen keeps when a way last read a device, and the numbers the lists show; the readings go
// to the graphs.
func (s *Store) noteSeen(ctx context.Context, tx *sql.Tx, deviceID int64, runSource string, ok bool, obs *Observation, now model.Millis) error {
	source := facts.SourceOf(runSource)
	// source is one of three words, not input.
	if _, err := tx.ExecContext(ctx, "INSERT INTO device_now (device_id, "+source+"_ok) VALUES (?, ?) ON CONFLICT (device_id) DO UPDATE SET "+source+"_ok = excluded."+source+"_ok", deviceID, ok); err != nil {
		return err
	}
	if !ok {
		// What this side said that the device draws is what it was.
		_, err := tx.ExecContext(ctx, "UPDATE device_now SET power_ok = 0 WHERE device_id = ? AND power_from = ?", deviceID, source)
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_now SET "+source+"_seen_at = ? WHERE device_id = ?", now, deviceID); err != nil {
		return err
	}
	list := metrics.From(obs.Facts)
	if source == "ssh" {
		// One number for what the machine draws: its BMC's, which measures the whole of it, where that is
		// read, and else what its firmware told the system.
		var fromBMC bool
		if err := tx.QueryRowContext(ctx, "SELECT power_from = 'bmc' AND power_ok = 1 FROM device_now WHERE device_id = ?", deviceID).Scan(&fromBMC); err != nil {
			return err
		}
		if fromBMC {
			list = slices.DeleteFunc(list, func(r metrics.Reading) bool { return r.Metric == "power.draw" })
		}
	}
	if err := s.AddSamples(ctx, tx, deviceID, source, now, list); err != nil {
		return err
	}
	if source == "snmp" {
		// What a PDU gives is the draw of the devices behind it, which the lists count already.
		return nil
	}
	// gone tells that the run looked for a fact and did not find it: what it was before is not what
	// it is now. A fact the run never came to keeps its last value.
	gone := func(key string) bool { _, missing := obs.Missing[key]; return missing }
	if source != "ssh" {
		var watts, inlet *float64
		for _, r := range list {
			v := r.Value
			switch r.Metric {
			case "power.draw":
				watts = &v
			case "temp.inlet":
				inlet = &v
			}
		}
		if err := noteWatts(ctx, tx, deviceID, "bmc", watts, gone("bmc.power_watts"), now); err != nil {
			return err
		}
		if err := noteBMC(ctx, tx, deviceID, obs); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE device_now SET inlet_temp = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, inlet_temp) END WHERE device_id = ?", gone("bmc.inlet_temp_c"), inlet, deviceID)
		return err
	}
	// One number for what there may be several of: the fullest disk, the hottest GPU, and the
	// GPUs' work averaged.
	var n model.Reading
	var gpus, gpuBusy, gpuMem float64
	var watts, stallCPU, stallMemory, stallIO *float64
	in, out := portsCarry(obs.Facts["net.interfaces"], obs.Facts["net.traffic"])
	top := func(p **float64, v float64) bool {
		if *p == nil || v > **p {
			*p = &v
			return true
		}
		return false
	}
	for _, r := range list {
		v := r.Value
		switch r.Metric {
		case "cpu.busy":
			n.CPUBusy = &v
		case "load.1m":
			n.Load = &v
		case "memory.used":
			n.MemoryUsed = &v
		case "filesystem.used":
			if top(&n.DiskUsed, v) {
				n.DiskMount = r.Label
			}
		case "temp.cpu":
			n.CPUTemp = &v
		case "power.draw":
			watts = &v
		case "pressure.cpu":
			stallCPU = &v
		case "pressure.memory":
			stallMemory = &v
		case "pressure.io":
			stallIO = &v
		case "gpu.busy":
			gpus++
			gpuBusy += v
		case "gpu.memory":
			gpuMem += v
		case "gpu.temp":
			top(&n.GPUTemp, v)
		}
	}
	if gpus > 0 {
		gpuBusy, gpuMem = gpuBusy/gpus, gpuMem/gpus
		n.GPUBusy, n.GPUMemory = &gpuBusy, &gpuMem
	}
	if n.DiskUsed != nil {
		if _, err := tx.ExecContext(ctx, "UPDATE device_now SET disk_mount = ? WHERE device_id = ?", n.DiskMount, deviceID); err != nil {
			return err
		}
	}
	if err := noteWatts(ctx, tx, deviceID, "ssh", watts, gone("system.power_watts"), now); err != nil {
		return err
	}
	// These are of the time between two reads, and a read has them or there are none.
	if _, err := tx.ExecContext(ctx, "UPDATE device_now SET stall_cpu = ?, stall_memory = ?, stall_io = ?, net_rx = ?, net_tx = ? WHERE device_id = ?", stallCPU, stallMemory, stallIO, in, out, deviceID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE device_now SET cpu_busy = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, cpu_busy) END, load_1m = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, load_1m) END,
		memory_used = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, memory_used) END, disk_used = ifnull(?, disk_used), cpu_temp = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, cpu_temp) END,
		gpu_busy = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, gpu_busy) END, gpu_memory = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, gpu_memory) END, gpu_temp = CASE WHEN ? = 1 THEN NULL ELSE ifnull(?, gpu_temp) END
		WHERE device_id = ?`,
		gone("cpu.busy_percent"), n.CPUBusy, gone("load.avg_1m"), n.Load, gone("memory.used_bytes"), n.MemoryUsed, n.DiskUsed, gone("cpu.temperature_c"), n.CPUTemp,
		gone("gpu.state"), n.GPUBusy, gone("gpu.state"), n.GPUMemory, gone("gpu.state"), n.GPUTemp, deviceID)
	return err
}

// noteWatts keeps what a side says that a device draws. The BMC measures the whole machine and comes first; its
// own system says it where the BMC gives none or does not answer. gone says that the side looked and found
// nothing: what it said before is then no longer so.
func noteWatts(ctx context.Context, tx *sql.Tx, deviceID int64, side string, watts *float64, gone bool, now model.Millis) error {
	if watts != nil {
		_, err := tx.ExecContext(ctx, "UPDATE device_now SET power_watts = ?, power_from = ?, power_ok = 1, power_seen_at = ? WHERE device_id = ?", watts, side, now, deviceID)
		return err
	}
	if gone {
		_, err := tx.ExecContext(ctx, "UPDATE device_now SET power_watts = NULL, power_from = '', power_ok = 0, power_seen_at = NULL WHERE device_id = ? AND power_from = ?", deviceID, side)
		return err
	}
	// It answered and did not come to that: what it said last is still its word.
	_, err := tx.ExecContext(ctx, "UPDATE device_now SET power_ok = 1, power_seen_at = ? WHERE device_id = ? AND power_from = ?", now, deviceID, side)
	return err
}

// fillNow adds how each device is doing: the numbers the lists show, its faults, and the state
// they make. pos is where each device is in devs, and in and ids the devices as SQL.
func fillNow(ctx context.Context, q querier, devs []model.Device, pos map[int64]int, in string, ids []any) error {
	for i := range devs {
		devs[i].Issues = []model.DeviceIssue{}
	}
	rows, err := q.QueryContext(ctx, `SELECT device_id, power_from, iif(power_ok = 1 AND power_seen_at >= ?, power_watts, NULL), ssh_seen_at, bmc_seen_at, snmp_seen_at, ssh_ok, bmc_ok, snmp_ok, cpu_busy, load_1m, memory_used, disk_used, disk_mount, cpu_temp, gpu_busy, gpu_memory, gpu_temp,
		turned_off_at, turned_off_by FROM device_now WHERE device_id IN `+in, append([]any{seenSince()}, ids...)...)
	if err != nil {
		return err
	}
	seen := map[int64]model.Millis{}
	fresh := model.Now() - staleAfter
	for rows.Next() {
		var id int64
		var n model.Reading
		var sshOK, bmcOK, snmpOK bool
		var offAt *model.Millis
		var offBy string
		var from string
		var watts *float64
		if err := rows.Scan(&id, &from, &watts, &n.SSHSeenAt, &n.BMCSeenAt, &n.SNMPSeenAt, &sshOK, &bmcOK, &snmpOK, &n.CPUBusy, &n.Load, &n.MemoryUsed, &n.DiskUsed, &n.DiskMount, &n.CPUTemp, &n.GPUBusy, &n.GPUMemory, &n.GPUTemp,
			&offAt, &offBy); err != nil {
			rows.Close()
			return err
		}
		g := &devs[pos[id]].Observed
		g.Reading = n
		if g.PowerWatts = watts; watts != nil {
			g.PowerFrom = from
		}
		g.TurnedOffAt, g.TurnedOffBy = offAt, offBy
		for _, at := range []*model.Millis{n.SSHSeenAt, n.BMCSeenAt, n.SNMPSeenAt} {
			if at != nil {
				seen[id] = max(seen[id], *at)
			}
		}
		g.ReadingStale = n.SSHSeenAt != nil && (!sshOK || *n.SSHSeenAt < fresh)
		g.SNMPStale = n.SNMPSeenAt != nil && (!snmpOK || *n.SNMPSeenAt < fresh)
		g.PowerStale = g.PowerState != "" && (!bmcOK || n.BMCSeenAt == nil || *n.BMCSeenAt < fresh)
		// Off by its BMC since it was last read: what its system said then is not how it is now, also
		// before SSH has been tried again.
		if g.PowerState == "off" && !g.PowerStale {
			g.ReadingStale = g.ReadingStale || n.SSHSeenAt != nil && *n.SSHSeenAt <= *n.BMCSeenAt
			g.SNMPStale = g.SNMPStale || n.SNMPSeenAt != nil && *n.SNMPSeenAt <= *n.BMCSeenAt
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	rows, err = q.QueryContext(ctx, `SELECT id, device_id, code, subject, level, value, limit_value, unit, detail, opened_at, acked_at IS NOT NULL FROM issues
		WHERE closed_at IS NULL AND device_id IN `+in+` ORDER BY acked_at IS NOT NULL, level = 'warning', id`, ids...)
	if err != nil {
		return err
	}
	levels := map[int64][]string{}
	var issues []any
	for rows.Next() {
		i := model.DeviceIssue{Tickets: []model.Ticket{}}
		var dev int64
		if err := rows.Scan(&i.ID, &dev, &i.Code, &i.Subject, &i.Level, &i.Value, &i.Limit, &i.Unit, &i.Detail, &i.OpenedAt, &i.Acked); err != nil {
			rows.Close()
			return err
		}
		d := &devs[pos[dev]]
		d.Issues, issues = append(d.Issues, i), append(issues, i.ID)
		if !i.Acked {
			levels[dev] = append(levels[dev], i.Level)
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	tickets, err := issueTickets(ctx, q, issues)
	if err != nil {
		return err
	}
	if tickets != nil {
		for i := range devs {
			for j := range devs[i].Issues {
				if t := tickets[devs[i].Issues[j].ID]; t != nil {
					devs[i].Issues[j].Tickets = t
				}
			}
		}
	}
	for i := range devs {
		devs[i].Health = health.Worst(levels[devs[i].ID], seen[devs[i].ID] >= fresh, devs[i].Status == "failed")
	}
	return nil
}
