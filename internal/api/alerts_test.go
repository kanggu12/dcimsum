package api

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts"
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

	// Channels are the admins' alone, and so is what the audit log says about them.
	o := e.user(a, "op", "operator")
	for _, r := range []reply{o.do("GET", "/alert-channels", nil), o.do("GET", path, nil), o.do("POST", path+"/test", nil), o.do("GET", "/alert-sends", nil), o.do("DELETE", path, nil, "If-Match", `"3"`)} {
		r.want(t, 403)
	}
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
