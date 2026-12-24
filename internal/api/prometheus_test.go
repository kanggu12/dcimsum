package api

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// /metrics takes a token and nothing else, and says how the devices are.
func TestMetricsForPrometheus(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": `Hall "A"`, "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201)
	id := int64(a.do("POST", "/devices", map[string]any{"name": "node-1", "kind": "server", "rack_id": 1, "position_u": 1, "host_ip": "192.0.2.1", "bmc_address": "192.0.2.2", "bmc_protocol": "auto"}).want(t, 201).body["id"].(float64))
	a.do("POST", "/devices", map[string]any{"name": "never-read", "kind": "server"}).want(t, 201)
	// dev is the device whose runs are stored.
	dev := id
	run := func(source, outcome, class string, facts map[string]any) {
		t.Helper()
		var obs *store.Observation
		if facts != nil {
			obs = &store.Observation{Facts: facts}
		}
		if err := e.st.Write(ctx, func(tx *sql.Tx) error {
			n, err := e.st.StartRun(ctx, tx, dev, source, "full", nil)
			if err != nil {
				return err
			}
			return e.st.FinishRun(ctx, tx, n, dev, source, obs, outcome, class, "", 10)
		}); err != nil {
			t.Fatal(err)
		}
	}
	run("redfish", "ok", "", map[string]any{"bmc.power_watts": 412.5, "bmc.inlet_temp_c": 34.0, "bmc.power_state": "on", "bmc.firmware": "1.21.4", "bmc.system.model": "EX-1", "bmc.bios.version": "2.4.1",
		"bmc.psus":    []any{map[string]any{"name": "PSU1", "state": "ok", "capacity_watts": 1600.0}, map[string]any{"name": "PSU2", "state": "critical", "capacity_watts": 1600.0}},
		"bmc.sensors": []any{map[string]any{"name": "CPU1", "kind": "temperature", "value": 80.0, "unit": "celsius", "status": "ok", "upper_critical": 95.0}, map[string]any{"name": "FAN1", "kind": "fan", "value": 9000.0, "unit": "rpm", "status": "ok"}}})
	run("ssh", "ok", "", map[string]any{"load.avg_1m": 2.5, "cpu.busy_percent": 31.0, "pressure.cpu_percent": 12.0, "pressure.io_percent": 3.5})
	dev = int64(a.do("POST", "/devices", map[string]any{"name": "leaf-1", "kind": "switch", "host_ip": "192.0.2.3", "snmp_enabled": true}).want(t, 201).body["id"].(float64))
	run("snmp", "ok", "", map[string]any{"uptime.seconds": 5})
	// A UPS that runs on its battery, a cooling unit, and a PDU that measures what a rack draws.
	for name, facts := range map[string]map[string]any{
		"ups-1":  {"ups.charge_pct": 91.0, "ups.load_pct": 42.0, "ups.on_battery": true, "ups.runtime_seconds": 1500.0},
		"crah-1": {"cooling.supply_c": 18.5, "cooling.return_c": 29.0, "cooling.fan_pct": 65.0, "cooling.leak": false},
		"pdu-1": {"pdu.power_watts": 903.5, "pdu.current_amps": 4.1, "pdu.loads": []any{map[string]any{"name": "Breaker 1", "kind": "breaker", "current_amps": 4.1, "rated_amps": 16, "load_percent": 25.6, "status": "ok"}},
			"env.sensors": []any{map[string]any{"name": "Cold aisle", "kind": "temperature", "value": 23.5, "unit": "celsius"}, map[string]any{"name": "Cold aisle humidity", "kind": "humidity", "value": 44, "unit": "percent"}, map[string]any{"name": "Floor", "kind": "water", "state": "wet", "status": "ok"}, map[string]any{"name": "Door", "kind": "door", "state": "closed", "status": "ok"}}},
	} {
		in := map[string]any{"name": name, "kind": map[string]string{"ups-1": "ups", "crah-1": "cooling", "pdu-1": "pdu"}[name], "host_ip": map[string]string{"ups-1": "192.0.2.4", "crah-1": "192.0.2.5", "pdu-1": "192.0.2.6"}[name], "snmp_enabled": true}
		if name == "pdu-1" {
			in["pdu_volts"], in["pdu_amps"], in["rack_id"] = 230, 32, 1
		}
		dev = int64(a.do("POST", "/devices", in).want(t, 201).body["id"].(float64))
		run("snmp", "ok", "", facts)
	}
	dev = id
	// A room and a rack of the same names in another site, this rack with limits. Two
	// devices of half depth share a unit, one on each face, and a third takes two units.
	a.do("POST", "/sites", map[string]any{"name": "Annex"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 2, "name": `Hall "A"`, "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 2, "name": "A01", "x_mm": 0, "y_mm": 0, "height_u": 24, "power_budget_w": 6000, "max_weight_kg": 900.5}).want(t, 201)
	for _, d := range []map[string]any{
		{"name": "front-half", "position_u": 3, "face": "front", "full_depth": false, "weight_kg": 9.1},
		{"name": "rear-half", "position_u": 3, "face": "rear", "full_depth": false, "weight_kg": 12.4},
		{"name": "two-units", "position_u": 10, "height_u": 2},
	} {
		d["kind"], d["rack_id"] = "server", 2
		a.do("POST", "/devices", d).want(t, 201)
	}
	a.do("POST", "/rack-reservations", map[string]any{"rack_id": 2, "name": "to come", "position_u": 14, "height_u": 6}).want(t, 201)

	ts := httptest.NewServer(e.srv.Metrics())
	defer ts.Close()
	ask := func(method, token string) (int, string, http.Header) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+"/metrics", nil)
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		// Signed in as a browser is: the cookie of the session goes along.
		for _, c := range a.http.Jar.Cookies(req.URL) {
			req.AddCookie(c)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	if code, body, h := ask("GET", ""); code != 401 || h.Get("WWW-Authenticate") == "" || strings.Contains(body, "dcimsum_device") {
		t.Fatalf("without a token: %d %s", code, body)
	}
	if code, _, _ := ask("GET", "Bearer dcs_nonsense"); code != 401 {
		t.Fatalf("a token nobody made: %d", code)
	}
	tok := a.do("POST", "/tokens", map[string]any{"name": "prometheus", "scope": "viewer"}).want(t, 201).body
	token := "Bearer " + tok["text"].(string)
	if code, _, _ := ask("POST", token); code != 405 {
		t.Fatalf("a write: %d", code)
	}
	code, body, h := ask("GET", token)
	if code != 200 || h.Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatalf("%d %v %s", code, h, body)
	}
	for _, l := range []string{
		`dcimsum_device_info{device="node-1",id="1",kind="server",status="active",site="Main",room="Hall \"A\"",rack="A01"} 1`,
		`dcimsum_device_info{device="never-read",id="2",kind="server",status="active",site="",room="",rack=""} 1`,
		`dcimsum_rack_units{site="Main",room="Hall \"A\"",rack="A01"} 42`, `dcimsum_rack_units_used{site="Main",room="Hall \"A\"",rack="A01"} 1`,
		`dcimsum_rack_power_limit_watts{site="Annex",room="Hall \"A\"",rack="A01"} 6000`,
		`dcimsum_rack_units{site="Annex",room="Hall \"A\"",rack="A01"} 24`, `dcimsum_rack_units_used{site="Annex",room="Hall \"A\"",rack="A01"} 3`,
		`dcimsum_rack_units_reserved{site="Annex",room="Hall \"A\"",rack="A01"} 6`, `dcimsum_rack_units_reserved{site="Main",room="Hall \"A\"",rack="A01"} 0`,
		`dcimsum_rack_weight_limit_kilograms{site="Annex",room="Hall \"A\"",rack="A01"} 900.5`, `dcimsum_rack_weight_kilograms{site="Annex",room="Hall \"A\"",rack="A01"} 21.5`,
		`dcimsum_rack_devices_without_weight{site="Annex",room="Hall \"A\"",rack="A01"} 1`, `dcimsum_rack_devices_without_weight{site="Main",room="Hall \"A\"",rack="A01"} 2`,
		`dcimsum_device_health{device="node-1"} 2`, `dcimsum_device_health{device="never-read"} -1`, `dcimsum_device_issues{device="node-1"} 2`,
		`dcimsum_device_power_watts{device="node-1"} 412.5`, `dcimsum_device_inlet_temperature_celsius{device="node-1"} 34`,
		`dcimsum_device_cpu_usage_ratio{device="node-1"} 0.31`, `dcimsum_device_load1{device="node-1"} 2.5`,
		`dcimsum_device_waiting_ratio{device="node-1",resource="cpu"} 0.12`, `dcimsum_device_waiting_ratio{device="node-1",resource="io"} 0.035`,
		`dcimsum_device_powered_on{device="node-1"} 1`, `dcimsum_device_temperature_margin_celsius{device="node-1"} 15`,
		`dcimsum_device_power_supplies{device="node-1",state="ok"} 1`, `dcimsum_device_power_supplies{device="node-1",state="failed"} 1`, `dcimsum_device_fans{device="node-1",state="ok"} 1`, `dcimsum_device_fans{device="node-1",state="failed"} 0`,
		`dcimsum_device_bmc_info{device="node-1",model="EX-1",firmware="1.21.4",bios="2.4.1"} 1`,
		`dcimsum_ups_battery_charge_ratio{device="ups-1"} 0.91`, `dcimsum_ups_load_ratio{device="ups-1"} 0.42`, `dcimsum_ups_on_battery{device="ups-1"} 1`, `dcimsum_ups_battery_runtime_seconds{device="ups-1"} 1500`,
		`dcimsum_cooling_supply_temperature_celsius{device="crah-1"} 18.5`, `dcimsum_cooling_return_temperature_celsius{device="crah-1"} 29`, `dcimsum_cooling_fan_ratio{device="crah-1"} 0.65`, `dcimsum_cooling_leak{device="crah-1"} 0`,
		`dcimsum_pdu_power_watts{device="pdu-1"} 903.5`, `dcimsum_pdu_rated_watts{device="pdu-1"} 7360`,
		`dcimsum_pdu_part_current_amperes{device="pdu-1",part="Breaker 1",kind="breaker"} 4.1`, `dcimsum_pdu_part_rated_amperes{device="pdu-1",part="Breaker 1",kind="breaker"} 16`, `dcimsum_pdu_part_load_ratio{device="pdu-1",part="Breaker 1",kind="breaker"} 0.256`,
		`dcimsum_sensor_temperature_celsius{device="pdu-1",sensor="Cold aisle"} 23.5`, `dcimsum_sensor_humidity_ratio{device="pdu-1",sensor="Cold aisle humidity"} 0.44`,
		`dcimsum_sensor_found{device="pdu-1",sensor="Floor",kind="water"} 1`, `dcimsum_sensor_found{device="pdu-1",sensor="Door",kind="door"} 0`, `dcimsum_rack_power_watts{site="Main",room="Hall \"A\"",rack="A01"} 903.5`,
		`dcimsum_issues{code="inlet",level="warning"} 1`, `dcimsum_jobs{state="queued"} 0`, `dcimsum_alerts_waiting 0`, `dcimsum_build_info{version="test"} 1`,
		`dcimsum_database_info{kind="` + string(e.st.Kind()) + `",version="` + e.st.ServerVersion() + `"} 1`,
	} {
		if !strings.Contains(body, "\n"+l+"\n") {
			t.Errorf("no line %s", l)
		}
	}
	for _, name := range []string{"dcimsum_database_size_bytes", "dcimsum_data_disk_size_bytes", "dcimsum_data_disk_free_bytes"} {
		if !strings.Contains(body, "\n"+name+" ") {
			t.Errorf("no %s", name)
		}
	}
	checkExposition(t, body)
	// A rack nobody gave a limit has no line for one: nought would say that it may draw nothing.
	if strings.Contains(body, `power_limit_watts{site="Main"`) {
		t.Errorf("a limit for a rack without one:\n%s", body)
	}
	// Nor one for a weight that nobody has said.
	if strings.Contains(body, `kilograms{site="Main"`) {
		t.Errorf("a weight for a rack without one:\n%s", body)
	}
	// The same count as the rack list and the pages show.
	if used := a.do("GET", "/racks/2", nil).want(t, 200).body["used_u"]; used != 3.0 {
		t.Errorf("the rack itself says %v units are used", used)
	}

	// A switch that only SNMP reads is as healthy as one read over SSH.
	if !strings.Contains(body, `read_timestamp_seconds{device="leaf-1",source="snmp"}`) || !strings.Contains(body, `dcimsum_device_health{device="leaf-1"} 0`) {
		t.Errorf("a switch read over SNMP:\n%s", body)
	}

	// The BMC no longer answers: its readings go, the rest stays, and its last time is there.
	run("redfish", "failed", "unreachable", nil)
	e.srv.metrics = kept[[]byte]{}
	_, body, _ = ask("GET", token)
	if strings.Contains(body, `powered_on{device="node-1"}`) || !strings.Contains(body, `waiting_ratio{device="node-1",resource="cpu"}`) {
		t.Errorf("what each side says after the BMC is gone:\n%s", body)
	}
	if strings.Contains(body, `power_watts{device="node-1"}`) || !strings.Contains(body, `load1{device="node-1"} 2.5`) || !strings.Contains(body, `read_timestamp_seconds{device="node-1",source="bmc"}`) {
		t.Errorf("after the BMC is gone:\n%s", body)
	}
	a.do("DELETE", fmt.Sprintf("/tokens/%v", tok["token"].(map[string]any)["id"]), nil).want(t, 204)
	if code, _, _ := ask("GET", token); code != 401 {
		t.Fatalf("a revoked token: %d", code)
	}
}

