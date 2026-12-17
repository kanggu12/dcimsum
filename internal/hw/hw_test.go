package hw_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/hw/ipmi"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
)

// replay serves a recorded mockup (see TestLabRecordFixtures) with sessions that always open.
// The redfish package's own tests check the sessions and the answers closely; here only the
// choice between Redfish and IPMI is tested.
func replay(t *testing.T, file string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile("redfish/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Responses map[string]struct {
			Status int             `json:"status"`
			Body   json.RawMessage `json:"body"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			w.Header().Set("X-Auth-Token", "t")
			w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"@odata.id":"/redfish/v1/SessionService/Sessions/1"}`)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			rec, ok := doc.Responses[r.URL.RequestURI()]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{}`)
				return
			}
			w.WriteHeader(rec.Status)
			w.Write(rec.Body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// closedPort is a TCP and UDP port on this machine nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestAutoPicksRedfish(t *testing.T) {
	srv := replay(t, "catfish.json")
	tg := collect.BMCTarget{Name: "bmc", Address: srv.Listener.Addr().String(), Protocol: "auto", TLS: "insecure", Username: "u", Password: "p"}
	src, res, err := hw.New(nil).Read(context.Background(), tg, collect.Full)
	if err != nil || src != "redfish" {
		t.Fatalf("source %q, error %v", src, err)
	}
	if err := bmc.Check(res); err != nil {
		t.Fatal(err)
	}
	if res.Facts["bmc.system.serial"] != "2M220100SL" {
		t.Errorf("serial %v", res.Facts["bmc.system.serial"])
	}
}

func TestAutoRedfishFailureStays(t *testing.T) {
	// A Redfish service that turns the credential down: IPMI is not tried with it as well,
	// so a wrong password counts once toward a lockout.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/redfish/v1/" {
			fmt.Fprint(w, `{"@odata.id":"/redfish/v1/","RedfishVersion":"1.15.0"}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	tg := collect.BMCTarget{Name: "bmc", Address: srv.Listener.Addr().String(), Protocol: "auto", TLS: "insecure", Username: "u", Password: "wrong"}
	src, _, err := hw.New(nil).Read(context.Background(), tg, collect.Status)
	if src != "redfish" || collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("source %q, class %s (%v)", src, collect.ClassOf(err), err)
	}
}

func TestAutoNothingAnswers(t *testing.T) {
	// No Redfish (refused) and no IPMI (the UDP port is closed as well): one error with
	// both reasons, classed as the Redfish one.
	tg := collect.BMCTarget{Name: "bmc", Address: closedPort(t), Protocol: "auto", TLS: "insecure", Username: "u", Password: "p"}
	src, _, err := hw.New(nil).Read(context.Background(), tg, collect.Status)
	if src != "redfish" || collect.ClassOf(err) != collect.Unreachable || !strings.Contains(err.Error(), "; IPMI: ") {
		t.Errorf("source %q, class %s (%v)", src, collect.ClassOf(err), err)
	}
	// The Redfish part is said once.
	if strings.Count(err.Error(), "connection refused") > 2 {
		t.Errorf("repeated detail: %v", err)
	}
}

func TestAutoThroughJumpHost(t *testing.T) {
	// Through a jump host only Redfish can go: when it is not there, the error says IPMI
	// needs a direct path.
	tg := collect.BMCTarget{Name: "bmc", Address: "10.0.0.5", Protocol: "auto", TLS: "insecure", Username: "u", Password: "p",
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, collect.Errorf(collect.Unreachable, "the jump host could not reach 10.0.0.5:443: connection refused")
		}}
	src, _, err := hw.New(nil).Read(context.Background(), tg, collect.Status)
	if src != "redfish" || collect.ClassOf(err) != collect.Unreachable || !errors.Is(err, ipmi.ErrNoJumpHost) && !strings.Contains(err.Error(), "jump host") {
		t.Errorf("source %q, class %s (%v)", src, collect.ClassOf(err), err)
	}
	if !errors.Is(err, redfish.ErrNoService) {
		t.Errorf("the Redfish cause is lost: %v", err)
	}
}

func TestForcedProtocols(t *testing.T) {
	srv := replay(t, "catfish.json")
	addr := srv.Listener.Addr().String()
	// Forced IPMI does not look at the Redfish service on the port.
	src, _, err := hw.New(nil).Read(context.Background(), collect.BMCTarget{Name: "bmc", Address: closedPort(t), Protocol: "ipmi", Username: "u", Password: "p"}, collect.Status)
	if src != "ipmi" || collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("ipmi: source %q, class %s (%v)", src, collect.ClassOf(err), err)
	}
	src, _, err = hw.New(nil).Read(context.Background(), collect.BMCTarget{Name: "bmc", Address: addr, Protocol: "redfish", TLS: "insecure", Username: "u", Password: "p"}, collect.Status)
	if src != "redfish" || err != nil {
		t.Errorf("redfish: source %q (%v)", src, err)
	}
	_, _, err = hw.New(nil).Read(context.Background(), collect.BMCTarget{Name: "bmc", Address: addr, Protocol: "snmp", Username: "u"}, collect.Status)
	if collect.ClassOf(err) != collect.NotConfigured {
		t.Errorf("unknown protocol: class %s (%v)", collect.ClassOf(err), err)
	}
}

func TestOwns(t *testing.T) {
	// A status read does not own the inventory, so storing it does not delete the inventory.
	if hw.Owns(collect.Status, "bmc.system.serial") || !hw.Owns(collect.Full, "bmc.system.serial") || !hw.Owns(collect.Status, "bmc.power_state") {
		t.Error("Owns is wrong")
	}
	if len(hw.Keys(collect.Status)) >= len(hw.Keys(collect.Full)) {
		t.Error("a status read covers as much as a full one")
	}
}
