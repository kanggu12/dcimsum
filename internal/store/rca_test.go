package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// wentWrong is a place where something went wrong: two devices of one model on one circuit that went dark one after the other,
// and a third elsewhere that had nothing to do with it.
type wentWrong struct {
	s                  *Store
	room, rack         int64
	a, b, c            int64
	first, second      int64
	start, seen, ended int64
}

func goWrong(t *testing.T) *wentWrong {
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	w := &wentWrong{s: s, room: room, rack: rack}
	var pdu, work int64
	now := int64(model.Now())
	w.start = now - 30*hourMS
	w.seen, w.ended = w.start+10*60_000, w.start+2*hourMS
	at := func(ms int64) int64 { return w.start + ms }
	write(t, s, func(tx *sql.Tx) (err error) {
		put := func(name string, unit int64) (id int64) {
			if err != nil {
				return 0
			}
			d := device(name)
			d.RackID, d.PositionU, d.RecordedManufacturer, d.RecordedModel = &rack, ptr(unit), "Supermicro", "SYS-221H"
			id, err = s.CreateDevice(ctx, tx, &d, false)
			return id
		}
		w.a, w.b = put("cn1", 1), put("cn2", 2)
		if err != nil {
			return err
		}
		other, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 12000, DepthMM: 9000, TileMM: 600})
		if err != nil {
			return err
		}
		far, err := s.CreateRack(ctx, tx, &model.RackInput{RoomID: other, Name: "B01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		if err != nil {
			return err
		}
		d := device("far1")
		d.RackID, d.PositionU = &far, ptr(int64(1))
		if w.c, err = s.CreateDevice(ctx, tx, &d, false); err != nil {
			return err
		}
		p := device("pdu-a")
		p.Kind, p.HeightU, p.RackID = "pdu", 0, &rack
		if pdu, err = s.CreateDevice(ctx, tx, &p, false); err != nil {
			return err
		}
		for i, id := range []int64{w.a, w.b} {
			if _, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: id, Port: "PSU 1"}, B: &model.CableEnd{DeviceID: pdu, Port: itoa(i + 1)}}); err != nil {
				return err
			}
		}
		if work, err = insertID(ctx, tx, "INSERT INTO work_orders (title, state, done_at, version, created_at, updated_at) VALUES ('Change PSU 2', 'done', ?, 1, ?, ?)", at(hourMS), at(0), at(hourMS)); err != nil {
			return err
		}
		return nil
	})
	w.first = hadIssue(t, s, w.a, "power_off", "critical", at(0), w.seen, at(hourMS))
	w.second = hadIssue(t, s, w.b, "power_off", "critical", at(60_000), 0, w.ended)
	hadIssue(t, s, w.a, "life.warranty", "warning", at(30_000), 0, 0)
	hadIssue(t, s, w.c, "gpu_ecc", "critical", at(60_000), 0, 0)
	write(t, s, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault) VALUES (?, 'bmc', '1', ?, ?, 'psu', 'critical', 'PSU 2', 'Power supply AC lost', 1)", []any{w.a, at(-60_000), now}},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault) VALUES (?, 'bmc', '2', ?, ?, 'psu', 'critical', 'PSU 2', 'Power supply AC lost', 1)", []any{w.a, at(-30_000), now}},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, private) VALUES (?, 'os', '3', ?, ?, 'other', 'warning', '', 'the kernel said something', 1)", []any{w.a, at(-20_000), now}},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message) VALUES (?, 'os', '4', ?, ?, 'other', 'info', '', 'of no use')", []any{w.a, at(-20_000), now}},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message) VALUES (?, 'bmc', '5', ?, ?, 'fan', 'warning', 'FAN 1', 'long before')", []any{w.a, at(-3 * hourMS), now}},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message) VALUES (?, 'bmc', '6', ?, ?, 'fan', 'warning', 'FAN 1', 'of another')", []any{w.c, at(0), now}},
			{"INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'bios.version', '\"1.1\"', '\"1.2\"', 1, ?)", []any{w.b, at(-3 * day)}},
			{"INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'bios.version', '\"1.0\"', '\"1.1\"', 1, ?)", []any{w.b, at(-9 * day)}},
			{"INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'bmc.power_state', '\"On\"', '\"Off\"', 1, ?)", []any{w.b, at(0)}},
			// Read for the first time, which is no change.
			{"INSERT INTO fact_changes (device_id, key, new_value, run_id, at) VALUES (?, 'os.name', '\"Linux\"', 1, ?)", []any{w.b, at(0)}},
			{"INSERT INTO power_actions (device_id, action, state, actor, created_at, sent_at, finished_at) VALUES (?, 'on', 'confirmed', 'kim', ?, ?, ?)", []any{w.a, at(hourMS / 2), at(hourMS / 2), at(hourMS / 2)}},
			{"INSERT INTO power_actions (device_id, action, state, actor, created_at, sent_at, finished_at) VALUES (?, 'identify_on', 'confirmed', 'kim', ?, ?, ?)", []any{w.a, at(hourMS / 2), at(hourMS / 2), at(hourMS / 2)}},
			{"INSERT INTO quiet_times (reason, starts_at, ends_at, created_by, created_at, updated_at) VALUES ('Work on the feed', ?, ?, 'lee', 1, 1)", []any{at(-hourMS / 2), at(hourMS / 2)}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return fmt.Errorf("%s: %w", q.sql, err)
			}
		}
		step, err := insertID(ctx, tx, "INSERT INTO work_steps (work_order_id, seq, kind, text, done_at, done_by, created_at, updated_at) VALUES (?, 1, 'note', 'Put in the new one', ?, 'park', 1, 1)", work, at(hourMS))
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO work_step_things (step_id, kind, thing_id) VALUES (?, 'device', ?)", step, w.a)
		return err
	})
	return w
}

