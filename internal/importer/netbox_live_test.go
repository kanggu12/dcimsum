//go:build netbox

package importer

// A test against a running NetBox, built only with -tags netbox. NETBOX_URL is its address and
// NETBOX_TOKEN a token that can read it; NETBOX_TOKEN_V1, when set, is an older token, to check
// that one too. With netbox-docker under the compose project dcimsum-netbox, from a throwaway
// container on its network:
//
//	NET=dcimsum-netbox_default scripts/throwaway.sh env NETBOX_URL=http://netbox:8080 \
//	  NETBOX_TOKEN=nbt_... NETBOX_TOKEN_V1=... go test -tags netbox -count=1 -run Live -v ./internal/importer/
//
// TestLiveFollow changes, adds and deletes devices in the NetBox between two runs. It does so only with
// NETBOX_THROWAWAY=1, which is for a NetBox that was made for the test, and a token that may write.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

func TestLiveNetBox(t *testing.T) {
	base, token := os.Getenv("NETBOX_URL"), os.Getenv("NETBOX_TOKEN")
	if base == "" || token == "" {
		t.Skip("NETBOX_URL and NETBOX_TOKEN are not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	read, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base, Token: token})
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
	small, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base + "/api/", Token: token, PageSize: 7})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := asJSON(t, small), asJSON(t, read); a != b {
		t.Fatal("a read in pages of 7 differs from a read in pages of 1000")
	}

	if v1 := os.Getenv("NETBOX_TOKEN_V1"); v1 != "" {
		if _, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base, Token: v1}); err != nil {
			t.Fatalf("the older token: %v", err)
		}
	}
	_, err = ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base, Token: "nbt_wrongkey0001.0000000000000000000000000000000000000000"})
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
	again, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base, Token: token})
	if err != nil {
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

// A NetBox that is followed: what is changed in it through its own API is what the next run takes in.
func TestLiveFollow(t *testing.T) {
	base, token := strings.TrimRight(os.Getenv("NETBOX_URL"), "/"), os.Getenv("NETBOX_TOKEN")
	if base == "" || token == "" || os.Getenv("NETBOX_THROWAWAY") != "1" {
		t.Skip("NETBOX_URL, NETBOX_TOKEN and NETBOX_THROWAWAY=1 are not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	authorization := "Token " + token
	if strings.HasPrefix(token, "nbt_") {
		authorization = "Bearer " + token
	}
	// ask sends one request to the NetBox's API, and gives its answer.
	ask := func(method, path string, body any) map[string]any {
		t.Helper()
		var b []byte
		if body != nil {
			var err error
			if b, err = json.Marshal(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, base+"/api/"+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", authorization)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		text, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s (%v)", method, path, res.StatusCode, text, err)
		}
		var out map[string]any
		if len(text) > 0 {
			if err := json.Unmarshal(text, &out); err != nil {
				t.Fatalf("%s: %v", text, err)
			}
		}
		return out
	}
	read := func() *NetBoxRead {
		t.Helper()
		r, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: base, Token: token})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// The test's own devices, of the type, role and site of one that is there.
	like := ask(http.MethodGet, "dcim/devices/?limit=1", nil)["results"].([]any)[0].(map[string]any)
	device := func(name string) string {
		t.Helper()
		ref := func(key string) any { return like[key].(map[string]any)["id"] }
		d := ask(http.MethodPost, "dcim/devices/", map[string]any{"name": name, "serial": "SN-" + name, "device_type": ref("device_type"), "role": ref("role"), "site": ref("site"), "status": "active"})
		path := fmt.Sprintf("dcim/devices/%d/", int64(d["id"].(float64)))
		// For another round with the same NetBox.
		t.Cleanup(func() {
			if req, err := http.NewRequest(http.MethodDelete, base+"/api/"+path, nil); err == nil {
				req.Header.Set("Authorization", authorization)
				if res, err := http.DefaultClient.Do(req); err == nil {
					res.Body.Close()
				}
			}
		})
		return path
	}
	made := []string{device("follow-1"), device("follow-2"), device("follow-3")}

	f := follow(t, nil)
	first := f.take(read())
	if !first.Applied || len(first.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, first))
	}
	t.Logf("the first run: %s", asJSON(t, first.Counts))
	if again := f.take(read()); f.rep.ChangesTotal+f.rep.KeptTotal+f.rep.GoneTotal+f.rep.RemovedTotal+f.changed != 0 {
		t.Fatalf("a second run over the same NetBox: %s, %s, %d items stored again", asJSON(t, again.Counts), asJSON(t, f.rep), f.changed)
	}

	f.edit("follow-1", func(in *model.DeviceInput) { in.RecordedSerial = "SEEN-ON-THE-LABEL" })
	ask(http.MethodPatch, made[0], map[string]any{"serial": "FROM-NETBOX", "description": "Changed in NetBox"})
	ask(http.MethodPatch, made[1], map[string]any{"name": "follow-2-renamed"})
	ask(http.MethodDelete, made[2], nil)
	device("follow-4")

	f.take(read())
	got, want := f.changes(), []string{"device follow-4 created", "device follow-1 updated description >Changed in NetBox", "device follow-2-renamed updated name follow-2>follow-2-renamed"}
	// They come in NetBox's order, which goes by the names.
	slices.Sort(got)
	slices.Sort(want)
	f.want("changes", got, want...)
	if d := f.device("follow-1"); d.RecordedSerial != "SEEN-ON-THE-LABEL" || d.Description != "Changed in NetBox" {
		t.Errorf("%+v", d)
	}
	if f.rep.KeptTotal != 1 || f.rep.Kept[0].There != "FROM-NETBOX" {
		t.Errorf("kept: %s", asJSON(t, f.rep.Kept))
	}
	if f.rep.GoneTotal != 1 || f.rep.Gone[0].Key != "follow-3" {
		t.Errorf("gone: %s", asJSON(t, f.rep.Gone))
	}
	f.device("follow-3")
	f.take(read())
	if f.rep.ChangesTotal != 0 || f.rep.KeptTotal != 1 || f.rep.GoneTotal != 1 {
		t.Errorf("the run after it: %s", asJSON(t, f.rep))
	}

	// Two devices change names with each other, which NetBox has its users do by way of a third name.
	one, two := f.device("follow-1").ID, f.device("follow-2-renamed").ID
	ask(http.MethodPatch, made[0], map[string]any{"name": "follow-between"})
	ask(http.MethodPatch, made[1], map[string]any{"name": "follow-1"})
	ask(http.MethodPatch, made[0], map[string]any{"name": "follow-2-renamed"})
	if res := f.take(read()); len(res.Problems) != 0 || f.rep.ChangesTotal != 2 {
		t.Errorf("names changed over: %s, %q", asJSON(t, res.Problems), f.changes())
	}
	if f.device("follow-1").ID != two || f.device("follow-2-renamed").ID != one {
		t.Errorf("the names are on other devices: %q", f.changes())
	}
}
