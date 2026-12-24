package example

import (
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp"
)

// A person can look around in a machine of the example and try a definition on it: what it would answer is what
// it says when it is read.
func TestLookingAroundInTheExample(t *testing.T) {
	w, devices := world(t)
	for _, d := range devices {
		if d.Name != "pdu-a01-a" && d.Name != "env-1" {
			continue
		}
		read, err := w.Read(d, collect.SourceSNMP, collect.Full, noon)
		if err != nil {
			t.Fatal(err)
		}
		target := collect.SNMPTarget{Kind: d.Kind, Answers: w.SNMPAnswers(d, noon)}
		own := read.Facts["snmp.object_id"].(string)
		walk, err := snmp.New().Walk(t.Context(), target, own, "")
		if err != nil || len(walk.Values) < 20 || walk.Values[0].Value != d.RecordedModel {
			t.Fatalf("%s: %+v %v", d.Name, walk, err)
		}
		if d.Kind != "pdu" {
			continue
		}
		got, err := snmp.New().TryDefinition(t.Context(), target, []model.SNMPEntry{{Fact: "pdu.power_watts", OID: own + ".2.1.0", Scale: 0.1}, {Fact: "outlet.state", OID: own + ".3.1.2", States: map[string]string{"1": "on", "2": "off"}}})
		if err != nil || got.Entries[1].Rows != exampleOutlets || got.Entries[1].Read[0] != "on" || got.Entries[0].Problem != "" {
			t.Errorf("%+v %v", got, err)
		}
	}
}

// No breaker of the example trips and no sensor of it has found anything: its faults are the ones issues.go counts.
func TestTheRoomsOfTheExampleAreWell(t *testing.T) {
	w, devices := world(t)
	banks, sensors := 0, 0
	for _, d := range devices {
		if d.Kind != "pdu" && d.Kind != "sensor" {
			continue
		}
		for h := range 24 * 14 {
			f := w.Facts(d, collect.SourceSNMP, noon.Add(-timeOf(h)))
			for _, l := range asRows(f["pdu.loads"]) {
				banks++
				if l["load_percent"].(float64) >= health.DefaultLimits.BankWarning {
					t.Errorf("%s %v is at %v %%", d.Name, l["name"], l["load_percent"])
				}
			}
			for _, s := range asRows(f["env.sensors"]) {
				if sensors++; s["status"] != "ok" {
					t.Errorf("%s: %v", d.Name, s)
				}
			}
		}
	}
	if banks < 10000 || sensors < 2000 {
		t.Errorf("%d banks and %d sensors were looked at", banks, sensors)
	}
}

func timeOf(h int) time.Duration { return time.Duration(h) * time.Hour }

func asRows(v any) []row {
	var out []row
	list, _ := v.([]any)
	for _, r := range list {
		out = append(out, r.(row))
	}
	return out
}
