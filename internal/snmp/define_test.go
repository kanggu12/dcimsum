package snmp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// example is the enterprise of the examples of RFC 5612, for a maker that no list here is of.
const example = "1.3.6.1.4.1.32473.9.2."

// described is a definition of agent.Undescribed: phases in tenths of a watt and hundredths of an amp, outlets
// that are 1 for on and 2 for off, and a probe in tenths of a degree Fahrenheit.
func definition() model.SNMPDefinition {
	return model.SNMPDefinition{Meta: model.Meta{ID: 3, Version: 1}, SNMPDefinitionInput: model.SNMPDefinitionInput{Name: "Example PDU", ObjectID: "1.3.6.1.4.1.32473.9", Entries: []model.SNMPEntry{
		{Fact: "system.product", OID: example + "1.0"},
		{Fact: "system.serial", OID: example + "2.0"},
		{Fact: "pdu.power_watts", OID: example + "3.1.2", Scale: 0.1, Many: "sum"},
		{Fact: "phase.power_watts", OID: example + "3.1.2", Scale: 0.1},
		{Fact: "phase.current_amps", OID: example + "3.1.3", Scale: 0.001},
		{Fact: "phase.rated_amps", OID: example + "3.1.4"},
		{Fact: "outlet.name", OID: example + "4.1.2"},
		{Fact: "outlet.state", OID: example + "4.1.3", States: map[string]string{"1": "on", "2": "off"}},
		{Fact: "outlet.power_watts", OID: example + "4.1.4"},
		{Fact: "room.temperature", OID: example + "5.0", Name: "Cold aisle", Scale: 0.1, Unit: "fahrenheit"},
	}}}
}

// A device of a maker that is not known here is read as a person described it, by its sysObjectID or when it
// was picked for the definition, and a short reading asks for what moves alone.
func TestADescribedDevice(t *testing.T) {
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.Undescribed("pdu-x")})
	r.target.Definitions = []model.SNMPDefinition{definition()}
	res, _, _, err := r.read(collect.Full)
	if err != nil {
		t.Fatal(err)
	}
	check(t, res)
	want := func(res *collect.Result) {
		t.Helper()
		has(t, res.Facts, map[string]any{"pdu.power_watts": 1560.0, "pdu.current_amps": 2.5})
		has(t, at(t, res, "pdu.loads", "Phase 3"), map[string]any{"kind": "phase", "current_amps": 2.5, "rated_amps": 16.0, "load_percent": 15.6, "power_watts": 530.0})
		has(t, at(t, res, "pdu.outlets", "6"), map[string]any{"name": "srv6", "state": "off", "power_watts": 600.0})
		has(t, at(t, res, "env.sensors", "Cold aisle"), map[string]any{"kind": "temperature", "value": 24.0, "unit": "celsius"})
	}
	want(res)
	has(t, res.Facts, map[string]any{"system.product": "EX-PDU 24", "system.serial": "LSX24000999"})
	short, asked, _, err := r.read(collect.Status)
	if err != nil {
		t.Fatal(err)
	}
	want(short)
	if asked > 3 {
		t.Errorf("a short reading asked %d questions", asked)
	}
	// Without the definition the device says nothing, and one that does not fit it changes nothing.
	other := definition()
	other.ObjectID = "1.3.6.1.4.1.32473.90"
	r.target.Definitions = []model.SNMPDefinition{other}
	if res, _, _, err = r.read(collect.Full); err != nil || res.Facts["pdu.power_watts"] != nil {
		t.Errorf("read by a definition of another device: %v %v", res.Facts["pdu.power_watts"], err)
	}
	// Picked by hand it holds whatever the device says it is.
	r.target.Picked = 3
	if res, _, _, err = r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	want(res)
}

