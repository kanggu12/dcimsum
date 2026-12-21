package importer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// withPanels gives the small NetBox two patch panels in its second rack: pp01, whose four front
// ports each pass to a rear port of their own, and pp02, whose four front ports share one rear port
// of four positions (a splice). cn01 is cabled into pp01's front port named Port 10, that port's
// rear port into pp02's splice, and cn02 into pp02's first front port. Port 10 is pp01's fourth
// front port in the order people number them, and its rear port is named otherwise.
func withPanels(old bool) *netboxData {
	nb := small()
	panel := func(id int64, name string, unit float64) nbDevice {
		d := nb.devices[0]
		d.ID, d.Name, d.Position, d.Serial, d.PrimaryIP4 = id, ptr(name), ptr(unit), "", nil
		d.Rack, d.Role = &nbRef{ID: 8, Name: "A02"}, &nbRef{ID: 4, Name: "Cabling", Slug: "cabling"}
		return d
	}
	nb.roles = append(nb.roles, nbRole{ID: 4, Name: "Cabling", Slug: "cabling"})
	nb.devices = append(nb.devices, panel(24, "pp01", 30), panel(25, "pp02", 34))
	pp01, pp02 := &nbRef{ID: 24, Name: "pp01"}, &nbRef{ID: 25, Name: "pp02"}
	front := func(id int64, dev *nbRef, name string, rear, position int64) nbFrontPort {
		f := nbFrontPort{ID: id, Device: dev, Name: name}
		if old {
			// NetBox before 4.5: one rear port, and no positions of its own.
			f.RearPort, f.RearPortPosition = &nbRef{ID: rear}, &position
			return f
		}
		f.Positions = ptr(int64(1))
		f.RearPorts = append(f.RearPorts, struct {
			Position         int64 `json:"position"`
			RearPort         int64 `json:"rear_port"`
			RearPortPosition int64 `json:"rear_port_position"`
		}{1, rear, position})
		return f
	}
	// pp01's ports, its front ports listed out of order, their rear ports with ids of their own.
	for i, name := range []string{"Port 10", "Port 2", "Port 1", "Port 3"} {
		nb.fronts = append(nb.fronts, front(int64(100+i), pp01, name, int64(200+i), 1))
		nb.rears = append(nb.rears, nbRearPort{ID: int64(200 + i), Device: pp01, Positions: 1})
	}
	// pp02's splice.
	for i := range 4 {
		nb.fronts = append(nb.fronts, front(int64(110+i), pp02, "Port "+strconv.Itoa(i+1), 210, int64(i+1)))
	}
	nb.rears = append(nb.rears, nbRearPort{ID: 210, Device: pp02, Positions: 4})
	end := func(kind string, id int64, dev *nbRef, port string) []nbTermination {
		e := nbTermination{ObjectType: kind, ObjectID: id}
		e.Object.Name, e.Object.Device = port, dev
		return []nbTermination{e}
	}
	cn01, cn02 := &nbRef{ID: 21, Name: "cn01"}, &nbRef{ID: 22, Name: "cn02"}
	nb.cables = append(nb.cables,
		nbCable{ID: 32, Type: "cat6", Status: nbChoice{"connected"}, A: end("dcim.interface", 211, cn01, "eth1"), B: end("dcim.frontport", 100, pp01, "Port 10")},
		// A rear port has the id of a front port of another panel: they are told apart by their type.
		nbCable{ID: 33, Type: "smf", Status: nbChoice{"connected"}, A: end("dcim.rearport", 200, pp01, "Rear 10"), B: end("dcim.rearport", 210, pp02, "Rear Splice")},
		nbCable{ID: 34, Type: "smf", Status: nbChoice{"connected"}, A: end("dcim.interface", 221, cn02, "eth1"), B: end("dcim.frontport", 110, pp02, "Port 1")})
	return nb
}

