package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What a preview says of each device is what resolving its credential says once the rule is
// stored, for a new rule and for a changed one, whatever the priorities are.
func TestRulePreviewSaysWhatTheRuleDoes(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	_, room, rack := fixture(t, s)
	creds := map[string]int64{}
	ids := map[string]int64{}
	var strong, weak int64
	write(t, s, func(tx *sql.Tx) error {
		for _, name := range []string{"wide", "narrow", "chosen", "new"} {
			id, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: name, Kind: "ssh_password", Username: "u", Sudo: "none"})
			if err != nil {
				return err
			}
			creds[name] = id
		}
		var err error
		if creds["new for BMCs"], err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "new for BMCs", Kind: "bmc", Sudo: "none"}); err != nil {
			return err
		}
		for i, name := range []string{"gpu1", "gpu2", "gpu10", "cpu1", "cpu2"} {
			d := device(name)
			if name != "gpu2" {
				d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", i+1))
			}
			if strings.HasPrefix(name, "gpu") {
				d.Tags = model.Tags{"GPU"}
			}
			if name == "cpu1" {
				d.RackID, d.PositionU = &rack, ptr(int64(1))
			}
			id, err := s.CreateDevice(ctx, tx, &d, false)
			if err != nil {
				return err
			}
			ids[name] = id
		}
		if err := s.SetDeviceCredential(ctx, tx, ids["gpu10"], "ssh", creds["chosen"]); err != nil {
			return err
		}
		if weak, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: creds["wide"], Purpose: "ssh", Match: "all"}); err != nil {
			return err
		}
		strong, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: creds["narrow"], Purpose: "ssh", Match: "name_glob", Value: "*1", Priority: 10})
		return err
	})

	for _, tc := range []struct {
		what string
		try  RuleTry
		want string
	}{
		{"over the rule for all", RuleTry{Purpose: "ssh", Match: "tag", Value: "gpu", Priority: 5}, "gpu1=rule:narrow gpu2=this gpu10=device:chosen; 3 1 1 1; 1 by narrow"},
		{"no priority: the older wide rule wins", RuleTry{Purpose: "ssh", Match: "tag", Value: "gpu"}, "gpu1=rule:narrow gpu2=rule:wide gpu10=device:chosen; 3 0 1 0; 1 by narrow 1 by wide"},
		{"the highest", RuleTry{Purpose: "ssh", Match: "room", Value: fmt.Sprint(room), Priority: 20}, "cpu1=this; 1 1 0 0;"},
		{"a network", RuleTry{Purpose: "ssh", Match: "cidr", Value: "192.0.2.4/31", Priority: 20}, "cpu1=this cpu2=this; 2 2 0 0;"},
		{"another purpose", RuleTry{Purpose: "bmc", Match: "name_glob", Value: "cpu*"}, "cpu1=this cpu2=this; 2 2 0 2;"},
		{"no device", RuleTry{Purpose: "ssh", Match: "tag", Value: "none"}, "; 0 0 0 0;"},
		{"a stored rule is not its own rival", RuleTry{ID: strong, Purpose: "ssh", Match: "name_glob", Value: "cpu*", Priority: 10}, "cpu1=this cpu2=this; 2 2 0 0;"},
		{"a stored one as old as it is", RuleTry{ID: weak, Purpose: "ssh", Match: "all", Priority: 10}, "cpu1=this cpu2=this gpu1=this gpu2=this gpu10=device:chosen; 5 4 1 1;"},
	} {
		p, err := s.PreviewRule(ctx, s.Read(), tc.try, 50, false)
		if err != nil {
			t.Fatalf("%s: %v", tc.what, err)
		}
		var said []string
		for _, d := range p.Devices {
			x := d.Name + "=" + d.Via
			if d.CredentialName != "" {
				x += ":" + d.CredentialName
			}
			said = append(said, x)
		}
		got := fmt.Sprintf("%s; %d %d %d %d;", strings.Join(said, " "), p.Matched, p.Used, p.Own, p.NoAddress)
		for _, b := range p.Beaten {
			got += fmt.Sprintf(" %d by %s", b.Devices, b.Rule.CredentialName)
		}
		if got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.what, got, tc.want)
		}

		// The same rule stored, in a write that is undone: the two must agree.
		undo := errors.New("undone")
		fresh := "new"
		if tc.try.Purpose == "bmc" {
			fresh = "new for BMCs"
		}
		err = s.Write(ctx, func(tx *sql.Tx) error {
			in := &model.CredentialRuleInput{CredentialID: creds[fresh], Purpose: tc.try.Purpose, Match: tc.try.Match, Value: tc.try.Value, Priority: tc.try.Priority}
			if tc.try.ID != 0 {
				r, err := s.GetCredentialRule(ctx, tx, tc.try.ID)
				if err != nil {
					return err
				}
				if err := s.UpdateCredentialRule(ctx, tx, r.ID, r.Version, in); err != nil {
					return err
				}
			} else if _, err := s.CreateCredentialRule(ctx, tx, in); err != nil {
				return err
			}
			for _, d := range p.Devices {
				m, err := s.ResolveCredentials(ctx, tx, d.ID)
				if err != nil {
					return err
				}
				want := d.CredentialName
				if d.Via == "this" {
					want = fresh
				}
				if got := m[tc.try.Purpose].Name; got != want {
					t.Errorf("%s: %s would get %q, the preview says %q", tc.what, d.Name, got, want)
				}
			}
			return undo
		})
		if !errors.Is(err, undo) {
			t.Fatal(err)
		}
	}
	if p, err := s.PreviewRule(ctx, s.Read(), RuleTry{Purpose: "ssh", Match: "all"}, 2, false); err != nil || len(p.Devices) != 2 || p.Matched != 5 {
		t.Errorf("limited: %+v, %v", p, err)
	}
	if p, err := s.PreviewRule(ctx, s.Read(), RuleTry{Purpose: "ssh", Match: "all"}, 2, true); err != nil || len(p.Devices) != 1 || p.Devices[0].Name != "gpu10" || p.Matched != 5 {
		t.Errorf("those with their own: %+v, %v", p, err)
	}
	var fe *FieldError
	if _, err := s.PreviewRule(ctx, s.Read(), RuleTry{Purpose: "ssh", Match: "name_glob", Value: "[a"}, 2, false); !errors.As(err, &fe) || fe.Field != "value" {
		t.Errorf("a pattern half typed: %v", err)
	}
}

