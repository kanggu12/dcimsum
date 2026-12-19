package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A role or a room that a credential rule names stays until the rule goes, and a rule names
// only a role or a room that is there: a rule left behind named nothing, and then whatever was
// made next with the same id.
func TestRulesKeepTheirRoleAndRoom(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, _ := fixture(t, s)
	var role, empty, cred, byRole, byRoom int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if role, err = s.CreateRole(ctx, tx, &model.DeviceRoleInput{Name: "GPU"}); err != nil {
			return err
		}
		if empty, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 10000, DepthMM: 10000, TileMM: 600}); err != nil {
			return err
		}
		if cred, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "ops", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if byRole, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: cred, Purpose: "ssh", Match: "role", Value: strconv.FormatInt(role, 10)}); err != nil {
			return err
		}
		byRoom, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: cred, Purpose: "bmc", Match: "room", Value: "0" + strconv.FormatInt(empty, 10)})
		return err
	})
	var inUse *InUseError
	r, _ := s.GetRole(ctx, s.Read(), role)
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRole(ctx, tx, role, r.Version) })
	if !errors.As(err, &inUse) || len(inUse.Blockers) != 1 || inUse.Blockers[0].ID != byRole || inUse.Blockers[0].Name != "ssh role GPU" {
		t.Fatalf("delete the role: %v", err)
	}
	rm, _ := s.GetRoom(ctx, s.Read(), empty)
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, empty, rm.Version) })
	if !errors.As(err, &inUse) || len(inUse.Blockers) != 1 || inUse.Blockers[0].ID != byRoom || inUse.Blockers[0].Name != "bmc room Hall B" {
		t.Fatalf("delete the room: %v", err)
	}
	// A rule for a role or a room that is not there.
	for _, in := range []model.CredentialRuleInput{
		{CredentialID: cred, Purpose: "snmp", Match: "role", Value: "999"},
		{CredentialID: cred, Purpose: "snmp", Match: "room", Value: "999"},
	} {
		var field *FieldError
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateCredentialRule(ctx, tx, &in); return err })
		if !errors.As(err, &field) || field.Field != "value" || field.Code != "not_found" {
			t.Fatalf("%s 999: %v", in.Match, err)
		}
	}
	// The value is kept as the number reads.
	if r, err := s.GetCredentialRule(ctx, s.Read(), byRoom); err != nil || r.Value != strconv.FormatInt(empty, 10) {
		t.Fatalf("%+v, %v", r, err)
	}
	// With the rules gone, both go.
	write(t, s, func(tx *sql.Tx) error {
		for _, id := range []int64{byRole, byRoom} {
			x, err := s.GetCredentialRule(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := s.DeleteCredentialRule(ctx, tx, id, x.Version); err != nil {
				return err
			}
		}
		if err := s.DeleteRole(ctx, tx, role, r.Version); err != nil {
			return err
		}
		return s.DeleteRoom(ctx, tx, empty, rm.Version)
	})
	_ = room
}

// A unit is a unit of the rack: one near the largest number made the top unit wrap around, and
// the device went in, after which its rack could not be read.
func TestPositionInRange(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	for _, pos := range []int64{math.MaxInt64, math.MaxInt64 - 1, 101, 43, 0, -1, math.MinInt64} {
		in := device("far")
		in.RackID, in.PositionU, in.HeightU = &rack, ptr(pos), 2
		var field *FieldError
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err })
		if !errors.As(err, &field) || field.Field != "position_u" {
			t.Fatalf("unit %d: %v", pos, err)
		}
	}
	// The schema says so too, for a write that does not come through here.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE racks SET height_u = 100 WHERE id = ?", rack)
		if err != nil {
			return err
		}
		in := device("top")
		in.RackID, in.PositionU, in.HeightU = &rack, ptr(int64(100)), 1
		id, err := s.CreateDevice(ctx, tx, &in, false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE devices SET position_u = 101 WHERE id = ?", id); err == nil {
			t.Fatal("the schema took unit 101")
		}
		return nil
	})
	if _, err := s.GetRack(ctx, s.Read(), rack); err != nil {
		t.Fatal(err)
	}
}

// A device of no height at the top unit keeps its rack from going below that unit: it was
// counted one unit lower, the rack was made shorter, and the device could not be saved again.
func TestZeroHeightDeviceAtTheTop(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := device("pdu")
		in.RackID, in.PositionU, in.HeightU = &rack, ptr(int64(42)), 0
		id, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	k, _ := s.GetRack(ctx, s.Read(), rack)
	in := k.RackInput
	in.HeightU = 41
	var field *FieldError
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateRack(ctx, tx, rack, k.Version, &in) })
	if !errors.As(err, &field) || field.Code != "too_short" {
		t.Fatalf("made shorter than its 0U device: %v", err)
	}
	d, _ := s.GetDevice(ctx, s.Read(), id)
	write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, d.ID, d.Version, &d.DeviceInput, false) })
}

// Two cables cannot take one port written in other letters: eth0 and ETH0 are one port.
func TestPortNamesIgnoreCase(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	var a, b int64
	write(t, s, func(tx *sql.Tx) (err error) {
		for i, id := range []*int64{&a, &b} {
			in := device([]string{"a", "b"}[i])
			in.RackID, in.PositionU, in.HeightU = &rack, ptr(int64(i+1)), 1
			if *id, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		_, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "eth0"}, B: &model.CableEnd{DeviceID: b, Port: "eth0"}})
		return err
	})
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "ETH0"}, B: &model.CableEnd{DeviceID: b, Port: "Eth1"}})
		return err
	})
	var field *FieldError
	if !errors.As(err, &field) || field.Code != "taken" || field.Field != "a.port" {
		t.Fatalf("a second cable on eth0 as ETH0: %v", err)
	}
}
