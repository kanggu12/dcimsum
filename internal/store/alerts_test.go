package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// channel makes an alert channel that tells of everything, changed by with.
func channel(t *testing.T, s *Store, with func(in *model.AlertChannelFields)) int64 {
	t.Helper()
	in := model.AlertChannelFields{Name: "ops", Kind: "webhook", Enabled: true, TellEnded: true}
	if with != nil {
		with(&in)
	}
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateAlertChannel(context.Background(), tx, &in); return })
	return id
}

// due settles what happened and gives what a channel is to be told at a time.
func due(t *testing.T, s *Store, id int64, at model.Millis) (opened, ended []model.Issue) {
	t.Helper()
	ctx := context.Background()
	all, err := s.ListAlertChannels(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.SettleAlerts(ctx, tx, all, at) })
	c, err := s.GetAlertChannel(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	if opened, ended, err = s.AlertsDue(ctx, s.Read(), c, at); err != nil {
		t.Fatal(err)
	}
	return opened, ended
}

// tell queues what is due for a channel and says what it was, as "+code" and "-code".
func tell(t *testing.T, s *Store, id int64, at model.Millis) []string {
	t.Helper()
	opened, ended := due(t, s, id, at)
	out := []string{}
	for _, i := range opened {
		out = append(out, "+"+i.DeviceName+" "+i.Code+" "+i.Level)
	}
	for _, i := range ended {
		out = append(out, "-"+i.DeviceName+" "+i.Code)
	}
	if len(out) > 0 {
		write(t, s, func(tx *sql.Tx) error {
			_, err := s.QueueAlert(context.Background(), tx, &AlertMessage{Content: model.RawJSON("{}"),
				AlertSend: model.AlertSend{ChannelID: id, Kind: "issues", Key: "k", Title: "t"}}, opened, ended)
			return err
		})
	}
	return out
}

func wants(t *testing.T, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
}

// filled is the facts of a machine whose disk is used by so many percent.
func filled(used int64) map[string]any {
	return map[string]any{"storage.filesystems": []any{map[string]any{"mount": "/data", "fstype": "xfs", "used_bytes": used, "available_bytes": 100 - used}}}
}

// A fault is told once, again when it gets serious, and its end once.
func TestAlertsTellOnce(t *testing.T) {
	s := open(t)
	_, run := watched(t, s, "node-1")
	id := channel(t, s, nil)
	strict := channel(t, s, func(in *model.AlertChannelFields) { in.Name, in.Level = "critical only", "critical" })
	silent := channel(t, s, func(in *model.AlertChannelFields) { in.Name, in.TellEnded = "no ends", false })
	run("ssh", "full", "ok", "", filled(50))
	wants(t, tell(t, s, id, model.Now()))
	run("ssh", "full", "ok", "", filled(90))
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem warning")
	wants(t, tell(t, s, id, model.Now()))
	wants(t, tell(t, s, strict, model.Now()))
	run("ssh", "full", "ok", "", filled(99))
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem critical")
	wants(t, tell(t, s, strict, model.Now()), "+node-1 filesystem critical")
	wants(t, tell(t, s, silent, model.Now()), "+node-1 filesystem critical")
	// Less serious again is not news.
	run("ssh", "full", "ok", "", filled(90))
	wants(t, tell(t, s, id, model.Now()))
	run("ssh", "full", "ok", "", filled(50))
	wants(t, tell(t, s, id, model.Now()), "-node-1 filesystem")
	wants(t, tell(t, s, id, model.Now()))
	wants(t, tell(t, s, strict, model.Now()), "-node-1 filesystem")
	wants(t, tell(t, s, silent, model.Now()))
	// The same again is a new fault.
	run("ssh", "full", "ok", "", filled(99))
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem critical")
	wants(t, tell(t, s, silent, model.Now()), "+node-1 filesystem critical")
}

