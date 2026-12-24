package alerts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The words of the messages are the pages' own.
func TestWordsAreThePages(t *testing.T) {
	page := map[string]map[string]string{}
	files, _ := filepath.Glob("../../web/src/i18n/areas/*.ts")
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		lang := ""
		for _, l := range strings.Split(string(b), "\n") {
			if m := regexp.MustCompile(`^  (en|ko): \{`).FindStringSubmatch(l); m != nil {
				lang = m[1]
				if page[lang] == nil {
					page[lang] = map[string]string{}
				}
			}
			if m := regexp.MustCompile(`^\s+"([^"]+)": "((?:[^"\\]|\\.)*)",?$`).FindStringSubmatch(l); m != nil {
				page[lang][m[1]] = m[2]
			}
		}
	}
	if len(page["en"]) < 100 || len(page["ko"]) < 100 {
		t.Fatalf("read only %d and %d words of the pages", len(page["en"]), len(page["ko"]))
	}
	for _, lang := range []string{"en", "ko"} {
		for _, code := range health.Kinds() {
			if faultNames[lang][code] == "" {
				t.Errorf("%s: no word for %s", lang, code)
			}
		}
		for prefix, table := range map[string]map[string]string{"issue.": faultNames[lang], "collect.error.": collectWords[lang], "event.kind.": kindNames[lang], "health.": levelNames[lang]} {
			for k, v := range table {
				if page[lang][prefix+k] != v {
					t.Errorf("%s %s%s: %q here, %q on the pages", lang, prefix, k, v, page[lang][prefix+k])
				}
			}
		}
		for k, v := range detailWords[lang] {
			if page[lang]["issue."+k] != v {
				t.Errorf("%s issue.%s: %q here, %q on the pages", lang, k, v, page[lang]["issue."+k])
			}
		}
	}
	for k := range phrases["en"] {
		if phrases["ko"][k] == "" && !strings.HasSuffix(k, "_one") {
			t.Errorf("no Korean for %s", k)
		}
	}
}

func ptr[T any](v T) *T { return &v }

var at = model.Millis(time.Date(2027, 3, 4, 5, 6, 0, 0, time.UTC).UnixMilli())

func fault(n int, device, rack, code, level string) Fault {
	return Fault{ID: int64(n), DeviceID: int64(n), Device: device, Room: "Room A", Rack: rack, Code: code, Level: level, OpenedAt: at}
}

