package redfish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// board is a Redfish service with one system that does what it is told, as far as it offers it.
type board struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	power   string
	resets  []string // the reset types offered, beside the action or in ActionInfo
	inInfo  bool
	silent  bool   // offers nothing and says nothing of it
	target  string // the boot override
	enabled string
	led     string
	etag    string // when set, changes need it
	// fail, when set, is the answer to every change.
	fail func(w http.ResponseWriter)
	// seen are the changes, as "PATCH /path body".
	seen   []string
	open   int
	closed int
}

func newBoard(t *testing.T) *board {
	t.Helper()
	b := &board{t: t, power: "On", target: "None", enabled: "Disabled", led: "Off",
		resets: []string{"On", "ForceOff", "GracefulShutdown", "GracefulRestart", "ForceRestart"}}
	b.srv = httptest.NewTLSServer(b)
	t.Cleanup(b.srv.Close)
	return b
}

func (b *board) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	defer b.mu.Unlock()
	say := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path != "/redfish/v1" && path != sessionsPath && r.Header.Get("X-Auth-Token") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPost && path != sessionsPath || r.Method == http.MethodPatch {
		b.seen = append(b.seen, r.Method+" "+path+" "+string(body))
		if b.fail != nil {
			b.fail(w)
			return
		}
		if r.Method == http.MethodPatch && b.etag != "" && r.Header.Get("If-Match") != b.etag {
			w.WriteHeader(http.StatusPreconditionRequired)
			return
		}
	}
	switch {
	case path == "/redfish/v1":
		say(map[string]any{"@odata.id": "/redfish/v1", "RedfishVersion": "1.11.0"})
	case path == sessionsPath:
		b.open++
		w.Header().Set("X-Auth-Token", "token")
		w.Header().Set("Location", sessionsPath+"/1")
		w.WriteHeader(http.StatusCreated)
	case path == sessionsPath+"/1" && r.Method == http.MethodDelete:
		b.closed++
		w.WriteHeader(http.StatusNoContent)
	case path == "/redfish/v1/Systems":
		say(map[string]any{"Members": []any{map[string]any{"@odata.id": "/redfish/v1/Systems/1"}}})
	case path == "/redfish/v1/Systems/1" && r.Method == http.MethodPatch:
		var in struct {
			Boot *struct {
				BootSourceOverrideTarget, BootSourceOverrideEnabled string
			}
			IndicatorLED string
		}
		_ = json.Unmarshal(body, &in)
		if in.Boot != nil {
			b.target, b.enabled = in.Boot.BootSourceOverrideTarget, in.Boot.BootSourceOverrideEnabled
		}
		if in.IndicatorLED != "" {
			b.led = in.IndicatorLED
		}
		w.WriteHeader(http.StatusNoContent)
	case path == "/redfish/v1/Systems/1":
		reset := map[string]any{"target": "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset"}
		if b.inInfo {
			reset["@Redfish.ActionInfo"] = "/redfish/v1/Systems/1/ResetActionInfo"
		} else if !b.silent {
			reset["ResetType@Redfish.AllowableValues"] = b.resets
		}
		if b.etag != "" {
			w.Header().Set("ETag", b.etag)
		}
		say(map[string]any{"@odata.id": path, "SystemType": "Physical", "PowerState": b.power, "IndicatorLED": b.led,
			"Boot": map[string]any{"BootSourceOverrideTarget": b.target, "BootSourceOverrideEnabled": b.enabled,
				"BootSourceOverrideTarget@Redfish.AllowableValues": []string{"None", "Pxe", "Hdd", "BiosSetup"}},
			"Actions": map[string]any{"#ComputerSystem.Reset": reset}})
	case path == "/redfish/v1/Systems/1/ResetActionInfo":
		say(map[string]any{"Parameters": []any{map[string]any{"Name": "ResetType", "AllowableValues": b.resets}}})
	case path == "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset":
		var in struct{ ResetType string }
		_ = json.Unmarshal(body, &in)
		switch in.ResetType {
		case "On", "ForceOn":
			b.power = "On"
		case "ForceOff", "GracefulShutdown":
			b.power = "Off"
		}
		w.WriteHeader(http.StatusNoContent)
	case path == "/redfish/v1/Managers":
		say(map[string]any{"Members": []any{map[string]any{"@odata.id": "/redfish/v1/Managers/1"}}})
	case path == "/redfish/v1/Managers/1":
		say(map[string]any{"Actions": map[string]any{"#Manager.Reset": map[string]any{"target": "/redfish/v1/Managers/1/Actions/Manager.Reset",
			"ResetType@Redfish.AllowableValues": []string{"ForceRestart"}}}})
	case path == "/redfish/v1/Managers/1/Actions/Manager.Reset":
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// change sets something of the board while it runs.
func (b *board) change(f func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f()
}

// sent are the changes the board was asked for.
func (b *board) sent() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.seen...)
}