func deviceOf(t *testing.T, read *NetBoxRead, name string) Device {
	t.Helper()
	i := slices.IndexFunc(read.Document.Devices, func(v Device) bool { return v.Name == name })
	if i < 0 {
		t.Fatalf("no %s in %s", name, asJSON(t, read.Document.Devices))
	}
	return read.Document.Devices[i]
}

func cableOf(t *testing.T, read *NetBoxRead, ref string) Cable {
	t.Helper()
	i := slices.IndexFunc(read.Document.Cables, func(c Cable) bool { return c.Ref == ref })
	if i < 0 {
		t.Fatalf("no %s in %s", ref, asJSON(t, read.Document.Cables))
	}
	return read.Document.Cables[i]
}

// A NetBox device whose front ports each pass to a rear port of their own is a patch panel with as
// many pairs, and its cables are in the ports of the pairs; a splice keeps NetBox's names. NetBox
// before 4.5 says the same in other fields.
func TestNetBoxPanelPairs(t *testing.T) {
	for _, old := range []bool{false, true} {
		read := withPanels(old).convert()
		pp01, pp02 := deviceOf(t, read, "pp01"), deviceOf(t, read, "pp02")
		if pp01.Kind != "patch_panel" || !pp01.KindGuessed || pp01.PanelPorts == nil || *pp01.PanelPorts != 4 || !pp01.Has["panel_ports"] {
			t.Errorf("old %v: pp01 %s", old, asJSON(t, pp01))
		}
		if pp02.Kind != "server" || pp02.PanelPorts != nil || pp02.Has["panel_ports"] {
			t.Errorf("old %v: pp02 %s", old, asJSON(t, pp02))
		}
		into, trunk, splice := cableOf(t, read, "cable/32"), cableOf(t, read, "cable/33"), cableOf(t, read, "cable/34")
		if into.B == nil || into.B.Port != "F4" || trunk.A.Port != "R4" || trunk.B == nil || trunk.B.Port != "Rear Splice" || splice.B == nil || splice.B.Port != "Port 1" {
			t.Errorf("old %v: %s", old, asJSON(t, []Cable{into, trunk, splice}))
		}
		// NetBox's names of the ports that have other names now, to find a cable put there before.
		if into.AWas != "" || into.BWas != "Port 10" || trunk.AWas != "Rear 10" || trunk.BWas != "" || splice.BWas != "" {
			t.Errorf("old %v: was %q %q, %q %q, %q", old, into.AWas, into.BWas, trunk.AWas, trunk.BWas, splice.BWas)
		}
		if len(read.Problems) != 0 {
			t.Errorf("old %v: %s", old, asJSON(t, read.Problems))
		}
	}

	// Ports that do not pass one to one leave the panel without pairs, its ports as NetBox names them.
	for why, change := range map[string]func(nb *netboxData){
		"a front port of two positions":      func(nb *netboxData) { nb.fronts[1].Positions = ptr(int64(2)) },
		"a rear port of two positions":       func(nb *netboxData) { nb.rears[1].Positions = 2 },
		"two front ports into one rear port": func(nb *netboxData) { nb.fronts[1].RearPorts[0].RearPort = 200 },
		"a front port at a second position":  func(nb *netboxData) { nb.fronts[1].RearPorts[0].RearPortPosition = 2 },
		"a front port joined to two rear ports": func(nb *netboxData) {
			nb.fronts[1].RearPorts = append(nb.fronts[1].RearPorts, nb.fronts[2].RearPorts[0])
		},
		"a front port joined to nothing": func(nb *netboxData) { nb.fronts[1].RearPorts = nil },
		"a front port of no device":      func(nb *netboxData) { nb.fronts[1].Device = nil },
		"a rear port of another device":  func(nb *netboxData) { nb.fronts[1].RearPorts[0].RearPort = 210 },
		"a rear port left over": func(nb *netboxData) {
			nb.rears = append(nb.rears, nbRearPort{ID: 299, Device: &nbRef{ID: 24}, Positions: 1})
		},
		"more front ports than a panel has pairs": func(nb *netboxData) { nb.fronts, nb.rears = manyPorts(513) },
	} {
		nb := withPanels(false)
		change(nb)
		read := nb.convert()
		pp01 := deviceOf(t, read, "pp01")
		if pp01.PanelPorts != nil || pp01.Kind != "server" {
			t.Errorf("%s: %s", why, asJSON(t, pp01))
		}
		if c := cableOf(t, read, "cable/32"); c.B == nil || c.B.Port != "Port 10" {
			t.Errorf("%s: %s", why, asJSON(t, c))
		}
	}
}