func (w *wentWrong) report(t *testing.T, in *model.RCAInput) *model.RCA {
	t.Helper()
	var r *model.RCA
	write(t, w.s, func(tx *sql.Tx) error {
		id, err := w.s.CreateRCA(context.Background(), tx, in)
		if err != nil {
			return err
		}
		r, err = w.s.GetRCA(context.Background(), tx, id, "answers", true)
		return err
	})
	return r
}

func (w *wentWrong) get(t *testing.T, id int64) *model.RCA {
	t.Helper()
	r, err := w.s.GetRCA(context.Background(), w.s.Read(), id, "answers", true)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// one is a number out of the database.
func (w *wentWrong) one(t *testing.T, query string, args ...any) (n int64) {
	t.Helper()
	if err := w.s.Read().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// lines are what a timeline has, a word for each.
func lines(r *model.RCA) []string {
	var out []string
	for _, e := range r.Entries {
		l := e.Kind + " " + e.DeviceName
		switch {
		case e.Said == nil:
			l = "note " + e.Text
		case e.Kind == "log":
			l += " " + e.Said.Message
		case e.Kind == "change":
			l += " " + e.Said.Key + " " + string(e.Said.Old) + " " + string(e.Said.New)
		case e.Kind == "power":
			l += " " + e.Said.Kind + " " + e.Actor
		case e.Kind == "work" || e.Kind == "window":
			l += e.Said.Name + " " + e.Actor
		}
		out = append(out, l)
	}
	return out
}

func issuesOf(ids ...int64) (out []model.RCAIssue) {
	for _, id := range ids {
		out = append(out, model.RCAIssue{IssueID: id})
	}
	return out
}

// TestRCA writes a report from two issues: what it is of, when it was and what was recorded around it fill in by themselves.
func TestRCA(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	r := w.report(t, &model.RCAInput{Title: "  Two nodes  went dark ", Issues: issuesOf(w.second, w.first, w.first)})
	if r.Title != "Two nodes went dark" || r.State != "draft" || int64(*r.StartedAt) != w.start || int64(*r.NoticedAt) != w.seen || int64(*r.EndedAt) != w.ended {
		t.Errorf("it is %q, %s, from %v known %v to %v", r.Title, r.State, *r.StartedAt-model.Millis(w.start), r.NoticedAt, r.EndedAt)
	}
	if len(r.Things) != 2 || r.Things[0].Name != "cn1" || r.Things[0].Model != "Supermicro SYS-221H" || *r.Things[1].RoomID != w.room || r.Things[0].DownS != 3600 || r.Numbers.DownS != 3600+2*3600-60 {
		t.Errorf("it is of %+v and comes to %+v", r.Things, r.Numbers)
	}
	if n := r.Numbers; n.Devices != 2 || n.Rooms != 1 || n.LastedS != 7200 || *n.NoticedS != 600 {
		t.Errorf("it comes to %+v", n)
	}
	want := []string{"change cn2 bios.version \"1.1\" \"1.2\"", "window Work on the feed lee", "log cn1 Power supply AC lost", "log cn1 the kernel said something", "issue_opened cn1", "issue_opened cn2",
		"issue_acked cn1", "power cn1 on kim", "issue_closed cn1", "work Change PSU 2 park", "issue_closed cn2"}
	if got := lines(r); !slices.Equal(got, want) {
		t.Errorf("the timeline is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if e := r.Entries[2]; e.Said.Times != 2 || int64(e.Said.Last) != w.start-30_000 || e.Level != "critical" {
		t.Errorf("the line that was there twice is %+v %+v", e, e.Said)
	}
	plain, err := s.GetRCA(ctx, s.Read(), r.ID, "answers", false)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Entries[3].Said.Message != "" || plain.Entries[2].Said.Message == "" {
		t.Error("the words of the kernel are read by all, or those of the BMC by none")
	}

	change := func(fn func(tx *sql.Tx) error) *model.RCA {
		t.Helper()
		write(t, s, fn)
		return w.get(t, r.ID)
	}
	// What somebody wrote, marked and hid stays when it is filled in anew, also once the histories have nothing of it any more.
	r = change(func(tx *sql.Tx) error {
		return s.AddRCAEntry(ctx, tx, r.ID, model.Millis(w.start+5), "kim", " Called the site ")
	})
	if r.Version != 1 || !slices.Contains(lines(r), "note Called the site") {
		t.Errorf("after the note it has %q", lines(r))
	}
	change(func(tx *sql.Tx) error {
		return s.ChangeRCAEntry(ctx, tx, r.ID, r.Entries[0].ID, RCAEntryChange{Pinned: ptr(true)})
	})
	change(func(tx *sql.Tx) error {
		return s.ChangeRCAEntry(ctx, tx, r.ID, r.Entries[1].ID, RCAEntryChange{Hidden: ptr(true)})
	})
	r = change(func(tx *sql.Tx) error {
		for _, q := range []string{"DELETE FROM device_events", "DELETE FROM fact_changes", "DELETE FROM quiet_times", fmt.Sprintf("DELETE FROM issues WHERE id = %d", w.first)} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return s.GatherRCA(ctx, tx, r.ID)
	})
	if len(r.Entries) != 12 || !r.Entries[0].Pinned || !r.Entries[1].Hidden || r.Issues[0].Issue.Code != "power_off" || *r.Issues[0].ClosedAt != model.Millis(w.start+hourMS) || r.Numbers.DownS != 3600+2*3600-60 {
		t.Errorf("once the histories have nothing of it it has %d lines: %q, and %+v", len(r.Entries), lines(r), r.Numbers)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		return s.ChangeRCAEntry(ctx, tx, r.ID, r.Entries[0].ID, RCAEntryChange{Text: ptr("no")})
	}); !errors.As(err, new(*FieldError)) {
		t.Errorf("the words of what was recorded were changed: %v", err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRCAEntry(ctx, tx, r.ID, r.Entries[0].ID) }); !errors.Is(err, ErrNotFound) {
		t.Errorf("what was recorded was deleted: %v", err)
	}

	// Of another time it has other lines: what was marked stays.
	in := r.RCAInput
	later := *in.StartedAt + model.Millis(hourMS*3/2)
	in.StartedAt, in.Causes = &later, []model.RCACause{{Role: "root", Kind: "power", Text: "One feed for both", Whys: model.Lines{"The PDU tripped", " ", "Both PSUs hung on it"}}}
	in.Actions = []model.RCAAction{{Kind: "fix", Text: "New PSU", DoneOn: ptr("2026-12-01")}, {Text: "Feed B", Owner: "lee", DueOn: ptr("2026-01-31")}}
	r = change(func(tx *sql.Tx) error { return s.UpdateRCA(ctx, tx, r.ID, r.Version, &in) })
	if got := lines(r); slices.Contains(got, "log cn1 Power supply AC lost") || !r.Entries[0].Pinned || !slices.Contains(got, "note Called the site") || !slices.Contains(got, "issue_opened cn1") {
		t.Errorf("of another time it has %q", got)
	}
	if len(r.Causes[0].Whys) != 2 || r.Actions[0].Late || !r.Actions[1].Late || r.Numbers.Open != 1 || r.Numbers.Late != 1 {
		t.Errorf("its causes are %+v, its actions %+v", r.Causes, r.Actions)
	}
	if o, err := s.GetOverview(ctx, s.Read()); err != nil || o.ActionsLate != 1 {
		t.Errorf("the overview counts %d late actions (%v)", o.ActionsLate, err)
	}
	for state, n := range map[string]int{"": 1, "draft": 1, "open": 1, "late": 1, "done": 0} {
		if list, err := s.ListRCAs(ctx, s.Read(), RCAFilter{State: state, Cause: "power", RoomID: w.room, DeviceID: w.b, IssueID: w.first, Q: "feed lee cn2"}); err != nil || len(list) != n {
			t.Errorf("%q gives %d (%v)", state, len(list), err)
		}
	}

	// An action that was made into a work order is done once that is, and open again with it.
	work := func(state string) {
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE work_orders SET state = ?", state)
			return err
		})
	}
	work("planned")
	var order int64
	if err := s.Read().QueryRowContext(ctx, "SELECT max(id) FROM work_orders").Scan(&order); err != nil {
		t.Fatal(err)
	}
	r = change(func(tx *sql.Tx) error {
		return s.StepRCAAction(ctx, tx, r.ID, r.Version, 2, &model.RCAActionStep{WorkOrderID: &order})
	})
	if a := r.Actions[1]; a.Work == nil || a.Work.Name != "Change PSU 2" || a.DoneOn != nil || a.Owner != "lee" {
		t.Errorf("with a work order the action is %+v", a)
	}
	work("done")
	if r = w.get(t, r.ID); r.Actions[1].DoneOn == nil || r.Numbers.Late != 0 {
		t.Errorf("with the work done the action is %+v", r.Actions[1])
	}
	r = change(func(tx *sql.Tx) error {
		in := r.RCAInput
		in.Lessons = "Two feeds"
		return s.UpdateRCA(ctx, tx, r.ID, r.Version, &in)
	})
	if r.Actions[1].DoneOn == nil {
		t.Error("the action is open after another change")
	}
	if tasks, err := s.RCATasks(ctx, s.Read(), RCAFilter{}, ""); err != nil || len(tasks) != 2 || !tasks[0].Done || tasks[0].Version != r.Version {
		t.Errorf("the actions are %+v (%v)", tasks, err)
	}
	work("under_way")
	if r = w.get(t, r.ID); r.Actions[1].DoneOn != nil || !r.Actions[1].Late {
		t.Errorf("with the work open again the action is %+v", r.Actions[1])
	}
	if tasks, err := s.RCATasks(ctx, s.Read(), RCAFilter{}, "late"); err != nil || len(tasks) != 1 || tasks[0].Nr != 2 {
		t.Errorf("the late actions are %+v (%v)", tasks, err)
	}

	// A device that is deleted keeps its name there, and the report its place.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, w.a, 1, true) })
	if r = w.get(t, r.ID); r.Things[0].DeviceID != nil || r.Things[0].Name != "cn1" || r.Things[0].Place == "" || r.Numbers.Devices != 2 {
		t.Errorf("without the device it is of %+v", r.Things)
	}
	in = r.RCAInput
	in.State = "done"
	r = change(func(tx *sql.Tx) error { return s.UpdateRCA(ctx, tx, r.ID, r.Version, &in) })
	if r.DoneAt == nil || len(r.Things) != 2 || r.Things[0].Name != "cn1" {
		t.Errorf("done it is %v of %+v", r.DoneAt, r.Things)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRCA(ctx, tx, r.ID, 1) }); !errors.As(err, new(*VersionError)) {
		t.Errorf("it was deleted at an old version: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteRCA(ctx, tx, r.ID, r.Version) })
	for _, table := range []string{"rcas", "rca_things", "rca_issues", "rca_causes", "rca_actions", "rca_entries"} {
		var n int
		if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s has %d rows after (%v)", table, n, err)
		}
	}
}

