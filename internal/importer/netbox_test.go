package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// readFixture reads the recorded NetBox the way the API does, given its address with /api/ on the
// end as people often paste it.
func readFixture(t *testing.T) (*NetBoxRead, *netboxtest.NetBox) {
	t.Helper()
	nb := netboxtest.Serve(t)
	read, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: nb.URL + "/api/", Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	return read, nb
}

// problemsBy indexes problems by key.
func problemsBy(ps []Problem) map[string]Problem {
	m := map[string]Problem{}
	for _, p := range ps {
		m[p.Key] = p
	}
	return m
}

// The demo NetBox, read whole: every list followed to its last page on the address given (the
// pages link to http://netbox.example), and what cannot be carried over named by its NetBox id.
func TestReadNetBox(t *testing.T) {
	read, nb := readFixture(t)
	if read.Version != "4.7.7" {
		t.Fatalf("version %q", read.Version)
	}
	// The status page and 49 pages of lists (19 of them of front ports and 13 of rear ports), every
	// one with the token as Bearer.
	if len(nb.Requests) != 50 {
		t.Fatalf("%d requests: %v", len(nb.Requests), nb.Requests)
	}
	for _, h := range nb.Headers {
		if h != "Bearer "+netboxtest.Token {
			t.Fatalf("sent %q", h)
		}
	}
	want := map[string]int{"sites": 24, "locations": 5, "racks": 43, "device_roles": 9, "tenants": 11, "device_types": 16, "devices": 76,
		"cables": 111, "prefixes": 92, "ip_addresses": 183}
	for k, n := range want {
		if read.Counts[k] != n {
			t.Fatalf("%s: read %d, want %d", k, read.Counts[k], n)
		}
	}

	// 22 devices with no name, 2 more named PP:MDF, 68 cables, and the network that is in the
	// VRF Alpha too.
	if len(read.Problems) != 93 {
		t.Fatalf("%d problems:\n%s", len(read.Problems), asJSON(t, read.Problems))
	}
	by := problemsBy(read.Problems)
	for key, want := range map[string]struct{ field, code, says string }{
		"device (id 74)":        {"name", "invalid", "48-Port Patch Panel in rack"},
		"device PP:MDF (id 91)": {"name", "taken", "device id 90 has the same name"},
		"cable (id 129)":        {"terminations", "invalid", "2 ends on side A and 2 on side B"},
		"cable (id 1)":          {"a_terminations", "invalid", "circuit termination DEOW4921: Termination Z"},
		"cable (id 130)":        {"a_terminations", "invalid", "power feed Feed A1"},
		"prefix 203.0.113.0/24 in VRF Alpha (id 97)": {"prefix", "taken", "prefix id 96"},
	} {
		p, ok := by[key]
		if !ok || p.Entity != "netbox" || p.Field != want.field || p.Code != want.code || !strings.Contains(p.Message, want.says) {
			t.Fatalf("%s: %+v", key, p)
		}
	}
	codes := map[string]int{}
	for _, p := range read.Problems {
		if strings.HasPrefix(p.Key, "cable") {
			codes[p.Code+" "+p.Field]++
			// A cable to a device left out says why that device is left out.
			if p.Code == "not_found" && !strings.Contains(p.Message, "not carried over: it has no name") && !strings.Contains(p.Message, "its name is taken") {
				t.Fatalf("%+v", p)
			}
		}
	}
	if codes["not_found b_terminations"]+codes["not_found a_terminations"] != 8 || codes["invalid terminations"] != 1 {
		t.Fatalf("%v", codes)
	}

	// The half unit, the rack numbered from 3, and the 16 sites with racks of no location.
	if len(read.Notes) != 18 {
		t.Fatalf("%d notes:\n%s", len(read.Notes), asJSON(t, read.Notes))
	}
	notes := map[string]string{}
	for _, n := range read.Notes {
		notes[n.Key] = n.Message
	}
	if !strings.Contains(notes["device dmi01-akron-shelf01 (id 108)"], "unit 2.5, 0.5 units high") ||
		!strings.Contains(notes["rack Bench rack (id 43)"], "numbers its units from 3") ||
		!strings.Contains(notes["site MDF (id 21)"], "2 racks have no location") {
		t.Fatalf("%s", asJSON(t, read.Notes))
	}

	d := read.Document
	if len(d.Sites) != 24 || len(d.Rooms) != 21 || len(d.Racks) != 43 || len(d.Roles) != 9 || len(d.Devices) != 52 ||
		len(d.Cables) != 43 || len(d.Prefixes) != 91 || len(d.Reservations) != 181 {
		t.Fatalf("sites %d rooms %d racks %d roles %d devices %d cables %d prefixes %d reservations %d", len(d.Sites), len(d.Rooms),
			len(d.Racks), len(d.Roles), len(d.Devices), len(d.Cables), len(d.Prefixes), len(d.Reservations))
	}
	devices := map[string]Device{}
	for _, v := range d.Devices {
		devices[v.Name] = v
	}
	srv := devices["dmi01-akron-srv01"]
	if srv.Kind != "server" || srv.Role != "Application Server" || srv.Status != "active" || srv.Site != "DM-Akron" || srv.Room != "Server room" ||
		srv.Rack != "Comms closet" || *srv.PositionU != 6 || *srv.HeightU != 1 || srv.Face != "front" || !*srv.FullDepth ||
		srv.HostIP != "203.0.113.10" || srv.BMCAddress != "203.0.113.110" || srv.Manufacturer != "Lenovo" || srv.Model != "ThinkSystem SR630" ||
		srv.Serial != "J30A1B2C" || srv.AssetTag != "AKR-0042" || srv.Description != "Branch file server" || !slices.Equal(srv.Tags, []string{"Alpha"}) {
		t.Fatalf("%s", asJSON(t, srv))
	}
	// Half a unit at 2.5 takes unit 2.
	if s := devices["dmi01-akron-shelf01"]; *s.PositionU != 2 || *s.HeightU != 1 || s.Face != "rear" || s.Status != "planned" || *s.FullDepth || s.Kind != "pdu" {
		t.Fatalf("%s", asJSON(t, s))
	}
	// Inventory is staged; a device in no rack names none, so that an update leaves its place alone.
	if s := devices["dmi01-akron-spare01"]; s.Status != "staged" || s.Rack != "" || s.Has["rack"] || s.Has["position_u"] {
		t.Fatalf("%s", asJSON(t, s))
	}
	// Unit 3 of a rack numbered from 3 is unit 1.
	if s := devices["grin-bench-pdu01"]; *s.PositionU != 1 || s.Status != "offline" || s.Rack != "Bench rack" || s.Room != mainRoom {
		t.Fatalf("%s", asJSON(t, s))
	}
	// Fields NetBox leaves empty are not in the file.
	if s := devices["dmi01-akron-rtr01"]; s.Kind != "switch" || s.Has["host_ip"] || s.Has["serial"] || s.Has["tags"] || s.Has["asset_tag"] {
		t.Fatalf("%s", asJSON(t, s))
	}
	for name, kind := range map[string]string{"dmi01-akron-sw01": "switch", "dmi01-akron-pdu01": "pdu"} {
		if devices[name].Kind != kind {
			t.Fatalf("%s: %s", name, devices[name].Kind)
		}
	}
	if d.Roles[0].Name != "Access Switch" || d.Roles[0].Color != "#03a9f4" {
		t.Fatalf("%+v", d.Roles[0])
	}

	var labelled *Cable
	kinds := map[string]int{}
	for i, c := range d.Cables {
		kinds[c.Kind]++
		if c.Label == "AKR-C001" {
			labelled = &d.Cables[i]
		}
	}
	if labelled == nil || labelled.Kind != "copper" || *labelled.LengthM != 3 || labelled.Color != "#2196f3" || labelled.Status != "connected" ||
		labelled.A != (End{"dmi01-akron-srv01", "eth0"}) || *labelled.B != (End{"dmi01-akron-sw01", "GigabitEthernet1/0/10"}) {
		t.Fatalf("%s", asJSON(t, labelled))
	}
	// cat5e is copper; a cable of no type is left to dcimsum's default.
	if kinds["copper"] != 27 || kinds[""] != 16 {
		t.Fatalf("%v", kinds)
	}

	// Racks: by location, or the site's only location, or the main room. NetBox has no floor
	// plan, so neither racks nor rooms say where or how big they are: the import places them.
	rooms := map[string]Room{}
	for _, r := range d.Rooms {
		rooms[r.Site+"/"+r.Name] = r
		if r.WidthMM != 0 || r.DepthMM != 0 {
			t.Fatalf("room %+v", r)
		}
	}
	if _, ok := rooms["MDF/Row 4"]; !ok {
		t.Fatalf("a location with no racks is a room too: %v", rooms)
	}
	for _, k := range d.Racks {
		if _, ok := rooms[k.Site+"/"+k.Room]; !ok {
			t.Fatalf("rack %s in no room", k.Name)
		}
		if k.XMM != nil || k.YMM != nil || k.WidthMM != 0 || k.DepthMM != 0 {
			t.Fatalf("rack %+v", k)
		}
		switch k.Site + "/" + k.Name {
		case "DM-Akron/Comms closet":
			// The site's only location holds its racks of no location.
			if k.Room != "Server room" || k.HeightU != 12 {
				t.Fatalf("%+v", k)
			}
		case "Grinnells Lab/Bench rack":
			if k.HeightU != 10 || k.Status != "planned" || k.Description != "Units numbered from 3" {
				t.Fatalf("%+v", k)
			}
		}
	}

	var akron *Prefix
	for i, p := range d.Prefixes {
		if p.CIDR == "203.0.113.0/24" {
			akron = &d.Prefixes[i]
		}
	}
	if akron == nil || akron.Site != "DM-Akron" || akron.Description != "Akron servers" {
		t.Fatalf("%s", asJSON(t, akron))
	}
	if p := d.Prefixes[slices.IndexFunc(d.Prefixes, func(p Prefix) bool { return p.CIDR == "10.112.129.0/24" })]; p.VLAN == nil || *p.VLAN != 100 || p.Site != "DM-Akron" {
		t.Fatalf("%s", asJSON(t, p))
	}
	r := d.Reservations[slices.IndexFunc(d.Reservations, func(r Reservation) bool { return r.Address == "203.0.113.20" })]
	if r.Name != "srv01-vip.example.net" || r.Device != "dmi01-akron-srv01" {
		t.Fatalf("%+v", r)
	}
	// An address on an interface that is not reserved is left to collection.
	if slices.ContainsFunc(d.Reservations, func(r Reservation) bool { return r.Address == "203.0.113.10" }) {
		t.Fatal("an address in use became a reservation")
	}
}