// manyPorts are n front ports of pp01, each passing to a rear port of its own.
func manyPorts(n int) ([]nbFrontPort, []nbRearPort) {
	var fronts []nbFrontPort
	var rears []nbRearPort
	for i := range n {
		f := nbFrontPort{ID: int64(1000 + i), Device: &nbRef{ID: 24}, Name: "Port " + strconv.Itoa(i+1), Positions: ptr(int64(1)), RearPort: &nbRef{ID: int64(5000 + i)}}
		fronts = append(fronts, f)
		rears = append(rears, nbRearPort{ID: int64(5000 + i), Device: &nbRef{ID: 24}, Positions: 1})
	}
	return fronts, rears
}

// A panel there already, whose cables came over in the ports as NetBox names them, takes its pairs
// in one run: its cables move to the ports of the pairs first. A panel kept here as another kind
// keeps it, and no pairs.
func TestFollowPanelPairs(t *testing.T) {
	nb := withPanels(false)
	fronts, rears := nb.fronts, nb.rears
	// As a NetBox read before dcimsum read ports: no panel has pairs.
	nb.fronts, nb.rears = nil, nil
	f := follow(t, nb)
	f.good()
	if d := f.device("pp01"); d.Kind != "server" || d.PanelPorts != nil {
		t.Fatalf("%s", asJSON(t, d))
	}
	// A person makes it a patch panel here, as it is.
	f.edit("pp01", func(in *model.DeviceInput) { in.Kind = "patch_panel" })
	nb.fronts, nb.rears = fronts, rears
	f.good()
	if d := f.device("pp01"); d.Kind != "patch_panel" || d.PanelPorts == nil || *d.PanelPorts != 4 {
		t.Fatalf("%s", asJSON(t, d))
	}
	ctx := context.Background()
	cables, _, err := f.st.ListCables(ctx, f.st.Read(), store.CableFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var ports []string
	for _, c := range cables {
		for _, e := range append([]*model.CableEnd{&c.A}, c.B) {
			if e != nil && strings.HasPrefix(e.DeviceName, "pp") {
				ports = append(ports, e.DeviceName+" "+e.Port)
			}
		}
	}
	slices.Sort(ports)
	if want := []string{"pp01 F4", "pp01 R4", "pp02 Port 1", "pp02 Rear Splice"}; !slices.Equal(ports, want) {
		t.Errorf("%v, want %v", ports, want)
	}
	// Read again, nothing changes.
	res := f.good()
	for _, entity := range []string{"device", "cable"} {
		if c := res.Counts[entity]; c != nil && c.Updated != 0 {
			t.Errorf("%s: %s", entity, asJSON(t, res.Counts))
		}
	}

	// pp02 is made a switch here: NetBox's pairs for it, were there any, are not taken.
	nb.fronts = slices.DeleteFunc(slices.Clone(nb.fronts), func(p nbFrontPort) bool { return p.Device.ID == 25 })
	nb.rears = slices.DeleteFunc(slices.Clone(nb.rears), func(p nbRearPort) bool { return p.Device.ID == 25 })
	for i := range 2 {
		nb.fronts = append(nb.fronts, nbFrontPort{ID: int64(120 + i), Device: &nbRef{ID: 25}, Name: "Port " + strconv.Itoa(i+1), RearPort: &nbRef{ID: int64(220 + i)}})
		nb.rears = append(nb.rears, nbRearPort{ID: int64(220 + i), Device: &nbRef{ID: 25}, Positions: 1})
	}
	f.edit("pp02", func(in *model.DeviceInput) { in.Kind = "switch" })
	f.good()
	if d := f.device("pp02"); d.Kind != "switch" || d.PanelPorts != nil {
		t.Errorf("%s", asJSON(t, d))
	}
}

// A NetBox taken in once by 0.2.1, which read no ports: its panels came in as patch panels by their
// role, with their cables in the ports as NetBox names them. Taken in once more with update, and
// not followed, the panels get their pairs and the cables move to them as in a run of a followed
// NetBox: one into a panel, one from a panel to a splice, and a trunk between two panels whose
// ports both have other names now. Nothing is made twice.
func TestNetBoxUpdateGivesPanelsTheirPairs(t *testing.T) {
	nb := withPanels(false)
	// 0.2.1 guessed patch_panel from a role whose slug says patch.
	for i := range nb.roles {
		if nb.roles[i].ID == 4 {
			nb.roles[i].Slug = "patch-panel"
		}
	}
	pp01 := nb.devices[slices.IndexFunc(nb.devices, func(d nbDevice) bool { return d.ID == 24 })]
	// pp03, a panel of two pairs above them, with a trunk from pp01's rear of Port 2 (R2) to its
	// rear of Port 1 (R1).
	pp03 := pp01
	pp03.ID, pp03.Name, pp03.Position = 26, ptr("pp03"), ptr(38.0)
	nb.devices = append(nb.devices, pp03)
	for i := range nb.devices {
		if d := &nb.devices[i]; d.Role != nil && d.Role.ID == 4 {
			d.Role = &nbRef{ID: 4, Name: "Cabling", Slug: "patch-panel"}
		}
	}
	at := &nbRef{ID: 26, Name: "pp03"}
	for i, name := range []string{"Port 1", "Port 2"} {
		f := nbFrontPort{ID: int64(130 + i), Device: at, Name: name, RearPort: &nbRef{ID: int64(230 + i)}}
		nb.fronts = append(nb.fronts, f)
		nb.rears = append(nb.rears, nbRearPort{ID: int64(230 + i), Device: at, Positions: 1})
	}
	end := func(id int64, dev *nbRef, port string) []nbTermination {
		e := nbTermination{ObjectType: "dcim.rearport", ObjectID: id}
		e.Object.Name, e.Object.Device = port, dev
		return []nbTermination{e}
	}
	nb.cables = append(nb.cables, nbCable{ID: 35, Type: "smf", Status: nbChoice{"connected"},
		A: end(201, &nbRef{ID: 24, Name: "pp01"}, "Rear 2"), B: end(230, at, "Rear 1")})
	// As 0.2.1 read it: no ports, so no pairs.
	fronts, rears := nb.fronts, nb.rears
	nb.fronts, nb.rears = nil, nil
	s := openStore(t)
	first := nb.convert()
	if res := run(t, s, first.Document, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	if d := deviceOf(t, first, "pp01"); d.Kind != "patch_panel" || d.PanelPorts != nil {
		t.Fatalf("%s", asJSON(t, d))
	}
	// Read again with its ports, and taken in with update.
	nb.fronts, nb.rears = fronts, rears
	res := run(t, s, nb.convert().Document, Options{Mode: "update"})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	ctx := context.Background()
	for name, pairs := range map[string]int64{"pp01": 4, "pp03": 2} {
		id, err := s.DeviceIDByName(ctx, s.Read(), name)
		if err != nil {
			t.Fatal(err)
		}
		if d, err := s.GetStoredDevice(ctx, s.Read(), id); err != nil || d.PanelPorts == nil || *d.PanelPorts != pairs {
			t.Errorf("%s: %+v %v", name, d, err)
		}
	}
	cables, _, err := s.ListCables(ctx, s.Read(), store.CableFilter{})
	if err != nil {
		t.Fatal(err)
	}
	// The ports of the panels that have cables, and how many cables those are.
	var ports []string
	n := 0
	for _, c := range cables {
		at := len(ports)
		for _, e := range append([]*model.CableEnd{&c.A}, c.B) {
			if e != nil && strings.HasPrefix(e.DeviceName, "pp") {
				ports = append(ports, e.DeviceName+" "+e.Port)
			}
		}
		if len(ports) > at {
			n++
		}
	}
	slices.Sort(ports)
	if want := []string{"pp01 F4", "pp01 R2", "pp01 R4", "pp02 Port 1", "pp02 Rear Splice", "pp03 R1"}; n != 4 || !slices.Equal(ports, want) {
		t.Errorf("%d cables of the panels, %v, want 4, %v", n, ports, want)
	}
	// Taken in again, nothing changes.
	res = run(t, s, nb.convert().Document, Options{Mode: "update"})
	for _, entity := range []string{"device", "cable"} {
		if c := res.Counts[entity]; !res.Applied || c == nil || c.Created+c.Updated != 0 {
			t.Errorf("%s: %s %s", entity, asJSON(t, res.Counts), asJSON(t, res.Problems))
		}
	}
}

// The recorded NetBox has patch panels of both sorts: the copper ones, whose ports pass one to one,
// have no names and stay out; the fiber ones are splices, and keep NetBox's port names.
func TestNetBoxRecordedPanels(t *testing.T) {
	read, _ := readFixture(t)
	for _, v := range read.Document.Devices {
		if v.PanelPorts != nil {
			t.Errorf("%s has pairs", v.Name)
		}
	}
	if v := deviceOf(t, read, "PP:B128"); v.Kind != "patch_panel" {
		t.Errorf("%s", asJSON(t, v))
	}
	if c := cableOf(t, read, "cable/112"); c.B == nil || c.B.Device != "PP:B128" || c.B.Port != "Port 1" {
		t.Errorf("%s", asJSON(t, c))
	}

	// One of the copper panels with a name has 48 pairs, and a cable into its front port 1 is in F1.
	nb := netboxtest.Serve(t)
	nb.Change(t, "dcim/devices", func(devs []map[string]any) []map[string]any {
		for _, d := range devs {
			if d["id"] == float64(74) {
				d["name"] = "pp-copper-01"
			}
		}
		return devs
	})
	nb.Change(t, "dcim/cables", func(cables []map[string]any) []map[string]any {
		for _, c := range cables {
			if c["id"] != float64(112) {
				continue
			}
			// The cable that went into PP:B128's front port 1 goes into the copper panel's port 1.
			end := c["b_terminations"].([]any)[0].(map[string]any)
			end["object_id"] = float64(625)
			obj := end["object"].(map[string]any)
			obj["id"], obj["device"] = float64(625), map[string]any{"id": float64(74), "name": nil, "display": "Panduit 48-Port Patch Panel (74)"}
		}
		return cables
	})
	read, err := ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: nb.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	if v := deviceOf(t, read, "pp-copper-01"); v.Kind != "patch_panel" || v.PanelPorts == nil || *v.PanelPorts != 48 {
		t.Errorf("%s", asJSON(t, v))
	}
	if c := cableOf(t, read, "cable/112"); c.B == nil || c.B.Device != "pp-copper-01" || c.B.Port != "F1" {
		t.Errorf("%s", asJSON(t, c))
	}

	// A token that may read all but the ports reads as before, and says so.
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: strings.TrimPrefix(nb.URL, "http://")})
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/dcim/rear-ports/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"detail":"You do not have permission to perform this action."}`))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer refusing.Close()
	read, err = ReadNetBox(context.Background(), NetBoxSource{ThisHost: true, URL: refusing.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	if v := deviceOf(t, read, "pp-copper-01"); v.PanelPorts != nil {
		t.Errorf("%s", asJSON(t, v))
	}
	if c := cableOf(t, read, "cable/112"); c.B == nil || c.B.Port != "Port 1" {
		t.Errorf("%s", asJSON(t, c))
	}
	if notes := asJSON(t, read.Notes); !strings.Contains(notes, "the token may not read them, so patch panels come without pairs") {
		t.Errorf("%s", notes)
	}
}
