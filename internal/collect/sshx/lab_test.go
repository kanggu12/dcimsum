//go:build ssh

// The SSH tests against real OpenSSH servers. The test starts nothing; scripts/sshtest.sh
// starts what it talks to, runs it twice, and removes everything after:
//
//	jump    sshd on the network the test runs on, account "jump"; it also sits on an inner
//	        network, and forwards TCP to it
//	target  sshd on the inner network only, so reachable through jump alone, with the accounts
//	        probe-none (no sudo), probe-nopw (sudo without a password), probe-pw (sudo with its
//	        password) and probe-key (a key the container made)
//
// Both use the image in testdata/sshd. Between the two runs the script starts target again,
// which makes it a new host key. Settings come in the environment:
//
//	DCIMSUM_LAB_JUMP     jump's address and port
//	DCIMSUM_LAB_TARGET   target's address as jump resolves it
//	DCIMSUM_LAB_PASS     every account's password
//	DCIMSUM_LAB_KEY      probe-key's private key
//	DCIMSUM_LAB_PHASE    1, then 2
//	DCIMSUM_LAB_TRUST    for phase 2: the keys phase 1 trusted, as phase 1 printed them
package sshx

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// lab is the lab's settings.
type lab struct {
	jumpAddr string
	jumpPort int
	target   string
	pass     string
	key      string
}

func readLab(t *testing.T) lab {
	t.Helper()
	jump := os.Getenv("DCIMSUM_LAB_JUMP")
	if jump == "" {
		t.Skip("run through scripts/sshtest.sh")
	}
	host, port, err := net.SplitHostPort(jump)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	return lab{jumpAddr: host, jumpPort: p, target: os.Getenv("DCIMSUM_LAB_TARGET"), pass: os.Getenv("DCIMSUM_LAB_PASS"), key: os.Getenv("DCIMSUM_LAB_KEY")}
}

// jumpHop is the jump host as a hop.
func (l lab) jumpHop() collect.Hop {
	return collect.Hop{Address: l.jumpAddr, Port: l.jumpPort, Auth: collect.Auth{Username: "jump", Password: l.pass}}
}

// behind is a target account on the device behind the jump host.
func (l lab) behind(user, sudo string) collect.SSHTarget {
	return collect.SSHTarget{Name: user, Address: l.target, Port: 22, Hops: []collect.Hop{l.jumpHop()},
		Auth: collect.Auth{Username: user, Password: l.pass}, Sudo: sudo}
}

func labCtx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return c
}

// export writes the trusted keys for the next phase.
func (tr *trust) export() string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	b, _ := json.Marshal(tr.keys)
	return base64.StdEncoding.EncodeToString(b)
}

// importKeys reads what export wrote.
func importKeys(t *testing.T, s string) *trust {
	t.Helper()
	tr := newTrust()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &tr.keys) != nil || len(tr.keys) == 0 {
		t.Fatalf("no trusted keys from phase 1: %v", err)
	}
	return tr
}

// TestLab is phase 1 or phase 2.
func TestLab(t *testing.T) {
	l := readLab(t)
	switch os.Getenv("DCIMSUM_LAB_PHASE") {
	case "1":
		labPhase1(t, l)
	case "2":
		labPhase2(t, l)
	default:
		t.Fatal("DCIMSUM_LAB_PHASE is 1 or 2")
	}
}