func TestOneFaultInWords(t *testing.T) {
	f := fault(5, "gpu05", "B03", "gpu_temp", "critical")
	f.Subject, f.Value, f.Limit, f.Unit = "GPU 3", ptr(93.04), ptr(92.0), "celsius"
	m := Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", OpenedCount: 1, Opened: []Fault{f}}
	seoul, _ := time.LoadLocation("Asia/Seoul")
	for lang, want := range map[string][3]string{
		"en": {"Critical: gpu05 High GPU temperature, GPU 3 93 °C (limit 92 °C), Room A / B03", "[Critical] gpu05 High GPU temperature, GPU 3 93 °C (limit 92 °C)\n    Room A / B03, since Mar 4 14:06\n", "https://dcim.example/issues"},
		"ko": {"심각: gpu05 GPU 온도 높음, GPU 3 93 °C (한도 92 °C), Room A / B03", "[심각] gpu05 GPU 온도 높음, GPU 3 93 °C (한도 92 °C)\n    Room A / B03, 3월 4일 14:06부터\n", "https://dcim.example/issues"},
	} {
		w := m.words(how{lang: lang, zone: seoul})
		if got := w.plainText(); w.Title != want[0] || !strings.HasPrefix(got, want[1]) || !strings.HasSuffix(got, want[2]+"\n") {
			t.Errorf("%s: %q\n%s", lang, w.Title, got)
		}
	}
	// The faults of the chain of power name the part and, for a load, the part whose failure would
	// put it over.
	over := fault(6, "pdu-b", "B03", "power.failover_over", "warning")
	over.Subject, over.Value, over.Unit, over.Detail = "pdu-b", ptr(120.0), "percent", "UPS-A"
	one := fault(7, "on-a", "B03", "power.single_source", "warning")
	one.Subject, one.Value, one.Detail = "pdu-a", ptr(2.0), "pdu"
	// One left on one of its two ways by a dead power supply says which one is dead.
	left := fault(8, "cn017", "B03", "power.single_source", "warning")
	left.Subject, left.Value, left.Detail = "pdu-b", ptr(1.0), "pdu PSU 2"
	m = Message{Event: "issues", Site: "Lab", OpenedCount: 3, Opened: []Fault{over, one, left}}
	for lang, want := range map[string][]string{
		"en": {"Over rating if a feed fails, pdu-b 120% when UPS-A fails", "Power not redundant, pdu-a all 2 power cables through it",
			"Power not redundant, pdu-b PSU 2 gives no power, the other cable through it"},
		"ko": {"한쪽 전원 장애 시 정격 초과, pdu-b UPS-A 장애 시 120%", "전원 이중화 안 됨, pdu-a 전원 케이블 2개 모두 이곳을 거침",
			"전원 이중화 안 됨, pdu-b PSU 2 이상, 남은 전원 케이블 1개가 이곳을 거침"},
	} {
		words := m.words(how{lang: lang, zone: time.UTC})
		got := words.plainText()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q not in\n%s", lang, w, got)
			}
		}
	}
	// A leak, a UPS on its battery and low on it, and an alarm of a cooling unit each say what the
	// unit says.
	leak := fault(8, "cdu-1", "B03", "leak.detected", "critical")
	leak.Subject, leak.Detail = "Overflow Float Switch", "Reservoir"
	battery := fault(9, "ups-a", "", "power.on_battery", "warning")
	battery.Value, battery.Unit = ptr(1080.0), "seconds"
	low := fault(10, "ups-b", "", "power.battery_low", "critical")
	low.Value, low.Unit, low.Detail = ptr(4.0), "percent", "depleted"
	alarm := fault(11, "crah-2", "", "cooling.alarm", "warning")
	alarm.Subject = "Air filter clogged"
	m = Message{Event: "issues", Site: "Lab", OpenedCount: 4, Opened: []Fault{leak, battery, low, alarm}}
	for lang, want := range map[string][]string{
		"en": {"[Critical] cdu-1 Leak detected, Overflow Float Switch Reservoir", "ups-a UPS on battery, 18 min left",
			"ups-b UPS battery low, depleted, 4% charged", "crah-2 Cooling unit alarm, Air filter clogged"},
		"ko": {"[심각] cdu-1 누수 감지, Overflow Float Switch Reservoir", "ups-a UPS 배터리 운전, 18분 남음",
			"ups-b UPS 배터리 부족, 방전됨, 충전량 4%", "crah-2 냉방기 알람, Air filter clogged"},
	} {
		w := m.words(how{lang: lang, zone: time.UTC})
		got := w.plainText()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q not in\n%s", lang, w, got)
			}
		}
	}
	// Over: from when to when, with the day once.
	f.EndedAt = ptr(at + 3_600_000)
	m = Message{Event: "issues", Site: "Lab", EndedCount: 1, Ended: []Fault{f}}
	w := m.words(how{lang: "en", zone: time.UTC})
	if got := w.plainText(); w.Title != "Resolved: gpu05 High GPU temperature, Room A / B03" || !strings.HasPrefix(got, "[Resolved] gpu05 ") || !strings.Contains(got, "Mar 4 05:06 to 06:06") || strings.Contains(got, "http") {
		t.Errorf("%q\n%s", w.Title, got)
	}
}