// counted is a collector that has read devices.
type counted struct{ Collector }

func (counted) Counts() map[[2]string]int64 {
	return map[[2]string]int64{{"ssh", "ok"}: 5, {"redfish", "ok"}: 3, {"ipmi", "ok"}: 2}
}

// Both protocols of a BMC count under the source that the time of the last read has for it.
func TestCollectionsAreCountedBySource(t *testing.T) {
	e := newEnv(t)
	e.srv.collect = counted{}
	b, err := e.srv.metricsText(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	checkExposition(t, string(b))
	for _, want := range []string{
		`dcimsum_collections_total{source="ssh",protocol="ssh",outcome="ok"} 5`,
		`dcimsum_collections_total{source="bmc",protocol="redfish",outcome="ok"} 3`,
		`dcimsum_collections_total{source="bmc",protocol="ipmi",outcome="ok"} 2`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
}

// checkExposition holds a text against the rules of the format that a scraper trips over: every
// sample under its own family, and no series twice.
func checkExposition(t *testing.T, body string) {
	t.Helper()
	family, families, seen := "", map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if rest, ok := strings.CutPrefix(l, "# TYPE "); ok {
			family, _, _ = strings.Cut(rest, " ")
			if families[family] {
				t.Errorf("%s is declared twice", family)
			}
			families[family] = true
			continue
		}
		if strings.HasPrefix(l, "# HELP ") {
			continue
		}
		at := strings.LastIndex(l, " ")
		if at < 0 || !strings.HasPrefix(l, family) || seen[l[:at]] {
			t.Errorf("out of place under %s: %q", family, l)
			continue
		}
		seen[l[:at]] = true
	}
}

// BenchmarkMetrics is one scrape of a site of 20,000 devices, all of them read and one in twenty
// with a fault.
func BenchmarkMetrics(b *testing.B) {
	e := newBenchEnv(b)
	for b.Loop() {
		body, err := e.metricsText(context.Background())
		if err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(len(body)))
	}
}

