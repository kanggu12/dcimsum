package importer

// The answers are openDCIM 26.01's, recorded in a throwaway container: testdata/opendcim/README.md
// says how, and opendcimtest serves them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/importer/opendcimtest"
)

// readOpenDCIM reads the recorded openDCIM with the web server's sign-in.
func readOpenDCIM(t *testing.T) (*OpenDCIMRead, *opendcimtest.OpenDCIM) {
	t.Helper()
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	read, err := ReadOpenDCIM(context.Background(), OpenDCIMSource{ThisHost: true, URL: o.URL, Auth: OpenDCIMBasic,
		User: opendcimtest.User, Secret: opendcimtest.Password})
	if err != nil {
		t.Fatal(err)
	}
	return read, o
}

func dcimDevice(t *testing.T, read *OpenDCIMRead, name string) Device {
	t.Helper()
	i := slices.IndexFunc(read.Document.Devices, func(v Device) bool { return v.Name == name })
	if i < 0 {
		t.Fatalf("no device %s", name)
	}
	return read.Document.Devices[i]
}

func dcimRack(t *testing.T, read *OpenDCIMRead, name string) Rack {
	t.Helper()
	i := slices.IndexFunc(read.Document.Racks, func(v Rack) bool { return v.Name == name })
	if i < 0 {
		t.Fatalf("no rack %s", name)
	}
	return read.Document.Racks[i]
}