// A rack that lost its power is a line for each kind of fault, not one for each device.
func TestManyFaultsAreAFewLines(t *testing.T) {
	var list []Fault
	for i := range 24 {
		ssh, bmc := fault(2*i+1, fmt.Sprintf("cn%03d", i+1), "A01", "ssh", "critical"), fault(2*i+2, fmt.Sprintf("cn%03d", i+1), "A01", "bmc", "warning")
		ssh.DeviceID, bmc.DeviceID, ssh.Detail, bmc.Detail = int64(i+1), int64(i+1), "unreachable", "timeout"
		list = append(list, ssh, bmc)
	}
	list = append(list, fault(90, "st01", "A02", "drive", "critical"), fault(91, "st02", "A02", "drive", "critical"))
	m := Message{Event: "issues", Site: "Lab", OpenedCount: int64(len(list)), Opened: list}
	w := m.words(how{lang: "en", zone: time.UTC})
	if len(w.Parts) != 1 || len(w.Parts[0].Lines) != 3 || w.Title != "50 new issues (26 critical): Room A" || w.Parts[0].Rest != "" {
		t.Fatalf("%+v", w)
	}
	// That a device answers over neither way is one thing that happened, and one line for the rack.
	if l := w.Parts[0].Lines[0]; l.Level != "Critical" || l.What != "No response (SSH, BMC): 24 devices (cn001, cn002, cn003, cn004, cn005, cn006 and 18 more)" || l.Where != "Room A / A01, since Mar 4 05:06" {
		t.Errorf("%+v", l)
	}
	// One of them alone, and one whose BMC refuses the sign-in, which is there.
	m = Message{Event: "issues", Site: "Lab", OpenedCount: 2, Opened: list[:2]}
	if got := m.title(how{lang: "ko", zone: time.UTC}); got != "심각: cn001 응답 없음(SSH, BMC), SSH 연결 실패, BMC 시간 초과, Room A / A01" {
		t.Errorf("%q", got)
	}
	list[1].Detail = "auth"
	if got := m.title(how{lang: "en", zone: time.UTC}); got != "Critical: cn001 Collection failed (SSH, BMC), SSH Connection failed, BMC Sign-in refused, Room A / A01" {
		t.Errorf("%q", got)
	}

	// Twenty racks: one line for a kind of fault, over all of them.
	list = nil
	for i := range 200 {
		list = append(list, fault(i+1, fmt.Sprintf("cn%03d", i+1), fmt.Sprintf("A%02d", i/10), "ssh", "warning"))
	}
	m = Message{Event: "issues", Site: "Lab", OpenedCount: 200, Opened: list}
	if w = m.words(how{lang: "ko", zone: time.UTC}); len(w.Parts[0].Lines) != 1 || !strings.Contains(w.Parts[0].Lines[0].What, "장비 200대 (cn001") || !strings.HasPrefix(w.Parts[0].Lines[0].Where, "Room A, 랙 20개") {
		t.Errorf("%+v", w.Parts[0])
	}

	// All different: as many lines as a person reads, and how many more there are.
	list = nil
	for i := range 40 {
		list = append(list, fault(i+1, fmt.Sprintf("cn%03d", i+1), fmt.Sprintf("A%02d", i), health.Codes[i%len(health.Codes)], "warning"))
	}
	m = Message{Event: "issues", Site: "Lab", OpenedCount: 2040, Opened: list}
	w = m.words(how{lang: "en", zone: time.UTC})
	if len(w.Parts[0].Lines) != maxLines || !strings.HasSuffix(w.Parts[0].Rest, "more issues are in dcimsum.") {
		t.Errorf("%d lines, %q", len(w.Parts[0].Lines), w.Parts[0].Rest)
	}
}

// What a device calls its parts cannot make a link, a line or a mention of its own.
func TestNamesFromDevicesStayText(t *testing.T) {
	f := faultsOf([]model.Issue{{ID: 1, DeviceID: 1, DeviceName: "cn001", Code: "service", Level: "warning", Subject: "<!channel> [here](http://evil.example)\n*now*\u202e", Detail: "failed", OpenedAt: at}}, "")
	m := Message{Event: "issues", Site: "Lab & <co>", OpenedCount: 1, Opened: f}
	w := m.words(how{lang: "en", zone: time.UTC})
	all, _ := json.Marshal(slack(&w))
	var parts struct {
		Text        string
		Attachments []struct{ Text string }
	}
	if err := json.Unmarshal(all, &parts); err != nil {
		t.Fatal(err)
	}
	s := parts.Text + parts.Attachments[0].Text
	if strings.Contains(s, "<") || !strings.Contains(s, "&lt;!channel&gt;") || strings.Contains(s, "*now*") || !strings.Contains(s, "Lab &amp; &lt;co&gt;") {
		t.Errorf("slack: %s", s)
	}
	b, _ := json.Marshal(teams(&w))
	if strings.Contains(string(b), "[here](") || strings.Contains(string(b), "\u202e") {
		t.Errorf("teams: %s", b)
	}
	if p := w.plainText(); strings.Count(p, "\n") != 2 {
		t.Errorf("a line break in a name made a line: %q", p)
	}
}