// What can be carried over goes into an empty installation whole, and a second read of the same
// NetBox changes nothing.
func TestNetBoxDocumentApplies(t *testing.T) {
	read, _ := readFixture(t)
	s := openStore(t)
	res := run(t, s, read.Document, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	for entity, n := range map[string]int{"site": 24, "room": 21, "rack": 43, "role": 9, "device": 52, "cable": 43, "prefix": 91, "reservation": 181} {
		if c := res.Counts[entity]; c == nil || c.Created != n {
			t.Fatalf("%s: %+v", entity, c)
		}
	}
	// The racks stand in rows inside their rooms, in the order people number them, none on
	// another.
	out := export(t, s)
	rooms := map[string]Room{}
	for _, r := range out.Rooms {
		rooms[r.Site+"/"+r.Name] = r
	}
	taken := map[string]bool{}
	row1 := []string{}
	for _, k := range out.Racks {
		r := rooms[k.Site+"/"+k.Room]
		if *k.XMM < 0 || *k.YMM < 0 || *k.XMM+k.WidthMM > r.WidthMM || *k.YMM+k.DepthMM > r.DepthMM {
			t.Fatalf("rack %s at %d,%d is outside %s (%dx%d)", k.Name, *k.XMM, *k.YMM, r.Name, r.WidthMM, r.DepthMM)
		}
		spot := k.Site + "/" + k.Room + "@" + asJSON(t, []int64{*k.XMM, *k.YMM})
		if taken[spot] {
			t.Fatalf("two racks at %s", spot)
		}
		taken[spot] = true
		if k.Room == "Row 1" {
			row1 = append(row1, asJSON(t, []any{k.Name, *k.XMM, *k.YMM}))
		}
	}
	if len(row1) != 8 {
		t.Fatalf("%v", row1)
	}
	again, _ := readFixture(t)
	res = run(t, s, again.Document, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second read: %+v", entity, c)
		}
	}
	// The file the installation writes has the devices as NetBox has them.
	out = export(t, s)
	i := slices.IndexFunc(out.Devices, func(v Device) bool { return v.Name == "dmi01-akron-srv01" })
	if v := out.Devices[i]; v.HostIP != "203.0.113.10" || v.Rack != "Comms closet" || v.Serial != "J30A1B2C" {
		t.Fatalf("%s", asJSON(t, v))
	}
}