// TestRCALoses: a report keeps what it says when things that it names are deleted, and whoever has it open then is told that it
// is another now.
func TestRCALoses(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	var back, todo int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if todo, err = insertID(ctx, tx, "INSERT INTO work_orders (title, state, version, created_at, updated_at) VALUES ('Open', 'planned', 1, 1, 1)"); err != nil {
			return err
		}
		back, err = s.CreateRMA(ctx, tx, &model.RMAInput{Vendor: "Acme", Kind: "advance", Items: []model.RMAItem{{DeviceID: &w.b, Part: "device"}}})
		return err
	})
	done := w.one(t, "SELECT id FROM work_orders WHERE title = 'Change PSU 2'")
	other := w.one(t, "SELECT id FROM rooms WHERE name = 'Hall B'")
	r := w.report(t, &model.RCAInput{Title: "Dark", Issues: issuesOf(w.first, w.second), Things: []model.RCAThing{{RoomID: &other}},
		Actions: []model.RCAAction{{Text: "a", DueOn: ptr("2026-01-01"), WorkOrderID: &done}, {Text: "b", WorkOrderID: &todo}, {Text: "c", RMAID: &back}}})
	down, first := r.Numbers.DownS, *r.Actions[0].DoneOn
	if down != 3600+7140 || r.Numbers.Open != 2 || r.Numbers.Late != 0 {
		t.Fatalf("it begins with %+v", r.Numbers)
	}
	version := func() int64 { return w.one(t, "SELECT version FROM rcas WHERE id = ?", r.ID) }
	at := version()
	loses := func(what string, do func(tx *sql.Tx) error) {
		t.Helper()
		write(t, s, do)
		if now := version(); now <= at {
			t.Errorf("with the %s gone it is still version %d", what, now)
		} else {
			at = now
		}
	}
	loses("device", func(tx *sql.Tx) error {
		return s.DeleteDevice(ctx, tx, w.b, w.one(t, "SELECT version FROM devices WHERE id = ?", w.b), true)
	})
	loses("work order that was done", func(tx *sql.Tx) error { return s.DeleteWorkOrder(ctx, tx, done, 1) })
	loses("work order", func(tx *sql.Tx) error { return s.DeleteWorkOrder(ctx, tx, todo, 1) })
	loses("return", func(tx *sql.Tx) error {
		return s.DeleteRMA(ctx, tx, back, w.one(t, "SELECT version FROM rmas WHERE id = ?", back))
	})
	write(t, s, func(tx *sql.Tx) error {
		if err := s.DeleteDevice(ctx, tx, w.c, w.one(t, "SELECT version FROM devices WHERE id = ?", w.c), true); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM racks WHERE room_id = ?", other)
		return err
	})
	loses("room", func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, other, 1) })

	r = w.get(t, r.ID)
	if r.Numbers.DownS != down || r.Numbers.Open != 2 || r.Numbers.Late != 0 {
		t.Errorf("it is then %+v", r.Numbers)
	}
	if a := r.Actions[0]; a.DoneOn == nil || *a.DoneOn != first || a.WorkOrderID != nil {
		t.Errorf("what was done is %+v", a)
	}
	// It is saved as it is, with the devices and the room that are gone.
	in := r.RCAInput
	in.Summary = "written since"
	write(t, s, func(tx *sql.Tx) error { return s.UpdateRCA(ctx, tx, r.ID, r.Version, &in) })
	if now := w.get(t, r.ID); now.Numbers.DownS != down || len(now.Things) != len(r.Things) || !slices.ContainsFunc(now.Things, func(x model.RCAThing) bool { return x.Name == "" && x.Place == "Hall B" }) {
		t.Errorf("saved it is of %+v, down for %d s", now.Things, now.Numbers.DownS)
	}
}

