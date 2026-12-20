package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The secret of the credential the rules of these tests give some devices only: a stronger one
// than the credential every device gets.
const dbSecret = "Db-Root-Only-Secret"

// saw tells whether a password the trap was offered holds secret.
func (g *sshTrap) saw(secret string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Contains(strings.Join(g.seen, "\n"), secret)
}

// places is a site with two rooms and a rack in each, for the rules that pick by room.
type places struct{ roomA, roomB, rackA, rackB any }

func (r *reachEnv) places() places {
	t := r.e.t
	t.Helper()
	site := r.a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201).body["id"]
	room := func(name string) any {
		return r.a.do("POST", "/rooms", map[string]any{"site_id": site, "name": name, "width_mm": 12000, "depth_mm": 9000}).want(t, 201).body["id"]
	}
	rack := func(name string, room any) any {
		return r.a.do("POST", "/racks", map[string]any{"room_id": room, "name": name, "x_mm": 600, "y_mm": 600}).want(t, 201).body["id"]
	}
	p := places{roomA: room("Hall A"), roomB: room("Hall B")}
	p.rackA, p.rackB = rack("A01", p.roomA), rack("B01", p.roomB)
	return p
}

// strongRule makes the credential dbSecret belongs to and a rule that gives it to the devices
// match and value pick, above the rule for every device.
func (r *reachEnv) strongRule(match string, value any) {
	t := r.e.t
	t.Helper()
	db := r.a.do("POST", "/credentials", map[string]any{"name": "db-root", "kind": "ssh_password", "username": "dbroot", "secret": dbSecret}).want(t, 201)
	r.a.do("POST", "/credential-rules", map[string]any{"credential_id": db.body["id"], "purpose": "ssh", "match": match, "value": fmt.Sprint(value), "priority": 10}).want(t, 201)
}

// put writes body over a device as c, from the version it is at.
func (r *reachEnv) put(c *client, id any, body map[string]any) reply {
	cur := r.device(id)
	return c.do("PUT", fmt.Sprintf("/devices/%v", id), body, "If-Match", cur.header.Get("ETag")).want(r.e.t, 200)
}

// bulk changes a device by a bulk edit as c.
func (r *reachEnv) bulk(c *client, id any, set map[string]any) {
	cur := r.device(id)
	c.do("POST", "/devices/bulk", map[string]any{"items": []any{map[string]any{"id": id, "version": cur.body["version"]}}, "set": set}).want(r.e.t, 200)
}

// sheet takes a CSV in over the devices as c.
func (r *reachEnv) sheet(c *client, csv string, mapping map[string]int) {
	t := r.e.t
	t.Helper()
	res := c.do("POST", "/import/table", map[string]any{"filename": "list.csv", "file": []byte(csv), "mapping": mapping, "mode": "update"}).want(t, 200)
	if res.body["result"].(map[string]any)["applied"] != true {
		t.Fatalf("the sheet was not taken in: %s", res.raw)
	}
}

