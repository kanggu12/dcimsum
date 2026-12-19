package importer

import "testing"

// A file that writes its names with a space after them, the same way everywhere, is the file
// without the spaces: each place that names a thing finds it, and reading it again finds it there.
func TestSpacedNames(t *testing.T) {
	s := openStore(t)
	file := func() *Document {
		return &Document{Format: Format, Version: Version,
			Sites:       []Site{{Name: "Seoul "}},
			Rooms:       []Room{{Site: "Seoul ", Name: "R1 "}},
			Racks:       []Rack{{Site: "Seoul ", Room: " R1", Name: "A01 "}},
			Roles:       []Role{{Name: "gpu "}},
			Credentials: []Credential{{Name: "ops ", Kind: "ssh_password", Username: "ops"}},
			AccessPaths: []AccessPath{{Name: "jump ", Hops: []Hop{{Host: "jump.example", Credential: "ops "}}}},
			CredentialRules: []CredentialRule{
				{Credential: "ops ", Purpose: "ssh", Match: "role", Value: "gpu "},
				{Credential: "ops ", Purpose: "ssh", Match: "room", Value: "Seoul /R1 "}},
			Devices: []Device{
				{Name: "a ", Role: "gpu ", Site: "Seoul ", Room: "R1 ", Rack: "A01 ", AccessPath: "jump ", Credentials: map[string]string{"ssh": "ops "}},
				{Name: "b ", Role: "gpu "}},
			Cables: []Cable{{A: End{Device: "a ", Port: "eth0"}, B: &End{Device: "b ", Port: "eth0"}}},
		}
	}
	if r := run(t, s, file(), Options{}); !r.Applied {
		t.Fatalf("not taken: %+v", r.Problems)
	}
	if r := run(t, s, file(), Options{Mode: "update"}); !r.Applied {
		t.Fatalf("not taken again: %+v", r.Problems)
	}
	// Two devices of a role that is not there yet make it once.
	two := &Document{Format: Format, Version: Version, Devices: []Device{{Name: "c", Role: "storage "}, {Name: "d", Role: "storage "}}}
	if r := run(t, s, two, Options{CreateMissing: true}); !r.Applied {
		t.Fatalf("a missing role used twice: %+v", r.Problems)
	}
}
