package api

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// alerting gives the server of a test an engine that may send to this host, where the test's own
// receiver is. start also runs its queue.
func (e *env) alerting(start bool) *alerts.Engine {
	en := alerts.New(alerts.Options{Store: e.st, Vault: e.srv.vault, Settings: e.srv.settings, Log: slog.New(slog.DiscardHandler),
		Sender: &alerts.Sender{Version: "test", ThisHost: true}, Changed: func(id int64) { e.srv.events.Changed("alert_send", id) }})
	e.srv.alerts = en
	if start {
		en.Start(context.Background())
		e.t.Cleanup(en.Stop)
	}
	return en
}

// An address and a secret go in and are not in anything that comes out again.
func TestAlertChannels(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const secret = "B0SECRET/verysecretpart"
	in := map[string]any{"name": "ops", "kind": "slack", "enabled": true, "tell_ended": true, "address": "https://hooks.example/services/T0/" + secret}
	made := a.do("POST", "/alert-channels", in).want(t, 201)
	if made.body["address_hint"] != "https://hooks.example/…part" || made.body["level"] != "warning" || made.body["language"] != "en" || made.body["has_secret"] != false {
		t.Fatalf("%s", made.raw)
	}
	path := fmt.Sprintf("/alert-channels/%v", made.body["id"])
	a.do("POST", "/alert-channels", in).want(t, 409, "taken")
	// A change without the address keeps it; one with it is said in the audit log, without it.
	delete(in, "address")
	in["level"] = "critical"
	got := a.do("PUT", path, in, "If-Match", `"1"`).want(t, 200)
	if got.body["address_hint"] != "https://hooks.example/…part" || got.body["level"] != "critical" {
		t.Fatalf("%s", got.raw)
	}
	a.do("PUT", path, in, "If-Match", `"1"`).want(t, 409, "version_conflict")
	in["address"] = "https://chat.example/hooks/" + secret
	a.do("PUT", path, in, "If-Match", `"2"`).want(t, 200)
	for _, p := range []string{path, "/alert-channels", "/alert-sends", "/audit", "/audit/3", "/audit/4", "/audit/5", "/audit/6"} {
		if r := a.do("GET", p, nil); strings.Contains(string(r.raw), "SECRET") || strings.Contains(string(r.raw), "/T0/") {
			t.Errorf("%s gives the address away: %s", p, r.raw)
		}
	}

	for field, change := range map[string]map[string]any{
		"address":       {"address": "http://127.0.0.1:9000/x"},
		"codes":         {"codes": []string{"nonsense"}},
		"room_ids":      {"room_ids": []int{77}},
		"mail_from":     {"kind": "email", "mail_host": "mail.example", "mail_from": "nobody", "mail_to": []string{"a@example.com"}},
		"mail_host":     {"kind": "email", "mail_host": "localhost", "mail_from": "a@example.com", "mail_to": []string{"a@example.com"}},
		"mail_security": {"kind": "email", "mail_host": "mail.example", "mail_security": "none", "mail_user": "u", "secret": "p", "mail_from": "a@example.com", "mail_to": []string{"a@example.com"}},
		"secret":        {"kind": "email", "mail_host": "mail.example", "mail_user": "u", "mail_from": "a@example.com", "mail_to": []string{"a@example.com"}},
	} {
		body := map[string]any{"name": "bad " + field, "kind": "webhook", "enabled": true, "tell_ended": false, "address": "https://hooks.example/x"}
		for k, v := range change {
			body[k] = v
		}
		r := a.do("POST", "/alert-channels", body).want(t, 422)
		if f, _ := r.body["fields"].([]any); len(f) != 1 || f[0].(map[string]any)["field"] != field {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
	a.do("POST", "/alert-channels", map[string]any{"name": "none", "kind": "teams", "enabled": true, "tell_ended": false}).want(t, 422, "required")

	// Channels are changed by admins alone, and what the audit log says about them is theirs. An operator reads what
	// each tells of, and not where it goes.
	o := e.user(a, "op", "operator")
	for _, r := range []reply{o.do("POST", path+"/test", nil), o.do("POST", "/alert-channels/preview", map[string]any{"name": "x", "kind": "slack", "enabled": true, "tell_ended": true}), o.do("DELETE", path, nil, "If-Match", `"3"`)} {
		r.want(t, 403)
	}
	for _, r := range []reply{o.do("GET", "/alert-channels", nil), o.do("GET", path, nil)} {
		if r.want(t, 200); !strings.Contains(string(r.raw), `"level":"critical"`) || strings.Contains(string(r.raw), "chat.example") || strings.Contains(string(r.raw), "hooks.") {
			t.Errorf("an operator reads %s", r.raw)
		}
	}
	o.do("GET", "/alert-sends", nil).want(t, 200)
	look := e.user(a, "look", "viewer")
	look.do("GET", "/alert-channels", nil).want(t, 403)
	if r := o.do("GET", "/audit", nil).want(t, 200); strings.Contains(string(r.raw), "alert_channel") {
		t.Errorf("an operator reads of the channels: %s", r.raw)
	}
	// Without an engine, as in --no-collect without one, nothing pretends to be sent.
	a.do("POST", path+"/test", nil).want(t, 409, "not_running")
	a.do("DELETE", path, nil, "If-Match", `"3"`).want(t, 204)
}

// The password for a mail server does not follow the channel to another one.
func TestMailPasswordStaysWithItsServer(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	in := map[string]any{"name": "mail", "kind": "email", "enabled": true, "tell_ended": true, "mail_host": "mail.example", "mail_user": "dcim", "secret": "open sesame",
		"mail_from": "dcim@example.com", "mail_to": []string{"ops@example.com"}}
	made := a.do("POST", "/alert-channels", in).want(t, 201)
	if made.body["has_secret"] != true || made.body["mail_security"] != "starttls" {
		t.Fatalf("%s", made.raw)
	}
	path := fmt.Sprintf("/alert-channels/%v", made.body["id"])
	delete(in, "secret")
	in["mail_to"] = []string{"ops@example.com", "night@example.com"}
	if got := a.do("PUT", path, in, "If-Match", `"1"`).want(t, 200); got.body["has_secret"] != true {
		t.Fatalf("%s", got.raw)
	}
	in["mail_host"] = "elsewhere.example"
	a.do("PUT", path, in, "If-Match", `"2"`).want(t, 422, "required")
	// Nothing of the refused change was kept.
	if got := a.do("GET", path, nil).want(t, 200); got.body["mail_host"] != "mail.example" || got.body["has_secret"] != true {
		t.Fatalf("%s", got.raw)
	}
	delete(in, "mail_user")
	if got := a.do("PUT", path, in, "If-Match", `"2"`).want(t, 200); got.body["has_secret"] != false {
		t.Fatalf("a password for nobody was kept: %s", got.raw)
	}
}

// A test says at once how it went; the log has it, and a message can be sent again.
func TestAlertTestAndResend(t *testing.T) {
	var answer atomic.Int64
	answer.Store(200)
	var got atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Add(1)
		w.WriteHeader(int(answer.Load()))
	}))
	defer ts.Close()
	e := newEnv(t)
	a := e.setup()
	e.alerting(false)
	made := a.do("POST", "/alert-channels", map[string]any{"name": "ops", "kind": "webhook", "enabled": true, "tell_ended": true, "address": ts.URL + "/in", "secret": "s"}).want(t, 201)
	path := fmt.Sprintf("/alert-channels/%v", made.body["id"])
	first := a.do("POST", path+"/test", nil).want(t, 200).body
	if first["state"] != "sent" || first["status"] != 200.0 || first["created_by"] != "admin" || first["title"] != "Test alert" {
		t.Fatalf("%v", first)
	}
	answer.Store(404)
	second := a.do("POST", path+"/test", nil).want(t, 200).body
	if second["state"] != "failed" || second["error"] != "status" || second["status"] != 404.0 {
		t.Fatalf("%v", second)
	}
	if c := a.do("GET", path, nil).want(t, 200).body; c["last_error"] != "status" || c["last_sent_at"] == nil {
		t.Fatalf("%v", c)
	}
	list := a.do("GET", "/alert-sends?state=failed", nil).want(t, 200).body
	if list["total"] != 1.0 {
		t.Fatalf("%v", list)
	}
	one := a.do("GET", fmt.Sprintf("/alert-sends/%v", second["id"]), nil).want(t, 200).body
	if m, _ := one["message"].(map[string]any); m["event"] != "test" || m["site"] != "Lab" {
		t.Fatalf("%v", one)
	}
	a.do("POST", "/alert-channels/999/test", nil).want(t, 404)
	resend := fmt.Sprintf("/alert-sends/%v/resend", second["id"])
	// A server whose queue stands still does not take what it would not send.
	a.do("POST", resend, nil).want(t, 409, "not_running")
	e.alerting(true)
	answer.Store(200)
	before := got.Load()
	again := a.do("POST", resend, nil).want(t, 202).body
	if again["resend_of"] != second["id"] || again["key"] != second["key"] {
		t.Fatalf("%v", again)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if s := a.do("GET", fmt.Sprintf("/alert-sends/%v", again["id"]), nil).body; s["state"] == "sent" {
			break
		} else if time.Now().After(end) {
			t.Fatalf("not sent: %v", s)
		}
	}
	if got.Load() != before+1 {
		t.Fatalf("sent %d times", got.Load()-before)
	}
	a.do("POST", "/alert-sends/999/resend", nil).want(t, 404)
}

