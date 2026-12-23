package store

import (
	"context"
	"database/sql"
	"errors"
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

// Each field of how a device is reached is a reach of its own: an operator who changes any one
// of them alone, the SSH port to another sshd on the same host or the BMC's access path to a
// host of their own, makes the device wait for an admin.
func TestReachFieldsEachWait(t *testing.T) {
	s := open(t)
	var cred, path, other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if cred, err = s.CreateCredential(bySystem, tx, &model.CredentialInput{Name: "jump", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if path, err = s.CreateAccessPath(bySystem, tx, &model.AccessPathInput{Name: "a", Hops: []model.Hop{{Host: "192.0.2.1", Port: 22, CredentialID: cred}}}); err != nil {
			return err
		}
		other, err = s.CreateAccessPath(bySystem, tx, &model.AccessPathInput{Name: "b", Hops: []model.Hop{{Host: "192.0.2.2", Port: 22, CredentialID: cred}}})
		return err
	})
	base := device("box")
	base.AccessPathID, base.BMCAccessPathID = &path, &path
	// Each device has addresses of its own: two devices may not share one.
	n := 0
	for name, change := range map[string]func(in *model.DeviceInput){
		"host_ip":            func(in *model.DeviceInput) { in.HostIP = ptr("203.0.113.1") },
		"ssh_port":           func(in *model.DeviceInput) { in.SSHPort = 2222 },
		"access_path_id":     func(in *model.DeviceInput) { in.AccessPathID = &other },
		"bmc_address":        func(in *model.DeviceInput) { in.BMCAddress = ptr("203.0.113.2") },
		"bmc_protocol":       func(in *model.DeviceInput) { in.BMCProtocol = "redfish" },
		"bmc_tls":            func(in *model.DeviceInput) { in.BMCTLS = "insecure" },
		"bmc_access_path_id": func(in *model.DeviceInput) { in.BMCAccessPathID = &other },
		"bmc_ssh_port":       func(in *model.DeviceInput) { in.BMCSSHPort = ptr(int64(2222)) },
	} {
		t.Run(name, func(t *testing.T) {
			n++
			in := base
			in.Name = "box-" + name
			in.HostIP, in.BMCAddress = ptr("192.0.2."+itoa(n)), ptr("198.51.100."+itoa(n))
			var id int64
			write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(bySystem, tx, &in, false); return })
			if w, _ := waits(t, s, id); w {
				t.Fatal("a device dcimsum made waits for an admin")
			}
			change(&in)
			update(t, s, byOperator, id, in)
			if w, by := waits(t, s, id); !w || by != "otto" {
				t.Fatalf("the operator changed %s alone and the device does not wait: %v %q", name, w, by)
			}
		})
	}
}

// A write that does not say who made it is not trusted: there is no writer to fall back to, so
// a forgotten WithWriter shows as devices that wait, not as addresses nobody confirmed.
func TestWriteWithoutWriterWaits(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	in := device("anon")
	in.HostIP = ptr("192.0.2.30")
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
	if w, by := waits(t, s, id); !w || by != "" {
		t.Fatalf("a device made with no writer: waits %v, by %q", w, by)
	}
	// Confirmed, then changed again by nobody in particular: it waits again.
	d, _ := s.GetDevice(ctx, s.Read(), id)
	write(t, s, func(tx *sql.Tx) error { return s.ConfirmReach(bySystem, tx, id, d.Version) })
	in.SSHPort = 2200
	update(t, s, ctx, id, in)
	if w, _ := waits(t, s, id); !w {
		t.Fatal("a change with no writer was confirmed")
	}
}

// Only an admin's write confirms a device, also when the call comes from code that did not ask
// the API's role check first.
func TestOnlyAnAdminConfirmsInTheStore(t *testing.T) {
	s := open(t)
	in := device("box")
	in.HostIP = ptr("192.0.2.40")
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(byOperator, tx, &in, false); return })
	d, _ := s.GetDevice(context.Background(), s.Read(), id)
	for name, ctx := range map[string]context.Context{"no writer": context.Background(), "an operator": byOperator} {
		err := s.Write(ctx, func(tx *sql.Tx) error { return s.ConfirmReach(ctx, tx, id, d.Version) })
		if !errors.Is(err, ErrNotAdmin) {
			t.Fatalf("a confirmation by %s: %v", name, err)
		}
	}
	if w, _ := waits(t, s, id); !w {
		t.Fatal("a refused confirmation cleared the mark")
	}
	write(t, s, func(tx *sql.Tx) error { return s.ConfirmReach(bySystem, tx, id, d.Version) })
	if w, by := waits(t, s, id); w || by != "" {
		t.Fatalf("an admin's confirmation left the mark: %v %q", w, by)
	}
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