// TestRCANoteOfTwo: of two who change a line of a timeline at once the second is told what it says by now.
func TestRCANoteOfTwo(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	r := w.report(t, &model.RCAInput{Title: "x", StartedAt: ptr(model.Millis(w.start))})
	write(t, s, func(tx *sql.Tx) error { return s.AddRCAEntry(ctx, tx, r.ID, model.Millis(w.start), "kim", "one") })
	id := w.one(t, "SELECT id FROM rca_entries WHERE text = 'one'")
	change := func(was, to string) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			return s.ChangeRCAEntry(ctx, tx, r.ID, id, RCAEntryChange{Text: &to, Was: &was})
		})
	}
	if err := change("one", "two"); err != nil {
		t.Error(err)
	}
	var v *VersionError
	if err := change("one", "three"); !errors.As(err, &v) || v.Current.(*model.RCAEntry).Text != "two" {
		t.Errorf("the second was told %v", err)
	}
	if err := change("two", "three"); err != nil {
		t.Error(err)
	}
}

// TestRCAHidesPower: a fault of the power names parts that can be of other rooms. What the list of issues keeps from somebody
// of one room, the report does too, also once the issue is there no more, and it has all of it for the others still.
func TestRCAHidesPower(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	var issue int64
	write(t, s, func(tx *sql.Tx) (err error) {
		issue, err = insertID(ctx, tx, "INSERT INTO issues (device_id, code, level, subject, detail, value, limit_value, opened_at, closed_at, part_level, part_id, other_level, other_id) VALUES (?, 'power.failover_over', 'critical', 'PANEL of hall B', 'UPS of hall B', 42, 40, ?, ?, 'panel', 999, 'source', 998)", w.a, w.start, w.ended)
		return err
	})
	r := w.report(t, &model.RCAInput{Title: "Of hall A", Issues: issuesOf(w.first, issue)})
	mine := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: w.room, Role: "operator"}}})
	look := func(when string) {
		t.Helper()
		for name, c := range map[string]context.Context{"the operator of hall A": mine, "who sees everything": ctx} {
			v, err := s.GetRCA(c, s.Read(), r.ID, "", true)
			if err != nil {
				t.Fatal(err)
			}
			list, err := s.ListRCAs(c, s.Read(), RCAFilter{})
			if err != nil {
				t.Fatal(err)
			}
			for what, said := range map[string]string{"the report": text(t, v), "the list": text(t, list)} {
				if hides := !strings.Contains(said, "of hall B") && !strings.Contains(said, `"reading":42`); hides != (c == mine) {
					t.Errorf("%s, %s of %s is %s", when, what, name, said)
				}
			}
		}
	}
	look("while it is there")
	in := r.RCAInput
	in.Summary = "written by the operator"
	if err := s.Write(mine, func(tx *sql.Tx) error { return s.UpdateRCA(mine, tx, r.ID, r.Version, &in) }); err != nil {
		t.Fatal(err)
	}
	look("once the operator has written in it")
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM issues WHERE id = ?", issue); return err })
	look("once it is pruned")
	now := w.get(t, r.ID)
	in = now.RCAInput
	in.Summary = "and again"
	if err := s.Write(mine, func(tx *sql.Tx) error { return s.UpdateRCA(mine, tx, r.ID, now.Version, &in) }); err != nil {
		t.Fatal(err)
	}
	look("once the operator has written in it again")
}

