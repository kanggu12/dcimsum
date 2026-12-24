package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// teamsOf says which team each rack and device is of, as "A01=Research cn01=": a device's own, and not the one of its rack.
func teamsOf(t *testing.T, st *store.Store) string {
	t.Helper()
	var out []string
	rows, err := st.Read().Query("SELECT name, team FROM (SELECT 1 AS n, k.name, t.name AS team FROM racks k LEFT JOIN teams t ON t.id = k.team_id UNION ALL SELECT 2, d.name, t.name FROM devices d LEFT JOIN teams t ON t.id = d.team_id) x ORDER BY n, name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var team *string
		if err := rows.Scan(&name, &team); err != nil {
			t.Fatal(err)
		}
		out = append(out, name+"="+deref(team))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

// A tenant of NetBox is a team, and its racks and devices are of it, from one run to the next. A device with the tenant of
// its rack is of the rack's team, whichever that is. A team that was given here stays where NetBox names none, and is told
// where it names another.
func TestFollowTenants(t *testing.T) {
	nb := small()
	nb.tenants = []nbTenant{{ID: 61, Name: "Research", Description: "The models"}, {ID: 62, Name: "Billing"}}
	nb.racks[0].Tenant, nb.devices[1].Tenant = &nbTenant{ID: 61, Name: "Research", Description: "The models"}, &nbTenant{ID: 62, Name: "Billing"}
	f := follow(t, nb)
	f.good()
	if got := teamsOf(t, f.st); got != "A01=Research A02= cn01= cn02=Billing cn03=" {
		t.Fatal(got)
	}
	f.good()
	f.want("nothing new", f.changes())

	// A mark that was given here, a tenant that has another name, and a device that is of another.
	f.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE teams SET mark = 'RES', version = version + 1 WHERE name = 'Research'")
		return err
	})
	nb.tenants[0].Name, nb.racks[0].Tenant.Name = "Research and models", "Research and models"
	nb.devices[0].Tenant, nb.devices[1].Tenant = &nbTenant{ID: 61, Name: "Research and models", Description: "The models"}, nil
	f.good()
	f.want("what changed", f.changes(), "team Research and models updated name Research>Research and models", "device cn02 updated team Billing>")
	if got := teamsOf(t, f.st); got != "A01=Research and models A02= cn01= cn02= cn03=" {
		t.Error(got)
	}
	teams, err := f.st.ListTeams(context.Background(), f.st.Read())
	if err != nil || len(teams) != 2 || teams[1].Mark != "RES" || teams[1].Description != "The models" {
		t.Errorf("%s %v", asJSON(t, teams), err)
	}

	// Given here to a team of its own: it stays, as NetBox has none for it but that of its rack.
	f.edit("cn01", func(in *model.DeviceInput) { in.TeamID = &teams[0].ID })
	f.edit("cn03", func(in *model.DeviceInput) { in.TeamID = &teams[0].ID })
	f.good()
	f.want("kept", f.kept())

	// A token that may not read the tenants any more: racks and devices have theirs in them, and no team is gone.
	nb.tenants, nb.tenantsRefused = nil, true
	f.good()
	if len(f.rep.Gone)+len(f.rep.Changes) > 0 {
		t.Errorf("without the list of tenants: %+v", f.rep)
	}
	if got := teamsOf(t, f.st); got != "A01=Research and models A02= cn01=Billing cn02= cn03=Billing" {
		t.Errorf("without the tenants: %s", got)
	}
}

// A rack that is given to another team here takes along the devices that NetBox has under the tenant of the rack.
func TestFollowTenantOfTheRack(t *testing.T) {
	nb := small()
	research := nbTenant{ID: 61, Name: "Research"}
	nb.tenants = []nbTenant{research, {ID: 62, Name: "Billing"}}
	nb.racks[0].Tenant, nb.devices[0].Tenant, nb.devices[1].Tenant = &research, &research, &nbTenant{ID: 62, Name: "Billing"}
	f := follow(t, nb)
	f.good()
	f.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE racks SET team_id = (SELECT id FROM teams WHERE name = 'Billing'), version = version + 1 WHERE name = 'A01'")
		return err
	})
	f.good()
	if got := teamsOf(t, f.st); got != "A01=Billing A02= cn01= cn02=Billing cn03=" {
		t.Error(got)
	}
	// Under a tenant of its own it is of that team again.
	nb.devices[0].Tenant = &nbTenant{ID: 62, Name: "Billing"}
	f.good()
	if got := teamsOf(t, f.st); got != "A01=Billing A02= cn01=Billing cn02=Billing cn03=" {
		t.Error(got)
	}
}

