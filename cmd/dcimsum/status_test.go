package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/service/servicetest"
)

// proc makes a process of the machine.
func proc(m *servicetest.Machine, pid, command string, env ...string) {
	m.Write("/proc/"+pid+"/cmdline", strings.Join(strings.Fields(command), "\x00")+"\x00")
	m.Write("/proc/"+pid+"/environ", strings.Join(env, "\x00")+"\x00")
}

func TestStatus(t *testing.T) {
	m := onMachine(t)
	is := func(code int, want string) {
		t.Helper()
		out, errs, got := cli(t, "", "status")
		if got != code || !strings.Contains(out+errs, want) {
			t.Errorf("%d, not %d with %q:\n%s%s", got, code, want, out, errs)
		}
	}
	is(1, "no dcimsum server and no gateway runs here")
	// Commands are neither, nor is another program.
	proc(m, "7", "/usr/local/bin/dcimsum status")
	proc(m, "8", "/usr/local/bin/dcimsum gateway install --server https://dcim.example.com")
	proc(m, "9", "/usr/bin/other serve")
	is(1, "no dcimsum server and no gateway runs here")

	answer := http.StatusOK
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		w.WriteHeader(answer)
	}))
	defer srv.Close()
	address := strings.TrimPrefix(srv.URL, "http://")
	// An address in a flag, which wins over the one in the environment.
	proc(m, "1", "dcimsum serve --listen "+address, "DCIMSUM_LISTEN=127.0.0.1:1")
	is(0, "The server answers at "+srv.URL+".")
	if asked != "/api/v1/info" {
		t.Errorf("it asked %s", asked)
	}
	proc(m, "1", "dcimsum serve", "DCIMSUM_LISTEN="+address)
	is(0, "The server answers at "+srv.URL+".")
	answer = http.StatusServiceUnavailable
	is(1, "503 Service Unavailable")
	answer = http.StatusOK

	// A gateway beside it, whose word is in its data folder.
	data := t.TempDir()
	proc(m, "2", "/usr/local/bin/dcimsum gateway --server https://dcim.example.com", "DCIMSUM_DATA="+data)
	is(1, "the gateway is not connected to a server")
	is(1, "The server answers at")
	_, g := gatewaySet()
	g.data = data
	if err := g.connected("https://dcim.example.com"); err != nil {
		t.Fatal(err)
	}
	is(0, "The gateway is connected to https://dcim.example.com.")
	if err := g.connected(""); err != nil {
		t.Fatal(err)
	}
	if err := g.connected(""); err != nil {
		t.Errorf("a second time: %v", err)
	}
	is(1, "the gateway is not connected to a server")

	// Its folder may be named from where it was started, or not at all.
	if err := g.connected("https://dcim.example.com"); err != nil {
		t.Fatal(err)
	}
	proc(m, "2", "dcimsum gateway --server https://dcim.example.com --data "+filepath.Base(data))
	if err := os.Symlink(filepath.Dir(data), m.Path("/proc/2/cwd")); err != nil {
		t.Fatal(err)
	}
	is(0, "The gateway is connected to https://dcim.example.com.")
	home := t.TempDir()
	proc(m, "2", "dcimsum gateway --server https://dcim.example.com", "XDG_DATA_HOME="+home)
	g.data = filepath.Join(home, "dcimsum")
	if err := g.connected("https://plant.example.com"); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		// The process is that of whoever its folder belongs to.
		if err := os.Chown(m.Path("/proc/2"), 65532, 65532); err != nil {
			t.Fatal(err)
		}
	}
	is(0, "The gateway is connected to https://plant.example.com.")

	// Under another name it is the file that says what it is.
	proc(m, "1", "/opt/dcimsum-new serve --listen "+address)
	if err := os.MkdirAll(m.Path("/proc/self"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"1", "self"} {
		if err := os.Symlink("/proc/self/exe", m.Path("/proc/"+pid+"/exe")); err != nil {
			t.Fatal(err)
		}
	}
	is(0, "The server answers at "+srv.URL+".")

	// One in a container is not of this machine.
	for pid, ns := range map[string]string{"self": "pid:[1]", "1": "pid:[1]", "2": "pid:[2]"} {
		if err := os.MkdirAll(m.Path("/proc/"+pid+"/ns"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(ns, filepath.Join(m.Path("/proc/"+pid+"/ns"), "pid")); err != nil {
			t.Fatal(err)
		}
	}
	is(0, "The server answers at")
}
