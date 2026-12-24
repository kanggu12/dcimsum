//go:build messenger

package alerts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// A real ntfy and a real Mattermost, which scripts/messengertest.sh starts: what they make of a message, read back from
// them.

// realMessage is one with a name that is full of marks, and one with more lines than a phone shows.
func realMessages() []Message {
	odd := Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", At: at, OpenedCount: 1, EndedCount: 1,
		Opened: []Fault{fault(1, "cn_001 *x* @channel <b> [a](b)", "A01", "ssh", "critical")}, Ended: []Fault{fault(2, "cn002", "A01", "psu", "warning")}}
	odd.Opened[0].URL = "https://dcim.example/issues?id=1"
	long := Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", At: at, OpenedCount: 400}
	for i := range 400 {
		long.Opened = append(long.Opened, fault(i+1, fmt.Sprintf("%s-%03d", strings.Repeat("서버", 40), i), fmt.Sprintf("R%03d", i), []string{"psu", "drive", "ssh", "inlet"}[i%4], "critical"))
	}
	return []Message{odd, long}
}

func TestRealNtfy(t *testing.T) {
	server, token := os.Getenv("DCIMSUM_LAB_NTFY"), os.Getenv("DCIMSUM_LAB_NTFY_TOKEN")
	s := &Sender{}
	d := delivery("ntfy", "", token)
	d.Channel.Server, d.Channel.Target = server, "dcimsum-duty"
	for _, d.Message = range realMessages() {
		if out := s.Send(context.Background(), d); out.Error != "" {
			t.Fatalf("%+v", out)
		}
	}
	d.Secret.Secret = "tk_0123456789abcdefghijklmnopqrs"
	if out := s.Send(context.Background(), d); out.Error != "auth" && out.Error != "permission" {
		t.Errorf("a wrong token: %+v", out)
	}
	d.Secret.Secret = ""
	if out := s.Send(context.Background(), d); out.Error != "permission" {
		t.Errorf("no token: %+v", out)
	}
	req, _ := http.NewRequest("GET", server+"/dcimsum-duty/json?poll=1", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	type kept struct {
		Event, Title, Message, Click string
		Priority                     int
		Tags                         []string
		Actions                      []struct{ Action, Label, URL string }
		Attachment                   any
	}
	var got []kept
	for lines := bufio.NewScanner(res.Body); lines.Scan(); {
		var k kept
		if err := json.Unmarshal(lines.Bytes(), &k); err != nil {
			t.Fatal(err)
		}
		if k.Event == "message" {
			got = append(got, k)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d messages", len(got))
	}
	if k := got[0]; !strings.Contains(k.Message, "Critical: cn_001 *x* @channel <b> [a](b) SSH collection failed") || k.Priority != 5 || k.Tags[0] != "rotating_light" || len(k.Actions) != 2 || k.Actions[0].Label != "Acknowledge" || k.Click == "" {
		t.Errorf("%+v", k)
	}
	if k := got[1]; k.Attachment != nil || !strings.Contains(k.Message, "more issues are in dcimsum.") {
		t.Errorf("a long one became a file: %+v", k)
	}
}

func TestRealMattermost(t *testing.T) {
	base := os.Getenv("DCIMSUM_LAB_MATTERMOST")
	token := ""
	do := func(method, path string, body, into any) *http.Response {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, base+"/api/v4"+path, bytes.NewReader(b))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		said, _ := io.ReadAll(res.Body)
		if res.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, said)
		}
		if into != nil {
			if err := json.Unmarshal(said, into); err != nil {
				t.Fatal(err)
			}
		}
		return res
	}
	for n := 0; ; n++ {
		if res, err := http.Get(base + "/api/v4/system/ping"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				break
			}
		}
		if n > 90 {
			t.Fatal("Mattermost did not start")
		}
		time.Sleep(time.Second)
	}
	type thing struct {
		ID string `json:"id"`
	}
	var user, team, channel, hook thing
	const password = "Made-up-Passw0rd!"
	do("POST", "/users", map[string]any{"email": "ops@example.com", "username": "ops", "password": password}, &user)
	token = do("POST", "/users/login", map[string]any{"login_id": "ops", "password": password}, nil).Header.Get("Token")
	do("POST", "/teams", map[string]any{"name": "lab", "display_name": "Lab", "type": "O"}, &team)
	do("POST", "/channels", map[string]any{"team_id": team.ID, "name": "alerts", "display_name": "Alerts", "type": "O"}, &channel)
	do("POST", "/hooks/incoming", map[string]any{"channel_id": channel.ID, "display_name": "dcimsum"}, &hook)
	s := &Sender{}
	d := delivery("mattermost", base+"/hooks/"+hook.ID, "")
	for _, d.Message = range realMessages() {
		if out := s.Send(context.Background(), d); out.Error != "" {
			t.Fatalf("%+v", out)
		}
	}
	d.Secret.Address = base + "/hooks/0123456789abcdefghijklmnop"
	if out := s.Send(context.Background(), d); out.Error == "" || out.Again || out.Detail == "" || strings.Contains(out.Detail, "0123456789abcdefghijklmnop") {
		t.Errorf("a wrong hook: %+v", out)
	}
	var posts struct {
		Order []string
		Posts map[string]struct {
			Message  string
			Metadata struct {
				Priority any
			}
			Props struct {
				Attachments []struct{ Color, Text, Title string }
			}
		}
	}
	do("GET", "/channels/"+channel.ID+"/posts", nil, &posts)
	var sent []int
	for _, id := range posts.Order {
		p := posts.Posts[id]
		if len(p.Props.Attachments) == 0 {
			continue
		}
		all := ""
		for _, a := range p.Props.Attachments {
			all += a.Title + "\n" + a.Text + "\n"
		}
		sent = append(sent, len(p.Props.Attachments))
		if strings.Contains(all, "@channel") {
			t.Errorf("it calls the channel: %s", all)
		}
		if strings.Contains(all, "cn\\_001") && (p.Props.Attachments[0].Color != "#e5484d" || !strings.Contains(all, "[**Critical**](https://dcim.example/issues?id=1)")) {
			t.Errorf("%+v", p.Props.Attachments)
		}
	}
	if len(sent) != 2 {
		t.Errorf("%d messages are there: %v", len(sent), sent)
	}
}
