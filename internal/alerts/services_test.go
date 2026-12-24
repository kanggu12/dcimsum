package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The messengers and PagerDuty, each played by a server on this machine that answers as its maker's reference says:
// docs.discord.com/developers/resources/webhook and /topics/rate-limits, core.telegram.org/bots/api,
// docs.pagerduty.com/developer/send-alert-event and /events-api-v2-overview, developers.google.com/workspace/chat,
// docs.mattermost.com/developers/integrate/webhooks/incoming and docs.ntfy.sh/publish.

// goes is a delivery to a service that is played by a receiver.
func goes(kind string, r *receiver) *Delivery {
	d := delivery(kind, "", "")
	d.Channel.Target, d.Install = "1", "lab"
	switch {
	case model.ByWebhook(kind):
		d.Secret = secretOf(r.URL+"/hooks/made-up-hook-key", "")
	default:
		d.Secret, d.Channel.Server = secretOf("", "123456789:made-up-token-of-a-bot"), r.URL
	}
	return d
}

// accepted is how each of them says that it took a message.
func accepted(kind string, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	switch kind {
	case "pagerduty":
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"status":"success","message":"Event processed","dedup_key":"x"}`)
	case "telegram":
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":7}}`)
	case "mattermost":
		fmt.Fprint(w, "ok")
	default:
		fmt.Fprint(w, `{"id":"1"}`)
	}
}

var messengers = []string{"discord", "telegram", "googlechat", "mattermost", "ntfy"}

// Each says what is wrong, where, and leads to it; none of its text is read as markup or calls anybody.
func TestServicesInTheirOwnForm(t *testing.T) {
	for _, kind := range messengers {
		t.Run(kind, func(t *testing.T) {
			var path string
			r := newReceiver(t, func(_ int, w http.ResponseWriter, req *http.Request) { path = req.URL.String(); accepted(kind, w) })
			d := goes(kind, r)
			d.Message.Opened[0].Device, d.Message.Opened[0].URL = "<b>*cn_001* @everyone [x](y)", "https://dcim.example/issues?id=1"
			if out := (&Sender{ThisHost: true}).Send(context.Background(), d); out.Error != "" || out.Status != 200 {
				t.Fatalf("%+v", out)
			}
			var v map[string]any
			if err := json.Unmarshal([]byte(r.bodies[0]), &v); err != nil {
				t.Fatal(err)
			}
			body := r.bodies[0]
			// JSON writes the three signs of markup by their numbers.
			body = strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(body)
			for _, want := range map[string][]string{
				"discord":    {`"title":"Lab: Critical: `, `"color":15026253`, `\\*cn\\_001\\*`, `"parse":[]`, "issues?told=key-1", "since Mar 4 05:06"},
				"telegram":   {`"chat_id":"1"`, `"parse_mode":"HTML"`, "&lt;b&gt;*cn_001*", "\U0001F534 <b>Critical</b>", `<a href=\"https://dcim.example/issues?told=key-1&amp;ack=1\">Acknowledge</a>`},
				"googlechat": {`"title":"Critical: `, `<font color=\"#e5484d\">Critical</font>`, "&lt;b&gt;*cn_001*", `"threadKey":"key-1"`, `"fallbackDescription":"Lab: Critical`},
				"mattermost": {`"color":"#e5484d"`, `\\*cn\\_001\\*`, "[**Critical**](https://dcim.example/issues"},
				"ntfy":       {`"topic":"1"`, `"priority":5`, `"rotating_light"`, `"click":"https://dcim.example/issues`, `"action":"view"`, "*cn_001*"},
			}[kind] {
				if !strings.Contains(body, want) {
					t.Errorf("no %s in %s", want, body)
				}
			}
			if kind != "ntfy" && kind != "telegram" && kind != "googlechat" && strings.Contains(body, "@everyone") {
				t.Errorf("it calls everyone: %s", body)
			}
			want := map[string]string{"discord": "/hooks/made-up-hook-key?wait=true", "telegram": "/bot123456789:made-up-token-of-a-bot/sendMessage", "googlechat": "/hooks/made-up-hook-key?messageReplyOption=REPLY_MESSAGE_FALLBACK_TO_NEW_THREAD",
				"mattermost": "/hooks/made-up-hook-key", "ntfy": "/"}[kind]
			if path != want {
				t.Errorf("sent to %s", path)
			}
			if kind == "ntfy" && r.got[0].Get("Authorization") != "Bearer 123456789:made-up-token-of-a-bot" {
				t.Error("without its token")
			}
		})
	}
}