// Operators make quiet times, everyone sees them, and the faults in one say so.
func TestQuietTimes(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	id := int64(a.do("POST", "/devices", map[string]any{"name": "node-1", "kind": "server", "host_ip": "192.0.2.1"}).want(t, 201).body["id"].(float64))
	if err := e.st.Write(ctx, func(tx *sql.Tx) error {
		run, err := e.st.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		return e.st.FinishRun(ctx, tx, run, id, "ssh", nil, "failed", "unreachable", "", 10)
	}); err != nil {
		t.Fatal(err)
	}
	o, v := e.user(a, "op", "operator"), e.user(a, "look", "viewer")
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	v.do("POST", "/quiet-times", map[string]any{"ends_at": until}).want(t, 403)
	made := o.do("POST", "/quiet-times", map[string]any{"device_id": id, "ends_at": until, "reason": "new disks"}).want(t, 201).body
	if made["scope"] != "device" || made["name"] != "node-1" || made["state"] != "now" || made["created_by"] != "op" {
		t.Fatalf("%v", made)
	}
	if l := v.do("GET", "/issues", nil).want(t, 200).body["items"].([]any); len(l) != 1 || l[0].(map[string]any)["quiet_until"] == nil {
		t.Fatalf("%v", l)
	}
	path := fmt.Sprintf("/quiet-times/%v", made["id"])
	v.do("POST", path+"/end", nil).want(t, 403)
	o.do("POST", path+"/end", nil).want(t, 204)
	if got := v.do("GET", path, nil).want(t, 200).body; got["state"] != "over" {
		t.Fatalf("%v", got)
	}
	// One that has not started is gone with its end.
	next := o.do("POST", "/quiet-times", map[string]any{"starts_at": until, "ends_at": "2099-01-01T00:00:00Z"}).want(t, 201).body
	o.do("POST", fmt.Sprintf("/quiet-times/%v/end", next["id"]), nil).want(t, 204)
	v.do("GET", fmt.Sprintf("/quiet-times/%v", next["id"]), nil).want(t, 404)
	if l := v.do("GET", "/quiet-times", nil).want(t, 200).body; l["total"] != 0.0 {
		t.Fatalf("%v", l)
	}
	if l := v.do("GET", "/quiet-times?past=true", nil).want(t, 200).body; l["total"] != 1.0 {
		t.Fatalf("%v", l)
	}
	o.do("POST", "/quiet-times", map[string]any{"ends_at": "2020-01-01T00:00:00Z"}).want(t, 422, "invalid")
	o.do("DELETE", path, nil, "If-Match", `"2"`).want(t, 204)
}

