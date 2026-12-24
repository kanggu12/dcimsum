package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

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
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateAlertChannel(context.Background(), tx, &in, false)
		return
	})
	return id
}

// due settles what happened and gives what a channel is to be told at a time.
func due(t *testing.T, s *Store, id int64, at model.Millis) *AlertNews {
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
	news, err := s.AlertsDue(ctx, s.Read(), c, at)
	if err != nil {
		t.Fatal(err)
	}
	return news
}

// tell queues what is due for a channel and says what it was, as "+code" for a new one, "=code" for one told
// again, "-code" for its end and "!code" for who knows of it.
func tell(t *testing.T, s *Store, id int64, at model.Millis) []string {
	t.Helper()
	out, _ := toldBy(t, s, id, at)
	return out
}

// toldBy is tell with the message's id.
func toldBy(t *testing.T, s *Store, id int64, at model.Millis) ([]string, int64) {
	t.Helper()
	news := due(t, s, id, at)
	out := []string{}
	for _, i := range news.Opened {
		out = append(out, "+"+i.DeviceName+" "+i.Code+" "+i.Level)
	}
	for _, i := range news.Again {
		out = append(out, "="+i.DeviceName+" "+i.Code)
	}
	for _, i := range news.Ended {
		out = append(out, "-"+i.DeviceName+" "+i.Code)
	}
	for _, i := range news.Acked {
		out = append(out, "!"+i.DeviceName+" "+i.Code+" "+i.AckedBy)
	}
	var send int64
	if len(out) > 0 {
		write(t, s, func(tx *sql.Tx) (err error) {
			send, err = s.QueueAlert(context.Background(), tx, &AlertMessage{Content: model.RawJSON("{}"),
				AlertSend: model.AlertSend{ChannelID: id, Kind: "issues", Key: "k", Title: "t"}}, news)
			return err
		})
	}
	return out, send
}

// went says how a message went.
func went(t *testing.T, s *Store, send int64, r AlertResult) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error { return s.EndAlert(context.Background(), tx, send, r, model.Now()) })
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
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateAlertChannel(ctx, tx, &f, false); return err })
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