func TestReadOpenDCIM(t *testing.T) {
	read, o := readOpenDCIM(t)
	want := map[string]int{"data_centers": 2, "zones": 2, "rows": 2, "cabinets": 6, "templates": 7, "devices": 19, "power_panels": 3,
		"ports": 57, "power_ports": 47, "connections": 7, "power_connections": 10}
	if asJSON(t, read.Counts) != asJSON(t, want) {
		t.Fatalf("%s", asJSON(t, read.Counts))
	}
	// The device list is always asked for by its fields: without them it has every device's SNMP
	// community and passwords.
	for _, r := range o.Sent() {
		if strings.HasPrefix(r, "/api/v1/device?") && !strings.Contains(r, "attributes=") || r == "/api/v1/device" {
			t.Fatalf("asked for %s", r)
		}
	}
	d := read.Document
	if len(d.Sites) != 2 || d.Sites[0].Name != "DC-North" || d.Sites[0].Description != "Building 4, 1 Example Way" {
		t.Fatalf("%s", asJSON(t, d.Sites))
	}
	rooms := []string{}
	for _, r := range d.Rooms {
		rooms = append(rooms, r.Site+"/"+r.Name)
	}
	if strings.Join(rooms, ",") != "DC-North/Hall A,DC-North/Hall B,DC-South/Main room" {
		t.Fatalf("%v", rooms)
	}
	// Hall A's area on the drawing is 390 by 190 pixels, at 10 mm to a pixel.
	if r := d.Rooms[0]; r.WidthMM != 3900 || r.DepthMM != 1900 {
		t.Fatalf("%s", asJSON(t, r))
	}

	// A01 is drawn at 40,40 to 100,160 in Hall A, whose area starts at 10,10, its front up.
	a01 := dcimRack(t, read, "A01")
	if a01.Room != "Hall A" || *a01.RowLabel != "Row A" || *a01.XMM != 300 || *a01.YMM != 300 || *a01.Rotation != 180 ||
		a01.WidthMM != 600 || a01.DepthMM != 1200 || a01.HeightU != 42 || *a01.PowerBudgetW != 8000 || *a01.MaxWeightKG != 680.389 ||
		a01.Description != "Network and servers" {
		t.Fatalf("%s", asJSON(t, a01))
	}
	// B01 faces down the drawing, as dcimsum's turn 0 does.
	if b01 := dcimRack(t, read, "B01"); b01.Room != "Hall B" || *b01.XMM != 300 || *b01.YMM != 400 || *b01.Rotation != 0 {
		t.Fatalf("%s", asJSON(t, b01))
	}
	// S01 is not on a drawing: the import puts it in a row.
	if s01 := dcimRack(t, read, "S01"); s01.XMM != nil || s01.Room != "Main room" || s01.HeightU != 24 {
		t.Fatalf("%s", asJSON(t, s01))
	}

	sw := dcimDevice(t, read, "NRTH-SW01")
	if sw.Kind != "switch" || sw.Rack != "A01" || *sw.PositionU != 42 || *sw.HeightU != 1 || sw.HostIP != "10.10.0.2" ||
		sw.Manufacturer != "Arista" || sw.Model != "DCS-7050SX3-48YC8" || sw.Serial != "SN-SW-0001" || sw.AssetTag != "AT-1001" ||
		*sw.WeightKG != 9.979 || sw.Status != "active" || sw.Face != "front" || !*sw.FullDepth {
		t.Fatalf("%s", asJSON(t, sw))
	}
	// How many power supplies it has; those of a PDU are its outlets.
	if pdu := dcimDevice(t, read, "NRTH-PDU-A1"); sw.PowerInlets == nil || *sw.PowerInlets != 2 || pdu.PowerInlets != nil || dcimDevice(t, read, "NRTH-SHELF01").PowerInlets != nil {
		t.Fatalf("%s %s", asJSON(t, sw), asJSON(t, pdu))
	}
	// A primary IP that is a name is the host name.
	if v := dcimDevice(t, read, "NRTH-R660-02"); v.HostIP != "" || v.Hostname != "nrth-r660-02.example.net" || v.Status != "planned" {
		t.Fatalf("%s", asJSON(t, v))
	}
	if v := dcimDevice(t, read, "NRTH-SHELF01"); v.Face != "rear" || *v.FullDepth || v.Kind != "other" {
		t.Fatalf("%s", asJSON(t, v))
	}
	// A03 is numbered from the top: position 5 of 48 is unit 44 from the bottom.
	if v := dcimDevice(t, read, "NRTH-R660-03"); v.Rack != "A03" || *v.PositionU != 44 {
		t.Fatalf("%s", asJSON(t, v))
	}
	// The PDUs hang in no unit, and their ratings come from their breakers: 3 poles of a 208 V
	// panel, 1 pole of one, 2 poles of a 400 V one.
	for name, want := range map[string][4]int64{"NRTH-PDU-A1": {208, 30, 3, 8}, "NRTH-PDU-B1": {120, 32, 1, 8}, "STH-PDU1": {400, 16, 1, 8}} {
		v := dcimDevice(t, read, name)
		if v.Kind != "pdu" || *v.HeightU != 0 || v.PositionU != nil || *v.PDUVolts != want[0] || *v.PDUAmps != want[1] || v.PDUPhases != want[2] || *v.PDUOutlets != want[3] {
			t.Fatalf("%s: %s", name, asJSON(t, v))
		}
	}
	// The chassis's two blades take its seven units, in bays 1 and 2 of 8.
	if v := dcimDevice(t, read, "NRTH-MX01"); *v.HeightU != 0 || v.PositionU != nil {
		t.Fatalf("%s", asJSON(t, v))
	}
	for i, name := range []string{"NRTH-MX01-B1", "NRTH-MX01-B2"} {
		if v := dcimDevice(t, read, name); *v.PositionU != 20 || *v.HeightU != 7 || v.Bays != 8 || v.Bay != int64(i+1) || v.Rack != "A02" {
			t.Fatalf("%s", asJSON(t, v))
		}
	}
	if v := dcimDevice(t, read, "STH-SPARE01"); v.Rack != "" || v.Status != "offline" {
		t.Fatalf("%s", asJSON(t, v))
	}
	if v := dcimDevice(t, read, "NRTH-GPU01"); v.Status != "active" {
		t.Fatalf("%s", asJSON(t, v))
	}
	// The second device of a label is a problem, keyed by it.
	if len(read.Problems) != 1 || read.Problems[0].Key != "device NRTH-R660-01 (id 14)" || read.Problems[0].Code != "taken" || read.Problems[0].Entity != "opendcim" {
		t.Fatalf("%s", asJSON(t, read.Problems))
	}

	cable := func(a, ap, b, bp string) Cable {
		t.Helper()
		for _, k := range d.Cables {
			if k.A.Device == a && k.A.Port == ap && k.B != nil && k.B.Device == b && k.B.Port == bp {
				return k
			}
		}
		t.Fatalf("no cable %s %s to %s %s in %s", a, ap, b, bp, asJSON(t, d.Cables))
		return Cable{}
	}
	if k := cable("NRTH-SW01", "Ethernet1", "NRTH-R660-01", "Port1"); k.Color != "Blue" || k.Description != "Cable C-0001" || k.Kind != "" {
		t.Fatalf("%s", asJSON(t, k))
	}
	if k := cable("NRTH-SW01", "Ethernet5", "NRTH-GPU01", "Port1"); k.Color != "Yellow" || k.Kind != "fiber" {
		t.Fatalf("%s", asJSON(t, k))
	}
	// The patch panels' ports are pairs, F1 to F4 and R1 to R4: the switch reaches the storage over
	// the front of one, the trunk between their rear ports and the front of the other.
	for _, name := range []string{"NRTH-PP01", "NRTH-PP02"} {
		if v := dcimDevice(t, read, name); v.Kind != "patch_panel" || v.PanelPorts == nil || *v.PanelPorts != 4 || !v.Has["panel_ports"] {
			t.Fatalf("%s", asJSON(t, v))
		}
	}
	cable("NRTH-SW01", "Ethernet3", "NRTH-PP01", "F1")
	if k := cable("NRTH-PP01", "R1", "NRTH-PP02", "R1"); k.Kind != "fiber" || k.Description != "Trunk A01-B01" {
		t.Fatalf("%s", asJSON(t, k))
	}
	cable("NRTH-PP02", "F1", "NRTH-STOR01", "Port1")
	// The panels hang where their PDUs are, and each PDU's breaker is a circuit with the PDU on it,
	// named and numbered as openDCIM numbers its poles.
	if len(d.PowerSources) != 0 {
		t.Fatalf("%s", asJSON(t, d.PowerSources))
	}
	panels := []string{}
	for _, p := range d.PowerPanels {
		panels = append(panels, fmt.Sprintf("%s/%s/%s %dV %dA %d", p.Site, p.Room, p.Name, *p.Volts, *p.Amps, p.Phases))
	}
	if strings.Join(panels, ",") != "DC-North/Hall A/PP-N1 208V 225A 3,DC-North/Hall A/PP-N2 208V 225A 3,DC-South/Main room/PP-S1 400V 100A 3" {
		t.Fatalf("%v", panels)
	}
	circuits := []string{}
	for _, k := range d.PowerCircuits {
		circuits = append(circuits, fmt.Sprintf("%s %s [%s] %dV %dA %d %v", k.Panel, k.Name, k.Breaker, k.Volts, k.Amps, k.Phases, k.PDUs))
	}
	if strings.Join(circuits, ",") != "PP-N1 1-2-3 [1,2,3] 208V 30A 3 [NRTH-PDU-A1],PP-N2 2 [2] 120V 32A 1 [NRTH-PDU-B1],PP-S1 3-4 [3,4] 400V 16A 1 [STH-PDU1]" {
		t.Fatalf("%v", circuits)
	}
	// openDCIM keeps no day for these devices: it writes none as 1969-12-31, which is none here.
	for _, v := range d.Devices {
		if v.WarrantyEnds != "" || v.SupportContract != "" || v.Has["warranty_ends"] || v.Has["support_contract"] {
			t.Fatalf("%s", asJSON(t, v))
		}
	}
	// A power cable goes from the supply to the PDU's outlet, by its number.
	if k := cable("NRTH-R660-01", "PSU1", "NRTH-PDU-A1", "1"); k.Kind != "power" {
		t.Fatalf("%s", asJSON(t, k))
	}
	cable("NRTH-STOR01", "PSU1", "NRTH-PDU-A1", "5")
	cable("STH-SRV01", "PSU1", "STH-PDU1", "1")
	if len(d.Cables) != 17 {
		t.Fatalf("%d cables", len(d.Cables))
	}
	notes := []string{}
	for _, n := range read.Notes {
		notes = append(notes, n.Key)
	}
	for _, k := range []string{"cabinet A03 (id 3)", "device NRTH-MX01 (id 8)", "status Test", "zone Hall A (id 1)", "data center DC-South (id 2)"} {
		if !slices.Contains(notes, k) {
			t.Fatalf("no note on %s: %v", k, notes)
		}
	}
	// Nothing is said of the panels, which come over whole, nor of days nobody gave.
	for _, k := range notes {
		if strings.HasPrefix(k, "power panel") || k == "MfgDate" || k == "InstallDate" || strings.Contains(k, "NRTH-PP0") {
			t.Fatalf("a note on %s: %v", k, notes)
		}
	}
}

