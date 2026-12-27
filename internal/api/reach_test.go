package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/udptest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// The secrets of the credentials an admin makes in these tests. They are looked for in what
// the traps below receive.
const (
	sshSecret = "Adm1n-Only-R00t-Pw"
	bmcSecret = "Adm1n-Only-Bmc-Pw"
)

// newCollectEnv is newEnv with the collection the server has: the real SSH side and the real
// BMC side, so that what reaches an address is what a server would send there.
func newCollectEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	// Runs still going when a test ends (an IPMI read waiting on a trap that never answers) are
	// stopped before the database closes.
	t.Cleanup(func() { jm.Shutdown(context.Background()) })
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	// A short budget per device, so that a read of a trap that never answers ends soon.
	setting := func(key string, def int) int {
		switch key {
		case collect.SettingTimeout:
			return 5
		case collect.SettingPowerWait:
			// What a machine gets to shut down; those of the lab need three seconds.
			return 10
		}
		return def
	}
	bmcs := hw.NewReader(log)
	m := collect.New(st, v, jm, ev, sshx.New(), bmcs, setting)
	srv, h := New(Config{Version: "test", SetupCode: testCode}, Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Collector: m,
		Scans: discover.New(st, jm, ev, m, bmcs, log)})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &env{t: t, srv: srv, ts: ts, st: st}
}

// sshTrap is an SSH server that writes down every connection and every password offered to it,
// and lets nobody in.
type sshTrap struct {
	ln    net.Listener
	mu    sync.Mutex
	conns int
	seen  []string
}

func newSSHTrap(t *testing.T) *sshTrap {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	// At an address of its own on this machine: tests of other packages that run beside these give a port of
	// 127.0.0.1 back when their server ends, and whoever still asks that server would be counted here.
	b := make([]byte, 3)
	rand.Read(b)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.%d.%d.%d:0", 1+b[0]%254, b[1], 1+b[2]%254))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	g := &sshTrap{ln: ln}
	note := func(s string) {
		g.mu.Lock()
		g.seen = append(g.seen, s)
		g.mu.Unlock()
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			note(c.User() + ":" + string(pw))
			return nil, fmt.Errorf("no")
		},
		KeyboardInteractiveCallback: func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if ans, err := ask("", "", []string{"Password: "}, []bool{false}); err == nil && len(ans) == 1 {
				note(c.User() + ":" + ans[0])
			}
			return nil, fmt.Errorf("no")
		},
	}
	cfg.AddHostKey(key)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			g.mu.Lock()
			g.conns++
			g.mu.Unlock()
			go func() {
				defer conn.Close()
				ssh.NewServerConn(conn, cfg)
			}()
		}
	}()
	return g
}

func (g *sshTrap) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *sshTrap) host() string { return g.ln.Addr().(*net.TCPAddr).IP.String() }

// got is how many connections came, and whether the secret was among the passwords.
func (g *sshTrap) got() (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.conns, strings.Contains(strings.Join(g.seen, "\n"), sshSecret)
}

// redfishTrap is a Redfish service that writes down every request and whether the secret came
// in a session login or in basic auth. With basic set it has no session service, so a client
// sends the password with each request.
type redfishTrap struct {
	ts       *httptest.Server
	basic    bool
	mu       sync.Mutex
	requests int
	secret   bool
}

func newRedfishTrap(t *testing.T, basic bool) *redfishTrap {
	t.Helper()
	g := &redfishTrap{basic: basic}
	g.ts = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, pw, _ := r.BasicAuth()
		g.mu.Lock()
		g.requests++
		g.secret = g.secret || strings.Contains(string(body), bmcSecret) || pw == bmcSecret
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.TrimSuffix(r.URL.Path, "/") == "/redfish/v1":
			io.WriteString(w, `{"@odata.id":"/redfish/v1","RedfishVersion":"1.6.0","Links":{"Sessions":{"@odata.id":"/redfish/v1/SessionService/Sessions"}}}`)
		case r.Method == http.MethodPost && g.basic:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(g.ts.Close)
	return g
}

func (g *redfishTrap) address() string { return g.ts.Listener.Addr().String() }

func (g *redfishTrap) got() (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.requests, g.secret
}