// Of the definitions that fit a device the one with the longest sysObjectID is taken.
func TestTheNearestDefinitionIsTaken(t *testing.T) {
	of := func(id int64, object string) model.SNMPDefinition {
		return model.SNMPDefinition{Meta: model.Meta{ID: id}, SNMPDefinitionInput: model.SNMPDefinitionInput{ObjectID: object}}
	}
	list := []model.SNMPDefinition{of(1, "1.3.6.1.4.1.32473"), of(2, "1.3.6.1.4.1.32473.9.1"), of(3, "1.3.6.1.4.1.32473.9"), of(4, "")}
	for id, want := range map[string]int64{"1.3.6.1.4.1.32473.9.1": 2, "1.3.6.1.4.1.32473.9.1.4": 2, "1.3.6.1.4.1.32473.9.12": 3, "1.3.6.1.4.1.32473.1": 1, "1.3.6.1.4.1.324731": 0} {
		got := int64(0)
		if d := definitionFor(list, 0, id); d != nil {
			got = d.ID
		}
		if got != want {
			t.Errorf("%s is read by %d, want %d", id, got, want)
		}
	}
	if d := definitionFor(list, 4, "1.3.6.1.4.1.32473.9.1"); d == nil || d.ID != 4 {
		t.Errorf("picked for 4 and read by %+v", d)
	}
}

// Every fact that an entry can be is one of the catalog's, or a column of one, and the facts that are states
// have the words that the readers here use.
func TestWhatAnEntryCanBe(t *testing.T) {
	for _, f := range model.SNMPFacts {
		table, _, _ := strings.Cut(f, ".")
		if InTable(f) || table == "room" {
			continue
		}
		if c, ok := facts.Lookup(f); !ok || c.Source != "snmp" && !c.SNMP {
			t.Errorf("%s is no fact that SNMP tells", f)
		}
	}
	for f, words := range model.SNMPStates {
		if !slices.Contains(model.SNMPFacts, f) {
			t.Errorf("%s has words and is no fact of an entry", f)
		}
		if kind, ok := strings.CutPrefix(f, "room."); ok && !slices.Equal(words, []string{twoStates[kind][0], twoStates[kind][1]}) {
			t.Errorf("%s has %v, and the readers %v", f, words, twoStates[kind])
		}
	}
	for _, c := range []struct {
		entry model.SNMPEntry
		bad   bool
	}{
		{model.SNMPEntry{Fact: "outlet.state", OID: "1.3.6", States: map[string]string{"1": "on"}}, false},
		{model.SNMPEntry{Fact: "outlet.state", OID: "1.3.6"}, true},
		{model.SNMPEntry{Fact: "outlet.state", OID: "1.3.6", States: map[string]string{"1": "lit"}}, true},
		{model.SNMPEntry{Fact: "pdu.power_watts", OID: "1.3.6"}, false},
		{model.SNMPEntry{Fact: "pdu.power_watts", OID: "1.3.6", Unit: "kilowatts"}, false},
		{model.SNMPEntry{Fact: "pdu.power_watts", OID: "1.3.6", Unit: "amps"}, true},
		{model.SNMPEntry{Fact: "outlet.name", OID: "1.3.6", Unit: "amps"}, true},
	} {
		if at, _, why := CheckEntries([]model.SNMPEntry{c.entry}); (at >= 0) != c.bad {
			t.Errorf("%+v: %d %s", c.entry, at, why)
		}
	}
}

// Units and scales come to the unit that is kept.
func TestUnitsOfADefinition(t *testing.T) {
	v := agent.NewValues().Int("1.3.6.1.9.1.0", 752).Text("1.3.6.1.9.2.0", "24.5").Int("1.3.6.1.9.3.0", 29665)
	for _, c := range []struct {
		entry model.SNMPEntry
		want  string
	}{
		{model.SNMPEntry{Fact: "cooling.supply_c", OID: "1.3.6.1.9.1.0", Scale: 0.1, Unit: "fahrenheit"}, "24 °C"},
		{model.SNMPEntry{Fact: "cooling.supply_c", OID: "1.3.6.1.9.3.0", Scale: 0.01, Unit: "kelvin"}, "23.5 °C"},
		// Some devices send a number as text.
		{model.SNMPEntry{Fact: "pdu.power_watts", OID: "1.3.6.1.9.2.0", Unit: "kilowatts"}, "24500 W"},
		{model.SNMPEntry{Fact: "ups.runtime_seconds", OID: "1.3.6.1.9.1.0", Unit: "minutes"}, "45120 s"},
		{model.SNMPEntry{Fact: "ups.runtime_seconds", OID: "1.3.6.1.9.1.0", Unit: "ticks"}, "7.52 s"},
		{model.SNMPEntry{Fact: "pdu.current_amps", OID: "1.3.6.1.9.1.0", Unit: "milliamps"}, "0.75 A"},
	} {
		got, err := try(t, v, c.entry)
		if err != nil || got.Entries[0].Read[0] != c.want {
			t.Errorf("%+v: %+v %v, want %s", c.entry, got, err, c.want)
		}
	}
}