func TestNumbersInWords(t *testing.T) {
	for _, c := range []struct {
		lang string
		n    float64
		unit string
		want string
	}{
		{"en", 93.04, "celsius", "93 °C"}, {"en", 97.25, "percent", "97.3%"}, {"en", 1234567, "", "1,234,567"}, {"en", -0.001, "", "0"},
		{"en", 3723, "seconds", "1 h 2 min"}, {"ko", 90000, "seconds", "1일 1시간"}, {"en", 86400 * 3, "seconds", "3 d"}, {"en", 0.25, "seconds", "250 ms"},
		{"en", -61, "seconds", "-1 min 1 s"}, {"en", 59.9, "seconds", "59 s"}, {"en", 2400, "mhz", "2.4 GHz"}, {"en", 1 << 40, "bytes", "1 TiB"}, {"en", 500 << 20, "bytes_per_sec", "500 MiB/s"},
	} {
		if got := withUnit(c.lang, c.n, c.unit); got != c.want {
			t.Errorf("%v %s: %q, want %q", c.n, c.unit, got, c.want)
		}
	}
}

func TestHintAndHide(t *testing.T) {
	const slackURL = "https://hooks.slack.example/services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXabcd"
	for address, want := range map[string]string{
		slackURL:                           "https://hooks.slack.example/…abcd",
		"http://chat.example:8065/hook":    "http://chat.example:8065/…",
		"https://u:password@chat.example/": "https://chat.example",
		"":                                 "",
	} {
		if got := Hint(address); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	s := secretOf(slackURL, "signing-secret")
	got := hide("Cannot POST /services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXabcd (B00000000) signing-secret", s)
	if strings.Contains(got, "T0000") || strings.Contains(got, "B0000") || strings.Contains(got, "abcd") || strings.Contains(got, "signing") || !strings.HasPrefix(got, "Cannot POST ") {
		t.Errorf("%q", got)
	}
}

// What a template of the channel's own makes of a title and a line, and that the usual one is there without.
func TestTemplates(t *testing.T) {
	f := fault(5, "gpu05", "B03", "gpu_temp", "critical")
	f.Subject, f.Value, f.Limit, f.Unit, f.URL = "GPU 3", ptr(93.0), ptr(92.0), "celsius", "https://dcim.example/issues?id=5"
	m := Message{Event: "issues", Site: "Lab", OpenedCount: 1, Opened: []Fault{f}}
	w := m.words(how{lang: "en", zone: time.UTC, title: "{site} [{critical}/{warning}] {title}", line: "{level} {rack} {device} {what} {part} {value} of {limit} {since} {url}"})
	if w.Title != "Lab [1/0] Critical: gpu05 High GPU temperature, GPU 3 93 °C (limit 92 °C), Room A / B03" {
		t.Errorf("%q", w.Title)
	}
	if l := w.Parts[0].Lines[0]; l.What != "Critical B03 gpu05 High GPU temperature GPU 3 93 °C of 92 °C since Mar 4 05:06 https://dcim.example/issues?id=5" || l.Level != "" || l.Where != "" {
		t.Errorf("%+v", l)
	}
}

// The parts of a message that is about more than new faults, and who knows of them.
func TestStillThereAndKnownOf(t *testing.T) {
	still, known, gone := fault(1, "cn001", "A01", "drive", "critical"), fault(2, "cn002", "A01", "psu", "warning"), fault(3, "cn003", "A02", "psu", "warning")
	known.AckedBy, known.AckNote, gone.EndedAt = "alice", "part is ordered", ptr(at+60_000)
	m := Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", AgainCount: 1, AckedCount: 1, EndedCount: 1, Again: []Fault{still}, Acked: []Fault{known}, Ended: []Fault{gone}}
	w := m.words(how{lang: "ko", zone: time.UTC, key: "k"})
	if w.Title != "아직 해결 안 된 문제 1건, 확인된 문제 1건, 해결된 문제 1건: Room A" || w.Tone != "critical" || len(w.Parts) != 3 || w.Ack == "" {
		t.Fatalf("%+v", w)
	}
	for i, want := range []MessageLine{{Tone: "critical", Level: "아직 해결 안 됨", What: "cn001 디스크 이상"}, {Tone: "plain", Level: "alice 확인", What: "cn002 전원 장치 이상"}, {Tone: "good", Level: "해결됨", What: "cn003 전원 장치 이상"}} {
		if l := w.Parts[i].Lines[0]; l.Tone != want.Tone || l.Level != want.Level || l.What != want.What {
			t.Errorf("%+v, want %+v", l, want)
		}
	}
	if !strings.HasSuffix(w.Parts[1].Lines[0].Where, "part is ordered") {
		t.Errorf("%+v", w.Parts[1])
	}
	m = Message{Event: "issues", Site: "Lab", URL: "https://dcim.example", AckedCount: 1, Acked: []Fault{known}}
	if w := m.words(how{lang: "en", zone: time.UTC, key: "k"}); w.Title != "Acknowledged by alice: cn002 Power supply fault, Room A / A01" || w.Ack != "" {
		t.Errorf("%+v", w)
	}
}

// A fault of a room begins with its name and does not say it twice, and one of the installation is dcimsum's.
func TestFaultsOfNoDevice(t *testing.T) {
	list := faultsOf([]model.Issue{{ID: 1, RoomName: "Hall A", Code: "power.over", Subject: "PP-A1 / 3", Level: "critical", Value: ptr(3890.0), Limit: ptr(3680.0), Unit: "watts", Detail: "circuit", OpenedAt: at},
		{ID: 2, Code: "backup.failed", Level: "warning", Detail: "no space left on device", OpenedAt: at}}, "https://dcim.example")
	for i, want := range []string{"심각: Hall A 정격 전력 초과, PP-A1 / 3 3,890 W (한도 3,680 W)", "주의: dcimsum 자동 백업 실패, no space left on device"} {
		m := Message{Event: "issues", Site: "Lab", OpenedCount: 1, Opened: list[i : i+1]}
		w := m.words(how{lang: "ko", zone: time.UTC})
		if w.Title != want || w.Parts[0].Lines[0].Where != "3월 4일 05:06부터" {
			t.Errorf("%q, %q", w.Title, w.Parts[0].Lines[0].Where)
		}
	}
	if list[0].Group != "power" || list[1].URL != "https://dcim.example/issues?id=2" {
		t.Errorf("%+v", list)
	}
}

// The pages and the documentation have the same kinds of issue in the same groups.
func TestGroupsAreThoseOfThePagesAndTheDocumentation(t *testing.T) {
	page, err := os.ReadFile("../../web/src/lib/health.ts")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../../docs/connections.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range health.Groups {
		want := `{ name: "` + g.Name + `", codes: ["` + strings.Join(g.Codes, `", "`) + `"] }`
		if !strings.Contains(string(page), want) {
			t.Errorf("the pages have the group %s in another way, want %s", g.Name, want)
		}
		row := regexp.MustCompile(`(?m)^\| ` + g.Name + ` \| (.*) \|$`).FindStringSubmatch(string(doc))
		if row == nil {
			t.Errorf("the documentation has no group %s", g.Name)
			continue
		}
		for _, c := range g.Codes {
			if !strings.Contains(row[1], "`"+c+"`") {
				t.Errorf("the documentation does not name %s in %s", c, g.Name)
			}
		}
	}
}
