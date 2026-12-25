package service_test

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/service/servicetest"
)

// owner is whose a file is, and not what a link leads to.
func owner(t *testing.T, path string) uint32 {
	t.Helper()
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		t.Fatal(err)
	}
	return st.Uid
}

// The folder that the token is put into is that of the user of the gateway, who may have been taken over and be waiting
// for just that: what they put in the place of the new file is given nobody else's.
func TestTokenIsPutWhereSomebodyWaits(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs to be root, as whoever installs a service is")
	}
	m := servicetest.New(t)
	m.Journal = service.GatewayLinked + "s://dcim.example.com"
	// The machine's own chown is a stand-in; here it does to the file what the system's does.
	run := m.System.Run
	m.System.Run = func(name string, args ...string) (string, error) {
		if name == "chown" {
			if b, err := exec.Command("chown", "998:998", "--", m.Path(args[len(args)-1])).CombinedOutput(); err != nil {
				return string(b), err
			}
		}
		return run(name, args...)
	}
	m.Write("/root/shadow", "the hashes of the passwords")
	shadow, token := m.Path("/root/shadow"), m.Path(service.GatewayToken)
	in := &service.Gateway{Binary: "/proc/self/exe", Version: "test", Token: "one", CA: "a certificate"}
	if err := m.InstallGateway(in); err != nil {
		t.Fatal(err)
	}
	for round := range 5 {
		old, err := os.Stat(token)
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
				}
				if now, err := os.Lstat(token); err == nil && !os.SameFile(old, now) {
					os.Rename(token, token+".taken")
					os.Symlink(shadow, token)
					return
				}
			}
		}()
		in.Token = "another " + strings.Repeat("x", round)
		err = m.InstallGateway(in)
		time.Sleep(10 * time.Millisecond)
		close(stop)
		<-done
		if err != nil {
			t.Fatal(err)
		}
		if got := owner(t, shadow); got != 0 {
			t.Fatalf("round %d: a file of root's was given to user %d", round, got)
		}
		os.Remove(token)
		if err := os.WriteFile(token, []byte("one"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// And when nobody is in the way, both files are of the user of the gateway alone.
	if err := m.InstallGateway(in); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{service.GatewayToken, service.GatewayCA} {
		st, err := os.Lstat(m.Path(p))
		if err != nil || st.Mode() != 0o600 || owner(t, m.Path(p)) != 998 {
			t.Errorf("%s: %v %v, of user %d", p, st, err, owner(t, m.Path(p)))
		}
	}
}