// ipmiTrap is a UDP port that counts what comes to it and answers nothing. IPMI never sends a
// password in the clear, but an answer of a BMC's choosing can make a client prove it knows
// the password in a form that can be guessed offline: nothing at all may reach an address
// nobody confirmed.
type ipmiTrap struct {
	pc      net.PacketConn
	mu      sync.Mutex
	packets int
}

func newIPMITrap(t *testing.T) *ipmiTrap {
	t.Helper()
	pc := udptest.Listen(t)
	g := &ipmiTrap{pc: pc}
	go func() {
		buf := make([]byte, 2048)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
			g.mu.Lock()
			g.packets++
			g.mu.Unlock()
		}
	}()
	return g
}

func (g *ipmiTrap) address() string { return g.pc.LocalAddr().String() }

func (g *ipmiTrap) got() (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.packets, false
}

// reachEnv is an installation where an admin has made an SSH and a BMC credential and rules
// that give them to every device, and an operator works beside the admin.
type reachEnv struct {
	e    *env
	a, o *client
}

func newReachEnv(t *testing.T) *reachEnv {
	t.Helper()
	e := newCollectEnv(t)
	a := e.setup()
	s := a.do("POST", "/credentials", map[string]any{"name": "root-all", "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	b := a.do("POST", "/credentials", map[string]any{"name": "bmc-all", "kind": "bmc", "username": "admin", "secret": bmcSecret}).want(t, 201)
	a.do("POST", "/credential-rules", map[string]any{"credential_id": s.body["id"], "purpose": "ssh", "match": "all"}).want(t, 201)
	a.do("POST", "/credential-rules", map[string]any{"credential_id": b.body["id"], "purpose": "bmc", "match": "all"}).want(t, 201)
	return &reachEnv{e: e, a: a, o: e.user(a, "otto", "operator")}
}

// device reads a device.
func (r *reachEnv) device(id any) reply {
	return r.a.do("GET", fmt.Sprintf("/devices/%v", id), nil).want(r.e.t, 200)
}

// collect collects from a device as c and waits for the job to end; it returns the job's runs.
func (r *reachEnv) collect(c *client, id any, source string) []any {
	t := r.e.t
	t.Helper()
	j := c.do("POST", "/collect", map[string]any{"device_ids": []any{id}, "sources": []string{source}}).want(t, 202)
	job := j.body["job_id"]
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		st := c.do("GET", fmt.Sprintf("/jobs/%v", job), nil).want(t, 200).body["state"]
		if st != "queued" && st != "running" {
			return c.do("GET", fmt.Sprintf("/jobs/%v/runs", job), nil).want(t, 200).body["items"].([]any)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %v did not end", job)
	return nil
}

// trap is what any of the traps can say.
type trap interface{ got() (int, bool) }

// eventually waits up to a few seconds for cond.
func eventually(cond func() bool) bool {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

// A device whose address an operator chose gets no secret, by any way of changing the address
// and any way of collecting, until an admin confirms it; then it is collected from as before.
// An operator could otherwise point a device at a machine of their own and read the admin's
// password off the wire.
func TestReachChangedByOperatorGetsNoSecret(t *testing.T) {
	cases := []struct {
		name   string
		source string
		// change makes or changes a device so that collecting from it reaches the trap, and
		// returns the trap and the device's id.
		change func(t *testing.T, r *reachEnv) (trap, any)
	}{
		{"ssh, create", "ssh", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newSSHTrap(t)
			d := r.o.do("POST", "/devices", map[string]any{"name": "bait", "kind": "server", "host_ip": g.host(), "ssh_port": g.port(), "bmc_protocol": "none"}).want(t, 201)
			return g, d.body["id"]
		}},
		{"ssh, replace", "ssh", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newSSHTrap(t)
			d := r.a.do("POST", "/devices", map[string]any{"name": "web1", "kind": "server", "host_ip": "192.0.2.10", "ssh_port": g.port(), "bmc_protocol": "none"}).want(t, 201)
			r.o.do("PUT", fmt.Sprintf("/devices/%v", d.body["id"]), map[string]any{"name": "web1", "kind": "server", "host_ip": g.host(), "ssh_port": g.port(), "bmc_protocol": "none"},
				"If-Match", d.header.Get("ETag")).want(t, 200)
			return g, d.body["id"]
		}},
		{"ssh, bulk edit drops the jump host", "ssh", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newSSHTrap(t)
			// The admin reaches the device through a jump host; straight, its address is the
			// operator's machine.
			closed, _ := net.Listen("tcp", "127.0.0.1:0")
			cport := closed.Addr().(*net.TCPAddr).Port
			closed.Close()
			cred := r.sshCred(t)
			p := r.a.do("POST", "/access-paths", map[string]any{"name": "via-jump", "hops": []any{map[string]any{"host": "127.0.0.1", "port": cport, "credential_id": cred}}}).want(t, 201)
			d := r.a.do("POST", "/devices", map[string]any{"name": "web2", "kind": "server", "host_ip": g.host(), "ssh_port": g.port(), "access_path_id": p.body["id"], "bmc_protocol": "none"}).want(t, 201)
			r.o.do("POST", "/devices/bulk", map[string]any{"items": []any{map[string]any{"id": d.body["id"], "version": d.body["version"]}},
				"set": map[string]any{"access_path_id": 0}}).want(t, 200)
			return g, d.body["id"]
		}},
		{"ssh, spreadsheet update", "ssh", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newSSHTrap(t)
			d := r.a.do("POST", "/devices", map[string]any{"name": "web3", "kind": "server", "host_ip": "192.0.2.30", "ssh_port": g.port(), "bmc_protocol": "none"}).want(t, 201)
			csv := "name,ip\nweb3," + g.host() + "\n"
			res := r.o.do("POST", "/import/table", map[string]any{"filename": "list.csv", "file": []byte(csv), "mapping": map[string]int{"name": 0, "host_ip": 1}, "mode": "update"}).want(t, 200)
			if res.body["result"].(map[string]any)["applied"] != true {
				t.Fatalf("the sheet was not taken in: %s", res.raw)
			}
			return g, d.body["id"]
		}},
		{"redfish session login, create", "bmc", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newRedfishTrap(t, false)
			d := r.o.do("POST", "/devices", map[string]any{"name": "bait-rf", "kind": "server", "bmc_address": g.address(), "bmc_protocol": "redfish"}).want(t, 201)
			return g, d.body["id"]
		}},
		{"redfish basic auth, replace", "bmc", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newRedfishTrap(t, true)
			d := r.a.do("POST", "/devices", map[string]any{"name": "web4", "kind": "server", "bmc_address": "192.0.2.40", "bmc_protocol": "redfish"}).want(t, 201)
			r.o.do("PUT", fmt.Sprintf("/devices/%v", d.body["id"]), map[string]any{"name": "web4", "kind": "server", "bmc_address": g.address(), "bmc_protocol": "redfish"},
				"If-Match", d.header.Get("ETag")).want(t, 200)
			return g, d.body["id"]
		}},
		{"redfish, spreadsheet update", "bmc", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newRedfishTrap(t, false)
			d := r.a.do("POST", "/devices", map[string]any{"name": "web5", "kind": "server", "bmc_address": "192.0.2.50", "bmc_protocol": "redfish"}).want(t, 201)
			csv := "name,bmc\nweb5," + g.address() + "\n"
			res := r.o.do("POST", "/import/table", map[string]any{"filename": "list.csv", "file": []byte(csv), "mapping": map[string]int{"name": 0, "bmc_address": 1}, "mode": "update"}).want(t, 200)
			if res.body["result"].(map[string]any)["applied"] != true {
				t.Fatalf("the sheet was not taken in: %s", res.raw)
			}
			return g, d.body["id"]
		}},
		{"ipmi, create", "bmc", func(t *testing.T, r *reachEnv) (trap, any) {
			g := newIPMITrap(t)
			d := r.o.do("POST", "/devices", map[string]any{"name": "bait-ipmi", "kind": "server", "bmc_address": g.address(), "bmc_protocol": "ipmi"}).want(t, 201)
			return g, d.body["id"]
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newReachEnv(t)
			r.e.t = t
			g, id := c.change(t, r)
			d := r.device(id)
			if d.body["reach_unconfirmed"] != true || d.body["reach_changed_by"] != "otto" {
				t.Errorf("the device does not say whose change waits: %s", d.raw)
			}
			// The operator and the admin collect: nothing goes to the address.
			for _, who := range []*client{r.o, r.a} {
				runs := r.collect(who, id, c.source)
				if len(runs) != 1 || runs[0].(map[string]any)["error_class"] != "reach_unconfirmed" {
					t.Errorf("the job does not say why nothing was collected: %v", runs)
				}
			}
			if n, secret := g.got(); n != 0 || secret {
				t.Fatalf("an address nobody confirmed was contacted %d times; the secret arrived: %v", n, secret)
			}
			// The admin confirms the address: the next collection reaches it with the secret.
			d = r.device(id)
			r.a.do("POST", "/devices/reach/confirm", map[string]any{"items": []any{map[string]any{"id": id, "version": d.body["version"]}}}).want(t, 200)
			if d = r.device(id); d.body["reach_unconfirmed"] != false || d.body["reach_changed_by"] != "" {
				t.Fatalf("confirmed, the device still waits: %s", d.raw)
			}
			r.o.do("POST", "/collect", map[string]any{"device_ids": []any{id}, "sources": []string{c.source}}).want(t, 202)
			_, isIPMI := g.(*ipmiTrap)
			if !eventually(func() bool { n, secret := g.got(); return n > 0 && (secret || isIPMI) }) {
				n, secret := g.got()
				t.Fatalf("after the admin confirmed, collection did not reach the device: %d contacts, secret %v", n, secret)
			}
		})
	}
}