// In a quiet time nothing is told. After it, what began in it and is still wrong is, once, and the end of what
// was told before. What was told before and is as it was is not told again.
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
	wants(t, tell(t, s, id, now+hour+1), "+during filesystem critical", "-mended filesystem")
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
			n, err = s.QueueAlert(ctx, tx, &AlertMessage{Content: model.RawJSON(`{"a":1}`), AlertSend: model.AlertSend{ChannelID: ch, Kind: "issues", Key: key, Title: key}}, &AlertNews{})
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
		return s.UpdateAlertChannel(ctx, tx, id, 1, &model.AlertChannelFields{Name: "ops", Kind: "webhook"}, false)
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
		return s.UpdateAlertChannel(ctx, tx, id, 2, &model.AlertChannelFields{Name: "ops", Kind: "slack"}, false)
	})
	if !errors.As(err, &fe) || fe.Field != "kind" {
		t.Fatalf("%v", err)
	}

	if l, err := s.ListAlertSends(ctx, s.Read(), AlertFilter{ChannelID: id, State: "failed", Limit: 1}); err != nil || len(l) != 1 || l[0].ID != fresh {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := s.Prune(ctx, Ends{Alerts: model.Now() + 1000}); err != nil {
		t.Fatal(err)
	}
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
		n, err := s.ForgetSecrets(ctx, tx)
		if n != (Forgotten{Channels: 1}) {
			t.Errorf("forgotten: %+v", n)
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

// A message that is given up told nobody: once the channel works again it tells what is wrong then, and says
// nothing of the end of what it was never told of. An end that did not arrive is told again.
func TestAlertsThatDidNotArrive(t *testing.T) {
	s := open(t)
	_, runA := watched(t, s, "stays")
	_, runB := watched(t, s, "ends")
	id := channel(t, s, nil)
	runA("ssh", "full", "ok", "", filled(90))
	runB("ssh", "full", "ok", "", filled(90))
	what, first := toldBy(t, s, id, model.Now())
	wants(t, what, "+ends filesystem warning", "+stays filesystem warning")
	gone := AlertResult{Error: "status", Status: 404}
	went(t, s, first, gone)
	get := func() *model.AlertChannel {
		t.Helper()
		c, err := s.GetAlertChannel(context.Background(), s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if get().FailedAt == nil {
		t.Fatal("nothing says that the channel does not work")
	}
	runB("ssh", "full", "ok", "", filled(10))
	what, second := toldBy(t, s, id, model.Now())
	wants(t, what, "+stays filesystem warning")
	went(t, s, second, AlertResult{Status: 200})
	if get().FailedAt != nil {
		t.Fatal("it works, and says that it does not")
	}
	// A repeat, a fault that got worse and an end that are lost come once more.
	runA("ssh", "full", "ok", "", filled(99))
	what, third := toldBy(t, s, id, model.Now())
	wants(t, what, "+stays filesystem critical")
	went(t, s, third, gone)
	what, fourth := toldBy(t, s, id, model.Now())
	wants(t, what, "+stays filesystem critical")
	went(t, s, fourth, AlertResult{Status: 200})
	runA("ssh", "full", "ok", "", filled(10))
	what, fifth := toldBy(t, s, id, model.Now())
	wants(t, what, "-stays filesystem")
	wants(t, tell(t, s, id, model.Now()))
	went(t, s, fifth, gone)
	what, sixth := toldBy(t, s, id, model.Now())
	wants(t, what, "-stays filesystem")
	went(t, s, sixth, AlertResult{Status: 200})
	wants(t, tell(t, s, id, model.Now()))
	// Sent once more by hand, a lost one is told by that.
	runA("ssh", "full", "ok", "", filled(90))
	_, seventh := toldBy(t, s, id, model.Now())
	went(t, s, seventh, gone)
	var again int64
	write(t, s, func(tx *sql.Tx) (err error) {
		again, err = s.ResendAlert(context.Background(), tx, seventh, "n", "someone")
		return
	})
	went(t, s, again, AlertResult{Status: 200})
	wants(t, tell(t, s, id, model.Now()))
}

// Turned off with a message on its way, a channel tells of what is wrong when it is turned on again.
func TestAlertsOfAChannelTurnedOff(t *testing.T) {
	s := open(t)
	_, run := watched(t, s, "node-1")
	id := channel(t, s, nil)
	run("ssh", "full", "ok", "", filled(90))
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem warning")
	turn := func(version int64, on bool) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			return s.UpdateAlertChannel(context.Background(), tx, id, version, &model.AlertChannelFields{Name: "ops", Kind: "webhook", Enabled: on, TellEnded: true}, false)
		})
	}
	turn(1, false)
	wants(t, tell(t, s, id, model.Now()))
	turn(2, true)
	wants(t, tell(t, s, id, model.Now()), "+node-1 filesystem warning")
}

// What a channel is for, by what the fault is of, and what it leaves out.
func TestAlertConditions(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var gpuRole, site, room, other, rack, own, lent int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if gpuRole, err = s.CreateRole(ctx, tx, &model.DeviceRoleInput{Name: "GPU node"}); err != nil {
			return err
		}
		if site, err = s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"}); err != nil {
			return err
		}
		if room, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 10000, DepthMM: 10000, TileMM: 600}); err != nil {
			return err
		}
		if other, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 10000, DepthMM: 10000, TileMM: 600}); err != nil {
			return err
		}
		// A rack of one team, with a device in no rack that is of another.
		if own, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: "Research"}}); err != nil {
			return err
		}
		if lent, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: "Web"}}); err != nil {
			return err
		}
		if rack, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A01", Owner: model.Owner{TeamID: &own}, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{"front"}}); err != nil {
			return err
		}
		g, w := device("gpu01"), device("web01")
		g.RoleID, g.Tags, g.RackID = &gpuRole, model.Tags{"ml", "prod"}, &rack
		w.Kind, w.TeamID = "switch", &lent
		one, err := s.CreateDevice(ctx, tx, &g, false)
		if err != nil {
			return err
		}
		two, err := s.CreateDevice(ctx, tx, &w, false)
		if err != nil {
			return err
		}
		for _, q := range []string{
			"INSERT INTO issues (device_id, code, subject, level, opened_at) VALUES (" + itoa(int(one)) + ", 'gpu_ecc', 'GPU 1', 'critical', 1)",
			"INSERT INTO issues (device_id, code, subject, level, opened_at) VALUES (" + itoa(int(two)) + ", 'link', 'e1', 'warning', 1)",
			"INSERT INTO issues (rack_id, code, subject, level, opened_at) VALUES (" + itoa(int(rack)) + ", 'rack.power_over', '', 'warning', 1)",
			"INSERT INTO issues (room_id, code, subject, level, opened_at) VALUES (" + itoa(int(other)) + ", 'spare.low', 'fan', 'warning', 1)",
			"INSERT INTO issues (code, subject, level, opened_at) VALUES ('backup.failed', '', 'warning', 1)",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	const all = "backup.failed gpu_ecc link rack.power_over spare.low"
	n := 0
	for name, c := range map[string]struct {
		with func(*model.AlertChannelFields)
		want string
	}{
		"everything":            {nil, all},
		"a group":               {func(f *model.AlertChannelFields) { f.Groups = model.Tags{"hardware"} }, "gpu_ecc"},
		"a group and a kind":    {func(f *model.AlertChannelFields) { f.Groups, f.Codes = model.Tags{"hardware"}, model.Tags{"link"} }, "gpu_ecc link"},
		"all but a group":       {func(f *model.AlertChannelFields) { f.Except.Groups = []string{"dcimsum", "power"} }, "gpu_ecc link spare.low"},
		"all but a kind":        {func(f *model.AlertChannelFields) { f.Except.Codes = []string{"link"} }, "backup.failed gpu_ecc rack.power_over spare.low"},
		"a room":                {func(f *model.AlertChannelFields) { f.RoomIDs = []int64{room} }, "gpu_ecc rack.power_over"},
		"all but a room":        {func(f *model.AlertChannelFields) { f.Except.RoomIDs = []int64{room} }, "backup.failed link spare.low"},
		"a rack":                {func(f *model.AlertChannelFields) { f.Only.RackIDs = []int64{rack} }, "gpu_ecc rack.power_over"},
		"all but a rack":        {func(f *model.AlertChannelFields) { f.Except.RackIDs = []int64{rack} }, "backup.failed link spare.low"},
		"a role":                {func(f *model.AlertChannelFields) { f.Only.RoleIDs = []int64{gpuRole} }, "gpu_ecc"},
		"all but a role":        {func(f *model.AlertChannelFields) { f.Except.RoleIDs = []int64{gpuRole} }, "backup.failed link rack.power_over spare.low"},
		"a team, by its rack":   {func(f *model.AlertChannelFields) { f.Only.TeamIDs = []int64{own} }, "gpu_ecc rack.power_over"},
		"all but a team":        {func(f *model.AlertChannelFields) { f.Except.TeamIDs = []int64{lent} }, "backup.failed gpu_ecc rack.power_over spare.low"},
		"a tag, and a rack's":   {func(f *model.AlertChannelFields) { f.Only.Tags = []string{"front", "ml"} }, "gpu_ecc rack.power_over"},
		"all but a tag":         {func(f *model.AlertChannelFields) { f.Except.Tags = []string{"prod"} }, "backup.failed link rack.power_over spare.low"},
		"a kind of device":      {func(f *model.AlertChannelFields) { f.Only.Kinds = []string{"switch"} }, "link"},
		"all but one":           {func(f *model.AlertChannelFields) { f.Except.Kinds = []string{"server", "switch"} }, "backup.failed rack.power_over spare.low"},
		"names, in either case": {func(f *model.AlertChannelFields) { f.Only.Names = []string{"GPU*"} }, "gpu_ecc"},
		"names of racks":        {func(f *model.AlertChannelFields) { f.Only.Names = []string{"a0*", "*01"} }, "gpu_ecc link rack.power_over"},
		"no names of a kind":    {func(f *model.AlertChannelFields) { f.Except.Names = []string{"web*"} }, "backup.failed gpu_ecc rack.power_over spare.low"},
		"a name is no pattern":  {func(f *model.AlertChannelFields) { f.Only.Names = []string{"gpu_1", "%"} }, ""},
		"both have to hold":     {func(f *model.AlertChannelFields) { f.Only.Kinds, f.Only.Tags = []string{"server"}, []string{"front"} }, ""},
		"what others pass on":   {func(f *model.AlertChannelFields) { f.PassedOnly = true }, ""},
	} {
		n++
		id := channel(t, s, func(f *model.AlertChannelFields) {
			if f.Name = "ch" + itoa(n); c.with != nil {
				c.with(f)
			}
		})
		var got []string
		for _, i := range due(t, s, id, model.Now()).Opened {
			got = append(got, i.Code)
		}
		slices.Sort(got)
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: told of %q, want %q", name, g, c.want)
		}
	}
}