// A channel in a form is tried and looked at before it is saved: with its stored address when none is typed, and by
// the same rules as when it is saved.
func TestTryAndPreviewAChannel(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.alerting(false)
	var got []string
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		if got = append(got, string(b)); req.URL.Path == "/gone" {
			w.WriteHeader(404)
		}
	}))
	defer r.Close()
	form := map[string]any{"name": "ops", "kind": "slack", "enabled": true, "tell_ended": true, "language": "ko", "address": r.URL + "/in"}
	v := a.do("POST", "/alert-channels/test", form).want(t, 200).body
	if v["state"] != "sent" || len(got) != 1 || !strings.Contains(got[0], "server-01 흡기 온도 높음") || !strings.Contains(got[0], `"color":"danger"`) {
		t.Fatalf("%v %v", v, got)
	}
	form["address"] = r.URL + "/gone"
	if v := a.do("POST", "/alert-channels/test", form).want(t, 200).body; v["state"] != "failed" || v["status"] != 404.0 || v["error"] != "status" {
		t.Fatalf("%v", v)
	}
	if n := len(a.do("GET", "/alert-channels", nil).body["items"].([]any)); n != 0 {
		t.Fatalf("%d channels are stored", n)
	}
	delete(form, "address")
	a.do("POST", "/alert-channels/test", form).want(t, 422, "required")
	form["address"] = r.URL + "/in"
	id := a.do("POST", "/alert-channels", form).want(t, 201).body["id"]
	delete(form, "address")
	form["id"], form["level"] = id, "critical"
	if v := a.do("POST", "/alert-channels/test", form).want(t, 200).body; v["state"] != "sent" || len(got) != 3 {
		t.Fatalf("%v %v", v, got)
	}
	form["kind"] = "webhook"
	a.do("POST", "/alert-channels/test", form).want(t, 422, "invalid")

	// The links lead to where dcimsum was open when a channel was saved, unless that is this machine alone.
	if strings.Contains(got[len(got)-1], "/issues") {
		t.Errorf("a link to this machine: %s", got[len(got)-1])
	}
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		return e.st.SetMeta(context.Background(), tx, store.AlertsOpenedAt, "http://dcim.example.com:8740")
	}); err != nil {
		t.Fatal(err)
	}
	form["kind"] = "slack"
	a.do("POST", "/alert-channels/test", form).want(t, 200)
	if !strings.Contains(got[len(got)-1], "http://dcim.example.com:8740/issues") {
		t.Errorf("no link: %s", got[len(got)-1])
	}

	// What it would have told in the last days.
	now := time.Now().UnixMilli()
	const hour = 3600 * 1000
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('gpu01', 'server', 1, 1), ('web01', 'server', 1, 1)"); err != nil {
			return err
		}
		for _, i := range []struct {
			device      int
			code, level string
			from, to    int64
		}{{1, "gpu_ecc", "critical", 50, 0}, {1, "psu", "warning", 40, 39}, {2, "drive", "critical", 30, 29}, {2, "psu", "warning", 400, 0}} {
			var to any
			if i.to > 0 {
				to = now - i.to*hour
			}
			if _, err := tx.Exec("INSERT INTO issues (device_id, code, level, opened_at, closed_at) VALUES (?, ?, ?, ?, ?)", i.device, i.code, i.level, now-i.from*hour, to); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		with     map[string]any
		total    float64
		messages float64
		text     string
	}{
		{nil, 3, 5, "gpu01 GPU ECC 오류"},
		{map[string]any{"level": "critical", "tell_ended": false}, 2, 2, "gpu01 GPU ECC 오류"},
		{map[string]any{"after_minutes": 120}, 1, 1, "gpu01"},
		{map[string]any{"only": map[string]any{"names": []string{"web*"}}}, 1, 2, "web01 디스크 이상"},
		{map[string]any{"except": map[string]any{"groups": []string{"hardware"}}}, 0, 0, "server-01 흡기 온도 높음"},
		{map[string]any{"line_template": "<{device}> {what}"}, 3, 5, "&lt;gpu01&gt; GPU ECC 오류"},
	} {
		in := map[string]any{"name": "ops", "kind": "slack", "enabled": true, "tell_ended": true, "language": "ko"}
		for k, v := range c.with {
			in[k] = v
		}
		v := a.do("POST", "/alert-channels/preview", in).want(t, 200)
		raw := string(v.raw)
		if v.body["total"] != c.total || v.body["messages"] != c.messages || !strings.Contains(strings.NewReplacer(`\u0026`, "&").Replace(raw), c.text) {
			t.Errorf("%v: %s\nwant %v and %v, with %q", c.with, raw, c.total, c.messages, c.text)
		}
	}
	mail := a.do("POST", "/alert-channels/preview", map[string]any{"name": "m", "kind": "email", "enabled": true, "tell_ended": true}).want(t, 200).body["preview"].(map[string]any)
	if mail["payload"] != nil || !strings.Contains(mail["html"].(string), "gpu01") || !strings.HasPrefix(mail["subject"].(string), "[") {
		t.Errorf("%v", mail)
	}
	for field, in := range map[string]map[string]any{
		"codes": {"codes": []string{"nothing"}}, "line_template": {"line_template": "{nobody}"}, "only.rack_ids": {"only": map[string]any{"rack_ids": []int{99}}}, "pass_to": {"pass_to": 99, "pass_after_minutes": 5},
		"hours": {"hours": map[string]any{"days": []int{1}}},
	} {
		in["name"], in["kind"], in["enabled"], in["tell_ended"] = "x", "slack", true, true
		if r := a.do("POST", "/alert-channels/preview", in).want(t, 422); !strings.Contains(string(r.raw), `"field":"`+field) {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
}

// The link of a message leads to its faults, and one press says that they are known. Opening it changes nothing.
func TestAcknowledgeWhatAnAlertTold(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const key = "00112233445566778899aabbccddeeff"
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('cn1', 'server', 1, 1)",
			"INSERT INTO issues (device_id, code, level, opened_at, closed_at) VALUES (1, 'drive', 'critical', 1, NULL), (1, 'psu', 'warning', 1, 2), (1, 'memory', 'warning', 1, NULL)",
			"INSERT INTO issues (code, level, opened_at) VALUES ('backup.failed', 'warning', 1)",
			"INSERT INTO alert_channels (name, kind, created_at, updated_at) VALUES ('ops', 'slack', 1, 1)",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		_, err := e.st.QueueAlert(context.Background(), tx, &store.AlertMessage{Content: model.RawJSON(`{"opened":[{"id":1},{"id":4}],"ended":[{"id":2}]}`),
			AlertSend: model.AlertSend{ChannelID: 1, Kind: "issues", Key: key, Title: "t"}}, &store.AlertNews{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	look := e.user(a, "look", "viewer")
	if v := look.do("GET", "/issues?told="+key, nil).want(t, 200); v.body["total"] != 3.0 {
		t.Fatalf("%s", v.raw)
	}
	if v := look.do("GET", "/issues?id=2,3", nil).want(t, 200); v.body["total"] != 2.0 {
		t.Fatalf("%s", v.raw)
	}
	look.do("POST", "/issues/ack", map[string]any{"told": key, "acked": true}).want(t, 403)
	if v := a.do("GET", "/issues?acked=yes", nil).want(t, 200); v.body["total"] != 0.0 {
		t.Fatalf("looking at it said that they are known: %s", v.raw)
	}
	a.do("POST", "/issues/ack", map[string]any{"acked": true}).want(t, 422, "required")
	if v := a.do("POST", "/issues/ack", map[string]any{"told": key, "acked": true, "note": "on it"}).want(t, 200); v.body["changed"] != 2.0 {
		t.Fatalf("%s", v.raw)
	}
	if v := a.do("POST", "/issues/ack", map[string]any{"told": key, "acked": true}).want(t, 200); v.body["changed"] != 0.0 {
		t.Fatalf("%s", v.raw)
	}
	v := a.do("GET", "/issues?acked=yes&site=true", nil).want(t, 200)
	if v.body["total"] != 1.0 || !strings.Contains(string(v.raw), `"ack_note":"on it"`) {
		t.Fatalf("%s", v.raw)
	}
	if v := a.do("GET", "/issues?group=dcimsum", nil).want(t, 200); v.body["total"] != 1.0 {
		t.Fatalf("%s", v.raw)
	}
	if v := a.do("GET", "/issues?told=ffff", nil).want(t, 200); v.body["total"] != 0.0 {
		t.Fatalf("%s", v.raw)
	}
}

// Limits of a room or a device are held against what the settings take, and against each other.
func TestLimitsOfPlaces(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('db01', 'server', 1, 1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set := func(l map[string]any) reply { return a.do("PUT", "/limits/devices/1", map[string]any{"limits": l}) }
	set(map[string]any{"memory_warning_percent": 99}).want(t, 204)
	if v := a.do("GET", "/limits?device=1", nil).want(t, 200); !strings.Contains(string(v.raw), `"memory_warning_percent":99`) || !strings.Contains(string(v.raw), `"name":"db01"`) {
		t.Fatalf("%s", v.raw)
	}
	set(map[string]any{"memory_warning_percent": 101}).want(t, 422, "invalid")
	set(map[string]any{"warranty_days": 9}).want(t, 422, "invalid")
	set(map[string]any{"disk_warning_percent": 98}).want(t, 422, "invalid")
	set(map[string]any{"disk_warning_percent": 98, "disk_critical_percent": 0}).want(t, 204)
	set(map[string]any{"disk_warning_percent": 98, "disk_critical_percent": 99}).want(t, 204)
	set(map[string]any{}).want(t, 204)
	if v := a.do("GET", "/limits", nil).want(t, 200); len(v.body["items"].([]any)) != 1 || !strings.Contains(string(v.raw), `"scope":"all"`) || !strings.Contains(string(v.raw), `"memory_warning_percent":95`) {
		t.Fatalf("%s", v.raw)
	}
	a.do("PUT", "/limits/rooms/9", map[string]any{"limits": map[string]any{}}).want(t, 404)
	e.user(a, "look", "viewer").do("PUT", "/limits/devices/1", map[string]any{"limits": map[string]any{}}).want(t, 403)
}
