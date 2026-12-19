package main

import (
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/pretend"
)

func TestDiscoverCommand(t *testing.T) {
	signedIn(t)
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []map[string]any{
		{"name": "rack root", "kind": "ssh_password", "username": "root", "secret": "right"},
		{"name": "other root", "kind": "ssh_password", "username": "root", "secret": "other"},
	} {
		if _, err := c.do("POST", "/credentials", v, nil); err != nil {
			t.Fatal(err)
		}
	}
	for i, h := range []string{"127.0.4.1", "127.0.4.2"} {
		s, err := pretend.SSH(h+":20022", pretend.Machine{Hostname: []string{"found1", "found2"}[i], Serial: "F" + h, User: "root", Password: "right"})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}

	wantError(t, []string{"discover"}, "give the addresses")
	wantError(t, []string{"discover", "--last"}, "no scan yet")
	wantError(t, []string{"discover", "--last", "192.0.2.1"}, "--last")
	wantError(t, []string{"discover", "192.0.2.1", "--prefix", "cn"}, "--add")
	wantError(t, []string{"discover", "10.0.0.0/8"}, "more than 4096")
	wantError(t, []string{"discover", "192.0.2.1", "--credential", "nobody"}, "no credential")
	wantError(t, []string{"discover", "192.0.2.1", "--credential", "rack root", "--credential", "other root"}, "second credential")
	wantError(t, []string{"discover", "192.0.2.1", "--via", "nowhere"}, "no access path")
	want(t, []string{"discover", "192.0.2.0/24", "--dry-run"}, "254 addresses would be looked at")

	want(t, []string{"discover", "127.0.4.1-3", "--ssh", "--port", "20022", "--credential", "Rack root"}, "HOST", "127.0.4.2", "found2", "F127.0.4.1", "ssh yes", "new")
	if m := jsonItems(t, "discover", "--last"); len(m) != 2 || m[0]["name"] != "found1" {
		t.Errorf("%v", m)
	}
	if out := want(t, []string{"discover", "--last", "--add", "--prefix", "cn", "--tag", "new, rack", "--dry-run"}); strings.Count(out, "\n") != 2 {
		t.Errorf("what would be made: %q", out)
	}
	want(t, []string{"discover", "--last", "--add", "--tag", "new, rack"}, "found1\nfound2\n")
	want(t, []string{"devices", "--tag", "rack"}, "found1", "found2")
	want(t, []string{"discover", "--last", "--add"}, "No new machine")
	want(t, []string{"discover", "--last", "--fix-addresses"}, "No recorded machine")
}