// A site that lost its power is more than any of them takes: the lines that fit are sent, and the rest is counted.
func TestServicesKeepTheirLimits(t *testing.T) {
	long := strings.Repeat("서버", 60)
	m := Message{Event: "issues", Site: "Lab", URL: "https://dcim.example"}
	for i := range 300 {
		f := fault(int(i)+1, fmt.Sprintf("%s-%03d", long, i), fmt.Sprintf("R%03d", i), []string{"psu", "drive", "ssh", "inlet"}[i%4], []string{"critical", "warning"}[i%2])
		f.URL = fmt.Sprintf("https://dcim.example/issues?id=%d", i+1)
		for _, l := range []*[]Fault{&m.Opened, &m.Again, &m.Acked, &m.Ended} {
			*l = append(*l, f)
		}
	}
	m.OpenedCount, m.AgainCount, m.AckedCount, m.EndedCount = 300, 300, 300, 300
	for _, kind := range append([]string{"pagerduty"}, messengers...) {
		d := goes(kind, newReceiver(t, nil))
		d.Message = m
		b, err := json.Marshal(payload(d))
		if err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "discord":
			var v struct{ Embeds []discordEmbed }
			_ = json.Unmarshal(b, &v)
			all := 0
			for _, e := range v.Embeds {
				all += units(e.Title) + units(e.Description)
				if units(e.Title) > 256 || units(e.Description) > 4096 {
					t.Errorf("discord: an embed of %d and %d", units(e.Title), units(e.Description))
				}
			}
			if len(v.Embeds) > 10 || all > 6000 || all < 3000 {
				t.Errorf("discord: %d embeds of %d characters", len(v.Embeds), all)
			}
		case "telegram":
			var v struct{ Text string }
			_ = json.Unmarshal(b, &v)
			// Without the marks, as the limit is held after they are read.
			plain := v.Text
			for {
				i := strings.IndexByte(plain, '<')
				if i < 0 {
					break
				}
				plain = plain[:i] + plain[i+strings.IndexByte(plain[i:], '>')+1:]
			}
			if n := units(plain); n > 4096 || n < 2000 {
				t.Errorf("telegram: %d characters", n)
			}
		case "googlechat":
			if len(b) > 32<<10 || len(b) < 8<<10 {
				t.Errorf("googlechat: %d bytes", len(b))
			}
		case "ntfy":
			var v struct{ Title, Message string }
			_ = json.Unmarshal(b, &v)
			if len(v.Message) > 4096 || len(v.Message) < 2000 || len(v.Title) > 1000 {
				t.Errorf("ntfy: %d and %d bytes", len(v.Title), len(v.Message))
			}
		case "mattermost":
			// It takes all of the lines there are.
			continue
		case "pagerduty":
			for _, e := range payload(d).([]pagerdutyEvent) {
				if len(e.DedupKey) > 255 || e.Payload != nil && units(e.Payload.Summary) > 1024 {
					t.Errorf("pagerduty: %+v", e)
				}
			}
			continue
		}
		if !strings.Contains(string(b), "more issues are in dcimsum.") {
			t.Errorf("%s: it does not say that there is more", kind)
		}
	}
	// The message itself is as it was: another channel gets all of its lines.
	if len(m.Opened) != 300 {
		t.Error("the message was cut")
	}
}

