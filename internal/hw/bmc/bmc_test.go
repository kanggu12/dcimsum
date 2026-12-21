package bmc

import (
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

func TestParseAddress(t *testing.T) {
	cases := map[string]Address{
		"10.0.0.5":                   {Host: "10.0.0.5"},
		" 10.0.0.5 ":                 {Host: "10.0.0.5"},
		"bmc01:8443":                 {Host: "bmc01", Port: 8443},
		"https://10.0.0.5/":          {Scheme: "https", Host: "10.0.0.5"},
		"https://bmc01:8443/redfish": {Scheme: "https", Host: "bmc01", Port: 8443},
		"http://bmc01":               {Scheme: "http", Host: "bmc01"},
		"fd00::5":                    {Host: "fd00::5"},
		"[fd00::5]":                  {Host: "fd00::5"},
		"[fd00::5]:623":              {Host: "fd00::5", Port: 623},
	}
	for in, want := range cases {
		got, err := ParseAddress(in)
		if err != nil || got != want {
			t.Errorf("ParseAddress(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "bmc:0", "bmc:65536", "bmc:x", "ftp://bmc", "https://", "a b", "bmc/x"} {
		if _, err := ParseAddress(bad); err == nil {
			t.Errorf("ParseAddress(%q) worked", bad)
		}
	}
	a, _ := ParseAddress("fd00::5")
	if a.HostPort(443) != "[fd00::5]:443" || a.PortOr(623) != 623 {
		t.Errorf("%s %d", a.HostPort(443), a.PortOr(623))
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		" ABC123 ": "ABC123", "To Be Filled By O.E.M.": "", "Not Specified": "", "N/A": "",
		"00000000-0000-0000-0000-000000000000": "", "0": "", "x\x00\x00": "x",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMAC(t *testing.T) {
	for in, want := range map[string]string{
		"AA:BB:CC:DD:EE:FF": "aa:bb:cc:dd:ee:ff", "aa-bb-cc-dd-ee-ff": "aa:bb:cc:dd:ee:ff",
		"00:00:00:00:00:00": "", "": "", "nonsense": "",
	} {
		if got := MAC(in); got != want {
			t.Errorf("MAC(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	s := Sensor{LowerCritical: Float(5), LowerWarning: Float(10), UpperWarning: Float(80), UpperCritical: Float(90)}
	for v, want := range map[float64]string{50: OK, 10: Warning, 4: Critical, 80: Warning, 95: Critical} {
		s.Value = Float(v)
		if got := Judge(&s); got != want {
			t.Errorf("%v: %s, want %s", v, got, want)
		}
	}
	if Judge(&Sensor{Value: Float(1)}) != Unknown || Judge(&Sensor{}) != Unknown {
		t.Error("a sensor without thresholds or reading was judged")
	}
}

func TestScopes(t *testing.T) {
	// Every fact a status read covers is a registered bmc fact.
	for _, k := range Keys(collect.Status) {
		f, ok := facts.Lookup(k)
		if !ok || f.Source != "bmc" {
			t.Errorf("status key %s is not a registered bmc fact", k)
		}
	}
	// A full read covers every bmc fact, the status ones included.
	full := map[string]bool{}
	for _, k := range Keys(collect.Full) {
		full[k] = true
	}
	for _, f := range facts.All() {
		if strings.HasPrefix(f.Key, "bmc.") && !full[f.Key] {
			t.Errorf("%s is not covered by a full read", f.Key)
		}
	}
	for _, k := range Keys(collect.Status) {
		if !full[k] {
			t.Errorf("status key %s is not covered by a full read", k)
		}
	}
	if Owns(collect.Status, "bmc.sel") || !Owns(collect.Full, "bmc.sel") || !Owns(collect.Status, "bmc.sensors") {
		t.Error("Owns is wrong about bmc.sel or bmc.sensors")
	}
}

func TestCatalog(t *testing.T) {
	// The keys the pages already read from core.go stay as they were.
	core := map[string]facts.Type{
		"bmc.power_state": facts.String, "bmc.power_watts": facts.Number, "bmc.inlet_temp_c": facts.Number,
		"bmc.system.manufacturer": facts.String, "bmc.system.model": facts.String, "bmc.system.serial": facts.String,
		"bmc.memory_total_bytes": facts.Integer, "bmc.cpu_model": facts.String,
	}
	for k, typ := range core {
		if f, ok := facts.Lookup(k); !ok || f.Type != typ {
			t.Errorf("%s is %v", k, f)
		}
	}
	for _, f := range facts.All() {
		if !strings.HasPrefix(f.Key, "bmc.") {
			continue
		}
		if f.Source != "bmc" {
			t.Errorf("%s has source %s", f.Key, f.Source)
		}
		if f.Type == facts.Table {
			cols := map[string]bool{}
			for _, c := range f.Columns {
				cols[c.Key] = true
			}
			if !cols[f.Identity] {
				t.Errorf("%s: identity %q is not a column", f.Key, f.Identity)
			}
		}
	}
}

func TestFinish(t *testing.T) {
	r := NewResult()
	r.Facts["bmc.power_state"] = "on"
	r.Missing["bmc.sensors"] = "error"
	r.Missing["bmc.power_state"] = "error"
	// A reason for a fact outside the scope means nothing to a status run.
	r.Missing["bmc.sel"] = "error"
	Finish(r, collect.Status)
	want := map[string]string{"bmc.sensors": "error", "bmc.power_watts": "unsupported", "bmc.inlet_temp_c": "unsupported", "bmc.health": "unsupported", "bmc.leaks": "unsupported"}
	if len(r.Missing) != len(want) {
		t.Errorf("missing %v, want %v", r.Missing, want)
	}
	for k, v := range want {
		if r.Missing[k] != v {
			t.Errorf("missing %s = %q, want %q", k, r.Missing[k], v)
		}
	}
}

func TestCheck(t *testing.T) {
	good := func() *collect.Result {
		r := NewResult()
		r.Facts["bmc.power_state"] = "on"
		r.Facts["bmc.cpu_count"] = int64(2)
		r.Facts["bmc.sensors"] = []map[string]any{Sensor{Name: "Inlet", Kind: Temperature, Value: Float(21), Unit: "celsius", Status: OK}.Row()}
		r.Facts["bmc.sel"] = []map[string]any{{"id": "1", "time": "2026-12-01T08:00:00Z", "severity": "info", "message": "m", "sensor": ""}}
		r.Addresses = []model.ObservedAddress{{Interface: "bmc", Address: "10.0.0.5/24", MAC: "02:00:00:00:00:05"}}
		return r
	}
	if err := Check(good()); err != nil {
		t.Fatalf("a good result: %v", err)
	}
	bad := map[string]func(r *collect.Result){
		"unknown key":  func(r *collect.Result) { r.Facts["bmc.nonsense"] = "x" },
		"ssh key":      func(r *collect.Result) { r.Facts["os.hostname"] = "x" },
		"wrong type":   func(r *collect.Result) { r.Facts["bmc.cpu_count"] = "2" },
		"bad word":     func(r *collect.Result) { r.Facts["bmc.power_state"] = "On" },
		"both":         func(r *collect.Result) { r.Missing["bmc.power_state"] = "error" },
		"bad reason":   func(r *collect.Result) { r.Missing["bmc.firmware"] = "gone" },
		"extra column": func(r *collect.Result) { r.Facts["bmc.sensors"].([]map[string]any)[0]["extra"] = 1 },
		"lacks column": func(r *collect.Result) { delete(r.Facts["bmc.sensors"].([]map[string]any)[0], "unit") },
		"column type":  func(r *collect.Result) { r.Facts["bmc.sensors"].([]map[string]any)[0]["value"] = "21" },
		"column word":  func(r *collect.Result) { r.Facts["bmc.sensors"].([]map[string]any)[0]["status"] = "OK" },
		"same identity": func(r *collect.Result) {
			r.Facts["bmc.sel"] = append(r.Facts["bmc.sel"].([]map[string]any), r.Facts["bmc.sel"].([]map[string]any)[0])
		},
		"local time": func(r *collect.Result) {
			r.Facts["bmc.sel"].([]map[string]any)[0]["time"] = "2026-12-01T08:00:00+09:00"
		},
		"not a table": func(r *collect.Result) { r.Facts["bmc.sensors"] = []any{} },
		"address":     func(r *collect.Result) { r.Addresses[0].Interface = "eth0" },
		"upper MAC":   func(r *collect.Result) { r.Addresses[0].MAC = "02:00:00:00:00:0A" },
	}
	for name, spoil := range bad {
		r := good()
		spoil(r)
		if Check(r) == nil {
			t.Errorf("%s: not caught", name)
		}
	}
}