func newBenchEnv(b *testing.B) *Server {
	b.Helper()
	st, err := store.Open(context.Background(), storetest.Where(b, b.TempDir()+"/dcimsum.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { st.Close() })
	now := time.Now().UnixMilli()
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{
			`INSERT INTO sites (name, created_at, updated_at) VALUES ('Main', 1, 1)`,
			`INSERT INTO rooms (site_id, name, width_mm, depth_mm, created_at, updated_at) VALUES (1, 'Hall A', 90000, 90000, 1, 1)`,
			"INSERT INTO racks (room_id, name, x_mm, y_mm, created_at, updated_at) SELECT 1, 'R' || n, 0, 0, 1, 1" + storetest.Numbers(800),
			"INSERT INTO devices (name, kind, rack_id, created_at, updated_at) SELECT 'node-' || n, 'server', 1 + n % 800, 1, 1" + storetest.Numbers(20000),
			fmt.Sprintf(`INSERT INTO device_now (device_id, ssh_seen_at, bmc_seen_at, ssh_ok, bmc_ok, cpu_busy, load_1m, memory_used, disk_used, disk_mount, cpu_temp, gpu_busy, gpu_memory, gpu_temp, power_watts, inlet_temp)
				SELECT id, %d, %d, 1, 1, 31.5, 2.25, 48.5, 71.25, '/', 61, 88.5, 70.25, 71, 412.5, 24.5 FROM devices`, now, now),
			fmt.Sprintf(`INSERT INTO issues (device_id, code, level, opened_at) SELECT id, 'ssh', 'warning', %d FROM devices WHERE id %% 20 = 0`, now),
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	srv, _ := New(Config{Version: "test"}, Deps{Store: st, Log: slog.New(slog.DiscardHandler)})
	return srv
}