// What each says of a message it does not take, and how long it asks to wait.
func TestServicesRefuse(t *testing.T) {
	for _, c := range []struct {
		kind, name string
		status     int
		body       string
		header     string
		want       outcome
	}{
		{"discord", "gone", 404, `{"message": "Unknown Webhook", "code": 10015}`, "", outcome{Error: "recipient", Status: 404, Detail: "Unknown Webhook"}},
		{"discord", "busy", 429, `{"message": "You are being rate limited.", "retry_after": 64.57, "global": false}`, "65", outcome{Error: "status", Status: 429, Detail: "You are being rate limited.", Again: true, After: 65 * time.Second}},
		{"discord", "busy, in the body alone", 429, `{"message": "You are being rate limited.", "retry_after": 1.5, "global": false}`, "", outcome{Error: "status", Status: 429, Detail: "You are being rate limited.", Again: true, After: 1500 * time.Millisecond}},
		{"telegram", "busy", 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 35","parameters":{"retry_after":35}}`, "", outcome{Error: "status", Status: 429, Detail: "Too Many Requests: retry after 35", Again: true, After: 35 * time.Second}},
		{"telegram", "no chat", 400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, "", outcome{Error: "recipient", Status: 400, Detail: "Bad Request: chat not found"}},
		{"telegram", "thrown out", 403, `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked from the group chat"}`, "", outcome{Error: "recipient", Status: 403, Detail: "Forbidden: bot was kicked from the group chat"}},
		{"telegram", "wrong token", 401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, "", outcome{Error: "auth", Status: 401, Detail: "Unauthorized"}},
		{"telegram", "a sign-in page", 200, `<html>Welcome</html>`, "", outcome{Error: "protocol", Status: 200, Detail: "this is not an answer of Telegram", Again: true}},
		{"googlechat", "busy", 429, `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`, "", outcome{Error: "status", Status: 429, Detail: "Resource has been exhausted (e.g. check quota).", Again: true}},
		{"mattermost", "gone", 400, `{"id":"web.incoming_webhook.invalid.app_error","message":"Invalid webhook.","status_code":400}`, "", outcome{Error: "status", Status: 400, Detail: "Invalid webhook."}},
		{"ntfy", "not allowed", 403, `{"code":40301,"http":403,"error":"forbidden","link":"https://ntfy.sh/docs/publish/#authentication"}`, "", outcome{Error: "permission", Status: 403, Detail: "forbidden"}},
		{"ntfy", "wait for ever", 429, `{"code":42901,"http":429,"error":"limit reached"}`, "99999999", outcome{Error: "status", Status: 429, Detail: "limit reached", Again: true, After: time.Hour}},
		{"pagerduty", "wrong key", 400, `{"status":"invalid event","message":"Event object is invalid","errors":["'routing_key' is invalid (must be a valid routing_key)"]}`, "", outcome{Error: "auth", Status: 400, Detail: "Event object is invalid: 'routing_key' is invalid (must be a valid routing_key)"}},
		{"pagerduty", "busy", 429, ``, "", outcome{Error: "status", Status: 429, Again: true}},
	} {
		r := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			if c.header != "" {
				w.Header().Set("Retry-After", c.header)
			}
			w.WriteHeader(c.status)
			fmt.Fprint(w, c.body)
		})
		if out := (&Sender{ThisHost: true}).Send(context.Background(), goes(c.kind, r)); out != c.want {
			t.Errorf("%s, %s: %+v", c.kind, c.name, out)
		}
	}
}

// An answer that repeats the token, or the key in the address, does not bring it into the log.
func TestServicesKeepTheirSecrets(t *testing.T) {
	for _, kind := range append([]string{"pagerduty"}, messengers...) {
		r := newReceiver(t, func(_ int, w http.ResponseWriter, req *http.Request) {
			w.WriteHeader(400)
			b, _ := json.Marshal(map[string]string{"message": "no " + req.URL.String() + " " + req.Header.Get("Authorization")})
			_, _ = w.Write(b)
		})
		out := (&Sender{ThisHost: true}).Send(context.Background(), goes(kind, r))
		if out.Error == "" || strings.Contains(out.Detail, "made-up") {
			t.Errorf("%s: %+v", kind, out)
		}
	}
	// Nor does one that is not there.
	d := goes("telegram", newReceiver(t, nil))
	d.Channel.Server = "http://127.0.0.1:1"
	if out := (&Sender{ThisHost: true}).Send(context.Background(), d); out.Error != "unreachable" || strings.Contains(out.Detail, "made-up") {
		t.Errorf("%+v", out)
	}
	// This host is no place for a token unless the server was started so.
	if out := (&Sender{}).Send(context.Background(), d); out.Error != "address" {
		t.Errorf("%+v", out)
	}
}

