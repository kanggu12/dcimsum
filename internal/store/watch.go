package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The issues of racks, of rooms and of the installation as a whole, dcimsum's own among them: a rack over its
// budget, a cluster that does not answer, a backup that was not made. They follow from what is stored and from
// what the server knows of itself, and not from one device's reading, so they are looked for once a minute.
// Those of the chain of power are found with it (RecheckPower), and a rack's overdue check with the checks.

// Watched is what the server knows of itself and the database does not.
type Watched struct {
	// BackupError is why the last daily backup was not made, empty when it was. BackupUnknown is that this
	// server has not looked yet: it was started a moment ago, or leads since then.
	BackupError   string
	BackupUnknown bool
	// GatewaysUnknown is that this server leads for less than GatewayGone: who was connected to the one before, or to this
	// one before it was stopped, has not had the time to come back.
	GatewaysUnknown bool
	DiskRoom
}

// DiskRoom is what room a server has for its data.
type DiskRoom struct {
	// Server is its name.
	Server string
	// DiskUsed is how full the disk with the data folder is, in percent, and DiskFree what is free on it, in
	// bytes. BackupSize is the size of the last backup, 0 when there is none to go by.
	DiskUsed, DiskFree, BackupSize float64
}

const (
	// silentFor is how long another system may not answer before it is said: one that is asked every minute
	// misses an answer now and then.
	silentFor = 5 * time.Minute
	// lostFor is how long a server of dcimsum may be gone without a word, which one started again is not.
	lostFor = time.Minute
	// forgotten is after how long a server that is gone, and that nobody has said they know of, is let go.
	forgotten = 7 * 24 * time.Hour
)

// watchedCodes are the kinds found here.
var watchedCodes = []string{health.RackPowerOver, health.RackWeightOver, health.SpareLow, health.ClusterUnreachable, health.NetBoxFailed,
	health.SecretStoreError, health.GatewayOffline, health.GatewayElsewhere, health.BackupFailed, health.SecretOld, health.ServerLost, health.DataDisk, health.AlertFailed, model.ReservationOver}

// placedIssue is an issue and what it is of.
type placedIssue struct {
	at place
	health.Issue
}

// openPlaced are the open issues of some kinds, by what they are of and by their keys.
func openPlaced(ctx context.Context, q querier, codes []string) (map[place]map[string]openIssue, error) {
	args := make([]any, len(codes))
	for i, c := range codes {
		args[i] = c
	}
	rows, err := q.QueryContext(ctx, "SELECT id, ifnull(device_id, 0), ifnull(rack_id, 0), ifnull(room_id, 0), code, subject, level, value, limit_value, unit, detail, part_level, ifnull(part_id, 0), other_level, ifnull(other_id, 0), opened_at, acked_at IS NOT NULL FROM issues WHERE closed_at IS NULL AND code IN ("+marks(len(codes))+")", args...)
	if err != nil {
		return nil, err
	}
	open := map[place]map[string]openIssue{}
	for rows.Next() {
		var o openIssue
		var at place
		var i health.Issue
		if err := rows.Scan(&o.id, &at.device, &at.rack, &at.room, &i.Code, &i.Subject, &o.level, &o.value, &o.limit, &o.unit, &o.detail, &o.part.Level, &o.part.ID, &o.other.Level, &o.other.ID, &o.opened, &o.acked); err != nil {
			rows.Close()
			return nil, err
		}
		if open[at] == nil {
			open[at] = map[string]openIssue{}
		}
		o.code, o.subject = i.Code, i.Subject
		open[at][i.Key()] = o
	}
	return open, closeRows(rows)
}

// syncIssues brings the open issues of some kinds in line with what was found, and gives the places whose
// issues changed.
func syncIssues(ctx context.Context, tx *sql.Tx, codes []string, found []placedIssue) ([]place, error) {
	open, err := openPlaced(ctx, tx, codes)
	if err != nil {
		return nil, err
	}
	byPlace := map[place][]health.Issue{}
	for _, f := range found {
		byPlace[f.at] = append(byPlace[f.at], f.Issue)
	}
	for at := range open {
		if _, ok := byPlace[at]; !ok {
			byPlace[at] = nil
		}
	}
	now := model.Now()
	var changed []place
	for at, list := range byPlace {
		// What there is and is as it was needs no write.
		same := len(list) == len(open[at])
		for _, i := range list {
			i.Subject = health.Short(i.Subject)
			o, ok := open[at][i.Key()]
			same = same && ok && o.same(&i)
		}
		if same {
			continue
		}
		// Deleted since it was looked at, it has no issue to open.
		if there, err := at.exists(ctx, tx); err != nil {
			return changed, err
		} else if !there {
			continue
		}
		if err := saveIssues(ctx, tx, at, open[at], list, now); err != nil {
			return changed, err
		}
		changed = append(changed, at)
	}
	return changed, nil
}