// Releasing a credential forgets its failures everywhere or on the devices named, and no other
// credential's.
func TestReleaseCredential(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	var a, b, d1, d2, d10 int64
	write(t, s, func(tx *sql.Tx) (err error) {
		for name, id := range map[string]*int64{"a": &a, "b": &b} {
			if *id, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: name, Kind: "ssh_password", Username: "u", Sudo: "none"}); err != nil {
				return err
			}
		}
		for name, id := range map[string]*int64{"n1": &d1, "n2": &d2, "n10": &d10} {
			d := device(name)
			if *id, err = s.CreateDevice(ctx, tx, &d, false); err != nil {
				return err
			}
		}
		for _, x := range []struct {
			device, cred int64
			times        int
		}{{d1, a, 3}, {d2, a, 4}, {d10, a, 2}, {d1, b, 3}} {
			for range x.times {
				if _, err := s.AddAuthStrike(ctx, tx, x.device, x.cred); err != nil {
					return err
				}
			}
		}
		return nil
	})
	paused := func() string {
		t.Helper()
		list, err := s.AllPaused(ctx, s.Read(), 3)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range list {
			out = append(out, fmt.Sprintf("%s@%s:%d", p.Name, p.DeviceName, p.Failures))
		}
		return strings.Join(out, " ")
	}
	if got := paused(); got != "a@n1:3 a@n2:4 b@n1:3" {
		t.Fatalf("paused: %s", got)
	}
	release := func(cred int64, devices ...int64) (n int64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) {
			n, err = s.ReleaseCredential(ctx, tx, cred, devices, 3)
			return err
		})
		return n
	}
	if n := release(a, d2, d10); n != 1 || paused() != "a@n1:3 b@n1:3" {
		t.Errorf("on two devices: %d, left %s", n, paused())
	}
	if n := release(a); n != 1 || paused() != "b@n1:3" {
		t.Errorf("everywhere: %d, left %s", n, paused())
	}
	if n := release(a); n != 0 {
		t.Errorf("again: %d", n)
	}
}