// A group that Telegram made a supergroup has another number, which its answer names.
func TestTelegramFollowsAChat(t *testing.T) {
	r := newReceiver(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-1001234567890}}`)
			return
		}
		accepted("telegram", w)
	})
	d := goes("telegram", r)
	d.Channel.Target = "-42/7"
	out := (&Sender{ThisHost: true}).Send(context.Background(), d)
	if out.Error != "" || out.Detail != "the chat has the new id -1001234567890" || !strings.Contains(r.bodies[1], `"chat_id":"-1001234567890"`) || !strings.Contains(r.bodies[1], `"message_thread_id":7`) {
		t.Fatalf("%+v %v", out, r.bodies)
	}
}

// events are what was sent to a PagerDuty, as "trigger 1 critical".
func (r *receiver) events(t *testing.T) []string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, b := range r.bodies {
		var e pagerdutyEvent
		if err := json.Unmarshal([]byte(b), &e); err != nil {
			t.Fatal(err)
		}
		s := e.Action + " " + e.DedupKey[strings.LastIndexByte(e.DedupKey, '/')+1:]
		if e.Payload != nil {
			s += " " + e.Payload.Severity
		}
		out = append(out, s)
	}
	return out
}

// Each issue is an alert of its own: opened, acknowledged and resolved under one key. A message that is cut off goes on
// from where it stopped, and one that takes long goes on in a try of its own.
func TestPagerDuty(t *testing.T) {
	busy := true
	r := newReceiver(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 2 && busy {
			busy = false
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		accepted("pagerduty", w)
	})
	d := goes("pagerduty", r)
	d.Message.Opened = append(d.Message.Opened, fault(2, "cn002", "A01", "gpu_temp", "warning"))
	d.Message.Acked, d.Message.Ended = []Fault{fault(3, "cn003", "A01", "psu", "critical")}, []Fault{fault(4, "cn004", "A01", "psu", "critical")}
	s := &Sender{ThisHost: true}
	out := s.Send(context.Background(), d)
	if out.Error != "status" || !out.Again || out.Step != 1 {
		t.Fatalf("%+v", out)
	}
	d.Step = out.Step
	if out = s.Send(context.Background(), d); out.Error != "" || out.Step != 4 || out.Status != 202 {
		t.Fatalf("%+v", out)
	}
	if got := strings.Join(r.events(t), ", "); got != "trigger 1 critical, trigger 2 warning, trigger 2 warning, acknowledge 3, resolve 4" {
		t.Error(got)
	}
	var first pagerdutyEvent
	_ = json.Unmarshal([]byte(r.bodies[0]), &first)
	p := first.Payload
	if first.DedupKey != "dcimsum/lab/1" || first.RoutingKey == "" || p.Summary != "cn001 SSH collection failed" || p.Source != "cn001" || p.Class != "ssh" || p.Group != "Room A / A01" || p.Timestamp != "2027-03-04T05:06:00Z" || first.Client != "Lab" {
		t.Errorf("%s", r.bodies[0])
	}
	// A test leaves nobody with an alert.
	d.Message.Event, d.Step = "test", 0
	if out := s.Send(context.Background(), d); out.Error != "" {
		t.Fatalf("%+v", out)
	}
	if got := r.events(t); got[5] != "trigger key-1 info" || got[6] != "resolve key-1" {
		t.Error(got)
	}
}

// A PagerDuty is told of an issue from its beginning to its end, by an engine, and of a wave of them in one message.
func TestPagerDutyFromBeginningToEnd(t *testing.T) {
	r := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) { accepted("pagerduty", w) })
	b := newBench(t)
	ids := b.devices(5)
	b.service(model.AlertChannelFields{Name: "pager", Kind: "pagerduty", Server: r.URL}, "0123456789abcdef0123456789abcdef", false)
	b.read(true, ids...)
	b.read(false, ids[0])
	b.pass(time.Minute)
	issue := b.issues()[0]
	b.ack(issue.ID, "alice")
	b.pass(5 * time.Minute)
	b.read(true, ids[0])
	b.pass(5 * time.Minute)
	n := fmt.Sprint(issue.ID)
	if got := strings.Join(r.events(t), ", "); got != "trigger "+n+" warning, acknowledge "+n+", resolve "+n {
		t.Fatal(got)
	}
	b.read(false, ids...)
	b.pass(5 * time.Minute)
	if got := r.events(t); len(got) != 8 {
		t.Fatalf("%v", got)
	}
	if log := b.log(); len(log) != 4 || log[0].Opened != 5 || log[0].State != "sent" {
		t.Errorf("%+v", log)
	}
}
