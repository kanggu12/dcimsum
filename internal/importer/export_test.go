package importer

import (
	"context"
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
	if len(d.Sites) != 1 || len(d.Rooms) != 1 || len(d.RoomObjects) != 1 || len(d.Racks) != 1 || len(d.Devices) != 2 || len(d.Cables) != 1 || len(d.Roles) != 1 {
		t.Fatalf("the file of one room: %s", asJSON(t, d))
	}
	text := asJSON(t, d)
	for _, no := range []string{"South", "spare", "sw01", "ops", "bastion", "Storage", "gateway", "198.51.100.0/24", `"credentials"`} {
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
