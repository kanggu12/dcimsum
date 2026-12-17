//go:build netbox

package importer

// A test against a running NetBox, built only with -tags netbox. NETBOX_URL is its address and
// NETBOX_TOKEN a token that can read it; NETBOX_TOKEN_V1, when set, is an older token, to check
// that one too. With netbox-docker under the compose project dcimsum-netbox, from a throwaway
// container on its network:
//
//	NET=dcimsum-netbox_default scripts/throwaway.sh env NETBOX_URL=http://netbox:8080 \
//	  NETBOX_TOKEN=nbt_... NETBOX_TOKEN_V1=... go test -tags netbox -count=1 -run Live -v ./internal/importer/

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestLiveNetBox(t *testing.T) {
	base, token := os.Getenv("NETBOX_URL"), os.Getenv("NETBOX_TOKEN")
	if base == "" || token == "" {
		t.Skip("NETBOX_URL and NETBOX_TOKEN are not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	read, err := ReadNetBox(ctx, NetBoxSource{URL: base, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("NetBox %s: read %v", read.Version, read.Counts)
	t.Logf("%d problems, %d notes; the file has %d sites, %d rooms, %d racks, %d devices, %d cables, %d prefixes, %d reservations",
		len(read.Problems), len(read.Notes), len(read.Document.Sites), len(read.Document.Rooms), len(read.Document.Racks),
		len(read.Document.Devices), len(read.Document.Cables), len(read.Document.Prefixes), len(read.Document.Reservations))
	if read.Counts["devices"] == 0 || len(read.Document.Devices) == 0 {
		t.Fatal("nothing read")
	}

	// Small pages make every list go through NetBox's own next links, and read the same.
	small, err := ReadNetBox(ctx, NetBoxSource{URL: base + "/api/", Token: token, PageSize: 7})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := asJSON(t, small), asJSON(t, read); a != b {
		t.Fatal("a read in pages of 7 differs from a read in pages of 1000")
	}

	if v1 := os.Getenv("NETBOX_TOKEN_V1"); v1 != "" {
		if _, err := ReadNetBox(ctx, NetBoxSource{URL: base, Token: v1}); err != nil {
			t.Fatalf("the older token: %v", err)
		}
	}
	_, err = ReadNetBox(ctx, NetBoxSource{URL: base, Token: "nbt_wrongkey0001.0000000000000000000000000000000000000000"})
	var ne *NetBoxError
	if !errors.As(err, &ne) || ne.Field != "token" {
		t.Fatalf("a wrong token: %v", err)
	}
	t.Logf("a wrong token: %v", err)

	// What can be carried over goes into an empty installation whole, and a second read with
	// the floor kept changes nothing.
	s := openStore(t)
	res := run(t, s, read.Document, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	t.Logf("stored: %s", asJSON(t, res.Counts))
	again, err := ReadNetBox(ctx, NetBoxSource{URL: base, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	if err := KeepFloor(ctx, s, s.Read(), again.Document); err != nil {
		t.Fatal(err)
	}
	res = run(t, s, again.Document, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second read: %+v", entity, c)
		}
	}
	for _, p := range read.Problems[:min(5, len(read.Problems))] {
		t.Logf("problem: %s: %s", p.Key, p.Message)
	}
}
