package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// stuckServer signs in with password "pw" and then never answers the opening of a session: a
// device that hangs right after the sign-in.
func stuckServer(t *testing.T) (string, int) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if string(pw) == "pw" {
			return nil, nil
		}
		return nil, fmt.Errorf("no")
	}}
	cfg.AddHostKey(key)
	var mu sync.Mutex
	var held []ssh.NewChannel
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					mu.Lock()
					held = append(held, nc)
					mu.Unlock()
				}
				sc.Wait()
			}()
		}
	}()
	a := ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

// A device that never opens a session: the scheduled run ends with the run's time, the device
// is free for the next run, and stopping the server does not wait for it.
func TestStopWithAStuckDevice(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	st, v := open(t, dir, filepath.Join(dir, "secret.key"))
	log := slog.New(slog.DiscardHandler)
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	defer jm.Shutdown(context.Background())
	host, port := stuckServer(t)
	var dev int64
	// Set up as the system: a device whose address nobody confirmed is not reached at all.
	setup := store.AsSystem(ctx, "test")
	err = st.Write(setup, func(tx *sql.Tx) error {
		cred, err := st.CreateCredential(setup, tx, &model.CredentialInput{Name: "ops", Kind: "ssh_password", Username: "u", Sudo: "none"})
		if err != nil {
			return err
		}
		sealed, err := v.SealSecret(cred, vault.Secret{Secret: "pw"})
		if err != nil {
			return err
		}
		if err := st.SetCredentialSecret(setup, tx, cred, sealed); err != nil {
			return err
		}
		in := model.DeviceInput{Name: "stuck", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
			HostIP: &host, SSHPort: int64(port), BMCProtocol: "none", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
		if dev, err = st.CreateDevice(setup, tx, &in, false); err != nil {
			return err
		}
		return st.SetDeviceCredential(setup, tx, dev, "ssh", cred)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Two seconds for each run.
	m := collect.New(st, v, jm, ev, sshx.New(), nil, func(key string, def int) int {
		if key == collect.SettingTimeout {
			return 2
		}
		return def
	})
	m.SetLog(log)
	m.Start(ctx)

	// The schedule starts a run at once; it ends as a timeout soon after its two seconds.
	var run *model.Run
	deadline := time.Now().Add(8 * time.Second)
	for run == nil && time.Now().Before(deadline) {
		runs, err := st.ListRuns(ctx, st.Read(), store.RunFilter{DeviceID: dev, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) > 0 && runs[0].FinishedAt != nil {
			run = &runs[0]
		}
		time.Sleep(50 * time.Millisecond)
	}
	if run == nil {
		t.Fatal("the run on a device that never opens a session did not end 8 s after it started; its time is 2 s")
	}
	if run.ErrorClass != collect.Timeout {
		t.Fatalf("run %+v", run)
	}

	// The device is free again: a collection by hand runs and ends the same way.
	id, err := m.CollectNow(ctx, []int64{dev}, []string{"ssh"}, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for {
		j, err := st.GetJob(ctx, st.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		if j.State == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the collection by hand did not end: %+v", j)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// A third run is going on when the server stops; Stop returns soon all the same.
	if _, err := m.CollectNow(ctx, []int64{dev}, []string{"ssh"}, nil, "test"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	stopped := make(chan struct{})
	start := time.Now()
	go func() {
		m.Stop()
		jm.Shutdown(context.Background())
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Logf("stopped in %s", time.Since(start).Round(time.Millisecond))
	case <-time.After(collect.StopWait + 5*time.Second):
		t.Fatalf("Stop is still waiting %s after it was called", time.Since(start).Round(time.Millisecond))
	}
}