// The same openDCIM behind its own sign-in, read with an API key, reads the same.
func TestOpenDCIMKey(t *testing.T) {
	read, _ := readOpenDCIM(t)
	o := opendcimtest.Serve(t, opendcimtest.APIKeys)
	keyed, err := ReadOpenDCIM(context.Background(), OpenDCIMSource{ThisHost: true, URL: o.URL + "/index.php", Auth: OpenDCIMKey,
		User: opendcimtest.User, Secret: opendcimtest.Key})
	if err != nil {
		t.Fatal(err)
	}
	if asJSON(t, keyed) != asJSON(t, read) {
		t.Fatal("a read with the API key differs")
	}
}

// A try asks for the data centers alone, and says what a read would say of a wrong key.
func TestTryOpenDCIM(t *testing.T) {
	o := opendcimtest.Serve(t, opendcimtest.APIKeys)
	src := OpenDCIMSource{ThisHost: true, URL: o.URL, Auth: OpenDCIMKey, User: opendcimtest.User, Secret: opendcimtest.Key}
	if n, err := TryOpenDCIM(context.Background(), src); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	if sent := o.Sent(); len(sent) != 1 || !strings.HasPrefix(sent[0], "/api/v1/datacenter?attributes=") {
		t.Fatalf("%v", sent)
	}
	src.Secret = "wrong"
	if _, err := TryOpenDCIM(context.Background(), src); OpenDCIMClassOf(err) != collect.AuthFailed {
		t.Fatalf("%v", err)
	}
}