// A v2 token goes as Bearer and an older one as Token; a token NetBox refuses says so, on the
// token.
func TestNetBoxTokens(t *testing.T) {
	nb := netboxtest.Serve(t)
	old := "0123456789abcdef0123456789abcdef01234567"
	nb.Auth = "Token " + old
	if _, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: nb.URL, Token: old, PageSize: netboxtest.PageSize}); err != nil {
		t.Fatal(err)
	}
	nb.Auth = "Bearer " + netboxtest.Token
	_, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: nb.URL, Token: "nbt_wrong.secret", PageSize: netboxtest.PageSize})
	var ne *NetBoxError
	if !errors.As(err, &ne) || ne.Field != "token" || !strings.Contains(ne.Msg, "Invalid v2 token") {
		t.Fatalf("%v", err)
	}
	// The token is never in a message.
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("%v", err)
	}
}

// What NetBox, or a proxy before it, says of a request is kept where everyone can read it: without the
// token, whole or cut, and no longer than a reason is.
func TestNetBoxSaysTheTokenBack(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	for name, answer := range map[string]http.HandlerFunc{
		"detail": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"detail": "bad header " + r.Header.Get("Authorization") + long})
		},
		"at the cut": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"detail": long[:475] + r.Header.Get("Authorization") + long})
		},
		"next link": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/status/" {
				w.Write([]byte(`{"netbox-version":"4.7.7"}`))
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"next": "x:" + r.Header.Get("Authorization") + long, "results": []any{map[string]any{"id": 1}}})
		},
		"next path": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/status/":
				w.Write([]byte(`{"netbox-version":"4.7.7"}`))
			case "/api/dcim/sites/":
				json.NewEncoder(w).Encode(map[string]any{"next": "/" + strings.ReplaceAll(r.Header.Get("Authorization"), " ", "/") + long[:5000], "results": []any{map[string]any{"id": 1}}})
			default:
				w.WriteHeader(http.StatusTeapot)
			}
		},
		"version": func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]string{"netbox-version": r.Header.Get("Authorization") + long})
		},
	} {
		srv := httptest.NewServer(answer)
		_, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: srv.URL, Token: "nbt_hunter2.shunter3secret"})
		srv.Close()
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if s := err.Error(); strings.Contains(s, "hunter") || len(s) > 1500 {
			t.Errorf("%s: %d bytes: %.700s", name, len(s), s)
		}
	}
}

