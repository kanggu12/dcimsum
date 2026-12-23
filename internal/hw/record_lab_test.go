//go:build lab

package hw_test

// TestLabRecordFixtures records what the lab's BMCs answer, as the fixtures of the unit tests
// (internal/hw/redfish/testdata and internal/hw/ipmi/testdata). It runs only when asked, and
// writes a tar file, since the throwaway container's copy of the repository is gone after:
//
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh sh -c \
//	  'DCIMSUM_RECORD=/tmp/fx.tar go test -tags lab -count=1 -run TestLabRecordFixtures ./internal/hw/ >&2 && cat /tmp/fx.tar' \
//	  | tar -x -C internal/hw
//
// The Redfish answers are the DMTF mockups' own, unchanged. The IPMI BMC's network settings
// are those of a lab container and are replaced by fixed made-up ones.

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/ipmi"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
)

// recorder keeps every GET answer by request URI.
type recorder struct {
	next http.RoundTripper
	mu   sync.Mutex
	got  map[string]recorded
}

// recorded is one answer.
type recorded struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body,omitempty"`
	Text   string          `json:"text,omitempty"`
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil || req.Method != http.MethodGet {
		// Logins and logouts are played by the fixture server itself.
		return resp, err
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	rec := recorded{Status: resp.StatusCode}
	var compact bytes.Buffer
	if json.Compact(&compact, data) == nil {
		rec.Body = compact.Bytes()
	} else {
		rec.Text = string(data)
	}
	r.mu.Lock()
	r.got[req.URL.RequestURI()] = rec
	r.mu.Unlock()
	return resp, nil
}

func TestLabRecordFixtures(t *testing.T) {
	out := os.Getenv("DCIMSUM_RECORD")
	if out == "" {
		t.Skip("set DCIMSUM_RECORD to a tar file to record the unit test fixtures")
	}
	files := map[string][]byte{}
	mockups := []struct {
		file, addr, mockup string
		viaJump            bool
	}{
		{"rackmount1.json", rf1, "public-rackmount1", false},
		{"liquid-cooled.json", rf2, "public-liquid-cooled-server", false},
		{"catfish.json", rf3, "public-catfish", true},
	}
	for _, m := range mockups {
		rec := &recorder{got: map[string]recorded{}}
		rr := redfish.New(nil)
		rr.Wrap = func(next http.RoundTripper) http.RoundTripper { rec.next = next; return rec }
		tg := target(m.mockup, m.addr, "redfish", rfUser, rfPass, newPins())
		if m.viaJump {
			tg.Dial = jump(t)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		_, err := rr.Read(ctx, tg, collect.Full)
		// Twice in short: the second asks only whether the event log changed.
		for range 2 {
			if err == nil {
				_, err = rr.Read(ctx, tg, collect.Status)
			}
		}
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", m.mockup, err)
		}
		data, err := json.MarshalIndent(struct {
			About     string              `json:"about"`
			Responses map[string]recorded `json:"responses"`
		}{
			"Answers of the DMTF Redfish Mockup Server serving the DMTF mockup " + m.mockup +
				" (Redfish-Publications, BSD-3-Clause), recorded from the lab by TestLabRecordFixtures.",
			rec.got,
		}, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		files["redfish/testdata/"+m.file] = append(data, '\n')
	}

	var snap *ipmi.Snapshot
	ir := ipmi.New(nil)
	ir.Record = func(s *ipmi.Snapshot) { snap = s }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	_, err := ir.Read(ctx, target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, nil), collect.Full)
	cancel()
	if err != nil || snap == nil {
		t.Fatalf("ipmi1: %v", err)
	}
	if snap.LAN != nil {
		// The container's address and MAC change with each lab start; fixed made-up ones
		// keep the fixture stable and say nothing about the machine it was recorded on.
		snap.LAN = &ipmi.LAN{IP: "10.0.0.17", Mask: "255.255.255.0", MAC: "02:00:00:00:01:17"}
	}
	data, err := json.MarshalIndent(struct {
		About    string         `json:"about"`
		Snapshot *ipmi.Snapshot `json:"snapshot"`
	}{"What go-ipmi read from the lab's ipmi_sim BMC (lab/bmc/ipmi), recorded by TestLabRecordFixtures.", snap}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	files["ipmi/testdata/ipmi1.json"] = append(data, '\n')

	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tw := tar.NewWriter(f)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}