// The file has the teams and what is of them, and reads back into an empty installation. One written before there were any
// takes none away.
func TestTeamsInTheFile(t *testing.T) {
	s := openStore(t)
	d := &Document{Format: Format, Version: Version, Sites: []Site{{Name: "S"}}, Rooms: []Room{{Site: "S", Name: "R"}},
		Teams:   []Team{{Name: "Research", Mark: "RES", Description: "The models"}, {Name: "Billing"}},
		Racks:   []Rack{{Site: "S", Room: "R", Name: "A01", Team: ptr("research")}, {Site: "S", Room: "R", Name: "A02"}},
		Devices: []Device{{Name: "cn01", Rack: "A01", PositionU: ptr(int64(1))}, {Name: "cn02", Rack: "A01", PositionU: ptr(int64(3)), Team: "Billing"}}}
	if res := run(t, s, d, Options{}); !res.Applied || len(res.Problems) > 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	want := "A01=Research A02= cn01= cn02=Billing"
	if got := teamsOf(t, s); got != want {
		t.Fatal(got)
	}
	out := export(t, s)
	other := openStore(t)
	if res := run(t, other, out, Options{}); !res.Applied || len(res.Problems) > 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if got := teamsOf(t, other); got != want {
		t.Errorf("read back: %s", got)
	}
	if a, b := asJSON(t, export(t, other)), asJSON(t, out); a != b {
		t.Errorf("the file of what was read back is another:\n%s\n%s", a, b)
	}

	// Without a word of teams everything stays; with an empty one the rack is of none.
	var old Document
	if err := json.Unmarshal([]byte(strings.ReplaceAll(asJSON(t, d), `"team"`, `"-"`)), &old); err != nil {
		t.Fatal(err)
	}
	old.Teams = nil
	run(t, s, &old, Options{Mode: "update"})
	if got := teamsOf(t, s); got != want {
		t.Errorf("after a file without teams: %s", got)
	}
	old.Racks[0].Team = ptr("")
	run(t, s, &old, Options{Mode: "update"})
	if got := teamsOf(t, s); got != "A01= A02= cn01= cn02=Billing" {
		t.Errorf("after a file with no team for the rack: %s", got)
	}

	// A name that is not there is told, and is made where names may be.
	old.Devices[0].Team, old.Devices[0].Has["team"] = "Night shift", true
	if res := run(t, s, &old, Options{Mode: "update"}); res.Applied || len(res.Problems) != 1 || res.Problems[0].Field != "team" || res.Problems[0].Value != "Night shift" {
		t.Errorf("%s", asJSON(t, res))
	}
	if res := run(t, s, &old, Options{Mode: "update", CreateMissing: true}); !res.Applied || res.Counts["team"].Created != 1 {
		t.Errorf("%s", asJSON(t, res))
	}
}

// A sheet has the team of every device, also of one that has it from its rack. Read back it gives none of them one of its own.
func TestTeamsInASheet(t *testing.T) {
	s := openStore(t)
	run(t, s, &Document{Format: Format, Version: Version, Sites: []Site{{Name: "S"}}, Rooms: []Room{{Site: "S", Name: "R"}}, Teams: []Team{{Name: "Research"}, {Name: "Billing"}},
		Racks:   []Rack{{Site: "S", Room: "R", Name: "A01", Team: ptr("Research")}},
		Devices: []Device{{Name: "cn01", Rack: "A01", PositionU: ptr(int64(1))}, {Name: "cn02", Rack: "A01", PositionU: ptr(int64(3))}}}, Options{})
	table, err := ReadTable(context.Background(), "list.csv", []byte("name,rack,담당 팀\ncn01,A01,Research\ncn02,A01,Billing\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	doc, problems := FromTable(table, GuessMapping(table.Columns), Place{Site: "S", Room: "R"})
	if len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
	if res := run(t, s, doc, Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	if got := teamsOf(t, s); got != "A01=Research cn01= cn02=Billing" {
		t.Error(got)
	}
}