// A fault that is still there is told again, those that would follow before long with it, until someone says
// they know, which is told as well.
func TestAlertsToldAgain(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const hour = 3_600_000
	_, runA := watched(t, s, "first")
	_, runB := watched(t, s, "second")
	id := channel(t, s, func(f *model.AlertChannelFields) { f.RepeatHours, f.TellAcked = 4, true })
	quietly := channel(t, s, func(f *model.AlertChannelFields) { f.Name = "once" })
	runA("ssh", "full", "ok", "", filled(90))
	now := model.Now()
	wants(t, tell(t, s, id, now), "+first filesystem warning")
	wants(t, tell(t, s, quietly, now), "+first filesystem warning")
	runB("ssh", "full", "ok", "", filled(99))
	now = model.Now()
	wants(t, tell(t, s, id, now), "+second filesystem critical")
	wants(t, tell(t, s, id, now+3*hour))
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE alert_told SET told_at = told_at + 3600000 WHERE level = 'critical'")
		return err
	})
	wants(t, tell(t, s, id, now+4*hour+1000), "=second filesystem", "=first filesystem")
	wants(t, tell(t, s, quietly, now+4*hour+1000), "+second filesystem critical")
	wants(t, tell(t, s, quietly, now+99*hour))
	list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Q: "first"})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.AckIssue(ctx, tx, list[0].ID, true, "alice", "") })
	wants(t, tell(t, s, id, model.Now()), "!first filesystem alice")
	wants(t, tell(t, s, id, model.Now()))
	wants(t, tell(t, s, quietly, model.Now()))
	wants(t, tell(t, s, id, now+30*hour), "=second filesystem")
}