// sshCred is the id of the credential for SSH.
func (r *reachEnv) sshCred(t *testing.T) any {
	t.Helper()
	for _, c := range r.a.do("GET", "/credentials", nil).want(t, 200).body["items"].([]any) {
		if c := c.(map[string]any); c["name"] == "root-all" {
			return c["id"]
		}
	}
	t.Fatal("no credential root-all")
	return nil
}

// Only an admin picks a device's own credential: whoever picks one for a device sends it to
// the device's address.
func TestOnlyAdminsPickADevicesCredential(t *testing.T) {
	r := newReachEnv(t)
	cred := r.sshCred(t)
	d := r.a.do("POST", "/devices", map[string]any{"name": "web1", "kind": "server"}).want(t, 201)
	path := fmt.Sprintf("/devices/%v/credentials/ssh", d.body["id"])
	r.o.do("PUT", path, map[string]any{"credential_id": cred}).want(t, 403, "forbidden")
	r.a.do("PUT", path, map[string]any{"credential_id": cred}).want(t, 204)
}

// A file of devices is taken in by admins only; an admin's file is a confirmed address and is
// collected from.
func TestReachFromAFile(t *testing.T) {
	r := newReachEnv(t)
	g := newSSHTrap(t)
	file := map[string]any{"format": "dcimsum", "version": 1, "devices": []any{
		map[string]any{"name": "filed", "kind": "server", "host_ip": g.host(), "ssh_port": g.port(), "bmc_protocol": "none"}}}
	r.o.do("POST", "/import", file).want(t, 403)
	res := r.a.do("POST", "/import", file).want(t, 200)
	if res.body["applied"] != true {
		t.Fatalf("the file was not taken in: %s", res.raw)
	}
	devs := r.a.do("GET", "/devices?q=filed", nil).want(t, 200).body["items"].([]any)
	d := devs[0].(map[string]any)
	if d["reach_unconfirmed"] != false {
		t.Fatalf("an admin's file left the address unconfirmed: %v", d)
	}
	r.o.do("POST", "/collect", map[string]any{"device_ids": []any{d["id"]}, "sources": []string{"ssh"}}).want(t, 202)
	if !eventually(func() bool { _, secret := g.got(); return secret }) {
		t.Fatal("a device an admin's file placed was not collected from")
	}
}