// Every way a read fails says which input to fix.
func TestNetBoxErrors(t *testing.T) {
	ctx := context.Background()
	field := func(err error) string {
		var ne *NetBoxError
		if errors.As(err, &ne) {
			return ne.Field
		}
		return "not a NetBoxError: " + err.Error()
	}
	serve := func(h http.HandlerFunc) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	for name, c := range map[string]struct {
		src   NetBoxSource
		field string
		says  string
	}{
		"no scheme": {NetBoxSource{URL: "netbox.example.net", Token: "t"}, "url", "not a NetBox address"},
		"no token":  {NetBoxSource{URL: "https://netbox.example.net"}, "token", "no NetBox API token"},
		"a web page": {NetBoxSource{ThisHost: true, URL: serve(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("<html>sign in</html>"))
		}), Token: "t"}, "url", "does not answer as NetBox's API does"},
		"NetBox 3": {NetBoxSource{ThisHost: true, URL: serve(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"netbox-version":"3.7.8"}`))
		}), Token: "t"}, "url", "this is NetBox 3.7.8"},
		"no NetBox": {NetBoxSource{ThisHost: true, URL: serve(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}), Token: "t"}, "url", "has no /api/status/"},
		"links round": {NetBoxSource{ThisHost: true, URL: serve(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/status/" {
				w.Write([]byte(`{"netbox-version":"4.7.7"}`))
				return
			}
			w.Write([]byte(`{"next":"http://netbox.example` + r.URL.RequestURI() + `","results":[{"id":1}]}`))
		}), Token: "t"}, "url", "back to a page already read"},
	} {
		_, err := ReadNetBox(ctx, c.src)
		if err == nil || field(err) != c.field || !strings.Contains(err.Error(), c.says) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// A NetBox that is not there.
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if _, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: gone.URL, Token: "t"}); field(err) != "url" || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("%v", err)
	}

	// A self-signed certificate is refused unless the caller asks for it to be taken.
	nb := netboxtest.Serve(t)
	tlsNB := httptest.NewTLSServer(nb.Config.Handler)
	t.Cleanup(tlsNB.Close)
	src := NetBoxSource{ThisHost: true, URL: tlsNB.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize}
	if _, err := ReadNetBox(ctx, src); field(err) != "url" || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("%v", err)
	}
	src.InsecureTLS = true
	if read, err := ReadNetBox(ctx, src); err != nil || len(read.Document.Devices) != 52 {
		t.Fatalf("%v", err)
	}

	// A NetBox that does not answer: one request is cut at its timeout, the whole read at the
	// context's end.
	stuck := serve(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	start := time.Now()
	if _, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: stuck, Token: "t", Timeout: 200 * time.Millisecond}); field(err) != "url" || time.Since(start) > 5*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := ReadNetBox(short, NetBoxSource{ThisHost: true, URL: stuck, Token: "t"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}

// The words NetBox uses, as dcimsum takes them. The cable types are NetBox 4.7's whole list.
func TestNetBoxWords(t *testing.T) {
	for kind, types := range map[string][]string{
		"copper": {"cat3", "cat5", "cat5e", "cat6", "cat6a", "cat7", "cat7a", "cat8", "mrj21-trunk"},
		"dac":    {"dac-active", "dac-passive"},
		"fiber":  {"mmf", "mmf-om1", "mmf-om2", "mmf-om3", "mmf-om4", "mmf-om5", "smf", "smf-os1", "smf-os2"},
		"aoc":    {"aoc"},
		"power":  {"power"},
		"other":  {"coaxial", "rg-6", "rg-8", "rg-11", "rg-59", "rg-62", "rg-213", "lmr-100", "lmr-200", "lmr-400", "usb"},
		"":       {""},
	} {
		for _, ty := range types {
			if got := cableKind(ty); got != kind {
				t.Fatalf("%q: %q, want %q", ty, got, kind)
			}
		}
	}
	for _, c := range []struct {
		pos, height float64
		start       int64
		lo, n       int64
	}{
		{6, 1, 1, 6, 1}, {2.5, 0.5, 1, 2, 1}, {2.5, 1, 1, 2, 2}, {1, 0.5, 1, 1, 1}, {3, 1, 3, 1, 1}, {10, 0, 1, 10, 0}, {40, 2, 1, 40, 2},
	} {
		if lo, n := wholeUnits(c.pos, c.height, c.start); lo != c.lo || n != c.n {
			t.Fatalf("%+v: %d %d", c, lo, n)
		}
	}
	for want, slugs := range map[string][]string{
		"switch": {"tor-switch", "core-switch", "router"}, "pdu": {"pdu"}, "patch_panel": {"patch-panel"},
		"storage": {"nas", "storage-array"}, "server": {"application-server", "sandbox", ""},
		"ups": {"ups", "rack-ups"}, "cooling": {"crah", "in-row-cooling", "cdu"},
	} {
		for _, s := range slugs {
			if got := guessKind(s, "c9200-48p"); got != want {
				t.Fatalf("%q: %q", s, got)
			}
		}
	}
	// The role tells before the device type.
	if guessKind("patch-panel", "48-pair-fiber-panel") != "patch_panel" || guessKind("", "qfx5100-48t-switch") != "switch" {
		t.Fatal("role or type")
	}
	names := []string{"Rack 10", "rack 2", "Rack 1", "A", "Rack 02b"}
	slices.SortFunc(names, func(a, b string) int {
		if naturalLess(a, b) {
			return -1
		}
		if naturalLess(b, a) {
			return 1
		}
		return 0
	})
	if !slices.Equal(names, []string{"A", "Rack 1", "rack 2", "Rack 02b", "Rack 10"}) {
		t.Fatalf("%v", names)
	}
	// Lengths in every unit NetBox has, in metres to the millimetre.
	for unit, m := range map[string]float64{"km": 1500, "m": 1.5, "cm": 0.015, "mi": 2414.016, "ft": 0.457, "in": 0.038} {
		one := 1.5
		d := &netboxData{cables: []nbCable{{ID: 1, Length: &one, LengthUnit: &nbChoice{Value: unit},
			A: []nbTermination{{ObjectType: "dcim.interface"}}, B: []nbTermination{{ObjectType: "dcim.interface"}}}}}
		d.cables[0].A[0].Object.Device, d.cables[0].B[0].Object.Device = &nbRef{ID: 1}, &nbRef{ID: 2}
		c := &converter{in: d, doc: &Document{}, out: &NetBoxRead{}, devName: map[int64]string{1: "a", 2: "b"}}
		c.cables()
		if len(c.doc.Cables) != 1 || *c.doc.Cables[0].LengthM != m {
			t.Fatalf("%s: %s", unit, asJSON(t, c.doc.Cables))
		}
	}
}

// A second read keeps what people drew in dcimsum: a rack moved, turned and given a power budget
// stays so, its room keeps its tiles, and a rack new to a room goes in a row behind the racks
// there.
func TestNetBoxKeepsTheFloor(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	first, _ := readFixture(t)
	// The first read before Bench rack and its device were added to NetBox.
	d := first.Document
	d.Racks = slices.DeleteFunc(d.Racks, func(k Rack) bool { return k.Name == "Bench rack" })
	d.Devices = slices.DeleteFunc(d.Devices, func(v Device) bool { return v.Rack == "Bench rack" })
	if res := run(t, s, d, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	// Someone draws the Akron room: the rack moved, turned, wider, labelled and budgeted, and
	// the floor in 500 mm tiles.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		id, err := s.RackIDByName(ctx, tx, "DM-Akron", "Server room", "Comms closet")
		if err != nil {
			return err
		}
		k, err := s.GetRack(ctx, tx, id)
		if err != nil {
			return err
		}
		in := k.RackInput
		in.XMM, in.YMM, in.Rotation, in.WidthMM, in.RowLabel, in.PowerBudgetW = 4800, 3000, 90, 800, "A", ptr(int64(5000))
		if err := s.UpdateRack(ctx, tx, id, k.Version, &in); err != nil {
			return err
		}
		r, err := s.GetRoom(ctx, tx, in.RoomID)
		if err != nil {
			return err
		}
		room := r.RoomInput
		room.TileMM = 500
		return s.UpdateRoom(ctx, tx, r.ID, r.Version, &room)
	})
	if err != nil {
		t.Fatal(err)
	}
	// NetBox has no floor plan, so the file leaves the floor out, and the import keeps it.
	again, _ := readFixture(t)
	res := run(t, s, again.Document, Options{Mode: "update"})
	if !res.Applied || res.Counts["rack"].Created != 1 || res.Counts["rack"].Updated != 0 || res.Counts["room"].Updated != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	for _, k := range out.Racks {
		switch k.Site + "/" + k.Name {
		case "DM-Akron/Comms closet":
			if *k.XMM != 4800 || *k.YMM != 3000 || *k.Rotation != 90 || k.WidthMM != 800 || *k.RowLabel != "A" || k.PowerBudgetW == nil || *k.PowerBudgetW != 5000 {
				t.Fatalf("the drawn rack: %+v", k)
			}
		case "Grinnells Lab/Bench rack":
			// The room's other rack stands at 1200,1200 and is 1200 deep: the new one goes a row
			// behind it, past the aisle.
			if *k.XMM != 1200 || *k.YMM != 3600 {
				t.Fatalf("the new rack: %+v", k)
			}
		}
	}
	if i := slices.IndexFunc(out.Rooms, func(r Room) bool { return r.Name == "Server room" }); out.Rooms[i].TileMM != 500 {
		t.Fatalf("%+v", out.Rooms[i])
	}
}

// A redirect is followed only to the address given: the token goes with every request, and Go
// keeps it on a redirect to another port or scheme of the same host.
func TestNetBoxRedirects(t *testing.T) {
	ctx := context.Background()
	nb := netboxtest.Serve(t)
	// What answers on another port of the same host, and what it was sent.
	var mu sync.Mutex
	var sent []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization"))
		mu.Unlock()
		nb.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(other.Close)
	to := func(target string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target+r.URL.RequestURI(), http.StatusFound)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	tlsTo := func(target string) string {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target+r.URL.RequestURI(), http.StatusFound)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	for name, url := range map[string]string{
		"another port":     to(other.URL),
		"https to http":    tlsTo(other.URL),
		"another host":     to(strings.Replace(other.URL, "127.0.0.1", "localhost", 1)),
		"one then another": to(to(other.URL)),
	} {
		_, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: url, Token: netboxtest.Token, PageSize: netboxtest.PageSize, InsecureTLS: true})
		var ne *NetBoxError
		if !errors.As(err, &ne) || ne.Field != "url" || !strings.Contains(err.Error(), "another address than the one given") {
			t.Errorf("%s: %v", name, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 0 {
		t.Fatalf("the other address was sent %q", sent)
	}
	// On the address given, a redirect is followed: a path that moved.
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := strings.CutPrefix(r.URL.Path, "/old"); ok {
			http.Redirect(w, r, p+"?"+r.URL.RawQuery, http.StatusMovedPermanently)
			return
		}
		nb.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(moved.Close)
	if read, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: moved.URL + "/old", Token: netboxtest.Token, PageSize: netboxtest.PageSize}); err != nil || len(read.Document.Devices) != 52 {
		t.Fatalf("%v", err)
	}
}

// The kind guessed from NetBox's words is a new device's: a second read does not put it over the
// kind people gave a device here.
func TestNetBoxKeepsTheKindSetHere(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	read, _ := readFixture(t)
	if res := run(t, s, read.Document, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	// The server, guessed a server, is storage.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		id, err := s.DeviceIDByName(ctx, tx, "dmi01-akron-srv01")
		if err != nil {
			return err
		}
		v, err := s.GetDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		if v.Kind != "server" {
			t.Errorf("guessed %s", v.Kind)
		}
		v.Kind = "storage"
		return s.UpdateDevice(ctx, tx, id, v.Version, &v.DeviceInput, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := readFixture(t)
	if res := run(t, s, again.Document, Options{Mode: "update"}); !res.Applied || res.Counts["device"].Updated != 0 {
		t.Fatalf("%s %s", asJSON(t, res.Problems), asJSON(t, res.Counts["device"]))
	}
	for _, v := range export(t, s).Devices {
		if v.Name == "dmi01-akron-srv01" && v.Kind != "storage" {
			t.Fatalf("the kind is %s", v.Kind)
		}
	}
}

// fromTheTop serves the recorded NetBox with the racks named numbered from the top, as NetBox's
// desc_units makes them, and gives their heights.
func fromTheTop(t *testing.T, names ...string) (string, map[string]int64) {
	t.Helper()
	heights := map[string]int64{}
	return changed(t, func(path string, k map[string]any) {
		if path != "/api/dcim/racks/" {
			return
		}
		// Only a rack whose answer has the field is changed: a reader that does not ask for it
		// does not get it.
		if _, ok := k["desc_units"]; ok && slices.Contains(names, k["name"].(string)) {
			k["desc_units"] = true
		}
		heights[k["name"].(string)] = int64(k["u_height"].(float64))
	}), heights
}

// changed serves the recorded NetBox with its objects changed, each as its list at a path has it.
func changed(t *testing.T, change func(path string, object map[string]any)) string {
	t.Helper()
	nb := netboxtest.Serve(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		nb.Config.Handler.ServeHTTP(rec, r)
		body := rec.Body.Bytes()
		var page map[string]any
		if rec.Code == http.StatusOK && json.Unmarshal(body, &page) == nil {
			list, _ := page["results"].([]any)
			for _, k := range list {
				change(r.URL.Path, k.(map[string]any))
			}
			body, _ = json.Marshal(page)
		}
		w.WriteHeader(rec.Code)
		w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// The weight of a device comes from its type and a rack's limit from the rack, in kilograms whatever
// they are in there. The demo data has neither, so they are put in here as NetBox 4.7.7 writes them:
// a weight and a maximum weight as numbers, and their unit as {"value": "lb", "label": "Pounds"}
// (netbox/dcim/api/serializers_/racks.py and devicetypes.py, netbox/netbox/choices.py).
func TestNetBoxWeights(t *testing.T) {
	unit := func(value, label string) map[string]any { return map[string]any{"value": value, "label": label} }
	racks := map[string]map[string]any{
		// The limit has the rack itself in it (docs/models/dcim/racktype.md, "Maximum Weight").
		"Comms closet": {"weight": 120.5, "max_weight": 1000, "weight_unit": unit("kg", "Kilograms")},
		"Bench rack":   {"weight": nil, "max_weight": 2000, "weight_unit": unit("lb", "Pounds")},
		// A rack heavier than what it carries is a slip of the pen, and no limit.
		"IDF128": {"weight": 300, "max_weight": 200, "weight_unit": unit("kg", "Kilograms")},
	}
	types := map[string]map[string]any{
		"thinksystem-sr630":  {"weight": 35.5, "weight_unit": unit("lb", "Pounds")},
		"half-u-cable-shelf": {"weight": 850, "weight_unit": unit("g", "Grams")},
		"ap7901":             {"weight": 12, "weight_unit": unit("oz", "Ounces")},
	}
	url := changed(t, func(path string, o map[string]any) {
		var with map[string]any
		switch path {
		case "/api/dcim/racks/":
			with = racks[o["name"].(string)]
		case "/api/dcim/device-types/":
			with = types[o["slug"].(string)]
		}
		for k, v := range with {
			if _, asked := o[k]; asked {
				o[k] = v
			}
		}
	})
	read, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: url, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	limits := map[string]*float64{}
	for _, k := range read.Document.Racks {
		limits[k.Name] = k.MaxWeightKG
	}
	for name, want := range map[string]float64{"Comms closet": 879.5, "Bench rack": 907.184, "IDF128": 0, "IDF117": 0} {
		if got := limits[name]; (got == nil) != (want == 0) || got != nil && *got != want {
			t.Errorf("%s holds %s kg, want %v", name, asJSON(t, got), want)
		}
	}
	for _, v := range read.Document.Devices {
		want := map[string]float64{"ThinkSystem SR630": 16.103, "Half-U cable shelf": 0.85, "AP7901": 0.34}[v.Model]
		if (v.WeightKG == nil) != (want == 0) || v.WeightKG != nil && *v.WeightKG != want || v.Has["weight_kg"] != (want != 0) {
			t.Errorf("%s weighs %s kg, want %v", v.Name, asJSON(t, v.WeightKG), want)
		}
	}
	if notes := asJSON(t, read.Notes); !strings.Contains(notes, "1000 kg includes the rack itself, 120.5 kg; the limit here is for its devices, 879.5 kg") {
		t.Errorf("%s", notes)
	}
	if res := run(t, openStore(t), read.Document, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
}

// A rack NetBox numbers from the top has its devices at the same height here, where units are
// numbered from the bottom: they were upside down.
func TestNetBoxUnitsFromTheTop(t *testing.T) {
	url, heights := fromTheTop(t, "Comms closet", "Bench rack")
	read, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: url, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	devices := map[string]Device{}
	for _, v := range read.Document.Devices {
		devices[v.Name] = v
	}
	closet := heights["Comms closet"]
	for name, want := range map[string][2]int64{
		// Unit 6 from the top, 1U: the sixth unit down.
		"dmi01-akron-srv01": {closet - 5, 1},
		// Units 2.5 to 3.0 from the top, half a unit: in the second unit down.
		"dmi01-akron-shelf01": {closet - 1, 1},
		// Unit 10 from the top, 1U: the third unit from the bottom.
		"dmi01-akron-sw01": {closet - 9, 1},
		// Unit 3 of a rack numbered from 3 at the top, 1U: the highest unit of ten.
		"grin-bench-pdu01": {10, 1},
	} {
		v := devices[name]
		if v.PositionU == nil || *v.PositionU != want[0] || *v.HeightU != want[1] {
			t.Errorf("%s: %s, want unit %d of %d", name, asJSON(t, v), want[0], heights[v.Rack])
		}
	}
	notes := map[string]string{}
	for _, n := range read.Notes {
		notes[n.Key] += n.Message
	}
	if !strings.Contains(notes["rack Bench rack (id 43)"], "from 3 at the top") || strings.Contains(notes["rack Bench rack (id 43)"], "lower in the numbering") {
		t.Fatalf("%v", notes)
	}
	// The other racks are as before, and the whole goes in.
	if v := devices["ncsu-coreswitch1"]; *v.PositionU != 6 {
		t.Fatalf("%s", asJSON(t, v))
	}
	if res := run(t, openStore(t), read.Document, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
}

// A "next" link that has no path of its own, an opaque one ("x:@host/...") or one that does not
// start with a slash ("@host/..."), is refused, and the token goes nowhere but the address given.
// Glued after that address as text, either named another host, which got the token.
func TestNetBoxNextLinkStaysOnTheAddress(t *testing.T) {
	nb := netboxtest.Serve(t)
	var mu sync.Mutex
	var sent []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"count":1,"next":null,"results":[]}`))
	}))
	t.Cleanup(other.Close)
	host := strings.TrimPrefix(other.URL, "http://")
	for _, next := range []string{"x:@" + host + "/api/dcim/sites/?offset=1", "@" + host + "/api/dcim/sites/?offset=1"} {
		front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/dcim/sites/" && r.URL.Query().Get("offset") == "" {
				w.Header().Set("Content-Type", "application/json")
				body, _ := json.Marshal(map[string]any{"count": 2, "next": next, "results": []any{map[string]any{"id": 1, "name": "s1"}}})
				w.Write(body)
				return
			}
			nb.Config.Handler.ServeHTTP(w, r)
		}))
		_, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: front.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
		front.Close()
		mu.Lock()
		got := len(sent)
		mu.Unlock()
		if got > 0 {
			t.Fatalf("next %q: the other host got the token %d times", next, got)
		}
		var ne *NetBoxError
		if !errors.As(err, &ne) || ne.Field != "url" || !strings.Contains(err.Error(), "next page link") {
			t.Fatalf("next %q: %v", next, err)
		}
	}
}