// exists is whether what an issue is of is still there.
func (p place) exists(ctx context.Context, tx *sql.Tx) (bool, error) {
	switch {
	case p.device != 0:
		return exists(ctx, tx, "devices", p.device)
	case p.rack != 0:
		return exists(ctx, tx, "racks", p.rack)
	case p.room != 0:
		return exists(ctx, tx, "rooms", p.room)
	}
	return true, nil
}

// Rewatch looks for these issues again, and says whether any opened, changed or closed. It reads first and
// takes the turn to write only when there is something to write.
func (s *Store) Rewatch(ctx context.Context, w Watched) (bool, error) {
	open, err := openPlaced(ctx, s.Read(), watchedCodes)
	if err != nil {
		return false, err
	}
	found, err := s.watch(ctx, s.Read(), w, open)
	if err != nil {
		return false, err
	}
	n := 0
	for _, list := range open {
		n += len(list)
	}
	same := n == len(found)
	for _, f := range found {
		o, ok := open[f.at][health.Issue{Code: f.Code, Subject: health.Short(f.Subject)}.Key()]
		same = same && ok && o.same(&f.Issue)
	}
	if same {
		return false, nil
	}
	var changed []place
	err = s.Write(ctx, func(tx *sql.Tx) error {
		changed, err = syncIssues(ctx, tx, watchedCodes, found)
		return err
	})
	return len(changed) > 0, err
}