// A fault that nobody has said they know of goes on to another channel, whatever that one's own conditions are.
func TestAlertsPassedOn(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const minute = 60_000
	_, runA := watched(t, s, "seen")
	_, runB := watched(t, s, "missed")
	boss := channel(t, s, func(f *model.AlertChannelFields) { f.Name, f.PassedOnly = "boss", true })
	id := channel(t, s, func(f *model.AlertChannelFields) { f.PassTo, f.PassAfterMinutes = &boss, 30 })
	runA("ssh", "full", "ok", "", filled(90))
	runB("ssh", "full", "ok", "", filled(90))
	now := model.Now()
	what, send := toldBy(t, s, id, now)
	wants(t, what, "+missed filesystem warning", "+seen filesystem warning")
	// That it did not arrive is no reason not to pass it on.
	went(t, s, send, AlertResult{Error: "status", Status: 404})
	list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Q: "seen"})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.AckIssue(ctx, tx, list[0].ID, true, "alice", "") })
	wants(t, tell(t, s, boss, now+29*minute))
	if v := due(t, s, boss, now+31*minute).Via; len(v) != 1 {
		t.Fatalf("passed on by %v", v)
	}
	wants(t, tell(t, s, boss, now+31*minute), "+missed filesystem warning")
	wants(t, tell(t, s, boss, now+99*minute))
	// The one that somebody knew of gets worse: there is as much time for that as there was for the first of it.
	runA("ssh", "full", "ok", "", filled(99))
	wants(t, tell(t, s, id, now+99*minute), "+seen filesystem critical", "+missed filesystem warning")
	now = model.Now()
	wants(t, tell(t, s, boss, now+29*minute))
	wants(t, tell(t, s, boss, now+31*minute), "+seen filesystem critical")
	runB("ssh", "full", "ok", "", filled(10))
	wants(t, tell(t, s, boss, now+99*minute), "-missed filesystem")
	// The channel it goes to is deleted: the other one stays, and passes on to nobody.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteAlertChannel(ctx, tx, boss, 1) })
	if c, err := s.GetAlertChannel(ctx, s.Read(), id); err != nil || c.PassTo != nil || c.PassAfterMinutes != 0 {
		t.Fatalf("%+v %v", c, err)
	}
}