// The credential rules pick a device's credential by its tags, role, room and name, and an
// operator may change all of those. A change of them by someone who is not an admin that gives
// a device another credential waits for an admin, as a change of its address does: otherwise an
// operator could have the strongest password of all sent to a device whose address an admin
// confirmed, a machine the operator has root on, and read it there.
func TestRuleFieldsChangedByOperatorGetNoSecret(t *testing.T) {
	// role makes a role, for the rules that name one.
	role := func(r *reachEnv) any {
		return r.a.do("POST", "/roles", map[string]any{"name": "database"}).want(r.e.t, 201).body["id"]
	}
	cases := []struct {
		name string
		// rule is the match of the rule for the strong credential and the value it names.
		rule func(r *reachEnv, p places) (string, any)
		// change is the operator's write that makes the device fit the rule. body is the
		// device as the admin made it.
		change func(r *reachEnv, p places, id any, value any, body map[string]any)
	}{
		{"tag, replace",
			func(*reachEnv, places) (string, any) { return "tag", "db" },
			func(r *reachEnv, _ places, id, _ any, body map[string]any) {
				body["tags"] = []string{"db"}
				r.put(r.o, id, body)
			}},
		{"tag, bulk edit",
			func(*reachEnv, places) (string, any) { return "tag", "db" },
			func(r *reachEnv, _ places, id, _ any, _ map[string]any) {
				r.bulk(r.o, id, map[string]any{"tags_add": []string{"db"}})
			}},
		{"tag, spreadsheet update",
			func(*reachEnv, places) (string, any) { return "tag", "db" },
			func(r *reachEnv, _ places, _, _ any, _ map[string]any) {
				r.sheet(r.o, "name,tags\nlab1,db\n", map[string]int{"name": 0, "tags": 1})
			}},
		{"role, bulk edit",
			func(r *reachEnv, _ places) (string, any) { return "role", role(r) },
			func(r *reachEnv, _ places, id, value any, _ map[string]any) {
				r.bulk(r.o, id, map[string]any{"role_id": value})
			}},
		{"role, replace",
			func(r *reachEnv, _ places) (string, any) { return "role", role(r) },
			func(r *reachEnv, _ places, id, value any, body map[string]any) {
				body["role_id"] = value
				r.put(r.o, id, body)
			}},
		{"name, replace",
			func(*reachEnv, places) (string, any) { return "name_glob", "db-*" },
			func(r *reachEnv, _ places, id, _ any, body map[string]any) {
				body["name"] = "db-lab1"
				r.put(r.o, id, body)
			}},
		{"room, the device moved to a rack there",
			func(_ *reachEnv, p places) (string, any) { return "room", p.roomB },
			func(r *reachEnv, p places, id, _ any, body map[string]any) {
				body["rack_id"] = p.rackB
				r.put(r.o, id, body)
			}},
		{"room, spreadsheet moves the device",
			func(_ *reachEnv, p places) (string, any) { return "room", p.roomB },
			func(r *reachEnv, _ places, _, _ any, _ map[string]any) {
				r.sheet(r.o, "name,room,rack\nlab1,Hall B,B01\n", map[string]int{"name": 0, "room": 1, "rack": 2})
			}},
		{"room, the device's rack moved there",
			func(_ *reachEnv, p places) (string, any) { return "room", p.roomB },
			func(r *reachEnv, p places, _, _ any, _ map[string]any) {
				t := r.e.t
				cur := r.a.do("GET", fmt.Sprintf("/racks/%v", p.rackA), nil).want(t, 200)
				r.o.do("PUT", fmt.Sprintf("/racks/%v", p.rackA), map[string]any{"room_id": p.roomB, "name": "A01", "x_mm": 600, "y_mm": 1800},
					"If-Match", cur.header.Get("ETag")).want(t, 200)
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newReachEnv(t)
			r.e.t = t
			p := r.places()
			match, value := c.rule(r, p)
			r.strongRule(match, value)
			g := newSSHTrap(t)
			body := map[string]any{"name": "lab1", "kind": "server", "host_ip": "127.0.0.1", "ssh_port": g.port(), "bmc_protocol": "none", "rack_id": p.rackA}
			d := r.a.do("POST", "/devices", body).want(t, 201)
			id := d.body["id"]
			if d.body["reach_unconfirmed"] != false {
				t.Fatalf("the admin's device waits: %s", d.raw)
			}
			c.change(r, p, id, value, body)
			got := r.device(id)
			if got.body["reach_unconfirmed"] != true || got.body["reach_changed_by"] != "otto" {
				t.Errorf("the device does not say whose change waits: %s", got.raw)
			}
			// Whoever collects, nothing goes to the device.
			for _, who := range []*client{r.o, r.a} {
				runs := r.collect(who, id, "ssh")
				if len(runs) != 1 || runs[0].(map[string]any)["error_class"] != "reach_unconfirmed" {
					t.Errorf("the job does not say why nothing was collected: %v", runs)
				}
			}
			if n, _ := g.got(); n != 0 || g.saw(dbSecret) {
				t.Fatalf("the device was contacted %d times; the strong secret arrived: %v", n, g.saw(dbSecret))
			}
			// The admin confirms the device as it is now: the strong credential goes to it.
			got = r.device(id)
			r.a.do("POST", "/devices/reach/confirm", map[string]any{"items": []any{map[string]any{"id": id, "version": got.body["version"]}}}).want(t, 200)
			r.collect(r.o, id, "ssh")
			if !eventually(func() bool { return g.saw(dbSecret) }) {
				n, _ := g.got()
				t.Fatalf("after the admin confirmed, the strong credential did not reach the device: %d contacts", n)
			}
		})
	}
}