// What is read goes into an empty installation whole; a second read changes nothing.
func TestOpenDCIMDocumentApplies(t *testing.T) {
	read, _ := readOpenDCIM(t)
	s := openStore(t)
	res := run(t, s, read.Document, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	// The panels, a circuit for each PDU's breaker, and each PDU on its circuit.
	for entity, n := range map[string]int{"site": 2, "room": 3, "rack": 6, "device": 18, "cable": 17, "power_panel": 3, "power_circuit": 3, "pdu_circuit": 3} {
		if c := res.Counts[entity]; c == nil || c.Created != n {
			t.Fatalf("%s: %+v", entity, c)
		}
	}
	out := export(t, s)
	rooms := map[string]Room{}
	for _, r := range out.Rooms {
		rooms[r.Site+"/"+r.Name] = r
	}
	// The racks drawn in a zone stand inside its room; those not drawn, in rows inside theirs.
	for _, k := range out.Racks {
		r := rooms[k.Site+"/"+k.Room]
		if *k.XMM < 0 || *k.YMM < 0 || *k.XMM+k.WidthMM > r.WidthMM || *k.YMM+k.DepthMM > r.DepthMM {
			t.Fatalf("rack %s at %d,%d is outside %s (%dx%d)", k.Name, *k.XMM, *k.YMM, r.Name, r.WidthMM, r.DepthMM)
		}
	}
	again, _ := readOpenDCIM(t)
	res = run(t, s, again.Document, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second read: %+v", entity, c)
		}
	}
}