// Outside of its hours a channel tells of nothing or of what is critical, and of the rest when they begin.
func TestAlertHours(t *testing.T) {
	s := open(t)
	_, run := watched(t, s, "node-1")
	_, runB := watched(t, s, "node-2")
	write(t, s, func(tx *sql.Tx) error {
		return s.SetSetting(context.Background(), tx, "install.timezone", `"Asia/Seoul"`, "")
	})
	days := model.AlertHours{Days: []int64{1, 2, 3, 4, 5}, From: "09:00", To: "18:00"}
	work := channel(t, s, func(f *model.AlertChannelFields) { f.Name, f.Hours = "work", days })
	days.Outside = "critical"
	night := channel(t, s, func(f *model.AlertChannelFields) { f.Name, f.Hours = "night", days })
	run("ssh", "full", "ok", "", filled(90))
	runB("ssh", "full", "ok", "", filled(99))
	at := func(day, clock string) model.Millis {
		v, err := time.Parse(time.RFC3339, day+"T"+clock+":00+09:00")
		if err != nil {
			t.Fatal(err)
		}
		return model.Millis(v.UnixMilli())
	}
	// 2099-01-02 is a Friday.
	wants(t, tell(t, s, work, at("2099-01-02", "18:00")))
	wants(t, tell(t, s, work, at("2099-01-03", "12:00")))
	wants(t, tell(t, s, night, at("2099-01-03", "12:00")), "+node-2 filesystem critical")
	wants(t, tell(t, s, night, at("2099-01-05", "09:00")), "+node-1 filesystem warning")
	wants(t, tell(t, s, work, at("2099-01-05", "08:59")))
	wants(t, tell(t, s, work, at("2099-01-05", "09:00")), "+node-2 filesystem critical", "+node-1 filesystem warning")
	run("ssh", "full", "ok", "", filled(1))
	runB("ssh", "full", "ok", "", filled(1))
	wants(t, tell(t, s, night, at("2099-01-05", "20:00")), "-node-2 filesystem")
	wants(t, tell(t, s, night, at("2099-01-06", "09:00")), "-node-1 filesystem")
	over := model.AlertHours{Days: []int64{5}, From: "22:00", To: "06:00"}
	for clock, on := range map[string]bool{"2099-01-02 21:59": false, "2099-01-02 22:00": true, "2099-01-03 05:59": true, "2099-01-03 06:00": false, "2099-01-03 22:30": false} {
		v, _ := time.Parse("2006-01-02 15:04", clock)
		if over.On(v) != on {
			t.Errorf("past midnight, %s: %v", clock, !on)
		}
	}
}

// That someone knows of a warning waits for the hours too, over a weekend.
func TestAcksInHours(t *testing.T) {
	s := open(t)
	_, run := watched(t, s, "node-1")
	id := channel(t, s, func(f *model.AlertChannelFields) {
		f.Hours, f.TellAcked = model.AlertHours{Days: []int64{1, 2, 3, 4, 5}, From: "09:00", To: "18:00", Outside: "critical"}, true
	})
	run("ssh", "full", "ok", "", filled(90))
	// 2099-01-02 is a Friday.
	at := func(day, hour int) model.Millis {
		return model.Millis(time.Date(2099, 1, day, hour, 0, 0, 0, time.UTC).UnixMilli())
	}
	wants(t, tell(t, s, id, at(2, 10)), "+node-1 filesystem warning")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE issues SET acked_at = ?, acked_by = 'alice'", at(2, 19))
		return err
	})
	wants(t, tell(t, s, id, at(2, 20)))
	wants(t, tell(t, s, id, at(5, 9)), "!node-1 filesystem alice")
}

