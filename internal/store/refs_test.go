package store

import (
	"context"
	"database/sql"
	"errors"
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
