package answer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/model"
)

func pointer[T any](v T) *T { return &v }

func written(t *testing.T, a Answer, known []masking.Known, hide []string) File {
	t.Helper()
	f, err := Write(context.Background(), a, known, hide)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// sample is a server that is read over SSH and through its BMC, of which the second did not work the last time.
func sample() Answer {
	d := &model.Device{}
	d.ID, d.Name, d.Kind = 7, "falcon07", "server"
	d.Observed.Manufacturer, d.Observed.Model = "Dell Inc.", "PowerEdge R760"
	at := model.Millis(1_767_139_200_000) // 2025-12-31
	return Answer{Version: "0.18.0", Now: at, Device: d,
		Reads: []Read{
			{Source: "ssh", Scope: "full", At: at, Run: &model.Run{Outcome: pointer("ok"), StartedAt: at}, Raw: []byte("@@dcimsum hostname 0 n1@@\nfalcon07\n@@dcimsum uname 0 n1@@\nLinux\n6.8.0-60-generic\n@@dcimsum end 0 n1@@\n")},
			{Source: "redfish", Scope: "full", At: at, Run: &model.Run{Outcome: pointer("failed"), ErrorClass: "unreachable", ErrorDetail: "dial tcp 10.31.7.44:443: connect: no route to host", StartedAt: at},
				Raw: []byte(`{"protocol":"redfish","responses":[{"uri":"/redfish/v1/Systems/1","status":200,"body":{"SerialNumber":"7XK2M93","PowerState":"On"}}]}`)},
			{Source: "ipmi", Scope: "status", Run: &model.Run{Outcome: pointer("failed"), ErrorClass: "auth", StartedAt: at}},
		},
		Facts: []model.Fact{
			{Key: "bios.version", Value: model.RawJSON(`"2.19.1"`)}, {Key: "os.hostname", Value: model.RawJSON(`"falcon07"`)}, {Key: "system.serial", Value: model.RawJSON(`"7XK2M93"`)},
			{Key: "storage.disks", Value: model.RawJSON(`[{"name":"sda","serial":"S6ESNS0W123456"},{"name":"sdb","serial":"S6ESNS0W123457"}]`)},
		},
		Missing: []model.FactMissing{{Key: "memory.dimms", Reason: "needs_root"}},
	}
}

// The file says what the device is, how each read ended, what it answered and what was read of it, and nothing of
// whose it is.
func TestWrite(t *testing.T) {
	f := written(t, sample(), []masking.Known{{Kind: masking.Name, As: "host", Text: "falcon07"}, {Kind: masking.Name, As: "room", Text: "Hall Orion"}}, nil)
	if f.Name != "dcimsum-answer-dell-inc-poweredge-r760.txt" {
		t.Errorf("the file is called %q", f.Name)
	}
	for _, w := range []string{
		"dcimsum       0.18.0\n", "day           2025-12-31\n", "kind          server\n", "maker         Dell Inc.\n", "model         PowerEdge R760\n", "BIOS          2.19.1\n",
		"ssh      full    ok       2025-12-31\n", "redfish  full    failed   2025-12-31  unreachable\n    dial tcp 192.0.2.1:443: connect: no route to host\n", "ipmi     status  failed   2025-12-31  auth\n",
		"======== ssh, full read, 2025-12-31 ========\n@@dcimsum hostname 0 n1@@\nhost-1\n", "6.8.0-60-generic",
		// JSON has a line for each value.
		"\n    \"PowerState\": \"On\"\n",
		"os.hostname = \"host-1\"\n", "storage.disks = [\n  {\"name\":\"sda\",", "memory.dimms: needs_root\n",
	} {
		if !strings.Contains(f.Text, w) {
			t.Errorf("%q is not in the file", w)
		}
	}
	for _, w := range []string{"falcon", "10.31.7", "7XK2M93", "S6ESNS0W12345"} {
		if strings.Contains(f.Text, w) {
			t.Errorf("%q is in the file", w)
		}
	}
	counts := map[masking.Kind]masking.Count{}
	for _, c := range f.Counts {
		counts[c.Kind] = c
	}
	if n := counts[masking.Name]; n.Values != 1 || n.Places != 2 {
		t.Errorf("one name in two places: %+v", n)
	}
	if n := counts[masking.Serial]; n.Values != 3 || n.Places != 4 {
		t.Errorf("three serial numbers in four places: %+v", n)
	}
	if t.Failed() {
		t.Log("\n" + f.Text)
	}
	lines := strings.Split(f.Text, "\n")
	for _, c := range f.Changes {
		if c.Line < 1 || c.Line > len(lines) || c.To > len([]rune(lines[c.Line-1])) || c.From >= c.To {
			t.Errorf("a change that is not in the text: %+v", c)
		}
	}
}

// A word that a person adds goes from the text and from the name of the file.
func TestHide(t *testing.T) {
	f := written(t, sample(), nil, []string{"PowerEdge R760", "generic"})
	if strings.Contains(strings.ToLower(f.Text), "r760") || strings.Contains(f.Text, "generic") || f.Name != "dcimsum-answer-dell-inc.txt" {
		t.Errorf("%s\n%s", f.Name, f.Text)
	}
}

// A device that was never read has a file too, and its lists are lists.
func TestNothingRead(t *testing.T) {
	d := &model.Device{}
	d.Kind = "pdu"
	f := written(t, Answer{Version: "0.18.0", Device: d}, nil, nil)
	b, err := json.Marshal(f)
	if err != nil || f.Name != "dcimsum-answer-pdu.txt" || !strings.Contains(string(b), `"counts":[],"changes":[]`) {
		t.Errorf("%s %v", b, err)
	}
}

// Two installations with the same device get the same file but for the names of their own, which says that nothing in it
// is made of what was there.
func TestNothingOfWhatWasThere(t *testing.T) {
	a, b := sample(), sample()
	b.Reads[1].Raw = []byte(strings.ReplaceAll(string(b.Reads[1].Raw), "7XK2M93", "9QF8B71"))
	b.Reads[1].Run.ErrorDetail = strings.ReplaceAll(b.Reads[1].Run.ErrorDetail, "10.31.7.44", "172.20.0.9")
	b.Facts[2].Value = model.RawJSON(`"9QF8B71"`)
	if x, y := written(t, a, nil, nil), written(t, b, nil, nil); x.Text != y.Text {
		t.Errorf("not the same:\n%s\n%s", x.Text, y.Text)
	}
}

// Somebody who closed the page gets no file, and the server does not go on with it.
func TestWriteStops(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if f, err := Write(ctx, sample(), nil, nil); !errors.Is(err, context.Canceled) || len(f.Text) != 0 {
		t.Errorf("got %d bytes and %v", len(f.Text), err)
	}
}