func TestRCARefuses(t *testing.T) {
	w := goWrong(t)
	ctx := context.Background()
	at := func(ms int64) *model.Millis { return ptr(model.Millis(ms)) }
	now := int64(model.Now())
	for field, in := range map[string]*model.RCAInput{
		"title":         {Title: " \t"},
		"started_at":    {Title: "x"},
		"ended_at":      {Title: "x", StartedAt: at(w.start), EndedAt: at(w.start - 1)},
		"noticed_at":    {Title: "x", StartedAt: at(w.start), NoticedAt: at(now + 5*hourMS)},
		"issues":        {Title: "x", Issues: issuesOf(99999)},
		"device_id":     {Title: "x", StartedAt: at(w.start), Things: []model.RCAThing{{DeviceID: ptr(int64(99999))}}},
		"room_id":       {Title: "x", StartedAt: at(w.start), Things: []model.RCAThing{{RoomID: ptr(int64(99999))}}},
		"things":        {Title: "x", StartedAt: at(w.start), Things: []model.RCAThing{{}}},
		"causes":        {Title: "x", StartedAt: at(w.start), Causes: []model.RCACause{{Text: " "}}},
		"actions":       {Title: "x", StartedAt: at(w.start), Actions: []model.RCAAction{{Text: " "}}},
		"due_on":        {Title: "x", StartedAt: at(w.start), Actions: []model.RCAAction{{Text: "y", DueOn: ptr("2027-02-31")}}},
		"done_on":       {Title: "x", StartedAt: at(w.start), Actions: []model.RCAAction{{Text: "y", DoneOn: ptr("2199-01-01")}}},
		"work_order_id": {Title: "x", StartedAt: at(w.start), Actions: []model.RCAAction{{Text: "y", WorkOrderID: ptr(int64(99999))}}},
	} {
		err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := w.s.CreateRCA(ctx, tx, in); return err })
		var f *FieldError
		if !errors.As(err, &f) || f.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
}