// Into an installation with data of its own: what is there stays, what openDCIM has is added, and
// a device of the same name is changed only in update mode.
func TestOpenDCIMIntoAnInstallation(t *testing.T) {
	s := openStore(t)
	if res := run(t, s, sample(), Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	before := export(t, s)
	read, _ := readOpenDCIM(t)
	// One of openDCIM's devices is in the installation already, in a rack of its own, with a serial.
	first := run(t, s, &Document{Format: Format, Version: Version, Sites: []Site{{Name: "DC-North"}},
		Rooms:   []Room{{Site: "DC-North", Name: "Lab"}},
		Racks:   []Rack{{Site: "DC-North", Room: "Lab", Name: "L1"}},
		Devices: []Device{{Name: "NRTH-SW01", Kind: "switch", Site: "DC-North", Room: "Lab", Rack: "L1", PositionU: ptr(int64(1)), Serial: "OLD"}}}, Options{})
	if !first.Applied {
		t.Fatalf("%s", asJSON(t, first))
	}
	res := run(t, s, read.Document, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if c := res.Counts["device"]; c.Created != 17 || c.Skipped != 1 {
		t.Fatalf("%+v", c)
	}
	out := export(t, s)
	sw := out.Devices[slices.IndexFunc(out.Devices, func(v Device) bool { return v.Name == "NRTH-SW01" })]
	if sw.Serial != "OLD" || sw.Rack != "L1" {
		t.Fatalf("create mode changed it: %s", asJSON(t, sw))
	}
	// What the installation had before is all still there.
	for _, v := range before.Devices {
		if !slices.ContainsFunc(out.Devices, func(w Device) bool { return w.Name == v.Name }) {
			t.Fatalf("%s is gone", v.Name)
		}
	}
	res = run(t, s, read.Document, Options{Mode: "update"})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out = export(t, s)
	sw = out.Devices[slices.IndexFunc(out.Devices, func(v Device) bool { return v.Name == "NRTH-SW01" })]
	if sw.Serial != "SN-SW-0001" || sw.Rack != "A01" || *sw.PositionU != 42 {
		t.Fatalf("update mode left it: %s", asJSON(t, sw))
	}
}

// serveHook is the recorded openDCIM with a test's own answer to some requests.
func serveHook(t *testing.T, hook func(w http.ResponseWriter, r *http.Request) bool) *opendcimtest.OpenDCIM {
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	o.Hook = hook
	return o
}

func basicSource(url string) OpenDCIMSource {
	return OpenDCIMSource{ThisHost: true, URL: url, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: opendcimtest.Password}
}

// Each way an openDCIM cannot be read names the input to fix, and why.
func TestOpenDCIMErrors(t *testing.T) {
	refused := httptest.NewServer(http.NotFoundHandler())
	gone := refused.URL
	refused.Close()
	keys := opendcimtest.Serve(t, opendcimtest.APIKeys)
	basic := opendcimtest.Serve(t, opendcimtest.Basic)
	open := opendcimtest.Serve(t, "none")
	for _, tc := range []struct {
		name, field, class, says string
		src                      OpenDCIMSource
	}{
		{"nothing answers", "url", collect.Unreachable, "cannot be read", basicSource(gone)},
		{"not an address", "url", collect.NotConfigured, "not an openDCIM address", basicSource("dcim.example.net")},
		{"this host", "url", collect.NotConfigured, "--allow-this-host", OpenDCIMSource{URL: basic.URL, Auth: OpenDCIMBasic, User: "u", Secret: "p"}},
		{"no way to sign in", "auth", collect.NotConfigured, "no way to sign in", OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: "ldap", User: "u", Secret: "p"}},
		{"no user", "user", collect.NotConfigured, "no openDCIM user", OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: OpenDCIMBasic, Secret: "p"}},
		{"no key", "secret", collect.NotConfigured, "Generate new key", OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: OpenDCIMKey, User: "u"}},
		{"no unit of weight", "weights", collect.NotConfigured, "lb or kg", OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: OpenDCIMKey, User: "u", Secret: "k", Weights: "stone"}},
		{"wrong password", "secret", collect.AuthFailed, "refused the user name and password (401 Unauthorized)",
			OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: "wrong"}},
		{"wrong key", "secret", collect.AuthFailed, "refused the user and API key (Access Denied)",
			OpenDCIMSource{ThisHost: true, URL: keys.URL, Auth: OpenDCIMKey, User: opendcimtest.User, Secret: "wrong"}},
		{"a key where the web server signs in", "auth", collect.AuthFailed, "asks for a user name and password",
			OpenDCIMSource{ThisHost: true, URL: basic.URL, Auth: OpenDCIMKey, User: opendcimtest.User, Secret: opendcimtest.Key}},
		{"a password where openDCIM signs in", "auth", collect.AuthFailed, "sign in with the key",
			OpenDCIMSource{ThisHost: true, URL: keys.URL, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: opendcimtest.Password}},
		{"a key where nobody signs in", "auth", collect.AuthFailed, "leaves signing in to the web server",
			OpenDCIMSource{ThisHost: true, URL: open.URL, Auth: OpenDCIMKey, User: opendcimtest.User, Secret: opendcimtest.Key}},
		{"a password where nobody signs in", "url", collect.NotConfigured, "let the request in without a user",
			OpenDCIMSource{ThisHost: true, URL: open.URL, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: opendcimtest.Password}},
		{"no API there", "url", collect.Protocol, "has no /api/v1/datacenter", basicSource(basic.URL + "/dcim")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadOpenDCIM(context.Background(), tc.src)
			var oe *OpenDCIMError
			if !errors.As(err, &oe) || oe.Field != tc.field || OpenDCIMClassOf(err) != tc.class || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("%v (%s)", err, OpenDCIMClassOf(err))
			}
		})
	}
}