// A quiet time may be for several things, and with all of them deleted it is for nothing. One that comes every
// week is followed by the next one.
func TestQuietTimesOfManyAndEveryWeek(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, runA := watched(t, s, "a")
	b, runB := watched(t, s, "b")
	_, runC := watched(t, s, "c")
	id := channel(t, s, nil)
	now := model.Now()
	const hour = 3_600_000
	var quiet int64
	write(t, s, func(tx *sql.Tx) (err error) {
		quiet, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{DeviceIDs: []int64{b, a, a}, EndsAt: now + hour, Reason: "new disks"}, "someone")
		return
	})
	q, err := s.GetQuietTime(ctx, s.Read(), quiet)
	if err != nil || q.Scope != "many" || q.Name != "a, b" || len(q.Targets) != 2 || !slices.Equal(q.DeviceIDs, []int64{a, b}) {
		t.Fatalf("%+v %v", q, err)
	}
	for _, run := range []func(string, string, string, string, map[string]any){runA, runB, runC} {
		run("ssh", "full", "ok", "", filled(90))
	}
	wants(t, tell(t, s, id, model.Now()), "+c filesystem warning")
	if l, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{DeviceID: b}); err != nil || len(l) != 1 {
		t.Fatalf("%v %v", l, err)
	}
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM quiet_targets"); return err })
	wants(t, tell(t, s, id, model.Now()), "+a filesystem warning", "+b filesystem warning")
	// One in a list is that one.
	write(t, s, func(tx *sql.Tx) (err error) {
		quiet, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{DeviceIDs: []int64{a}, EndsAt: now + hour}, "")
		return
	})
	if q, err := s.GetQuietTime(ctx, s.Read(), quiet); err != nil || q.Scope != "device" || q.Name != "a" {
		t.Fatalf("%+v %v", q, err)
	}

	write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "install.timezone", `"America/New_York"`, "") })
	zone, _ := time.LoadLocation("America/New_York")
	at := func(s string) model.Millis {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return model.Millis(v.UnixMilli())
	}
	// Tuesday and Thursday at two in the morning. The clocks there are set forward on 8 March 2099, a Sunday.
	days := []int64{2, 4}
	at2 := func(long time.Duration) model.Weekly {
		return model.Weekly{Clock: 2 * 3600, Lasts: long.Milliseconds()}
	}
	from, to := nextQuiet(at("2099-03-05 02:00"), at2(90*time.Minute), days, zone, at("2099-03-05 03:30"), false)
	if from != at("2099-03-10 02:00") || to != at("2099-03-10 03:30") {
		t.Fatalf("next: %s to %s", from.Time().In(zone), to.Time().In(zone))
	}
	if from, _ := nextQuiet(at("2099-03-02 02:00"), at2(time.Hour), days, zone, at("2099-03-01 00:00"), true); from != at("2099-03-03 02:00") {
		t.Fatalf("begun on a Monday: %s", from.Time().In(zone))
	}
	write(t, s, func(tx *sql.Tx) (err error) {
		quiet, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{DeviceIDs: []int64{a, b}, StartsAt: at("2099-03-02 02:00"), EndsAt: at("2099-03-02 03:00"), Weekdays: days, Reason: "reboots"}, "someone")
		return
	})
	write(t, s, func(tx *sql.Tx) error {
		n, err := s.RollQuietTimes(ctx, tx, at("2099-03-03 03:00"))
		if n != 1 {
			t.Errorf("%d went on to the next week", n)
		}
		return err
	})
	was, err := s.GetQuietTime(ctx, s.Read(), quiet)
	if err != nil || len(was.Weekdays) != 0 || was.StartsAt != at("2099-03-03 02:00") {
		t.Fatalf("%+v %v", was, err)
	}
	next, err := s.GetQuietTime(ctx, s.Read(), quiet+1)
	if err != nil || next.StartsAt != at("2099-03-05 02:00") || next.Name != "a, b" || next.Reason != "reboots" || next.By != "someone" || len(next.Weekdays) != 2 {
		t.Fatalf("%+v %v", next, err)
	}

	// Sundays at half past two, which 8 March does not have: an hour later on that day, and only on that day.
	// Ended early in the week after, it is as long as before in the one that follows, also with its reason changed.
	last := func() *model.QuietTime {
		list, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{})
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(list, func(a, b model.QuietTime) int { return int(a.ID - b.ID) })
		return &list[len(list)-1]
	}
	write(t, s, func(tx *sql.Tx) (err error) {
		_, err = s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{DeviceIDs: []int64{a}, StartsAt: at("2099-03-01 02:30"), EndsAt: at("2099-03-01 05:30"), Weekdays: []int64{7}}, "someone")
		return
	})
	for _, c := range []struct{ now, start string }{{"2099-03-01 05:30", "2099-03-08 03:30"}, {"2099-03-08 07:00", "2099-03-15 02:30"}, {"2099-03-15 03:00", "2099-03-22 02:30"}} {
		write(t, s, func(tx *sql.Tx) error {
			v := last()
			v.Reason = "patches"
			if err := s.UpdateQuietTime(ctx, tx, v.ID, v.Version, &v.QuietTimeInput); err != nil {
				return err
			}
			// Over at the time given, which for the last one is before its end.
			if _, err := tx.Exec("UPDATE quiet_times SET ends_at = ? WHERE id = ? AND ends_at > ?", at(c.now), v.ID, at(c.now)); err != nil {
				return err
			}
			_, err := s.RollQuietTimes(ctx, tx, at(c.now))
			return err
		})
		if v := last(); v.StartsAt != at(c.start) || v.EndsAt-v.StartsAt != 3*hour || v.Reason != "patches" {
			t.Errorf("after %s: %s, %d minutes, %q", c.now, v.StartsAt.Time().In(zone), (v.EndsAt-v.StartsAt)/60_000, v.Reason)
		}
	}
	// Ended by a change of its end to now, as the other one is.
	now = model.Now()
	write(t, s, func(tx *sql.Tx) error {
		id, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{StartsAt: now - hour, EndsAt: now + 2*hour, Weekdays: []int64{1, 2, 3, 4, 5, 6, 7}}, "")
		if err != nil {
			return err
		}
		v, err := s.GetQuietTime(ctx, tx, id)
		if err != nil {
			return err
		}
		v.EndsAt = model.Now()
		if err := s.UpdateQuietTime(ctx, tx, id, v.Version, &v.QuietTimeInput); err != nil {
			return err
		}
		_, err = s.RollQuietTimes(ctx, tx, model.Now()+1)
		return err
	})
	if v := last(); v.StartsAt <= now || v.EndsAt-v.StartsAt != 3*hour {
		t.Errorf("after it was ended by a change: %s, %d minutes", v.StartsAt.Time().In(zone), (v.EndsAt-v.StartsAt)/60_000)
	}
}