// TestRCASuggest looks at what belongs to an issue: what began at the same time and has something in common with it.
func TestRCASuggest(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	v, err := s.SuggestRCA(ctx, s.Read(), []int64{w.first})
	if err != nil {
		t.Fatal(err)
	}
	if int64(*v.StartedAt) != w.start || v.Severity != "major" || len(v.Things) != 1 || v.Things[0].Model != "Supermicro SYS-221H" || v.Has != nil || len(v.Alike) != 0 {
		t.Errorf("it begins with %+v", v)
	}
	// The one elsewhere began at the same time and has nothing in common with it; a warranty is no fault.
	if len(v.Near) != 1 || v.Near[0].ID != w.second || !slices.Equal(v.Near[0].Why, []string{"circuit", "rack", "code", "room"}) {
		t.Errorf("near it are %+v", v.Near)
	}
	first := w.report(t, &model.RCAInput{Title: "The first time", Issues: issuesOf(w.first), Causes: []model.RCACause{{Role: "root", Kind: "power", Text: "x"}, {Role: "factor", Kind: "power", Text: "y"}},
		Actions: []model.RCAAction{{Text: "done late", DueOn: ptr("2026-01-01"), DoneOn: ptr("2026-02-01")}}})
	if v, err = s.SuggestRCA(ctx, s.Read(), []int64{w.first}); err != nil || v.Has == nil || v.Has.ID != first.ID {
		t.Errorf("it has no word of the report there is: %+v (%v)", v, err)
	}
	if v, err = s.SuggestRCA(ctx, s.Read(), []int64{w.second}); err != nil || len(v.Alike) != 1 || !slices.Equal(v.Alike[0].Why, []string{"model"}) {
		t.Errorf("alike are %+v (%v)", v.Alike, err)
	}
	second := w.report(t, &model.RCAInput{Title: "The second time", Severity: "critical", State: "done", Issues: issuesOf(w.second), Things: []model.RCAThing{{DeviceID: &w.a}}, Causes: []model.RCACause{{Role: "trigger", Kind: "work", Text: "z"}}})
	if len(second.Alike) != 1 || !slices.Equal(second.Alike[0].Why, []string{"device", "model"}) {
		t.Errorf("the second is like %+v", second.Alike)
	}
	if _, err := s.SuggestRCA(ctx, s.Read(), []int64{99999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("of an issue that is not there: %v", err)
	}

	from, to := model.Millis(time.Now().AddDate(0, -2, 0).UnixMilli()), model.Now()
	a, err := s.AnalyzeRCAs(ctx, s.Read(), RCAFilter{From: &from, To: &to, Measure: "answers"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Reports != 2 || a.States["done"] != 1 || len(a.Months) < 3 || len(a.Causes) != 2 || a.Done != 1 || a.Due != 1 || a.InTime != 0 || *a.LastedS != 3600 {
		t.Errorf("the analysis is %+v", a)
	}
	if c := a.Causes[1]; c.Kind != "power" || c.Reports != 1 || c.Root != 1 {
		t.Errorf("the causes are %+v", a.Causes)
	}
	var again []string
	for _, r := range a.Repeats {
		again = append(again, r.What+" "+r.Name+" "+r.Code)
	}
	// That it was always the one model says more than the kind of issue.
	if !slices.Equal(again, []string{"device cn1 ", "model Supermicro SYS-221H power_off"}) {
		t.Errorf("there again were %q", again)
	}
	n := int64(0)
	for _, m := range a.Months {
		n += m.Major + m.Critical + m.Minor
	}
	if n != 2 {
		t.Errorf("the months have %+v", a.Months)
	}
}

// TestRCASeen: a report is seen by whoever sees all that it is of.
func TestRCASeen(t *testing.T) {
	w := goWrong(t)
	s, ctx := w.s, context.Background()
	near := w.report(t, &model.RCAInput{Title: "Of hall A", Issues: issuesOf(w.first)})
	both := w.report(t, &model.RCAInput{Title: "Of both", Issues: issuesOf(w.first), Things: []model.RCAThing{{DeviceID: &w.c}}})
	none := w.report(t, &model.RCAInput{Title: "Of nothing", StartedAt: ptr(model.Millis(w.start))})
	mine := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: w.room, Role: "operator"}}})
	list, err := s.ListRCAs(mine, s.Read(), RCAFilter{})
	if err != nil || len(list) != 1 || list[0].ID != near.ID || len(list[0].Things) != 1 {
		t.Errorf("of hall A are seen %+v (%v)", list, err)
	}
	for _, id := range []int64{both.ID, none.ID} {
		if _, err := s.GetRCA(mine, s.Read(), id, "", true); !errors.Is(err, ErrNotFound) {
			t.Errorf("%d is seen: %v", id, err)
		}
	}
	// One that has something of another hall cannot be written by who does not see that.
	for name, in := range map[string]*model.RCAInput{
		"a device": {Title: "x", Issues: issuesOf(w.first), Things: []model.RCAThing{{DeviceID: &w.c}}},
	} {
		if err := s.Write(mine, func(tx *sql.Tx) error { _, err := s.CreateRCA(mine, tx, in); return err }); err == nil {
			t.Errorf("%s of elsewhere was taken", name)
		}
	}
	in := near.RCAInput
	in.Summary = "written"
	if err := s.Write(mine, func(tx *sql.Tx) error { return s.UpdateRCA(mine, tx, near.ID, near.Version, &in) }); err != nil {
		t.Errorf("the operator of hall A may not change the report: %v", err)
	}
	viewer := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: w.room, Role: "viewer"}}})
	if err := s.Write(viewer, func(tx *sql.Tx) error { return s.GatherRCA(viewer, tx, near.ID) }); err == nil {
		t.Error("a viewer filled in a timeline")
	}
}
