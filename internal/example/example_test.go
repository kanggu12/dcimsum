package example

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

var noon = time.Date(2026, 5, 12, 12, 0, 0, 0, time.UTC)

// world gives the example's machines and the devices as they are stored.
func world(t testing.TB) (*World, []*model.Device) {
	w, err := New(examples.Example, func(context.Context, int64) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Devices []struct {
			Name, Kind, Manufacturer, Model, Serial string
			HostIP                                  string `json:"host_ip"`
			BMC                                     string `json:"bmc_address"`
			SNMP                                    bool   `json:"snmp_enabled"`
			SNMPAddress                             string `json:"snmp_address"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(examples.Example, &doc); err != nil {
		t.Fatal(err)
	}
	var out []*model.Device
	for _, d := range doc.Devices {
		str := func(s string) *string {
			if s == "" {
				return nil
			}
			return &s
		}
		out = append(out, &model.Device{DeviceInput: model.DeviceInput{Name: d.Name, Kind: d.Kind, RecordedManufacturer: d.Manufacturer, RecordedModel: d.Model, RecordedSerial: d.Serial, HostIP: str(d.HostIP), BMCAddress: str(d.BMC), SNMPEnabled: d.SNMP, SNMPAddress: str(d.SNMPAddress)}})
	}
	return w, out
}

// Every value a machine gives is one the facts catalog knows, of its type, and a row of a table
// has the catalog's columns: the pages draw these facts as they draw real ones.
func TestFactsFollowTheCatalog(t *testing.T) {
	w, devices := world(t)
	answered := 0
	for _, d := range devices {
		for _, source := range sources {
			if !has(d, source) || !Answers(d) {
				continue
			}
			for _, scope := range []collect.Scope{collect.Full, collect.Status} {
				res, err := w.Read(d, source, scope, noon)
				if err != nil {
					continue
				}
				answered++
				// As it will be stored: JSON has no difference between an int and an int64.
				b, err := json.Marshal(res.Facts)
				if err != nil {
					t.Fatal(err)
				}
				var got map[string]any
				json.Unmarshal(b, &got)
				for k, v := range got {
					checkFact(t, d.Name, source, k, v)
				}
				// Only an interface carries traffic: a power supply has a cable too. (The short
				// readings have the traffic without the list of interfaces.)
				named := map[any]bool{}
				for _, r := range rowsOf(got["net.interfaces"]) {
					named[r["name"]] = true
				}
				for _, r := range rowsOf(got["net.traffic"]) {
					if len(named) > 0 && !named[r["name"]] {
						t.Errorf("%s: traffic on %v, which is no interface of it", d.Name, r["name"])
					}
				}
			}
		}
	}
	if answered < 300 {
		t.Fatalf("only %d readings were checked", answered)
	}
}

// rowsOf are the rows of a table fact, and none for one that is not there.
func rowsOf(v any) []map[string]any {
	var out []map[string]any
	list, _ := v.([]any)
	for _, r := range list {
		out = append(out, r.(map[string]any))
	}
	return out
}

func checkFact(t *testing.T, name, source, k string, v any) {
	t.Helper()
	f, ok := facts.Lookup(k)
	if !ok || f.Source != source && (source != collect.SourceSNMP || !f.SNMP) {
		t.Errorf("%s: %s is no %s fact", name, k, source)
		return
	}
	if f.Type != facts.Table {
		checkType(t, name+" "+k, f.Type, v)
		return
	}
	rows, ok := v.([]any)
	if !ok {
		t.Errorf("%s: %s is a %T", name, k, v)
		return
	}
	seen := map[any]bool{}
	for _, r := range rows {
		m := r.(map[string]any)
		if len(m) != len(f.Columns) {
			t.Errorf("%s: %s has %d columns, the catalog %d: %v", name, k, len(m), len(f.Columns), m)
			return
		}
		for _, c := range f.Columns {
			cv, ok := m[c.Key]
			if !ok {
				t.Errorf("%s: %s has no column %s", name, k, c.Key)
			}
			if cv != nil {
				checkType(t, name+" "+k+"."+c.Key, c.Type, cv)
			}
		}
		if seen[m[f.Identity]] {
			t.Errorf("%s: %s has two rows %v", name, k, m[f.Identity])
		}
		seen[m[f.Identity]] = true
	}
}

func checkType(t *testing.T, what string, want facts.Type, v any) {
	t.Helper()
	ok := false
	switch want {
	case facts.String:
		_, ok = v.(string)
	case facts.Integer:
		n, is := v.(float64)
		ok = is && n == float64(int64(n))
	case facts.Number:
		_, ok = v.(float64)
	case facts.Bool:
		_, ok = v.(bool)
	case facts.List:
		_, ok = v.([]any)
	}
	if !ok {
		t.Errorf("%s: %v is a %T, the catalog says %s", what, v, v, want)
	}
}

// The same machine at the same time says the same, and shares stay shares.
func TestReadingsRepeatAndStayInRange(t *testing.T) {
	w, devices := world(t)
	for _, d := range devices {
		if !Answers(d) || d.HostIP == nil {
			continue
		}
		for h := range 72 {
			at := noon.Add(time.Duration(h*37) * time.Minute)
			a := w.Facts(d, collect.SourceSSH, at)
			if h == 0 && !reflect.DeepEqual(a, w.Facts(d, collect.SourceSSH, at)) {
				t.Fatalf("%s: two readings at one time differ", d.Name)
			}
			if a == nil {
				continue
			}
			if p := a["cpu.busy_percent"].(float64); p < 0 || p > 100 {
				t.Fatalf("%s: processors %v%% busy", d.Name, p)
			}
			if a["memory.used_bytes"].(int64) >= a["memory.total_bytes"].(int64) {
				t.Fatalf("%s: more memory used than there is", d.Name)
			}
			for _, r := range a["storage.filesystems"].([]any) {
				if free := r.(row)["available_bytes"].(int64); free <= 0 {
					t.Fatalf("%s: %v", d.Name, r)
				}
			}
		}
	}
}

// Only a device of the example, of a kind that answers, at an address that leads nowhere, is
// answered for.
func TestCovers(t *testing.T) {
	ctx := context.Background()
	w, err := New(examples.Example, func(_ context.Context, id int64) bool { return id == 1 })
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) *string { return &s }
	for _, c := range []struct {
		name string
		d    model.Device
		want bool
	}{
		{"a machine of the example", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "server", HostIP: at("198.51.100.11"), BMCAddress: at("192.0.2.111")}}, true},
		{"someone's own device", model.Device{Meta: model.Meta{ID: 2}, DeviceInput: model.DeviceInput{Kind: "server", HostIP: at("198.51.100.11")}}, false},
		{"given a real address", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "server", HostIP: at("10.0.0.5"), BMCAddress: at("192.0.2.111")}}, false},
		{"given a name for an address", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "server", HostIP: at("web.example.net")}}, false},
		{"no address", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "server"}}, false},
		{"a PDU read over SNMP", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "pdu", SNMPEnabled: true, SNMPAddress: at("192.0.2.21:1161")}}, true},
		{"a switch whose SNMP was given a real address", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "switch", HostIP: at("198.51.100.11"), SNMPEnabled: true, SNMPAddress: at("10.0.0.6")}}, false},
		{"a kind that says nothing", model.Device{Meta: model.Meta{ID: 1}, DeviceInput: model.DeviceInput{Kind: "pdu", HostIP: at("198.51.100.11")}}, false},
	} {
		if got := w.Covers(ctx, &c.d); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func BenchmarkFacts(b *testing.B) {
	w, devices := world(b)
	for b.Loop() {
		for _, d := range devices {
			if Answers(d) {
				w.Facts(d, collect.SourceSSH, noon)
				w.Facts(d, collect.SourceBMC, noon)
			}
		}
	}
}