// What does not wait: an operator's write that gives the device the credential it had (a
// description, a tag no rule names, a move within the room, a rack renamed), and every choice of
// an admin's. A tag or a rule the admin adds is the admin choosing the credential, and the next
// collection sends it.
func TestRuleFieldsThatDoNotWait(t *testing.T) {
	r := newReachEnv(t)
	p := r.places()
	r.strongRule("tag", "db")
	// A rule by room too, so that a move between rooms would matter.
	hall := r.a.do("POST", "/credentials", map[string]any{"name": "hall-b", "kind": "ssh_password", "username": "hall", "secret": "Hall-B-Secret"}).want(t, 201)
	r.a.do("POST", "/credential-rules", map[string]any{"credential_id": hall.body["id"], "purpose": "ssh", "match": "room", "value": fmt.Sprint(p.roomB), "priority": 5}).want(t, 201)
	rackA2 := r.a.do("POST", "/racks", map[string]any{"room_id": p.roomA, "name": "A02", "x_mm": 1800, "y_mm": 600}).want(t, 201).body["id"]
	g := newSSHTrap(t)
	body := map[string]any{"name": "lab1", "kind": "server", "host_ip": "127.0.0.1", "ssh_port": g.port(), "bmc_protocol": "none", "rack_id": p.rackA}
	id := r.a.do("POST", "/devices", body).want(t, 201).body["id"]
	still := func(what string) {
		t.Helper()
		if d := r.device(id); d.body["reach_unconfirmed"] != false {
			t.Fatalf("%s made the device wait: %s", what, d.raw)
		}
	}
	body["description"], body["tags"] = "spare", []string{"web"}
	r.put(r.o, id, body)
	still("an operator's description and a tag no rule names")
	body["rack_id"] = rackA2
	r.put(r.o, id, body)
	still("an operator's move to a rack in the same room")
	cur := r.a.do("GET", fmt.Sprintf("/racks/%v", rackA2), nil).want(t, 200)
	r.o.do("PUT", fmt.Sprintf("/racks/%v", rackA2), map[string]any{"room_id": p.roomA, "name": "A02-new", "x_mm": 1800, "y_mm": 600},
		"If-Match", cur.header.Get("ETag")).want(t, 200)
	still("an operator's new name for the device's rack")
	// A device with no address has nothing a credential could go to.
	shelf := r.a.do("POST", "/devices", map[string]any{"name": "shelf", "kind": "other"}).want(t, 201).body["id"]
	r.bulk(r.o, shelf, map[string]any{"tags_add": []string{"db"}})
	if d := r.device(shelf); d.body["reach_unconfirmed"] != false {
		t.Fatalf("a device with no address waits: %s", d.raw)
	}

	// The admin's tag: nothing waits, and the strong credential goes.
	body["tags"] = []string{"db"}
	r.put(r.a, id, body)
	still("the admin's tag")
	r.collect(r.o, id, "ssh")
	if !eventually(func() bool { return g.saw(dbSecret) }) {
		t.Fatal("the credential the admin's tag picks did not reach the device")
	}
	// The admin's new rule: nothing waits, and its credential goes.
	const topSecret = "Top-Rule-Secret"
	top := r.a.do("POST", "/credentials", map[string]any{"name": "top", "kind": "ssh_password", "username": "top", "secret": topSecret}).want(t, 201)
	r.a.do("POST", "/credential-rules", map[string]any{"credential_id": top.body["id"], "purpose": "ssh", "match": "name_glob", "value": "lab*", "priority": 20}).want(t, 201)
	still("the admin's rule")
	r.collect(r.o, id, "ssh")
	if !eventually(func() bool { return g.saw(topSecret) }) {
		t.Fatal("the credential the admin's rule picks did not reach the device")
	}
}