// One that comes every week goes on at the times it is shown at when the installation's time zone is changed, and is
// as long in every week as the clock said in the night in which it was made.
func TestWeeklyInAnotherZone(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const hour = 3_600_000
	set := func(zone string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "install.timezone", `"`+zone+`"`, "") })
	}
	utc := func(day, h, m int) model.Millis {
		return model.Millis(time.Date(2099, 3, day, h, m, 0, 0, time.UTC).UnixMilli())
	}
	last := func() model.QuietTime {
		t.Helper()
		list, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{})
		if err != nil || len(list) == 0 {
			t.Fatal(list, err)
		}
		slices.SortFunc(list, func(a, b model.QuietTime) int { return int(b.ID - a.ID) })
		return list[0]
	}
	roll := func(at model.Millis) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { _, err := s.RollQuietTimes(ctx, tx, at); return err })
	}
	// 2 March 2099 is a Monday. At 18:20 in UTC it is 03:20 of the day after in Seoul.
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{StartsAt: utc(2, 18, 20), EndsAt: utc(2, 20, 20), Weekdays: []int64{1, 7}}, "")
		return err
	})
	set("Asia/Seoul")
	if v := last(); v.StartsAt != utc(2, 18, 20) || !slices.Equal([]int64(v.Weekdays), []int64{1, 2}) {
		t.Fatalf("moved to Seoul: %s on %v", v.StartsAt.Time().UTC(), v.Weekdays)
	}
	for _, day := range []int{8, 9, 15} {
		roll(last().EndsAt)
		if v := last(); v.StartsAt != utc(day, 18, 20) || v.EndsAt-v.StartsAt != 2*hour {
			t.Errorf("after the move: %s, want the %dth", v.StartsAt.Time().UTC(), day)
		}
	}
	// The clocks in Berlin are set back on 25 October 2099, in the night of a window from eleven to three.
	set("Europe/Berlin")
	zone, _ := time.LoadLocation("Europe/Berlin")
	at := func(month time.Month, day, h int) model.Millis {
		return model.Millis(time.Date(2099, month, day, h, 0, 0, 0, zone).UnixMilli())
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{StartsAt: at(10, 24, 23), EndsAt: at(10, 25, 3), Weekdays: []int64{6}}, "")
		return err
	})
	if v := last(); v.EndsAt-v.StartsAt != 5*hour {
		t.Errorf("in the night itself: %d hours", (v.EndsAt-v.StartsAt)/hour)
	}
	roll(at(10, 25, 3))
	if v := last(); v.StartsAt != at(10, 31, 23) || v.EndsAt != at(11, 1, 3) {
		t.Errorf("a week later: %s to %s", v.StartsAt.Time().In(zone), v.EndsAt.Time().In(zone))
	}
}