func labPhase1(t *testing.T, l lab) {
	c := New()
	defer c.Close()
	tr := newTrust()

	t.Run("straight", func(t *testing.T) {
		res, err := c.Collect(labCtx(t), collect.SSHTarget{Name: "jump", Address: l.jumpAddr, Port: l.jumpPort,
			Auth: collect.Auth{Username: "jump", Password: l.pass}, Sudo: "none"}, tr)
		if err != nil {
			t.Fatal(err)
		}
		if res.Facts["os.hostname"] != "lab-jump" || res.Partial {
			t.Fatalf("hostname %v partial %v missing %v", res.Facts["os.hostname"], res.Partial, res.Missing)
		}
		if res.Facts["os.id"] != "debian" || res.Facts["ssh.sudo"] != "none" {
			t.Fatalf("facts %v", res.Facts)
		}
	})

	t.Run("sudo none", func(t *testing.T) {
		res, err := c.Collect(labCtx(t), l.behind("probe-none", "none"), tr)
		if err != nil {
			t.Fatal(err)
		}
		if res.Facts["os.hostname"] != "lab-target" || res.Facts["ssh.sudo"] != "none" || res.SudoUsed {
			t.Fatalf("facts %v used %v", res.Facts, res.SudoUsed)
		}
		if res.Missing["memory.dimms"] != "needs_root" {
			t.Fatalf("dimms missing as %q", res.Missing["memory.dimms"])
		}
	})

	// A script of dcimsum's own, as a Slurm is asked with on one of its machines.
	t.Run("script", func(t *testing.T) {
		on := l.behind("probe-none", "none")
		out, err := c.Run(labCtx(t), on, tr, "hostname\necho second line\necho not this >&2\n", 1<<20)
		if err != nil || string(out) != "lab-target\nsecond line\n" {
			t.Errorf("%q, %v", out, err)
		}
		// A command that fails after it printed is the reader's to judge, by what it printed.
		if out, err := c.Run(labCtx(t), on, tr, "echo before\nexit 3\n", 1<<20); err != nil || string(out) != "before\n" {
			t.Errorf("%q, %v", out, err)
		}
		if _, err := c.Run(labCtx(t), on, tr, "echo no such thing >&2\nexit 127\n", 1<<20); collect.ClassOf(err) != collect.Protocol || !strings.Contains(err.Error(), "no such thing") {
			t.Errorf("nothing printed: %v", err)
		}
		if _, err := c.Run(labCtx(t), on, tr, "while :; do echo more; done\n", 1<<20); collect.ClassOf(err) != collect.Protocol {
			t.Errorf("without an end: %v", err)
		}
		// The end of the time ends it, whatever it waits for.
		short, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := c.Run(short, on, tr, "sleep 60\n", 1<<20); collect.ClassOf(err) != collect.Timeout {
			t.Errorf("too slow: %v", err)
		}
	})

	// A look around the network: what the server shows to anyone, then one sign-in that reads
	// which machine it is, as root where the account may.
	t.Run("look and identify", func(t *testing.T) {
		hops := []collect.Hop{l.jumpHop()}
		srv, err := Look(labCtx(t), c.Dialer(collect.Path{Hops: hops}, tr), l.target, 22, nil, 3*time.Second)
		if err != nil || srv == nil || !strings.HasPrefix(srv.Banner, "SSH-2.0-OpenSSH") || len(srv.Key) == 0 {
			t.Fatalf("%+v, %v", srv, err)
		}
		if srv, err := Look(labCtx(t), c.Dialer(collect.Path{Hops: hops}, tr), l.target, 2222, nil, 3*time.Second); srv != nil || err != nil {
			t.Fatalf("a port nothing listens on: %+v, %v", srv, err)
		}
		for user, sudo := range map[string]string{"probe-none": "none", "probe-nopw": "nopasswd", "probe-pw": "password"} {
			res, err := c.Identify(labCtx(t), l.behind(user, sudo), tr, tr)
			if err != nil {
				t.Fatalf("%s: %v", user, err)
			}
			want := map[string]string{"none": "none"}[sudo]
			if want == "" {
				want = "sudo"
			}
			if res.Facts["os.hostname"] != "lab-target" || res.Facts["ssh.sudo"] != want || len(res.Addresses) == 0 || bytes.Count(res.Raw, []byte("@@dcimsum dmi-id ")) != 1 {
				t.Errorf("%s: facts %v, addresses %v", user, res.Facts, res.Addresses)
			}
		}
		// Refused after the one time it was offered.
		bad := l.behind("probe-none", "none")
		bad.Auth.Password = "wrong"
		if _, err := c.Identify(labCtx(t), bad, tr, tr); collect.ClassOf(err) != collect.AuthFailed {
			t.Errorf("a wrong password: %v", err)
		}
	})

	t.Run("sudo nopasswd", func(t *testing.T) {
		res, err := c.Collect(labCtx(t), l.behind("probe-nopw", "nopasswd"), tr)
		if err != nil {
			t.Fatal(err)
		}
		if res.Facts["ssh.sudo"] != "sudo" || !res.SudoUsed {
			t.Fatalf("sudo %v used %v", res.Facts["ssh.sudo"], res.SudoUsed)
		}
		// dmidecode ran as root and found no tables (a container has none): not needs_root.
		if why := res.Missing["memory.dimms"]; why == "needs_root" || why == "" {
			t.Fatalf("dimms missing as %q", why)
		}
	})

	t.Run("sudo password", func(t *testing.T) {
		res, err := c.Collect(labCtx(t), l.behind("probe-pw", "password"), tr)
		if err != nil {
			t.Fatal(err)
		}
		if res.Facts["ssh.sudo"] != "sudo" || !res.SudoUsed {
			t.Fatalf("sudo %v used %v", res.Facts["ssh.sudo"], res.SudoUsed)
		}
		if bytes.Contains(res.Raw, []byte(l.pass)) {
			t.Fatal("the password is in the output")
		}
		// The probe's own processes are not listed, and no listed process shows the password.
		if b, _ := json.Marshal(res.Facts["processes.top"]); bytes.Contains(b, []byte(l.pass)) {
			t.Fatal("the password is in the process list")
		}
	})

	t.Run("sudo refused", func(t *testing.T) {
		// sudo needs a password the mode does not give, and an account not in sudoers at all.
		for _, tg := range []collect.SSHTarget{l.behind("probe-pw", "nopasswd"), l.behind("probe-none", "password")} {
			res, err := c.Collect(labCtx(t), tg, tr)
			if err != nil {
				t.Fatalf("%s: %v", tg.Name, err)
			}
			if res.Facts["ssh.sudo"] != "refused" || res.SudoUsed || res.Missing["memory.dimms"] != "needs_root" {
				t.Fatalf("%s: sudo %v missing %v", tg.Name, res.Facts["ssh.sudo"], res.Missing["memory.dimms"])
			}
			if bytes.Contains(res.Raw, []byte(l.pass)) {
				t.Fatalf("%s: the password is in the output", tg.Name)
			}
		}
	})

	// A console: a login shell of a real OpenSSH, with a terminal, behind the jump host.
	t.Run("shell", func(t *testing.T) {
		term, err := c.Shell(labCtx(t), l.behind("probe-none", "none"), tr, collect.Size{Cols: 101, Rows: 31}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		// What it said, until it has said want.
		said := make(chan string)
		go func() {
			defer close(said)
			b := make([]byte, 4096)
			for {
				n, err := term.Read(b)
				if n > 0 {
					said <- string(b[:n])
				}
				if err != nil {
					return
				}
			}
		}()
		var all string
		until := func(want string) {
			t.Helper()
			late := time.After(20 * time.Second)
			for !strings.Contains(all, want) {
				select {
				case s, ok := <-said:
					if !ok {
						t.Fatalf("ended before %q: %q", want, all)
					}
					all += s
				case <-late:
					t.Fatalf("waiting for %q: %q", want, all)
				}
			}
		}
		say := func(s string) {
			t.Helper()
			if _, err := io.WriteString(term, s); err != nil {
				t.Fatal(err)
			}
		}
		// Asked in two halves, so that the echo of the question is not taken for the answer.
		say("echo who=$(id -un) at=$(hostname) term=$TERM size=$(stty size | tr ' ' x)\n")
		until("who=probe-none at=lab-target term=xterm-256color size=31x101")
		if err := term.Resize(133, 44); err != nil {
			t.Fatal(err)
		}
		say("echo now=$(stty size | tr ' ' x)\n")
		until("now=44x133")
		// Ctrl-C reaches the program that runs.
		say("sleep 60; echo slept=$?\n")
		time.Sleep(300 * time.Millisecond)
		say("\x03")
		say("echo after=$((40+2))\n")
		until("after=42")
		say("exit\n")
		late := time.After(20 * time.Second)
		for {
			select {
			case _, ok := <-said:
				if !ok {
					return
				}
			case <-late:
				t.Fatal("the shell was left and the console stays open")
			}
		}
	})

	t.Run("key", func(t *testing.T) {
		tg := l.behind("probe-key", "none")
		tg.Auth = collect.Auth{Username: "probe-key", PrivateKey: []byte(l.key)}
		res, err := c.Collect(labCtx(t), tg, tr)
		if err != nil || res.Facts["os.hostname"] != "lab-target" {
			t.Fatalf("%v %v", err, res)
		}
	})

	t.Run("wrong password", func(t *testing.T) {
		tg := l.behind("probe-none", "none")
		tg.Auth.Password = "not it"
		_, err := c.Collect(labCtx(t), tg, tr)
		var he *collect.HopError
		if collect.ClassOf(err) != collect.AuthFailed || errors.As(err, &he) {
			t.Fatalf("device refused: %v", err)
		}
		tg = l.behind("probe-none", "none")
		tg.Hops[0].Auth.Password = "not it either"
		_, err = c.Collect(labCtx(t), tg, tr)
		if collect.ClassOf(err) != collect.AuthFailed || !errors.As(err, &he) || he.Hop != 0 {
			t.Fatalf("jump host refused: %v", err)
		}
	})

	t.Run("closed port", func(t *testing.T) {
		_, err := c.Collect(labCtx(t), collect.SSHTarget{Name: "closed", Address: l.jumpAddr, Port: 2,
			Auth: collect.Auth{Username: "jump", Password: l.pass}}, tr)
		if collect.ClassOf(err) != collect.Unreachable {
			t.Fatalf("straight: %v", err)
		}
		tg := l.behind("probe-none", "none")
		tg.Port = 2
		_, err = c.Collect(labCtx(t), tg, tr)
		var he *collect.HopError
		if collect.ClassOf(err) != collect.Unreachable || errors.As(err, &he) {
			t.Fatalf("through the jump host: %v", err)
		}
	})

	// The chain to the jump host was made once for all of the above.
	c.pool.mu.Lock()
	chains := len(c.pool.chains)
	c.pool.mu.Unlock()
	t.Logf("%d chains", chains)

	// The trusted keys, for phase 2.
	fmt.Println("DCIMSUM_TRUST=" + tr.export())
}

func labPhase2(t *testing.T, l lab) {
	tr := importKeys(t, os.Getenv("DCIMSUM_LAB_TRUST"))
	c := New()
	defer c.Close()
	// The jump host is the same container: its key is trusted still.
	if _, err := c.Collect(labCtx(t), collect.SSHTarget{Name: "jump", Address: l.jumpAddr, Port: l.jumpPort,
		Auth: collect.Auth{Username: "jump", Password: l.pass}, Sudo: "none"}, tr); err != nil {
		t.Fatalf("jump host: %v", err)
	}
	// The target was started again with a new key: refused.
	_, err := c.Collect(labCtx(t), l.behind("probe-none", "none"), tr)
	if collect.ClassOf(err) != collect.HostKeyChanged {
		t.Fatalf("a new host key was let in: %v", err)
	}
	t.Logf("refused as it should be: %v", err)
}