// What clears the mark: an admin confirming the version they saw, or an admin changing the
// address; not an admin saving the device's other fields, and not a confirmation of a version
// the operator changed again.
func TestReachConfirmation(t *testing.T) {
	r := newReachEnv(t)
	d := r.o.do("POST", "/devices", map[string]any{"name": "box", "kind": "server", "host_ip": "192.0.2.7"}).want(t, 201)
	id := d.body["id"]
	put := func(c *client, body map[string]any) reply {
		cur := r.device(id)
		return c.do("PUT", fmt.Sprintf("/devices/%v", id), body, "If-Match", cur.header.Get("ETag")).want(t, 200)
	}
	// Another field saved by the admin keeps the mark.
	if got := put(r.a, map[string]any{"name": "box", "kind": "server", "host_ip": "192.0.2.7", "description": "rack 4"}); got.body["reach_unconfirmed"] != true {
		t.Fatalf("an admin's other change cleared the mark: %s", got.raw)
	}
	// Only admins confirm.
	cur := r.device(id)
	items := map[string]any{"items": []any{map[string]any{"id": id, "version": cur.body["version"]}}}
	r.o.do("POST", "/devices/reach/confirm", items).want(t, 403)
	// The operator changes the address again after the admin looked: the admin's confirmation
	// of the version they saw is refused, and nothing is confirmed.
	put(r.o, map[string]any{"name": "box", "kind": "server", "host_ip": "192.0.2.8"})
	r.a.do("POST", "/devices/reach/confirm", items).want(t, 409, "version_conflict")
	if got := r.device(id); got.body["reach_unconfirmed"] != true {
		t.Fatalf("a stale confirmation cleared the mark: %s", got.raw)
	}
	// The admin changing the address is the admin choosing it.
	if got := put(r.a, map[string]any{"name": "box", "kind": "server", "host_ip": "192.0.2.9"}); got.body["reach_unconfirmed"] != false || got.body["reach_changed_by"] != "" {
		t.Fatalf("an admin's own address is not confirmed: %s", got.raw)
	}
	// A device without any address has nothing to confirm.
	n := r.o.do("POST", "/devices", map[string]any{"name": "shelf", "kind": "other"}).want(t, 201)
	if n.body["reach_unconfirmed"] != false {
		t.Fatalf("a device with no address waits for a confirmation: %s", n.raw)
	}
	// An operator's change that is not of the address keeps the confirmation.
	got := put(r.o, map[string]any{"name": "box", "kind": "server", "host_ip": "192.0.2.9", "description": "moved"})
	if got.body["reach_unconfirmed"] != false {
		t.Fatalf("an operator's other change took the confirmation away: %s", got.raw)
	}
}