// What comes back from an address that is not openDCIM's API, or from one that fails half way,
// stops the read on the address.
func TestOpenDCIMBadAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, says string
		hook       func(w http.ResponseWriter, r *http.Request) bool
	}{
		{"a sign-in page", "does not answer as openDCIM's API does", func(w http.ResponseWriter, r *http.Request) bool {
			w.Write([]byte("<html><body>Sign in</body></html>"))
			return true
		}},
		{"JSON of another API", "is not openDCIM's JSON", func(w http.ResponseWriter, r *http.Request) bool {
			w.Write([]byte(`{"results":[]}`))
			return true
		}},
		{"an error of openDCIM's", "refused /datacenter: Forbidden", func(w http.ResponseWriter, r *http.Request) bool {
			w.Write([]byte(`{"error":true,"errorcode":403,"message":"Forbidden"}`))
			return true
		}},
		{"a list of another form", "of another form than openDCIM 26.01's", func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/cabinet") {
				w.Write([]byte(`{"error":false,"errorcode":200,"cabinet":"none"}`))
				return true
			}
			return false
		}},
		{"a server error", "answered 500 Internal Server Error to /zone", func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/zone") {
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("<html>Slim Application Error</html>"))
				return true
			}
			return false
		}},
		{"a port list that stops half way", "was cut off", func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/api/v1/deviceport/1" {
				return false
			}
			// It says how long the answer is, sends a part and closes the connection.
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				panic(err)
			}
			buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 5000\r\n\r\n{\"error\":false,\"errorcode\":200,\"deviceport\":{\"1\":")
			buf.Flush()
			conn.Close()
			return true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := serveHook(t, tc.hook)
			_, err := ReadOpenDCIM(context.Background(), basicSource(o.URL))
			var oe *OpenDCIMError
			if !errors.As(err, &oe) || oe.Field != "url" || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("%v", err)
			}
		})
	}
}

// An answer far larger than openDCIM's, in bytes or in values, is not read whole.
func TestOpenDCIMTooLarge(t *testing.T) {
	size, items := maxOpenDCIMAnswer, maxOpenDCIMItems
	t.Cleanup(func() { maxOpenDCIMAnswer, maxOpenDCIMItems = size, items })
	maxOpenDCIMAnswer, maxOpenDCIMItems = 1<<20, 1000
	big := serveHook(t, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/device") {
			return false
		}
		// Twice the bound, and the answer would go on.
		w.Write([]byte(`{"error":false,"errorcode":200,"device":["`))
		w.Write([]byte(strings.Repeat("x", 2<<20)))
		return true
	})
	if _, err := ReadOpenDCIM(context.Background(), basicSource(big.URL)); err == nil || !strings.Contains(err.Error(), "sent more than 1 MB for /device") {
		t.Fatalf("%v", err)
	}
	many := serveHook(t, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/device") {
			return false
		}
		w.Write([]byte(`{"error":false,"errorcode":200,"device":[` + strings.Repeat("0,", 5000) + `0]}`))
		return true
	})
	if _, err := ReadOpenDCIM(context.Background(), basicSource(many.URL)); err == nil || !strings.Contains(err.Error(), "sent more than 1000 values for /device") {
		t.Fatalf("%v", err)
	}
}