func try(t *testing.T, v *agent.Values, entries ...model.SNMPEntry) (*model.SNMPTryResult, error) {
	t.Helper()
	target := serve(t, &agent.Agent{Community: "c", Values: v})
	return New().TryDefinition(t.Context(), target, entries)
}

// Tried on a device, each entry says what came back and what it was read as, or why it was nothing.
func TestTryADefinition(t *testing.T) {
	d := definition()
	entries := append(d.Entries,
		model.SNMPEntry{Fact: "ups.charge_pct", OID: "1.3.6.1.4.1.32473.77.0"},
		model.SNMPEntry{Fact: "ups.charge_pct", OID: example + "1.0"},
		model.SNMPEntry{Fact: "cooling.mode", OID: example + "5.0", States: map[string]string{"1": "on"}})
	got, err := try(t, agent.Undescribed("pdu-x"), entries...)
	if err != nil {
		t.Fatal(err)
	}
	e := got.Entries
	if len(e) != len(entries) || e[0].Read[0] != "EX-PDU 24" || e[2].Rows != 3 || e[2].Answers[1].Value != "5200" || e[2].Read[1] != "520 W" || e[2].Answers[1].OID != example+"3.1.2.2" {
		t.Errorf("%+v", e[:3])
	}
	if e[7].Read[4] != "on" || len(e[7].Answers) != 5 || e[7].Rows != 6 || e[9].Read[0] != "24 °C" {
		t.Errorf("%+v %+v", e[7], e[9])
	}
	for i, want := range map[int]string{10: "not_there", 11: "no_number", 12: "no_word"} {
		if e[i].Problem != want {
			t.Errorf("entry %d: %q, want %q", i, e[i].Problem, want)
		}
	}
	// Of the short reading are the values that move: 3 watts twice, 3 amps, 6 states, 6 watts, and 3 more.
	if got.Short != 24 || got.Questions == 0 {
		t.Errorf("%d values a short reading, %d questions", got.Short, got.Questions)
	}
	// A device that is not there is an error and not a list of nothing.
	target := serve(t, &agent.Agent{Community: "c", Values: agent.NewValues(), Fault: func(int, string, int) agent.Fault { return agent.Silent }})
	if _, err := New().TryDefinition(t.Context(), target, entries); collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("%v", err)
	}
}

// A definition has bounds: of a column 64 rows are read, and a short reading asks for 200 values at most,
// however much a definition names.
func TestADefinitionHasBounds(t *testing.T) {
	v := agent.Undescribed("pdu-x")
	for col := 1; col <= 6; col++ {
		for i := 1; i <= 90; i++ {
			v.Int(fmt.Sprintf("%s8.1.%d.%d", example, col, i), int64(i))
		}
	}
	d := definition()
	d.Entries = nil
	for col := 1; col <= 6; col++ {
		d.Entries = append(d.Entries, model.SNMPEntry{Fact: "room.temperature", OID: fmt.Sprintf("%s8.1.%d", example, col), Name: fmt.Sprintf("Row %d", col)})
	}
	got, err := try(t, v, d.Entries...)
	if err != nil || got.Entries[0].Rows != model.MaxSNMPRows || got.Entries[0].Problem != "too_many" {
		t.Fatalf("%+v %v", got, err)
	}
	r := readerOf(t, "sensor", &agent.Agent{Values: v})
	r.target.Definitions = []model.SNMPDefinition{d}
	for _, scope := range []collect.Scope{collect.Full, collect.Status} {
		res, asked, _, err := r.read(scope)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(res.Facts["env.sensors"].([]any)); n != model.MaxSNMPShort {
			t.Errorf("%d sensors, want %d", n, model.MaxSNMPShort)
		}
		if scope == collect.Status && asked > model.MaxSNMPShort/perQuestion+2 {
			t.Errorf("a short reading asked %d questions", asked)
		}
	}
}

