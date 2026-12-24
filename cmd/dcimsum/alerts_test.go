package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
)

// The channels, a test and the log, from the command line.
func TestAlertsCommand(t *testing.T) {
	var answer atomic.Int64
	answer.Store(200)
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(int(answer.Load())) }))
	defer in.Close()
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.do(http.MethodPost, "/alert-channels", map[string]any{"name": "Night shift", "kind": "webhook", "enabled": true, "tell_ended": true, "address": in.URL + "/in"}, nil); err != nil {
		t.Fatal(err)
	}
	out, errs, code := cli(t, "", "alerts", "list")
	if code != 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), "Night shift webhook yes warning "+in.URL+"/…") || !strings.Contains(errs, "13 channels\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "alerts", "test", "night shift"); code != 0 || out != "Sent to Night shift.\n" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	answer.Store(403)
	if _, errs, code := cli(t, "", "alerts", "test", "Night shift"); code != 1 || !strings.Contains(errs, "did not arrive: status, 403") {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code = cli(t, "", "alerts", "log", "Night shift", "--state", "failed")
	if code != 0 || !strings.Contains(out, "Test alert") || !strings.Contains(out, "status, 403") || !strings.Contains(errs, "1 message\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	var log []alertSend
	if out, _, code := cli(t, "", "alerts", "log", "--json"); code != 0 || json.Unmarshal([]byte(out), &log) != nil || len(log) != 2 || log[1].State != "sent" {
		t.Fatalf("%d %s", code, out)
	}
	// A server whose queue stands still says so, and takes nothing.
	if _, errs, code := cli(t, "", "alerts", "resend", "2"); code != 1 || !strings.Contains(errs, "does not send alerts") {
		t.Fatalf("%d %s", code, errs)
	}
	for _, args := range [][]string{{"alerts"}, {"alerts", "nonsense"}, {"alerts", "test"}, {"alerts", "test", "nobody"}, {"alerts", "log", "a", "b"}, {"alerts", "resend", "x"}, {"quiet"}, {"quiet", "end"}} {
		if _, errs, code := cli(t, "", args...); code != 1 || !strings.HasPrefix(errs, "dcimsum: ") {
			t.Errorf("%q: %d %s", args, code, errs)
		}
	}
	if out, _, code := cli(t, "", "alerts", "-h"); code != 0 || out != alertsUsage {
		t.Errorf("%d %s", code, out)
	}
}

// A channel that opens tickets, from what there is to choose to the ticket of a work order.
func TestTicketsCommand(t *testing.T) {
	jira := alertstest.NewJira(t, true)
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	run := func(want string, args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("%q: %d %s %s", args, code, out, errs)
		}
		return out
	}
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	dir := t.TempDir()
	file, token := filepath.Join(dir, "tickets.json"), filepath.Join(dir, "token")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(token, alertstest.JiraToken+"\n")
	write(file, `{"name": "Tickets", "kind": "jira", "enabled": true, "tell_ended": true, "server": "`+jira.URL+`", "account": "`+alertstest.JiraUser+`", "ticket": {"edition": "cloud"}}`)
	// The example has two that open them.
	if _, errs, code := cli(t, "", "work", "ticket", "1"); code != 1 || !strings.Contains(errs, "say in which: Facilities desk, Hardware tickets") {
		t.Fatalf("%d %s", code, errs)
	}
	out := run("ticket.project", "alerts", "choices", file, "--secret-file", token)
	if !strings.Contains(out, "OPS") || !strings.Contains(out, "Operations (OPS)") {
		t.Errorf("%s", out)
	}
	write(file, `{"name": "Tickets", "kind": "jira", "enabled": true, "tell_ended": true, "server": "`+jira.URL+`", "account": "`+alertstest.JiraUser+`", "ticket": {"edition": "cloud", "project": "OPS", "type": "Task"}}`)
	run("Opened the test ticket OPS-1: "+jira.URL+"/browse/OPS-1", "alerts", "try", file, "--secret-file", token)
	run("Added Tickets.", "alerts", "save", file, "--secret-file", token)
	run("it would have opened tickets for", "alerts", "preview", "Tickets")
	run(jira.URL+" OPS", "alerts", "list")
	run("Added work order", "work", "add", "Swap a disk", "--ticket", "ops-1")
	run("OPS-1", "work", "show", "3")
	run("Added work order 4", "work", "add", "Move a server")
	run("Opened OPS-2 for work order 4: "+jira.URL+"/browse/OPS-2", "work", "ticket", "4", "tickets")
	run("OPS-2 (To Do)", "work", "list")
	run("OPS-2 (To Do) "+jira.URL+"/browse/OPS-2", "work", "show", "4")
	run("TICKET", "issues")
	run("TICKET", "alerts", "log")
}

// A quiet time is added for a device, a rack, a room or everything, and ended.
func TestQuietCommand(t *testing.T) {
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code := cli(t, "", "quiet", "add", "--device", "cn005", "--for", "2h", "--reason", "new disk")
	if code != 0 || !strings.HasPrefix(out, "No alerts for device cn005 (") || !strings.HasSuffix(out, " (1).\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "quiet", "add", "--all", "--from", "2090-01-01 10:00", "--until", "2090-01-01 12:00"); code != 0 || !strings.Contains(out, "everything from 2090-01-01 10:00 to 2090-01-01 12:00") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "quiet", "list")
	if code != 0 || !strings.Contains(out, "now     device cn005 (") || !strings.Contains(out, "coming  everything") || !strings.Contains(out, "new disk  admin") || !strings.Contains(errs, "2 quiet times") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, code := cli(t, "", "quiet", "end", "1"); code != 0 || !strings.Contains(out, "has ended") {
		t.Fatalf("%d %s", code, out)
	}
	if out, _, code := cli(t, "", "quiet", "end", "2"); code != 0 || !strings.Contains(out, "There will be no quiet time") {
		t.Fatalf("%d %s", code, out)
	}
	if _, errs, code := cli(t, "", "quiet", "end", "1"); code != 1 || !strings.Contains(errs, "over already") {
		t.Fatalf("%d %s", code, errs)
	}
	if out, errs, _ := cli(t, "", "quiet", "list", "--past"); !strings.Contains(out, "over") || !strings.Contains(errs, "1 quiet time\n") {
		t.Fatalf("%s %s", out, errs)
	}
	for _, args := range [][]string{
		{"--for", "2h"}, {"--all"}, {"--all", "--device", "cn005", "--for", "2h"}, {"--all", "--for", "2h", "--until", "18:00"}, {"--all", "--for", "-1h"}, {"--all", "--for", "soon"},
		{"--all", "--until", "later"}, {"--rack", "nowhere", "--for", "1d"}, {"--room", "nowhere", "--for", "1d"}, {"--device", "nothing", "--for", "1d"},
	} {
		if _, errs, code := cli(t, "", append([]string{"quiet", "add"}, args...)...); code != 1 {
			t.Errorf("%q: %d %s", args, code, errs)
		}
	}
}

// A calendar address is made, read by a program that is signed in as nobody, replaced and ended.
func TestQuietCalendarCommand(t *testing.T) {
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	status := func(address string) int {
		t.Helper()
		res, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if out, errs, code := cli(t, "", "quiet", "calendar"); code != 0 || !strings.Contains(out, "no calendar address") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if _, errs, code := cli(t, "", "quiet", "calendar", "--off"); code != 1 || !strings.Contains(errs, "you have no calendar address") {
		t.Fatalf("%d %s", code, errs)
	}
	one, errs, code := cli(t, "", "quiet", "calendar", "--new")
	one = strings.TrimSuffix(one, "\n")
	if code != 0 || !strings.HasPrefix(one, base+"/api/v1/calendar/") || strings.ContainsAny(one, " \n") || strings.Contains(errs, "before it") {
		t.Fatalf("%d %q %s", code, one, errs)
	}
	if out, _, _ := cli(t, "", "quiet", "calendar"); !strings.Contains(out, "no program has read it yet") {
		t.Fatal(out)
	}
	if s := status(one); s != 200 {
		t.Fatal(s)
	}
	if out, _, _ := cli(t, "", "quiet", "calendar"); !strings.Contains(out, "last read it at 20") {
		t.Fatal(out)
	}
	two, errs, code := cli(t, "", "quiet", "calendar", "--new", "--json")
	var v struct{ URL string }
	if err := json.Unmarshal([]byte(two), &v); err != nil || code != 0 || v.URL == one {
		t.Fatalf("%d %s %s", code, two, errs)
	}
	if a, b := status(one), status(v.URL); a != 404 || b != 200 {
		t.Fatal(a, b)
	}
	if _, errs, _ := cli(t, "", "quiet", "calendar", "--new"); !strings.Contains(errs, "before it has stopped working") {
		t.Fatal(errs)
	}
	if out, _, code := cli(t, "", "quiet", "calendar", "--off"); code != 0 || !strings.Contains(out, "has stopped working") {
		t.Fatalf("%d %s", code, out)
	}
	if _, errs, code := cli(t, "", "quiet", "calendar", "--new", "--off"); code != 1 || !strings.Contains(errs, "one or the other") {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestLengthsAndMoments(t *testing.T) {
	for s, want := range map[string]time.Duration{"30m": 30 * time.Minute, "2h": 2 * time.Hour, "1d": 24 * time.Hour, "1.5d": 36 * time.Hour, "1h30m": 90 * time.Minute} {
		if got, err := lengthOf(s); err != nil || got != want {
			t.Errorf("%s: %v %v", s, got, err)
		}
	}
	for _, s := range []string{"", "d", "0h", "-1d", "3", "99999d", "NaNd"} {
		if got, err := lengthOf(s); err == nil {
			t.Errorf("%q is %v", s, got)
		}
	}
	after := time.Date(2027, 3, 4, 17, 0, 0, 0, time.Local)
	for s, want := range map[string]time.Time{
		"18:00": time.Date(2027, 3, 4, 18, 0, 0, 0, time.Local), "16:00": time.Date(2027, 3, 5, 16, 0, 0, 0, time.Local), "17:00": time.Date(2027, 3, 5, 17, 0, 0, 0, time.Local),
		"2027-04-01 09:30": time.Date(2027, 4, 1, 9, 30, 0, 0, time.Local), "2027-04-01T09:30:00Z": time.Date(2027, 4, 1, 9, 30, 0, 0, time.UTC),
	} {
		if got, err := moment(s, after); err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v", s, got, err)
		}
	}
}

// A channel as a file: added, changed, tried and looked at. What an alert told of is acknowledged by its link.
func TestChannelFiles(t *testing.T) {
	var got atomic.Int64
	in := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got.Add(1) }))
	defer in.Close()
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	dir := t.TempDir()
	address := filepath.Join(dir, "address")
	if err := os.WriteFile(address, []byte(in.URL+"/in\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := `{"name": "GPU team", "kind": "slack", "enabled": true, "tell_ended": true, "only": {"names": ["gpu*"]}, "repeat_hours": 4}`
	if out, errs, code := cli(t, file, "alerts", "try", "-", "--address-file", address); code != 0 || got.Load() != 1 || !strings.Contains(out, "arrived") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, file, "alerts", "save", "-", "--address-file", address); code != 0 || out != "Added GPU team.\n" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code := cli(t, "", "alerts", "show", "gpu team")
	if code != 0 || !strings.Contains(out, `"gpu*"`) || strings.Contains(out, "version") || strings.Contains(out, in.URL) {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, strings.Replace(out, `"repeat_hours": 4`, `"repeat_hours": 8`, 1), "alerts", "save", "-"); code != 0 || out != "Changed GPU team.\n" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, _ := cli(t, "", "alerts", "show", "GPU team"); !strings.Contains(out, `"repeat_hours": 8`) {
		t.Fatalf("%s", out)
	}
	if out, errs, code := cli(t, "", "alerts", "preview", "GPU team", "--days", "90"); code != 0 || !strings.Contains(out, "In the last 90 days it would have told of ") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "alerts", "ack", "https://dcim.example.com/issues?told=00ff&ack=1"); code != 0 || !strings.HasPrefix(out, "Nothing to acknowledge") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	for _, args := range [][]string{{"alerts", "show"}, {"alerts", "save"}, {"alerts", "save", "/nothing/here"}, {"alerts", "preview"}, {"alerts", "ack"}, {"limits"}, {"limits", "set"}, {"limits", "set", "--device", "cn005", "memory"}, {"limits", "clear", "--device", "cn005", "a=1"}} {
		if _, errs, code := cli(t, "{}", args...); code != 1 || !strings.HasPrefix(errs, "dcimsum: ") {
			t.Errorf("%q: %d %s", args, code, errs)
		}
	}

	// Limits of a device, one at a time, and taken away.
	if out, errs, code := cli(t, "", "limits", "set", "--device", "cn005", "memory_warning_percent=99"); code != 0 || out != "cn005: memory_warning_percent=99\n" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "limits", "set", "--device", "cn005", "gpu_warning_c=80"); code != 0 || out != "cn005: gpu_warning_c=80 memory_warning_percent=99\n" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "limits", "list", "--device", "cn005"); code != 0 || !strings.Contains(out, "gpu_warning_c=80 memory_warning_percent=99") || !strings.Contains(out, "all") || !strings.Contains(errs, "2 places\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, code := cli(t, "", "limits", "clear", "--device", "cn005"); code != 0 || out != "cn005 has the usual limits.\n" {
		t.Fatalf("%d %s", code, out)
	}

	// A maintenance window for several, every week.
	out, errs, code = cli(t, "", "quiet", "add", "--device", "cn005", "--device", "cn006", "--rack", "A02", "--room", "Hall A", "--from", "2090-01-02 02:00", "--for", "1h", "--weekly", "mon,thu")
	if code != 0 || !strings.HasPrefix(out, "No alerts for A02, cn005, cn006 from 2090-01-02 02:00 to 2090-01-02 03:00, and every week on mon thu (") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, _ := cli(t, "", "quiet", "list"); !strings.Contains(out, "mon thu") {
		t.Fatalf("%s", out)
	}
	if _, errs, code := cli(t, "", "quiet", "add", "--all", "--for", "1h", "--weekly", "moonday"); code != 1 || !strings.Contains(errs, "not a day of the week") {
		t.Fatalf("%d %s", code, errs)
	}
}