// watch finds them.
func (s *Store) watch(ctx context.Context, q querier, w Watched, open map[place]map[string]openIssue) ([]placedIssue, error) {
	limits, err := Limits(ctx, q)
	if err != nil {
		return nil, err
	}
	was := func(at place, code, subject string) string {
		return open[at][health.Issue{Code: code, Subject: health.Short(subject)}.Key()].level
	}
	var out []placedIssue
	add := func(at place, i health.Issue) { out = append(out, placedIssue{at, i}) }
	now := model.Now()

	racks, err := rackPower(ctx, q, 0, 0)
	if err != nil {
		return nil, err
	}
	// What the racks draw with what did not answer this once as it was before, for those that would be over their
	// budget no more.
	var before map[int64]*rackDraw
	for _, r := range racks {
		if r.BudgetW == nil {
			continue
		}
		at, load, most := place{rack: r.RackID}, 0.0, *r.BudgetW
		if r.LoadW != nil {
			load = *r.LoadW
		}
		if was(at, health.RackPowerOver, "") != "" {
			back := most * (1 - limits.RecoverPercent/100)
			if load <= back {
				if before == nil {
					since, err := answered(ctx, q)
					if err != nil {
						return nil, err
					}
					if before, err = rackDraws(ctx, q, 0, since); err != nil {
						return nil, err
					}
				}
				if d := before[r.RackID]; d != nil {
					load = d.watts
				}
			}
			if load <= back {
				continue
			}
		} else if load <= most {
			// Over it, and not at it: a rack is allowed what its budget says.
			continue
		}
		add(at, health.Issue{Code: health.RackPowerOver, Level: health.Warning, Value: whole(load), Limit: &most, Unit: "watts"})
	}
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.max_weight_kg, sum(d.weight_kg) FROM racks r JOIN devices d ON d.rack_id = r.id
		WHERE r.max_weight_kg IS NOT NULL AND d.weight_kg IS NOT NULL GROUP BY r.id, r.max_weight_kg`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rack int64
		var most, sum float64
		if err := rows.Scan(&rack, &most, &sum); err != nil {
			rows.Close()
			return nil, err
		}
		if sum = model.Kilos(sum); sum > most {
			add(place{rack: rack}, health.Issue{Code: health.RackWeightOver, Level: health.Warning, Value: &sum, Limit: &most, Unit: "kg"})
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	// Units still held for something that did not come by its day.
	late, err := reservationsOver(ctx, q)
	if err != nil {
		return nil, err
	}
	out = append(out, late...)

	rows, err = q.QueryContext(ctx, "SELECT p.room_id, p.name, p.quantity, p.minimum FROM spares p WHERE "+spareLow)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var room int64
		var name string
		var have, least float64
		if err := rows.Scan(&room, &name, &have, &least); err != nil {
			rows.Close()
			return nil, err
		}
		add(place{room: room}, health.Issue{Code: health.SpareLow, Subject: name, Level: health.Warning, Value: &have, Limit: &least})
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	// Other systems, by their names here and the class of what failed.
	for _, c := range []struct {
		code, query string
		args        []any
	}{
		{health.ClusterUnreachable, "SELECT name, error FROM clusters WHERE enabled = 1 AND error <> '' AND ifnull(answered_at, created_at) < ?", []any{now - model.Millis(silentFor.Milliseconds())}},
		{health.NetBoxFailed, "SELECT name, CASE WHEN error = '' THEN outcome ELSE error END FROM netboxes WHERE outcome IN ('failed', 'refused')", nil},
		// One that answers and has not what is asked for will not have it in a moment either; and one that has an issue
		// keeps it until all is well.
		{health.SecretStoreError, "SELECT name, error FROM secret_stores WHERE error <> '' AND (answered_at >= asked_at OR ifnull(answered_at, updated_at) < ? OR name IN (SELECT subject FROM issues WHERE code = 'secret_store.error' AND closed_at IS NULL))", []any{now - model.Millis(silentFor.Milliseconds())}},
		{health.GatewayOffline, gatewaysOff, []any{now - model.Millis(GatewayGone.Milliseconds())}},
		{health.GatewayElsewhere, gatewaysElsewhere, []any{now - model.Millis(elsewhereFor.Milliseconds())}},
		{health.AlertFailed, "SELECT c.name, " + lastSendError + " FROM alert_channels c WHERE " + channelFailing, []any{now - model.Millis(silentFor.Milliseconds())}},
	} {
		rows, err := q.QueryContext(ctx, c.query, c.args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			i := health.Issue{Code: c.code, Level: health.Warning}
			if c.code == health.GatewayOffline {
				// Nobody is told of anything behind it meanwhile.
				i.Level = health.Critical
			}
			if err := rows.Scan(&i.Subject, &i.Detail); err != nil {
				rows.Close()
				return nil, err
			}
			if _, was := open[place{}][i.Key()]; c.code == health.GatewayOffline && w.GatewaysUnknown && !was {
				// One that was away before stays an issue all the while.
				continue
			}
			add(place{}, i)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}

	old, err := s.oldSecrets(ctx, q, now)
	if err != nil {
		return nil, err
	}
	for _, i := range old {
		add(place{}, i)
	}

	if o, ok := open[place{}][health.Issue{Code: health.BackupFailed}.Key()]; ok && w.BackupUnknown {
		// As it was, until it is known: every start told of its end, and a moment later of the next one.
		add(place{}, health.Issue{Code: health.BackupFailed, Level: o.level, Detail: o.detail})
	} else if w.BackupError != "" {
		add(place{}, health.Issue{Code: health.BackupFailed, Level: health.Warning, Detail: truncate(w.BackupError, 500)})
	}
	disks, err := s.disks(ctx, w.DiskRoom)
	if err != nil {
		return nil, err
	}
	for _, d := range disks {
		used := math.Round(d.DiskUsed*10) / 10
		level, limit := health.Past(used, limits.DiskWarning, limits.DiskCritical, limits.RecoverPercent, was(place{}, health.DataDisk, d.Server))
		i := health.Issue{Code: health.DataDisk, Subject: d.Server, Level: level, Value: &used, Unit: "percent"}
		if limit > 0 {
			i.Limit = &limit
		}
		// A disk that is far from full in percent may still have no room for the next backup.
		if d.BackupSize > 0 && d.DiskFree < d.BackupSize*1.1 {
			i.Detail = "backup"
			if level == "" {
				i.Level = health.Warning
			}
		}
		if i.Level != "" {
			add(place{}, i)
		}
	}
	for _, o := range open[place{}] {
		if o.code != health.DataDisk || slices.ContainsFunc(disks, func(d DiskRoom) bool { return strings.EqualFold(health.Short(d.Server), o.subject) }) {
			s.away.Delete(o.subject)
			continue
		}
		// One that is started again is off the list for a moment, in which its disk is not empty.
		if since, _ := s.away.LoadOrStore(o.subject, now); now-since.(model.Millis) < model.Millis(silentFor.Milliseconds()) {
			i := health.Issue{Code: o.code, Subject: o.subject, Level: o.level, Unit: o.unit, Detail: o.detail}
			if o.value.Valid {
				i.Value = &o.value.Float64
			}
			if o.limit.Valid {
				i.Limit = &o.limit.Float64
			}
			add(place{}, i)
		}
	}
	lost, err := s.lostServers(ctx, open[place{}], now)
	if err != nil {
		return nil, err
	}
	for _, i := range lost {
		add(place{}, i)
	}
	return out, nil
}

// disks are what room the servers on the database have for their data: this one, and what the others said of
// theirs, also one that is gone and not off the list yet.
func (s *Store) disks(ctx context.Context, own DiskRoom) ([]DiskRoom, error) {
	var out []DiskRoom
	if own.DiskUsed > 0 {
		out = append(out, own)
	}
	if s.d == nil {
		return out, nil
	}
	rows, err := s.side.QueryContext(ctx, "SELECT name, disk_used, disk_free, backup_size FROM servers WHERE alone = 0 AND disk_used > 0 ORDER BY seen_at DESC, id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d DiskRoom
		if err := rows.Scan(&d.Server, &d.DiskUsed, &d.DiskFree, &d.BackupSize); err != nil {
			rows.Close()
			return nil, err
		}
		// By name, the one heard of last: one that was started again is there twice for a while.
		if !slices.ContainsFunc(out, func(o DiskRoom) bool { return strings.EqualFold(o.Server, d.Server) }) {
			out = append(out, d)
		}
	}
	return out, closeRows(rows)
}

// whole is a reading in whole units: a rack's draw changes by a watt all the time.
func whole(v float64) *float64 {
	v = math.Round(v)
	return &v
}

// oldSecrets are the credentials whose secret was not changed for longer than the setting has it.
func (s *Store) oldSecrets(ctx context.Context, q querier, now model.Millis) ([]health.Issue, error) {
	// The setting's own default, as the catalog of the settings has it.
	most := int64(365)
	var stored string
	switch err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'health.secret_days'").Scan(&stored); {
	case err == nil:
		_ = json.Unmarshal([]byte(stored), &most)
	case err != sql.ErrNoRows:
		return nil, err
	}
	if most <= 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT name, secret_at FROM credentials WHERE secret_at < ? ORDER BY name", now-model.Millis(most*24*hourMS))
	if err != nil {
		return nil, err
	}
	var out []health.Issue
	for rows.Next() {
		var name string
		var at model.Millis
		if err := rows.Scan(&name, &at); err != nil {
			rows.Close()
			return nil, err
		}
		days, limit := float64((now-at)/(24*hourMS)), float64(most)
		out = append(out, health.Issue{Code: health.SecretOld, Subject: name, Level: health.Warning, Value: &days, Limit: &limit, Unit: "days"})
	}
	return out, closeRows(rows)
}

// lostServers are the servers on the database that are gone without a word: one that is stopped says so and is
// off the list. One is lost until it is back, or another that began after it was gone has taken its place, whose
// name may be another one. The list forgets it after an hour, and then it stays lost until someone has said that
// they know.
func (s *Store) lostServers(ctx context.Context, open map[string]openIssue, now model.Millis) ([]health.Issue, error) {
	if s.d == nil {
		return nil, nil
	}
	list, err := s.Servers(ctx, "")
	if err != nil {
		return nil, err
	}
	type gone struct {
		name string
		at   model.Millis
	}
	var lost []gone
	listed, there := map[string]bool{}, map[string]bool{}
	for _, v := range list {
		if listed[strings.ToLower(v.Name)] = true; v.Alive {
			there[strings.ToLower(v.Name)] = true
		}
	}
	for _, v := range list {
		// By the clock of the database, as the servers' own may differ from it.
		if !v.Alive && !there[strings.ToLower(v.Name)] && v.Gone >= lostFor {
			lost = append(lost, gone{v.Name, v.SeenAt})
		}
	}
	for _, o := range open {
		name := strings.ToLower(o.subject)
		if o.code != health.ServerLost || listed[name] || o.acked || time.Duration(now-o.opened)*time.Millisecond > forgotten {
			continue
		}
		lost = append(lost, gone{o.subject, o.opened - model.Millis(lostFor.Milliseconds())})
	}
	slices.SortFunc(lost, func(a, b gone) int { return cmp.Compare(a.at, b.at) })
	taken := map[string]bool{}
	var out []health.Issue
	for _, g := range lost {
		at := slices.IndexFunc(list, func(v model.Server) bool { return v.Alive && !taken[v.ID] && v.StartedAt > g.at })
		if at >= 0 {
			taken[list[at].ID] = true
			continue
		}
		out = append(out, health.Issue{Code: health.ServerLost, Subject: g.name, Level: health.Warning})
	}
	return out, nil
}