// A redirect is followed only to the address given: the password or key goes with every request.
func TestOpenDCIMRedirects(t *testing.T) {
	other := opendcimtest.Serve(t, opendcimtest.Basic)
	away := serveHook(t, func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
		return true
	})
	_, err := ReadOpenDCIM(context.Background(), basicSource(away.URL))
	if err == nil || !strings.Contains(err.Error(), "another address than the one given") {
		t.Fatalf("%v", err)
	}
	if n := len(other.Sent()); n != 0 {
		t.Fatalf("the other address was sent %d requests", n)
	}
	// On the address given, a path that moved is followed.
	moved := serveHook(t, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/old/") {
			http.Redirect(w, r, strings.TrimPrefix(r.URL.Path, "/old")+"?"+r.URL.RawQuery, http.StatusMovedPermanently)
			return true
		}
		return false
	})
	if _, err := ReadOpenDCIM(context.Background(), basicSource(moved.URL+"/old")); err != nil {
		t.Fatal(err)
	}
}

// A request that takes too long is a timeout; a read the caller stops is the caller's error.
func TestOpenDCIMTimeouts(t *testing.T) {
	slow := serveHook(t, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/api/v1/powerport/") {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return true
		}
		return false
	})
	src := basicSource(slow.URL)
	src.Timeout = 200 * time.Millisecond
	_, err := ReadOpenDCIM(context.Background(), src)
	if OpenDCIMClassOf(err) != collect.Timeout {
		t.Fatalf("%v (%s)", err, OpenDCIMClassOf(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = ReadOpenDCIM(ctx, basicSource(slow.URL))
	if !errors.Is(err, context.DeadlineExceeded) || OpenDCIMClassOf(err) != collect.Timeout {
		t.Fatalf("%v", err)
	}
}

// What openDCIM, or a proxy before it, says back is kept where everyone can read it: never with the
// password or key in it.
func TestOpenDCIMSaysTheSecretBack(t *testing.T) {
	const secret = "s3cret-pass-4-test"
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	o.Hook = func(w http.ResponseWriter, r *http.Request) bool {
		_, password, _ := r.BasicAuth()
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte(`{"error":true,"errorcode":502,"message":"upstream refused ` + password + `"}`))
		return true
	}
	_, err := ReadOpenDCIM(context.Background(), OpenDCIMSource{ThisHost: true, URL: o.URL, Auth: OpenDCIMBasic, User: "u", Secret: secret})
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "upstream refused") {
		t.Fatalf("%v", err)
	}
}

// The address is kept without a page's name or the API's path, and never with a user in it.
func TestCheckOpenDCIMURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://DCIM.example.net/":                    "https://dcim.example.net",
		"https://dcim.example.net/dcim/index.php":      "https://dcim.example.net/dcim",
		"https://dcim.example.net/api/v1/device?x=1":   "https://dcim.example.net",
		"http://192.0.2.10:8080/opendcim/api/v1/zone/": "http://192.0.2.10:8080/opendcim",
	} {
		if got, err := CheckOpenDCIMURL(in, false); err != nil || got != want {
			t.Fatalf("%s: %q %v", in, got, err)
		}
	}
	if _, err := CheckOpenDCIMURL("https://admin:pw@dcim.example.net", false); err == nil {
		t.Fatal("a user in the address was kept")
	}
}

// TestOpenDCIMPowerFromOneEnd: openDCIM 26.02 tells a power connection at the device alone, where 26.01 told it at the
// outlet of the PDU as well.
func TestOpenDCIMPowerFromOneEnd(t *testing.T) {
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	for _, pdu := range []string{"6", "7", "16"} {
		key := "/api/v1/powerport/" + pdu
		var a map[string]any
		if err := json.Unmarshal(o.Answer(key), &a); err != nil {
			t.Fatal(err)
		}
		was := 0
		for _, p := range a["powerport"].(map[string]any) {
			if p := p.(map[string]any); p["ConnectedDeviceID"] != nil {
				p["ConnectedDeviceID"], p["ConnectedPort"] = nil, nil
				was++
			}
		}
		if was == 0 {
			t.Fatalf("PDU %s tells of no connection", pdu)
		}
		b, _ := json.Marshal(a)
		o.Set(key, b)
	}
	read, err := ReadOpenDCIM(context.Background(), OpenDCIMSource{ThisHost: true, URL: o.URL, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: opendcimtest.Password})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range read.Document.Cables {
		if c.Kind == "power" {
			n++
		}
	}
	if len(read.Document.Cables) != 17 || n == 0 {
		t.Fatalf("%d cables, %d of them for power", len(read.Document.Cables), n)
	}
}