// A channel tells only of its rooms, its kinds and what lasts.
func TestAlertRules(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	here := device("here")
	here.RackID = &rack
	bothWays(&here, "here")
	write(t, s, func(tx *sql.Tx) error {
		id, err := s.CreateDevice(ctx, tx, &here, false)
		if err != nil {
			return err
		}
		run, err := s.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, id, "ssh", nil, "failed", "unreachable", "", 10)
	})
	_, run := watched(t, s, "elsewhere")
	run("ssh", "full", "ok", "", filled(99))
	inRoom := channel(t, s, func(in *model.AlertChannelFields) { in.Name, in.RoomIDs = "room", []int64{room, room} })
	disks := channel(t, s, func(in *model.AlertChannelFields) { in.Name, in.Codes = "disks", model.Tags{"filesystem"} })
	slow := channel(t, s, func(in *model.AlertChannelFields) { in.Name, in.AfterMinutes = "slow", 10 })
	now := model.Now()
	wants(t, tell(t, s, inRoom, now), "+here ssh warning")
	wants(t, tell(t, s, disks, now), "+elsewhere filesystem critical")
	wants(t, tell(t, s, slow, now))
	// One that is over before its time was never told, and neither is its end.
	run("ssh", "full", "ok", "", filled(10))
	wants(t, tell(t, s, slow, now+9*60_000))
	wants(t, tell(t, s, slow, now+10*60_000), "+here ssh warning")

	// The room a channel names stays: without it the channel would tell of every room.
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, room, 1) })
	var in *InUseError
	if !errors.As(err, &in) || !slices.ContainsFunc(in.Blockers, func(r Ref) bool { return r.Entity == "alert_channel" && r.Name == "room" }) {
		t.Fatalf("%v", err)
	}
	for field, with := range map[string]func(in *model.AlertChannelFields){
		"codes":    func(in *model.AlertChannelFields) { in.Codes = model.Tags{"nonsense"} },
		"room_ids": func(in *model.AlertChannelFields) { in.RoomIDs = []int64{999} },
		"mail_to": func(in *model.AlertChannelFields) {
			in.Kind, in.MailHost, in.MailFrom = "email", "mail.example", "a@example.com"
		},
		"mail_host": func(in *model.AlertChannelFields) { in.Kind = "email" },
	} {
		f := model.AlertChannelFields{Name: "bad", Kind: "webhook"}
		with(&f)
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateAlertChannel(ctx, tx, &f); return err })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
}

// What someone knows of is told only when it is over, and is told after all when they take it
// back.
func TestAlertsOfAcknowledgedFaults(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, run := watched(t, s, "node-1")
	id := channel(t, s, nil)
	run("ssh", "full", "ok", "", filled(90))
	list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	ack := func(on bool) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.AckIssue(ctx, tx, list[0].ID, on, "someone", "") })
	}
	ack(true)
	wants(t, tell(t, s, id, model.Now()))
	ack(false)
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem warning")
	ack(true)
	wants(t, tell(t, s, id, model.Now()))
	run("ssh", "full", "ok", "", filled(10))
	wants(t, tell(t, s, id, model.Now()), "-node-1 filesystem")

	// Known before anyone was told: only its end is told.
	run("ssh", "full", "ok", "", filled(90))
	list, _, _ = s.ListIssues(ctx, s.Read(), IssueFilter{})
	ack(true)
	wants(t, tell(t, s, id, model.Now()))
	run("ssh", "full", "ok", "", filled(10))
	wants(t, tell(t, s, id, model.Now()), "-node-1 filesystem")
}

// In a quiet time nothing is told. After it, what is still wrong is, once, whether it began
// before or during; what ended meanwhile is not.
func TestAlertsInAQuietTime(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, runA := watched(t, s, "before")
	_, runB := watched(t, s, "during")
	_, runC := watched(t, s, "mended")
	id := channel(t, s, nil)
	runA("ssh", "full", "ok", "", filled(90))
	runC("ssh", "full", "ok", "", filled(90))
	now := model.Now()
	wants(t, tell(t, s, id, now), "+before filesystem warning", "+mended filesystem warning")

	const hour = 3_600_000
	var quiet int64
	write(t, s, func(tx *sql.Tx) (err error) {
		quiet, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{StartsAt: now - 1000, EndsAt: now + hour, Reason: "moving the rack"}, "someone")
		return
	})
	runB("ssh", "full", "ok", "", filled(99))
	runC("ssh", "full", "ok", "", filled(10))
	wants(t, tell(t, s, id, now+hour/2))
	// The list has them all the same, marked.
	list, n, err := s.ListIssues(ctx, s.Read(), IssueFilter{})
	if err != nil || n != 2 || list[0].QuietUntil == nil || *list[0].QuietUntil != now+hour {
		t.Fatalf("%d %+v %v", n, list, err)
	}
	wants(t, tell(t, s, id, now+hour+1), "+during filesystem critical", "+before filesystem warning")
	wants(t, tell(t, s, id, now+hour+2))

	if q, err := s.GetQuietTime(ctx, s.Read(), quiet); err != nil || q.Scope != "all" || q.State != "now" || q.By != "someone" {
		t.Fatalf("%+v %v", q, err)
	}
	// One of a device covers that device alone.
	write(t, s, func(tx *sql.Tx) error {
		if err := s.DeleteQuietTime(ctx, tx, quiet, 1); err != nil {
			return err
		}
		_, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{DeviceID: &a, EndsAt: now + hour}, "someone")
		return err
	})
	runA("ssh", "full", "ok", "", filled(99))
	runC("ssh", "full", "ok", "", filled(90))
	wants(t, tell(t, s, id, model.Now()), "+mended filesystem warning")
	for _, c := range []struct {
		device int64
		want   int
	}{{0, 1}, {a, 1}, {a + 1, 0}} {
		if l, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{DeviceID: c.device}); err != nil || len(l) != c.want {
			t.Errorf("device %d is in %d quiet times: %v", c.device, len(l), err)
		}
	}
}

