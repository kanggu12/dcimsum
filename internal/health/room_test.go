package health

import (
	"strings"
	"testing"
)

// What the parts of a PDU carry is held against their rating, by the limits of the settings and by what the PDU
// itself takes for right, and what the sensors of a room find is a fault of its own kind.
func TestBanksAndRooms(t *testing.T) {
	loads := func(rows ...string) string { return "[" + strings.Join(rows, ",") + "]" }
	open := func(i Input, code, subject, level string) Input {
		i.Open = map[string]string{Issue{Code: code, Subject: subject}.Key(): level}
		return i
	}
	silent := func(i Input) Input {
		i.SNMP = &Run{"failed", "timeout"}
		i.SNMPAnswered = true
		i.Silent = map[string]bool{NoSNMP: true}
		return i
	}
	bank := `{"name":"Breaker 2","kind":"breaker","current_amps":13.1,"rated_amps":16,"load_percent":81.9,"status":"ok"}`
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"a breaker over its warning", in("pdu.loads", loads(bank)), "warning snmp.bank_over Breaker 2 82 (13.1 A / 16 A)"},
		{"a breaker at what it may carry", in("pdu.loads", loads(`{"name":"Breaker 2","kind":"breaker","current_amps":16.4,"rated_amps":16,"load_percent":102.5,"status":"warning"}`)), "critical snmp.bank_over Breaker 2 102 (16.4 A / 16 A)"},
		{"a breaker that is fine", in("pdu.loads", loads(`{"name":"Breaker 1","kind":"breaker","current_amps":4,"rated_amps":16,"load_percent":25,"status":"ok"}`)), ""},
		// The limits that are set on the PDU itself count too, also where nothing gives a rating.
		{"a phase the PDU calls overloaded", in("pdu.loads", loads(`{"name":"Phase 1","kind":"phase","current_amps":9.5,"status":"critical"}`)), "critical snmp.bank_over Phase 1 10"},
		{"a phase the PDU warns of under our limit", in("pdu.loads", loads(`{"name":"Phase 1","kind":"phase","current_amps":9.5,"rated_amps":16,"load_percent":59.4,"status":"warning"}`)), "warning snmp.bank_over Phase 1 59 (9.5 A / 16 A)"},
		{"the whole of a PDU beside its phases", in("pdu.loads", loads(`{"name":"Input 1","kind":"input","current_amps":31,"rated_amps":32,"load_percent":96.9,"status":"ok"}`, `{"name":"Phase 1","kind":"phase","current_amps":9,"rated_amps":32,"load_percent":28.1,"status":"ok"}`)), ""},
		{"the whole of a PDU that has no parts", in("pdu.loads", loads(`{"name":"Input 1","kind":"input","current_amps":31,"rated_amps":32,"load_percent":96.9,"status":"ok"}`)), "warning snmp.bank_over Input 1 97 (31 A / 32 A)"},
		{"a little under the limit, and open", open(in("pdu.loads", loads(`{"name":"Breaker 2","kind":"breaker","current_amps":12.6,"rated_amps":16,"load_percent":78.8,"status":"ok"}`)), BankOver, "Breaker 2", Warning), "warning snmp.bank_over Breaker 2 79 (12.6 A / 16 A)"},
		{"well under it", open(in("pdu.loads", loads(`{"name":"Breaker 2","kind":"breaker","current_amps":12,"rated_amps":16,"load_percent":75,"status":"ok"}`)), BankOver, "Breaker 2", Warning), ""},
		{"a breaker of a PDU gone silent", silent(in("pdu.loads", loads(bank))), "warning snmp (timeout)"},

		{"water on the floor", in("env.sensors", `[{"name":"Under CRAH","kind":"water","state":"wet","status":"critical"},{"name":"Drain","kind":"water","state":"dry","status":"ok"}]`), "critical leak.detected Under CRAH"},
		{"smoke", in("env.sensors", `[{"name":"Ceiling","kind":"smoke","state":"smoke","status":"critical"},{"name":"Floor","kind":"smoke","state":"clear","status":"ok"}]`), "critical snmp.smoke Ceiling"},
		// A door is a state and no fault, whatever the unit makes of it.
		{"an open door", in("env.sensors", `[{"name":"Front door","kind":"door","state":"open","status":"critical"}]`), ""},
		{"a probe past its limit", in("env.sensors", `[{"name":"Cold aisle","kind":"temperature","value":31,"unit":"celsius","status":"warning"},{"name":"Hot aisle","kind":"temperature","value":38,"unit":"celsius","status":"ok"}]`), "warning sensor Cold aisle 31"},
		{"a contact that is in alarm", in("env.sensors", `[{"name":"Panel","kind":"contact","state":"alarm","status":"critical"}]`), "critical sensor Panel (alarm)"},
		// Water that was found before the unit went silent is still there, as far as anyone knows; how warm it was says
		// nothing of now.
		{"a unit gone silent with water and warmth", silent(in("env.sensors", `[{"name":"Under CRAH","kind":"water","state":"wet","status":"critical"},{"name":"Cold aisle","kind":"temperature","value":41,"unit":"celsius","status":"critical"}]`)), "critical leak.detected Under CRAH; warning snmp (timeout)"},

		{"a battery to be replaced", in("ups.battery_replace", `true`, "ups.self_test", `"passed"`), "warning snmp.battery_replace"},
		{"a self test that failed", in("ups.battery_replace", `false`, "ups.self_test", `"failed"`, "ups.self_test_on", `"12/01/2026"`), "warning snmp.self_test (12/01/2026)"},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s: %s\n  want %s", c.name, got, c.want)
		}
	}
	// The limits are the settings'.
	i := in("pdu.loads", loads(bank))
	i.Limits.BankWarning, i.Limits.BankCritical = 60, 81
	if got := say(Check(i)); got != "critical snmp.bank_over Breaker 2 82 (13.1 A / 16 A)" {
		t.Errorf("by other limits: %s", got)
	}
}
