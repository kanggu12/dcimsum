package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The writers of these tests: an operator, and dcimsum itself for what an admin would set up.
var (
	byOperator = WithWriter(context.Background(), Writer{Name: "otto"})
	bySystem   = AsSystem(context.Background(), "test")
)

// waits reads whether a device waits for an admin, and whose change it waits on.
func waits(t *testing.T, s *Store, id int64) (bool, string) {
	t.Helper()
	d, err := s.GetDevice(context.Background(), s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.ReachUnconfirmed, d.ReachChangedBy
}

// update writes in over the device id as ctx's writer, from the version it is at.
func update(t *testing.T, s *Store, ctx context.Context, id int64, in model.DeviceInput) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.UpdateDevice(ctx, tx, id, d.Version, &in, false)
	})
}

// The rules pick a device's credential by its tags, role, room and name. An operator's change
// of those that gives a device another credential waits for an admin like a change of its
// address; one that gives every device the credential it had does not, and neither does an
// admin's.
func TestCredentialChangeWaits(t *testing.T) {
	s := open(t)
	site, roomA, rackA := fixture(t, s)
	var roomB, rackA2, rackB, role, plain, strong, bmcCred int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if roomB, err = s.CreateRoom(bySystem, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 12000, DepthMM: 9000, TileMM: 600}); err != nil {
			return err
		}
		rack := func(room int64, name string) (int64, error) {
			return s.CreateRack(bySystem, tx, &model.RackInput{RoomID: room, Name: name, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		}
		if rackA2, err = rack(roomA, "A02"); err != nil {
			return err
		}
		if rackB, err = rack(roomB, "B01"); err != nil {
			return err
		}
		if role, err = s.CreateRole(bySystem, tx, &model.DeviceRoleInput{Name: "database"}); err != nil {
			return err
		}
		if plain, err = s.CreateCredential(bySystem, tx, &model.CredentialInput{Name: "plain", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if strong, err = s.CreateCredential(bySystem, tx, &model.CredentialInput{Name: "strong", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if bmcCred, err = s.CreateCredential(bySystem, tx, &model.CredentialInput{Name: "bmc", Kind: "bmc", Sudo: "none"}); err != nil {
			return err
		}
		// Every device gets the plain one; the strong one goes by tag, role, room and name.
		for _, r := range []model.CredentialRuleInput{
			{CredentialID: plain, Purpose: "ssh", Match: "all"},
			{CredentialID: strong, Purpose: "ssh", Match: "tag", Value: "db", Priority: 10},
			{CredentialID: strong, Purpose: "ssh", Match: "role", Value: itoa(int(role)), Priority: 10},
			{CredentialID: strong, Purpose: "ssh", Match: "room", Value: itoa(int(roomB)), Priority: 10},
			{CredentialID: strong, Purpose: "ssh", Match: "name_glob", Value: "db-*", Priority: 10},
			// A BMC credential only some devices get.
			{CredentialID: bmcCred, Purpose: "bmc", Match: "tag", Value: "ipmi"},
		} {
			if _, err := s.CreateCredentialRule(bySystem, tx, &r); err != nil {
				return err
			}
		}
		return nil
	})
	// made is a device placed in rack A01 with an address, made by dcimsum: confirmed.
	n := 0
	made := func() (int64, model.DeviceInput) {
		n++
		in := device("box" + itoa(n))
		in.RackID, in.HostIP = &rackA, ptr("192.0.2."+itoa(n))
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(bySystem, tx, &in, false); return })
		return id, in
	}
	cases := []struct {
		name   string
		change func(in *model.DeviceInput)
		// wait is whether the operator's change makes the device wait.
		wait bool
	}{
		{"a tag a rule names", func(in *model.DeviceInput) { in.Tags = model.Tags{"DB"} }, true},
		{"a role a rule names", func(in *model.DeviceInput) { in.RoleID = &role }, true},
		{"a name a rule matches", func(in *model.DeviceInput) { in.Name = "db-" + in.Name }, true},
		{"a rack in a room a rule names", func(in *model.DeviceInput) { in.RackID = &rackB }, true},
		{"a tag no rule names", func(in *model.DeviceInput) { in.Tags = model.Tags{"web"} }, false},
		{"a rack in the same room", func(in *model.DeviceInput) { in.RackID = &rackA2 }, false},
		{"the description", func(in *model.DeviceInput) { in.Description = "spare" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, in := made()
			c.change(&in)
			update(t, s, byOperator, id, in)
			if w, by := waits(t, s, id); w != c.wait || (w && by != "otto") {
				t.Fatalf("waits %v by %q, want %v", w, by, c.wait)
			}
			// The same change by an admin is the admin choosing the credential.
			id, in = made()
			c.change(&in)
			update(t, s, bySystem, id, in)
			if w, _ := waits(t, s, id); w {
				t.Fatal("an admin's change waits")
			}
		})
	}

	// A device with no address has nothing to send a credential to.
	t.Run("no address", func(t *testing.T) {
		in := device("shelf")
		in.RackID = &rackA
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(bySystem, tx, &in, false); return })
		in.Tags = model.Tags{"db"}
		update(t, s, byOperator, id, in)
		if w, _ := waits(t, s, id); w {
			t.Fatal("a device with no address waits")
		}
	})

	// Going from a credential a rule gives some devices back to the one every device gets is a
	// new credential too: the admin confirmed the device with the other one, and the one for
	// every device may be the very password the operator should not see.
	t.Run("back to the credential for every device", func(t *testing.T) {
		id, in := made()
		in.Tags = model.Tags{"db"}
		update(t, s, bySystem, id, in)
		in.Tags = model.Tags{}
		update(t, s, byOperator, id, in)
		if w, _ := waits(t, s, id); !w {
			t.Fatal("going back to the plain credential does not wait")
		}
	})

	// A change that leaves a purpose with no credential at all sends nothing new: the device
	// keeps its confirmation.
	t.Run("a credential taken away", func(t *testing.T) {
		id, in := made()
		in.Tags = model.Tags{"ipmi"}
		update(t, s, bySystem, id, in)
		in.Tags = model.Tags{}
		update(t, s, byOperator, id, in)
		if w, _ := waits(t, s, id); w {
			t.Fatal("a device left with no BMC credential waits")
		}
	})

	// A rack moved to another room moves its devices with it: those with an address and a new
	// credential wait, and count up their version, so that a page holding the device as it
	// was cannot confirm it.
	t.Run("a rack moved to another room", func(t *testing.T) {
		var rack, moved, shelf int64
		write(t, s, func(tx *sql.Tx) (err error) {
			if rack, err = s.CreateRack(bySystem, tx, &model.RackInput{RoomID: roomA, Name: "A09", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}}); err != nil {
				return err
			}
			in := device("rackmate")
			in.RackID, in.HostIP = &rack, ptr("198.51.100.60")
			if moved, err = s.CreateDevice(bySystem, tx, &in, false); err != nil {
				return err
			}
			in = device("rackshelf")
			in.RackID = &rack
			shelf, err = s.CreateDevice(bySystem, tx, &in, false)
			return err
		})
		before, _ := s.GetDevice(context.Background(), s.Read(), moved)
		moveRack := func(ctx context.Context, room int64) {
			write(t, s, func(tx *sql.Tx) error {
				r, err := s.GetRack(ctx, tx, rack)
				if err != nil {
					return err
				}
				in := r.RackInput
				in.RoomID = room
				return s.UpdateRack(ctx, tx, rack, r.Version, &in)
			})
		}
		moveRack(byOperator, roomB)
		after, _ := s.GetDevice(context.Background(), s.Read(), moved)
		if !after.ReachUnconfirmed || after.ReachChangedBy != "otto" || after.Version == before.Version {
			t.Fatalf("a device the operator's rack took to another room: %+v", after)
		}
		if w, _ := waits(t, s, shelf); w {
			t.Fatal("a device with no address waits")
		}
		// The admin takes the rack back and confirms; the admin moving it again does not wait.
		moveRack(bySystem, roomA)
		write(t, s, func(tx *sql.Tx) error {
			d, err := s.GetDevice(bySystem, tx, moved)
			if err != nil {
				return err
			}
			return s.ConfirmReach(bySystem, tx, moved, d.Version)
		})
		moveRack(bySystem, roomB)
		if w, _ := waits(t, s, moved); w {
			t.Fatal("the admin's move of the rack waits")
		}
	})
}
