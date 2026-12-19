//go:build lab

// These tests read the pretend BMCs of the lab (lab/bmc). Run them in a throwaway container on
// the lab's management network:
//
//	scripts/lab.sh up
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -p 1 -run TestLab ./internal/hw ./internal/api
//	scripts/lab.sh down
//
// The BMC on the internal network is reached through the lab's SSH jump host, as a device
// behind a jump host is in a real server room.
package hw_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/hw/ipmi"
	"golang.org/x/crypto/ssh"
)

// The lab's devices and their made-up credentials, as lab/README.md lists them.
var (
	rf1      = env("LAB_BMC_RF1", "bmc-rf1")
	rf2      = env("LAB_BMC_RF2", "bmc-rf2:8443")
	rf3      = env("LAB_BMC_RF3", "bmc-rf3")
	ipmi1    = env("LAB_BMC_IPMI", "bmc-ipmi1")
	jumpHost = env("LAB_JUMP", "jump:22")
)

const (
	rfUser, rfPass     = "labadmin", "Lab-Redfish-Pass1"
	ipmiUser, ipmiPass = "labadmin", "Lab-Ipmi-Pass1"
	jumpUser, jumpPass = "jump", "Lab-Jump-Pass1"
)

// env is a setting from the environment, or its lab default.
func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// pins is an in-memory pin store that trusts the first certificate seen, as the real one does.
type pins struct {
	mu sync.Mutex
	m  map[string][32]byte
}

func newPins() *pins { return &pins{m: map[string][32]byte{}} }

func (p *pins) Check(_ context.Context, address string, port int, cert *x509.Certificate) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := fmt.Sprintf("%s:%d", address, port)
	sum := sha256.Sum256(cert.Raw)
	if old, ok := p.m[k]; ok && old != sum {
		return collect.Errorf(collect.TLSPinChanged, "the certificate of %s changed", k)
	}
	p.m[k] = sum
	return nil
}

// jump opens an SSH connection to the lab's jump host and gives a dialer through it.
func jump(t *testing.T) collect.Dialer {
	t.Helper()
	cfg := &ssh.ClientConfig{
		User: jumpUser,
		Auth: []ssh.AuthMethod{ssh.Password(jumpPass)},
		// The lab's jump host makes a new key each time it is built; host keys are the
		// collect package's work and its tests, not this one's.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}
	c, err := ssh.Dial("tcp", jumpHost, cfg)
	if err != nil {
		t.Fatalf("jump host: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := c.DialContext(ctx, network, address)
		if err != nil {
			// As the collect package does: a failure of the path is unreachable.
			return nil, &collect.Error{Class: collect.Unreachable, Detail: "through the jump host", Err: err}
		}
		return conn, nil
	}
}

// target is a lab BMC target.
func target(name, addr, protocol, user, pass string, p *pins) collect.BMCTarget {
	return collect.BMCTarget{Name: name, Address: addr, Protocol: protocol, TLS: "pin", Username: user, Password: pass, Pins: p}
}

// read reads a target and fails the test on an error.
func read(t *testing.T, r collect.BMCReader, tg collect.BMCTarget, scope collect.Scope) (string, *collect.Result) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src, res, err := r.Read(ctx, tg, scope)
	if err != nil {
		t.Fatalf("%s: %v", tg.Name, err)
	}
	if err := bmc.Check(res); err != nil {
		t.Fatalf("%s: the result breaks the catalog: %v", tg.Name, err)
	}
	return src, res
}

// fail reads a target that must fail and gives the error.
func fail(t *testing.T, r collect.BMCReader, tg collect.BMCTarget) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	src, res, err := r.Read(ctx, tg, collect.Status)
	if err == nil {
		t.Fatalf("%s: read worked, want a failure (%v)", tg.Name, res.Facts)
	}
	return src, err
}