// The look around gives a part of the tree at a time and says where to go on, and never the community.
func TestWalk(t *testing.T) {
	v := agent.Undescribed("pdu-x")
	v.Text(example+"0.1.0", "c")
	for i := 1; i <= 250; i++ {
		v.Int(fmt.Sprintf("%s9.%d.0", example, i), int64(i))
	}
	target := serve(t, &agent.Agent{Community: "c", Values: v})
	rd := New()
	first, err := rd.Walk(t.Context(), target, "1.3.6.1.4.1.32473.9.2", "")
	if err != nil || len(first.Values) != walkRows || first.Next != first.Values[walkRows-1].OID {
		t.Fatalf("%d values, next %q, %v", len(first.Values), first.Next, err)
	}
	if first.Values[0].Value != "(community)" {
		t.Errorf("the community is shown: %+v", first.Values[0])
	}
	if first.Values[1].Value != "EX-PDU 24" || first.Values[1].Type != "OctetString" {
		t.Errorf("%+v", first.Values[1])
	}
	second, err := rd.Walk(t.Context(), target, "1.3.6.1.4.1.32473.9.2", first.Next)
	if err != nil || second.Next != "" || compareOIDs(second.Values[0].OID, first.Next) <= 0 {
		t.Fatalf("%+v %v", second, err)
	}
	seen := map[string]bool{}
	for _, x := range append(first.Values, second.Values...) {
		if seen[x.OID] {
			t.Errorf("%s twice", x.OID)
		}
		seen[x.OID] = true
	}
	if !seen[example+"9.250.0"] {
		t.Error("the last one is not there")
	}
	// A place with nothing under it is an empty look.
	if none, err := rd.Walk(t.Context(), target, "1.3.6.1.4.1.99", ""); err != nil || len(none.Values) != 0 || none.Next != "" {
		t.Errorf("%+v %v", none, err)
	}
}

// A device that answers slowly is looked at for as long as a look may take, and what came by then is given
// with where to go on.
func TestAWalkEndsInItsTime(t *testing.T) {
	v := agent.NewValues()
	for i := 1; i <= 100; i++ {
		v.Int(fmt.Sprintf("1.3.6.1.4.1.32473.1.%d.0", i), 1)
	}
	target := serve(t, &agent.Agent{Community: "c", Values: v, Lag: 200 * time.Millisecond, Size: 260})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	start := time.Now()
	got, err := New().Walk(ctx, target, "1.3.6.1.4.1.32473", "")
	if err != nil || len(got.Values) == 0 || got.Next == "" || time.Since(start) > 4*time.Second {
		t.Errorf("%v values and next %v after %s: %v", got, err, time.Since(start), err)
	}
}

// The devices of the example have no address: what they would answer is played, and tried and walked alike.
func TestAnswersThatArePlayed(t *testing.T) {
	target := collect.SNMPTarget{Kind: "pdu", Answers: []collect.SNMPAnswer{{OID: example + "3.1.2.10", Value: 7}, {OID: example + "3.1.2.2", Value: int64(5200)}, {OID: example + "1.0", Value: "EX-PDU 24"}}}
	got, err := New().TryDefinition(t.Context(), target, []model.SNMPEntry{{Fact: "system.product", OID: example + "1.0"}, {Fact: "pdu.power_watts", OID: example + "3.1.2", Scale: 0.1}})
	if err != nil || len(got.Entries[0].Read) == 0 || got.Entries[0].Read[0] != "EX-PDU 24" || got.Entries[1].Read[0] != "520 W" || got.Entries[1].Rows != 2 {
		t.Errorf("%+v %v", got, err)
	}
	walk, err := New().Walk(t.Context(), target, "1.3.6.1.4.1", "")
	if err != nil || len(walk.Values) != 3 || walk.Values[2].OID != example+"3.1.2.10" || walk.Next != "" {
		t.Errorf("%+v %v", walk, err)
	}
}