// The quiet times that cannot be.
func TestQuietTimesThatCannotBe(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	now := model.Now()
	gone := int64(999)
	for field, in := range map[string]model.QuietTimeInput{
		"ends_at":   {StartsAt: now, EndsAt: now},
		"rack_id":   {RoomID: &room, RackID: &rack, EndsAt: now + 1000},
		"device_id": {DeviceID: &gone, EndsAt: now + 1000},
	} {
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateQuietTime(ctx, tx, &in, ""); return err })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{StartsAt: now - 2000, EndsAt: now - 1000}, "")
		return err
	}); err == nil {
		t.Error("one that is over was made")
	}
	// A rack's is found from its devices, and goes with the rack.
	in := device("in the rack")
	in.RackID = &rack
	var dev int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if dev, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		_, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{RackID: &rack, EndsAt: now + 100_000}, "")
		return err
	})
	if l, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{DeviceID: dev}); err != nil || len(l) != 1 || l[0].Scope != "rack" || l[0].Name == "" || l[0].Place == "" {
		t.Fatalf("%+v %v", l, err)
	}
}

// The queue: one message a channel at a time in order, again later when it did not arrive, and
// off when the channel is.
func TestAlertQueue(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := channel(t, s, nil)
	other := channel(t, s, func(in *model.AlertChannelFields) { in.Name = "other" })
	add := func(ch int64, key string) int64 {
		t.Helper()
		var n int64
		write(t, s, func(tx *sql.Tx) (err error) {
			n, err = s.QueueAlert(ctx, tx, &AlertMessage{Content: model.RawJSON(`{"a":1}`), AlertSend: model.AlertSend{ChannelID: ch, Kind: "issues", Key: key, Title: key}}, nil, nil)
			return
		})
		return n
	}
	first, second, third := add(id, "first"), add(id, "second"), add(other, "third")
	now := model.Now()
	waiting := func(at model.Millis) []int64 {
		t.Helper()
		l, err := s.WaitingAlerts(ctx, s.Read(), at)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, m := range l {
			ids = append(ids, m.ID)
		}
		return ids
	}
	if got := waiting(now); !slices.Equal(got, []int64{first, third}) {
		t.Fatalf("%v", got)
	}
	try := func(n int64, r AlertResult) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			if err := s.TryAlert(ctx, tx, n, now, now+30_000); err != nil {
				return err
			}
			return s.EndAlert(ctx, tx, n, r, now)
		})
	}
	// Not taken: the second waits behind it, and the other channel does not.
	try(first, AlertResult{Error: "status", Status: 503, Detail: "busy", NextAt: now + 60_000})
	if got := waiting(now); !slices.Equal(got, []int64{third}) {
		t.Fatalf("%v", got)
	}
	if c, _ := s.GetAlertChannel(ctx, s.Read(), id); c.LastError != "status" || c.LastDetail != "busy" || c.Waiting != 2 || c.LastSentAt != nil {
		t.Fatalf("%+v", c)
	}
	if at, err := s.NextAlertAt(ctx, s.Read()); err != nil || at > now {
		t.Fatalf("%v %v", at, err)
	}
	try(third, AlertResult{Status: 200})
	if at, err := s.NextAlertAt(ctx, s.Read()); err != nil || at != now+60_000 {
		t.Fatalf("%v %v", at-now, err)
	}
	try(first, AlertResult{Error: "status", Status: 404})
	try(second, AlertResult{Status: 200})
	m, err := s.GetAlertSend(ctx, s.Read(), first)
	if err != nil || m.State != "failed" || m.Attempts != 2 || *m.Status != 404 || m.DoneAt == nil || m.NextAt != nil || m.ChannelName != "ops" {
		t.Fatalf("%+v %v", m, err)
	}

	// Sent once more: with its key when it did not arrive, with a new one when it did.
	var again, fresh int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if again, err = s.ResendAlert(ctx, tx, first, "new", "someone"); err != nil {
			return err
		}
		fresh, err = s.ResendAlert(ctx, tx, second, "new", "someone")
		return err
	})
	a, _ := s.GetAlertSend(ctx, s.Read(), again)
	b, _ := s.GetAlertSend(ctx, s.Read(), fresh)
	if a.Key != "first" || b.Key != "new" || *a.ResendOf != first || a.By != "someone" || string(a.Content) != `{"a":1}` {
		t.Fatalf("%+v %+v", a, b)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error { _, err := s.ResendAlert(ctx, tx, again, "x", ""); return err })
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "waiting" {
		t.Fatalf("%v", err)
	}

	// Turned off: what waited is not sent, and one that was on its way says that it arrived.
	write(t, s, func(tx *sql.Tx) error {
		if err := s.TryAlert(ctx, tx, again, now, now+30_000); err != nil {
			return err
		}
		return s.UpdateAlertChannel(ctx, tx, id, 1, &model.AlertChannelFields{Name: "ops", Kind: "webhook"})
	})
	if got := waiting(now + 999_999); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	write(t, s, func(tx *sql.Tx) error { return s.EndAlert(ctx, tx, again, AlertResult{Status: 200}, now) })
	a, _ = s.GetAlertSend(ctx, s.Read(), again)
	b, _ = s.GetAlertSend(ctx, s.Read(), fresh)
	if a.State != "sent" || a.Error != "" || b.State != "failed" || b.Error != "off" {
		t.Fatalf("%+v %+v", a, b)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.TryAlert(ctx, tx, fresh, now, now) })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("one that is over was tried: %v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error { _, err := s.ResendAlert(ctx, tx, first, "x", ""); return err })
	if !errors.As(err, &fe) || fe.Code != "channel_off" {
		t.Fatalf("%v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		return s.UpdateAlertChannel(ctx, tx, id, 2, &model.AlertChannelFields{Name: "ops", Kind: "slack"})
	})
	if !errors.As(err, &fe) || fe.Field != "kind" {
		t.Fatalf("%v", err)
	}

	if l, err := s.ListAlertSends(ctx, s.Read(), AlertFilter{ChannelID: id, State: "failed", Limit: 1}); err != nil || len(l) != 1 || l[0].ID != fresh {
		t.Fatalf("%+v %v", l, err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.PruneAlerts(ctx, tx, model.Now()+1000) })
	if l, err := s.ListAlertSends(ctx, s.Read(), AlertFilter{}); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}