func (b *board) where() collect.BMCTarget {
	return collect.BMCTarget{Name: "board", Address: b.srv.Listener.Addr().String(), Protocol: "redfish", TLS: "pin", Username: fxUser, Password: fxPass, Pins: newPins()}
}

// session signs in and reads the state, as every order starts.
func (b *board) session() (*Session, *collect.BMCState) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := New(nil).Open(ctx, b.where())
	if err != nil {
		b.t.Fatal(err)
	}
	st, err := s.State(ctx, true)
	if err != nil {
		b.t.Fatal(err)
	}
	return s, st
}

const resetPath = "POST /redfish/v1/Systems/1/Actions/ComputerSystem.Reset "

// Each order picks the best of the reset types the BMC offers, wherever it says so, and an order
// it has no type for is refused here, without asking it.
func TestResetTypes(t *testing.T) {
	ilo := []string{"On", "ForceOff", "ForceRestart", "Nmi", "PushPowerButton"}
	for _, c := range []struct {
		name   string
		resets []string
		inInfo bool
		silent bool
		power  string
		order  string
		want   string // the type sent, or empty for an order that is not
	}{
		{"shutdown", []string{"On", "ForceOff", "GracefulShutdown"}, false, false, "On", collect.OrderShutdown, "GracefulShutdown"},
		{"types in ActionInfo", []string{"ForceOn", "ForceOff"}, true, false, "Off", collect.OrderOn, "ForceOn"},
		{"shutdown by the button", ilo, false, false, "On", collect.OrderShutdown, "PushPowerButton"},
		{"the button would turn it on", ilo, false, false, "", collect.OrderShutdown, ""},
		{"no restart that asks", ilo, false, false, "On", collect.OrderRestart, ""},
		{"a cycle for a reset", []string{"On", "PowerCycle"}, false, false, "On", collect.OrderForceRestart, "PowerCycle"},
		{"a BMC that does not say", nil, false, true, "On", collect.OrderForceOff, "ForceOff"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBoard(t)
			b.resets, b.inInfo, b.silent, b.power = c.resets, c.inInfo, c.silent, c.power
			s, _ := b.session()
			defer s.Close(context.Background())
			err := s.Send(context.Background(), collect.Order{Action: c.order})
			if c.want == "" {
				if collect.ClassOf(err) != collect.Unsupported || len(b.sent()) != 0 {
					t.Fatalf("got %v after %v", err, b.sent())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := b.sent(); len(got) != 1 || got[0] != resetPath+`{"ResetType":"`+c.want+`"}` {
				t.Fatalf("sent %v, want %s", got, c.want)
			}
		})
	}
}

// What a BMC offers is said with its state, and the session is closed again.
func TestControlState(t *testing.T) {
	b := newBoard(t)
	b.target, b.enabled = "Pxe", "Continuous"
	s, st := b.session()
	if st.Power != "on" || st.BootDevice != "network" || !st.BootAlways || st.Identify != "off" {
		t.Errorf("state %+v", st)
	}
	if got := strings.Join(st.BootDevices, " "); got != "none network disk bios" {
		t.Errorf("boot devices %q", got)
	}
	if got := strings.Join(st.Actions, " "); got != "on shutdown restart force_off force_restart boot identify_on identify_off bmc_restart" {
		t.Errorf("actions %q", got)
	}
	for word, want := range map[string]string{"PoweringOff": "turning_off", "PoweringOn": "turning_on", "Off": "off", "Paused": "on", "": ""} {
		b.change(func() { b.power = word })
		if st, err := s.State(context.Background(), false); err != nil || st.Power != want {
			t.Errorf("%q is %+v, %v", word, st, err)
		}
	}
	s.Close(context.Background())
	if b.open != 1 || b.closed != 1 {
		t.Errorf("%d sessions opened, %d closed", b.open, b.closed)
	}
}

// The boot device and the light, with the version some BMCs want with a change, and a BMC that
// takes no target beside "Disabled".
func TestBootAndLight(t *testing.T) {
	b := newBoard(t)
	b.etag = `W/"7"`
	s, _ := b.session()
	defer s.Close(context.Background())
	ctx := context.Background()
	for _, o := range []collect.Order{{Action: collect.OrderBoot, Device: collect.BootBIOS}, {Action: collect.OrderIdentifyOn}} {
		if err := s.Send(ctx, o); err != nil {
			t.Fatalf("%+v: %v", o, err)
		}
	}
	st, err := s.State(ctx, true)
	if err != nil || st.BootDevice != "bios" || st.BootAlways || st.Identify != "on" {
		t.Fatalf("%+v, %v", st, err)
	}
	if err := s.Send(ctx, collect.Order{Action: collect.OrderBoot, Device: collect.BootCD}); collect.ClassOf(err) != collect.Unsupported {
		t.Errorf("a boot device it does not offer: %v", err)
	}
	refuse := 1
	b.change(func() {
		b.fail = func(w http.ResponseWriter) {
			if refuse--; refuse >= 0 {
				answer(w, http.StatusBadRequest, `{"error":{"@Message.ExtendedInfo":[{"MessageId":"Base.1.8.PropertyValueNotInList"}]}}`)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	})
	if err := s.Send(ctx, collect.Order{Action: collect.OrderBoot, Device: collect.BootNone}); err != nil {
		t.Fatal(err)
	}
	if got := b.sent(); !strings.HasSuffix(got[len(got)-1], `{"Boot":{"BootSourceOverrideEnabled":"Disabled"}}`) {
		t.Errorf("the second try was %s", got[len(got)-1])
	}
}

// A BMC that says no says why, and the class follows from it. None of these counts as a refused
// sign-in but the 401, and none of them is an order that may have been carried out.
func TestRefusalClasses(t *testing.T) {
	info := func(id, msg string) string {
		return fmt.Sprintf(`{"error":{"code":"Base.1.0.GeneralError","@Message.ExtendedInfo":[{"MessageId":%q,"Message":%q}]}}`, id, msg)
	}
	for _, c := range []struct {
		status int
		body   string
		class  string
		why    string
	}{
		{400, info("Base.1.5.ActionNotSupported", "The action is not supported by the resource."), collect.Unsupported, "not supported by the resource"},
		{405, "", collect.Unsupported, ""},
		{403, info("Base.1.5.InsufficientPrivilege", "There are insufficient privileges."), collect.Permission, "insufficient privileges"},
		{401, "", collect.AuthFailed, ""},
		{409, info("Base.1.5.ResourceInUse", "The server is\n performing a power operation."), collect.Refused, "is performing a power operation"},
		{500, "<html>", collect.Refused, ""},
	} {
		b := newBoard(t)
		s, _ := b.session()
		b.change(func() { b.fail = func(w http.ResponseWriter) { answer(w, c.status, c.body) } })
		err := s.Send(context.Background(), collect.Order{Action: collect.OrderForceOff})
		if collect.ClassOf(err) != c.class || !strings.Contains(err.Error(), c.why) || errors.Is(err, collect.ErrUnanswered) {
			t.Errorf("%d %s: %v (class %s)", c.status, c.body, err, collect.ClassOf(err))
		}
		s.Close(context.Background())
	}
}

// The BMC hangs up after it got the order: it may have carried it out, and it is not sent again.
func TestUnansweredOrder(t *testing.T) {
	b := newBoard(t)
	s, _ := b.session()
	defer s.Close(context.Background())
	b.change(func() { b.fail = func(http.ResponseWriter) { panic(http.ErrAbortHandler) } })
	err := s.Send(context.Background(), collect.Order{Action: collect.OrderForceRestart})
	if !errors.Is(err, collect.ErrUnanswered) {
		t.Errorf("got %v", err)
	}
	if n := len(b.sent()); n != 1 {
		t.Errorf("sent %d times", n)
	}
}

// The BMC's own restart goes to its manager, with a type that one offers.
func TestRestartBMC(t *testing.T) {
	b := newBoard(t)
	s, _ := b.session()
	defer s.Close(context.Background())
	if err := s.Send(context.Background(), collect.Order{Action: collect.OrderBMCRestart}); err != nil {
		t.Fatal(err)
	}
	if got := b.sent(); len(got) != 1 || got[0] != `POST /redfish/v1/Managers/1/Actions/Manager.Reset {"ResetType":"ForceRestart"}` {
		t.Errorf("sent %v", got)
	}
	r := New(nil)
	tg := b.where()
	tg.Password = "wrong"
	if !r.Answers(context.Background(), tg) {
		t.Error("a BMC that answers was not heard")
	}
	if b.open != 1 {
		t.Errorf("asking whether it answers signed in (%d sessions)", b.open)
	}
	b.srv.Close()
	if r.Answers(context.Background(), tg) {
		t.Error("a BMC that is gone answered")
	}
}
