package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// One room goes to another installation as it is, without what is the whole installation's, and
// back into its own without taking anything away there.
func TestExportOneRoom(t *testing.T) {
	s := openStore(t)
	whole := sample()
	whole.Roles = append(whole.Roles, Role{Name: "Storage"})
	// A cable inside the room, beside the one of the sample that leaves it.
	whole.Cables = append(whole.Cables, Cable{Kind: "copper", A: End{"cn01", "eth1"}, B: &End{"cn02", "eth1"}})
	// The plan's cooling unit and a UPS stand for devices in no rack, which go with the room, and
	// so does the UPS of the room's power and a cable to it. Another cooling unit on the plan stands
	// for one in a rack of the other room, which stays out, and the object stands for none in the file.
	whole.Devices = append(whole.Devices, Device{Name: "crah-1", Kind: "cooling"}, Device{Name: "ups-1", Kind: "ups"},
		Device{Name: "inrow-s", Kind: "cooling", Site: "South", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(1))})
	whole.RoomObjects[0].Device = "crah-1"
	whole.RoomObjects = append(whole.RoomObjects,
		RoomObject{Site: "North", Room: "Hall A", Kind: "ups", Label: "UPS-1", XMM: 3000, WMM: 900, DMM: 900, Device: "ups-1"},
		RoomObject{Site: "North", Room: "Hall A", Kind: "cooling", Label: "In-row", XMM: 6000, WMM: 300, DMM: 1200, Device: "inrow-s"})
	whole.PowerSources = []PowerSource{{Name: "UPS-1", Device: "ups-1"}}
	whole.PowerPanels = []PowerPanel{{Site: "North", Room: "Hall A", Name: "PP-1", Source: "UPS-1"}}
	whole.Cables = append(whole.Cables, Cable{Kind: "copper", A: End{"cn02", "eth9"}, B: &End{"ups-1", "mgmt"}})
	if res := run(t, s, whole, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	room := func(s *store.Store, site string) *Document {
		t.Helper()
		rooms, err := s.ListRooms(context.Background(), s.Read(), 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rooms {
			if r.SiteName != site {
				continue
			}
			d, err := Export(context.Background(), s, s.Read(), time.Unix(0, 0), ExportOptions{Pictures: true, RoomID: r.ID})
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		t.Fatalf("no room at %s", site)
		return nil
	}
	d := room(s, "North")
	// As a file: what it leaves out is told apart from what it says is empty.
	if err := json.Unmarshal([]byte(asJSON(t, d)), d); err != nil {
		t.Fatal(err)
	}
	if len(d.Sites) != 1 || len(d.Rooms) != 1 || len(d.RoomObjects) != 3 || len(d.Racks) != 1 || len(d.Devices) != 4 || len(d.Cables) != 2 || len(d.Roles) != 1 {
		t.Fatalf("the file of one room: %s", asJSON(t, d))
	}
	tie := map[string]string{}
	for _, o := range d.RoomObjects {
		tie[o.Label] = o.Device
	}
	if tie["CRAH 1"] != "crah-1" || tie["UPS-1"] != "ups-1" || tie["In-row"] != "" || len(d.PowerSources) != 1 || d.PowerSources[0].Device != "ups-1" {
		t.Errorf("the ties of the file of one room: %v, %s", tie, asJSON(t, d.PowerSources))
	}
	text := asJSON(t, d)
	for _, no := range []string{"South", "spare", "sw01", "inrow-s", "ops", "bastion", "Storage", "gateway", "198.51.100.0/24", `"credentials"`} {
		if strings.Contains(text, no) {
			t.Errorf("%q is in the file of one room", no)
		}
	}
	// Into an empty installation, and out of it again.
	other := openStore(t)
	if res := run(t, other, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if again := asJSON(t, room(other, "North")); again != text {
		t.Errorf("the room came back another:\n%s\nwas\n%s", again, text)
	}
	// Into its own installation: nothing changes, also not how its devices are reached.
	before := asJSON(t, export(t, s))
	res := run(t, s, d, Options{Mode: "update"})
	if !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if after := asJSON(t, export(t, s)); after != before {
		t.Errorf("a room's file changed its own installation:\n%s\nwas\n%s", after, before)
	}
	if _, err := Export(context.Background(), s, s.Read(), time.Unix(0, 0), ExportOptions{RoomID: 99}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a room that is not there: %v", err)
	}
}

// The secret stores go with a file, and the place of each credential's secret; what signs in to a store
// does not. A store that the file gives another address loses its token: it was for the one before.
func TestExportSecretStores(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	doc := func(url string) *Document {
		return &Document{Format: Format, Version: Version,
			SecretStores: []SecretStore{{Name: "Vault", URL: url, Auth: "token"}},
			Credentials:  []Credential{{Name: "bmc", Kind: "bmc", Username: "admin", Store: "Vault", StorePath: "secret/dc/bmc", StoreField: "password"}, {Name: "own", Kind: "bmc", Username: "admin", Secret: "x"}}}
	}
	take := func(d *Document) *Result {
		t.Helper()
		r := run(t, st, d, Options{Mode: "update"})
		if len(r.Problems) > 0 {
			t.Fatalf("%+v", r.Problems)
		}
		return r
	}
	take(doc("https://vault.example"))
	stores, err := st.ListSecretStores(ctx, st.Read())
	if err != nil || len(stores) != 1 {
		t.Fatal(stores, err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error { return st.SetSecretStoreSecret(ctx, tx, stores[0].ID, []byte("sealed")) }); err != nil {
		t.Fatal(err)
	}
	out := export(t, st)
	if b, _ := json.Marshal(out); strings.Contains(string(b), "sealed") || len(out.SecretStores) != 1 || out.Credentials[0].Store != "Vault" || out.Credentials[0].StorePath != "secret/dc/bmc" || out.Credentials[1].Store != "" {
		t.Errorf("%s", b)
	}
	// Read back, it changes nothing. Nor does a file from before there were stores move a secret.
	if r := take(out); r.Counts["credential"].Unchanged != 2 || r.Counts["secret_store"].Unchanged != 1 {
		t.Errorf("%+v", r.Counts)
	}
	take(&Document{Format: Format, Version: Version, Credentials: []Credential{{Name: "bmc", Kind: "bmc", Username: "ops"}}})
	has := func() (string, bool) {
		t.Helper()
		creds, err := st.ListCredentials(ctx, st.Read())
		if err != nil {
			t.Fatal(err)
		}
		v, err := st.GetSecretStore(ctx, st.Read(), stores[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return creds[0].Username + " " + creds[0].StoreName + " " + creds[0].Path, v.HasSecret
	}
	if where, token := has(); where != "ops Vault secret/dc/bmc" || !token {
		t.Errorf("%s, %v", where, token)
	}
	if r := take(doc("https://another.example")); len(r.NoToken) != 1 || r.NoToken[0] != "Vault" {
		t.Errorf("%+v", r.NoToken)
	}
	if where, token := has(); where != "admin Vault secret/dc/bmc" || token {
		t.Errorf("%s, %v", where, token)
	}
	// A store that is nowhere, and a secret beside a place, are told.
	r := run(t, st, &Document{Format: Format, Version: Version, Credentials: []Credential{
		{Name: "a", Kind: "bmc", Username: "x", Store: "Nowhere", StorePath: "secret/a", StoreField: "p"},
		{Name: "b", Kind: "bmc", Username: "x", Store: "Vault", StorePath: "secret/a", StoreField: "p", Secret: "y"},
		{Name: "c", Kind: "bmc", Username: "x", Store: "Vault", StorePath: "a", StoreField: "p"},
		{Name: "d", Kind: "bmc", Username: "x", Store: "Vault", StorePath: "secret/a"}}}, Options{Mode: "update"})
	if len(r.Problems) != 4 {
		t.Errorf("%+v", r)
	}
}