// The sealed address goes with the secrets when the key is lost, and with the channel.
func TestAlertSecrets(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := channel(t, s, nil)
	write(t, s, func(tx *sql.Tx) error {
		return s.SetAlertSecret(ctx, tx, id, []byte("sealed"), "https://hooks.example/…abcd", true)
	})
	if b, err := s.AlertSecret(ctx, s.Read(), id); err != nil || string(b) != "sealed" {
		t.Fatalf("%q %v", b, err)
	}
	if c, _ := s.GetAlertChannel(ctx, s.Read(), id); !c.HasSecret || c.AddressHint != "https://hooks.example/…abcd" {
		t.Fatalf("%+v", c)
	}
	write(t, s, func(tx *sql.Tx) error {
		creds, channels, _, err := s.ForgetSecrets(ctx, tx)
		if creds != 0 || channels != 1 {
			t.Errorf("%d credentials and %d channels", creds, channels)
		}
		return err
	})
	if c, _ := s.GetAlertChannel(ctx, s.Read(), id); c.HasSecret || c.AddressHint != "" {
		t.Fatalf("%+v", c)
	}
	if b, err := s.AlertSecret(ctx, s.Read(), id); err != nil || len(b) != 0 {
		t.Fatalf("%q %v", b, err)
	}
}