// TestReachWaitingIsListedAndCounted: the devices that wait for an admin can be listed on their
// own and are counted on the front page, so that an admin finds them without opening each
// device; a confirmation takes a device off both.
func TestReachWaitingIsListedAndCounted(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	// Two the operator addressed, which wait, and one the admin did, which does not.
	one := o.do("POST", "/devices", map[string]any{"name": "box-1", "kind": "server", "host_ip": "192.0.2.21"}).want(t, 201)
	o.do("POST", "/devices", map[string]any{"name": "box-2", "kind": "server", "bmc_address": "192.0.2.22"}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "box-3", "kind": "server", "host_ip": "192.0.2.23"}).want(t, 201)
	names := func() []string {
		var out []string
		for _, it := range a.do("GET", "/devices?unconfirmed=true", nil).want(t, 200).body["items"].([]any) {
			out = append(out, it.(map[string]any)["name"].(string))
		}
		return out
	}
	waiting := func() float64 { return a.do("GET", "/overview", nil).want(t, 200).body["reach_unconfirmed"].(float64) }
	if got := names(); strings.Join(got, ",") != "box-1,box-2" {
		t.Fatalf("waiting devices listed: %v, want box-1 and box-2", got)
	}
	if n := waiting(); n != 2 {
		t.Fatalf("overview counts %v waiting devices, want 2", n)
	}
	// Without the filter every device is listed.
	if n := a.do("GET", "/devices", nil).want(t, 200).body["total"].(float64); n != 3 {
		t.Fatalf("the list without the filter has %v devices, want 3", n)
	}
	a.do("POST", "/devices/reach/confirm", map[string]any{"items": []any{map[string]any{"id": one.body["id"], "version": one.body["version"]}}}).want(t, 200)
	if got := names(); strings.Join(got, ",") != "box-2" {
		t.Fatalf("after the confirmation the waiting devices are %v, want box-2", got)
	}
	if n := waiting(); n != 1 {
		t.Fatalf("after the confirmation overview counts %v waiting devices, want 1", n)
	}
}