// sessions counts the open Redfish sessions on a lab BMC, signing in with basic auth so that
// counting opens none.
func sessions(t *testing.T, addr string, dial collect.Dialer) int {
	t.Helper()
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	if dial != nil {
		tr.DialContext = dial
	}
	defer tr.CloseIdleConnections()
	req, _ := http.NewRequest(http.MethodGet, "https://"+addr+"/redfish/v1/SessionService/Sessions", nil)
	req.SetBasicAuth(rfUser, rfPass)
	resp, err := (&http.Client{Transport: tr, Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("counting sessions on %s: %v", addr, err)
	}
	defer resp.Body.Close()
	var c struct {
		Count int `json:"Members@odata.count"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatalf("counting sessions on %s: %v", addr, err)
	}
	return c.Count
}

// str is a fact as a string.
func str(res *collect.Result, key string) string {
	s, _ := res.Facts[key].(string)
	return s
}

// rows is a table fact's rows.
func rows(res *collect.Result, key string) []map[string]any {
	r, _ := res.Facts[key].([]map[string]any)
	return r
}

// onlyStatus checks that a status read reported nothing a status read does not own.
func onlyStatus(t *testing.T, res *collect.Result) {
	t.Helper()
	for k := range res.Facts {
		if !hw.Owns(collect.Status, k) {
			t.Errorf("a status read reported %s", k)
		}
	}
	if res.Addresses != nil {
		t.Errorf("a status read reported addresses %v; they would replace the full read's", res.Addresses)
	}
}

func TestLabRedfish(t *testing.T) {
	r := hw.New(nil)
	cases := []struct {
		name, addr string
		viaJump    bool
		// What the DMTF mockup each one serves says about the machine.
		serial, model string
		watts, inlet  float64
		events        int
	}{
		{"rack-mount, older and newer power and thermal", rf1, false, "437XR1138R2", "3500", 374, 24.8, 2},
		{"liquid-cooled, newer subsystems only", rf2, false, "437XR1138R2", "3500", 374, 24.8, 1},
		{"older Thermal and Power only, through the jump host", rf3, true, "2M220100SL", "YellowCat1000", 224, 25, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newPins()
			tg := target(c.name, c.addr, "redfish", rfUser, rfPass, p)
			if c.viaJump {
				tg.Dial = jump(t)
			}
			src, res := read(t, r, tg, collect.Status)
			if src != "redfish" {
				t.Errorf("source %q", src)
			}
			onlyStatus(t, res)
			if got := str(res, "bmc.power_state"); got != "on" {
				t.Errorf("power state %q", got)
			}
			if got := res.Facts["bmc.power_watts"]; got != c.watts {
				t.Errorf("power %v, want %v", got, c.watts)
			}
			if got := res.Facts["bmc.inlet_temp_c"]; got != c.inlet {
				t.Errorf("inlet %v, want %v", got, c.inlet)
			}
			if n := len(rows(res, "bmc.sensors")); n < 4 {
				t.Errorf("%d sensors", n)
			}
			if res.Partial {
				t.Errorf("partial status read: %v", res.Missing)
			}

			_, res = read(t, r, tg, collect.Full)
			if got := str(res, "bmc.system.serial"); got != c.serial {
				t.Errorf("serial %q, want %q", got, c.serial)
			}
			if got := str(res, "bmc.system.model"); got != c.model {
				t.Errorf("model %q, want %q", got, c.model)
			}
			for _, k := range []string{"bmc.firmware", "bmc.mac", "bmc.ip", "bmc.bios.version", "bmc.redfish_version"} {
				if str(res, k) == "" {
					t.Errorf("no %s", k)
				}
			}
			if n := len(rows(res, "bmc.sel")); n != c.events {
				t.Errorf("%d events, want %d", n, c.events)
			}
			if len(res.Addresses) == 0 {
				t.Error("no BMC address")
			}
			if res.Partial {
				t.Errorf("partial full read: %v", res.Missing)
			}
			if n := sessions(t, c.addr, tg.Dial); n != 0 {
				t.Errorf("%d sessions left open", n)
			}
		})
	}
}

func TestLabPinTrustedThenChanged(t *testing.T) {
	r := hw.New(nil)
	p := newPins()
	read(t, r, target("rf1", rf1, "redfish", rfUser, rfPass, p), collect.Status)
	// The same address now answers with another BMC's certificate, as after a board swap or
	// a man in the middle.
	tg := target("rf1", rf1, "auto", rfUser, rfPass, p)
	tg.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, rf2)
	}
	src, err := fail(t, r, tg)
	if collect.ClassOf(err) != collect.TLSPinChanged {
		t.Fatalf("class %s (%v), want %s", collect.ClassOf(err), err, collect.TLSPinChanged)
	}
	if src != "redfish" {
		t.Errorf("source %q: a changed pin must not move on to IPMI", src)
	}
}

func TestLabWrongPassword(t *testing.T) {
	r := hw.New(nil)
	_, err := fail(t, r, target("rf1", rf1, "auto", rfUser, "not-the-password", newPins()))
	if collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("redfish: class %s (%v)", collect.ClassOf(err), err)
	}
	if n := sessions(t, rf1, nil); n != 0 {
		t.Errorf("%d sessions left open", n)
	}
	src, err := fail(t, r, target("ipmi1", ipmi1, "ipmi", ipmiUser, "not-the-password", nil))
	if collect.ClassOf(err) != collect.AuthFailed || src != "ipmi" {
		t.Errorf("ipmi: source %s class %s (%v)", src, collect.ClassOf(err), err)
	}
}

func TestLabClosedPort(t *testing.T) {
	r := hw.New(nil)
	host, _, _ := strings.Cut(rf1, ":")
	_, err := fail(t, r, target("closed", host+":9443", "redfish", rfUser, rfPass, newPins()))
	if collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
}

func TestLabIPMI(t *testing.T) {
	r := hw.New(nil)
	tg := target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, nil)
	src, res := read(t, r, tg, collect.Status)
	if src != "ipmi" {
		t.Errorf("source %q", src)
	}
	onlyStatus(t, res)
	if got := str(res, "bmc.power_state"); got != "on" {
		t.Errorf("power state %q", got)
	}
	// FAN2 runs below its lower non-critical line in the lab.
	if got := str(res, "bmc.health"); got != "warning" {
		t.Errorf("health %q", got)
	}
	if got := res.Facts["bmc.power_watts"]; got != 280.0 {
		t.Errorf("power %v", got)
	}
	if got := res.Facts["bmc.inlet_temp_c"]; got != 24.0 {
		t.Errorf("inlet %v", got)
	}
	if n := len(rows(res, "bmc.sensors")); n != 8 {
		t.Errorf("%d sensors, want 8", n)
	}

	_, res = read(t, r, tg, collect.Full)
	want := map[string]string{
		"bmc.system.manufacturer": "Lab Systems", "bmc.system.model": "LS-1U-2", "bmc.system.serial": "LSX24000117",
		"bmc.board.serial": "LSB24000117", "bmc.chassis.serial": "LSC24000117", "bmc.firmware": "2.81", "bmc.ipmi_version": "2.0",
	}
	for k, v := range want {
		if got := str(res, k); got != v {
			t.Errorf("%s %q, want %q", k, got, v)
		}
	}
	// The lab BMC refuses suite 17, so the reader must have moved on to 3.
	if got := res.Facts["bmc.ipmi_cipher_suite"]; got != int64(3) {
		t.Errorf("cipher suite %v, want 3", got)
	}
	sel := rows(res, "bmc.sel")
	if len(sel) != 7 {
		t.Fatalf("%d events, want 7", len(sel))
	}
	if sel[0]["time"] != "2026-12-12T21:05:51Z" || sel[0]["sensor"] != "12V" || sel[0]["severity"] != "critical" {
		t.Errorf("newest event %v", sel[0])
	}
	if str(res, "bmc.mac") == "" || str(res, "bmc.ip") == "" || len(res.Addresses) != 1 {
		t.Errorf("BMC address: mac %q ip %q %v", str(res, "bmc.mac"), str(res, "bmc.ip"), res.Addresses)
	}
}

// A look around the network: what each BMC says to anyone, and which machine it is in.
func TestLabWho(t *testing.T) {
	r := hw.NewReader(nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	svc, err := r.Look(ctx, rf1, nil)
	if err != nil || svc == nil || svc.Version == "" || svc.Cert == nil {
		t.Fatalf("rf1: %+v, %v", svc, err)
	}
	if svc, err := r.Look(ctx, rf3, jump(t)); err != nil || svc == nil {
		t.Errorf("rf3 through the jump host: %+v, %v", svc, err)
	}
	if svc, err := r.Look(ctx, ipmi1, nil); err != nil || svc != nil {
		t.Errorf("a BMC without Redfish: %+v, %v", svc, err)
	}
	for _, c := range []struct {
		tg     collect.BMCTarget
		serial string
	}{
		{target("rf1", rf1, "redfish", rfUser, rfPass, newPins()), "437XR1138R2"},
		{target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, nil), "LSX24000117"},
	} {
		_, res := read(t, r, c.tg, collect.Who)
		if str(res, "bmc.system.serial") != c.serial || str(res, "bmc.mac") == "" {
			t.Errorf("%s: %v", c.tg.Name, res.Facts)
		}
		// Nothing of how the machine is doing: that takes the time a scan does not have.
		if res.Facts["bmc.sensors"] != nil || res.Facts["bmc.sel"] != nil {
			t.Errorf("%s read more than who it is", c.tg.Name)
		}
	}
}

func TestLabAuto(t *testing.T) {
	r := hw.New(nil)
	src, _ := read(t, r, target("rf1", rf1, "auto", rfUser, rfPass, newPins()), collect.Status)
	if src != "redfish" {
		t.Errorf("rf1: source %q, want redfish", src)
	}
	// No Redfish on the IPMI BMC: 443 is refused, and auto mode moves on.
	src, res := read(t, r, target("ipmi1", ipmi1, "auto", ipmiUser, ipmiPass, newPins()), collect.Status)
	if src != "ipmi" || str(res, "bmc.power_state") != "on" {
		t.Errorf("ipmi1: source %q, power %q", src, str(res, "bmc.power_state"))
	}
}

func TestLabIPMIThroughJumpHost(t *testing.T) {
	r := hw.New(nil)
	tg := target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, nil)
	tg.Dial = jump(t)
	_, err := fail(t, r, tg)
	if collect.ClassOf(err) != collect.Unsupported || !errors.Is(err, ipmi.ErrNoJumpHost) {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
	// Auto mode through the jump host: no Redfish there, and IPMI cannot follow.
	tg.Protocol = "auto"
	_, err = fail(t, r, tg)
	if collect.ClassOf(err) != collect.Unreachable || !strings.Contains(err.Error(), "jump host") {
		t.Errorf("auto: class %s (%v)", collect.ClassOf(err), err)
	}
}