// An admin's change of one way to a device does not confirm another that somebody else chose: the
// SNMP switch set on many devices at once, or a sheet with only the BMC addresses, says nothing of
// the host address an operator gave one of them, and the admin's password stayed the admin's.
func TestAdminChangeKeepsTheMarkOfOtherAddresses(t *testing.T) {
	for name, change := range map[string]func(r *reachEnv, id any){
		"SNMP on for many": func(r *reachEnv, id any) { r.bulk(r.a, id, map[string]any{"snmp_enabled": true}) },
		"a sheet of BMC addresses": func(r *reachEnv, _ any) {
			r.sheet(r.a, "name,bmc\nbait,192.0.2.77\n", map[string]int{"name": 0, "bmc_address": 1})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReachEnv(t)
			g := newSSHTrap(t)
			id := r.o.do("POST", "/devices", map[string]any{"name": "bait", "kind": "server", "host_ip": "127.0.0.1", "ssh_port": g.port(), "bmc_protocol": "none"}).want(t, 201).body["id"]
			change(r, id)
			if d := r.device(id); d.body["reach_unconfirmed"] != true || d.body["reach_changed_by"] != "otto" {
				t.Errorf("confirmed by a change of something else: %v", d.body["reach_unconfirmed"])
			}
			r.collect(r.o, id, "ssh")
			if _, secret := g.got(); secret {
				t.Error("the admin's password went to the address of an operator")
			}
			// The address itself, chosen by an admin, is confirmed.
			r.put(r.a, id, map[string]any{"name": "bait", "kind": "server", "host_ip": "192.0.2.9"})
			if d := r.device(id); d.body["reach_unconfirmed"] != false {
				t.Error("an address chosen by an admin still waits")
			}
		})
	}
}

// A rack with a device recorded as failed is as bad as the list of devices says that device is.
func TestRackOfAFailedDeviceIsCritical(t *testing.T) {
	r := newReachEnv(t)
	p := r.places()
	// Nothing is known of a device that was never read: its rack is not told to be well.
	if k := r.a.do("GET", fmt.Sprintf("/racks/%v", p.rackA), nil).want(t, 200); k.body["worst_health"] != "" {
		t.Errorf("an empty rack's worst_health = %q", k.body["worst_health"])
	}
	r.a.do("POST", "/devices", map[string]any{"name": "new", "kind": "server", "rack_id": p.rackA, "position_u": 2}).want(t, 201)
	if k := r.a.do("GET", fmt.Sprintf("/racks/%v", p.rackA), nil).want(t, 200); k.body["worst_health"] != "unknown" {
		t.Errorf("worst_health of a rack nothing was read of = %q", k.body["worst_health"])
	}
	r.a.do("POST", "/devices", map[string]any{"name": "dead", "kind": "server", "rack_id": p.rackA, "position_u": 1, "status": "failed"}).want(t, 201)
	if k := r.a.do("GET", fmt.Sprintf("/racks/%v", p.rackA), nil).want(t, 200); k.body["worst_health"] != "critical" {
		t.Errorf("worst_health = %q", k.body["worst_health"])
	}
}

// An import that changes a device and the credential it gets says both in the audit log.
func TestImportLogsTheCredential(t *testing.T) {
	r := newReachEnv(t)
	for _, name := range []string{"known", "new"} {
		if name == "known" {
			r.a.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}).want(t, 201)
		}
		res := r.a.do("POST", "/import?mode=update", map[string]any{"format": "dcimsum", "version": 1, "devices": []any{
			map[string]any{"name": name, "kind": "server", "description": "moved", "credentials": map[string]any{"ssh": "root-all"}}}}).want(t, 200)
		if n := len(r.a.do("GET", "/audit?entity=device&action=credential", nil).want(t, 200).body["items"].([]any)); n != map[string]int{"known": 1, "new": 2}[name] {
			t.Errorf("%s: %d entries of a credential after %s", name, n, res.raw)
		}
	}
}

// A caller of the health check that hangs up does not leave its own end as the answer for others.
func TestHealthOutlivesACallerThatLeaves(t *testing.T) {
	e := newEnv(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.srv.writable(gone); err != nil {
		t.Errorf("after a caller that left: %v", err)
	}
	e.client().do("GET", "/health", nil).want(t, 200)
}
