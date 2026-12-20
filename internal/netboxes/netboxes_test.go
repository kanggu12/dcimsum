package netboxes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// lab is an engine over a database of its own, with a clock the test moves.
type lab struct {
	t    *testing.T
	e    *Engine
	st   *store.Store
	jobs *jobs.Manager
	now  time.Time
}

func newLab(t *testing.T) *lab {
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
	ev, log := events.New(), storetest.Log(t)
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	// A little on, so that what the test adds was added before.
	l := &lab{t: t, st: st, jobs: jm, now: time.Now().Add(time.Minute)}
	l.e = New(Options{Store: st, Vault: v, Jobs: jm, Events: ev, Log: log, ThisHost: true})
	l.e.now = func() time.Time { return l.now }
	t.Cleanup(func() {
		l.e.Stop()
		jm.Shutdown(context.Background())
	})
	return l
}

// add stores a NetBox with its token.
func (l *lab) add(name, url string, every int64) int64 {
	l.t.Helper()
	var id int64
	err := l.st.Write(context.Background(), func(tx *sql.Tx) (err error) {
		if id, err = l.st.CreateNetBox(context.Background(), tx, &model.NetBoxFields{Name: name, URL: url, EveryHours: every, Partly: true}); err != nil {
			return err
		}
		sealed, err := l.e.o.Vault.SealNetBox(id, netboxtest.Token)
		if err != nil {
			return err
		}
		return l.st.SetNetBoxSecret(context.Background(), tx, id, sealed)
	})
	if err != nil {
		l.t.Fatal(err)
	}
	return id
}

func (l *lab) get(id int64) *model.NetBox {
	l.t.Helper()
	n, err := l.st.GetNetBox(context.Background(), l.st.Read(), id)
	if err != nil {
		l.t.Fatal(err)
	}
	return n
}

// idle waits until no run is under way.
func (l *lab) idle(id int64) {
	l.t.Helper()
	for end := time.Now().Add(30 * time.Second); l.e.Running(id); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			l.t.Fatal("the run does not end")
		}
	}
}

// looked is how many runs there are after the schedule looked.
func (l *lab) looked(id int64) int64 {
	l.t.Helper()
	if err := l.e.look(context.Background()); err != nil {
		l.t.Fatal(err)
	}
	l.idle(id)
	_, total, err := l.st.ListNetBoxRuns(context.Background(), l.st.Read(), id, 1, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	return total
}

// The schedule runs a new NetBox at once and then every so many hours, one that fails within the hour,
// and one that has no interval never. What it did is by the NetBox in the audit log.
func TestSchedule(t *testing.T) {
	l := newLab(t)
	nb := netboxtest.Serve(t)
	byHand := l.add("By hand", nb.URL, 0)
	id := l.add("Main", nb.URL, 24)
	if n := l.looked(id); n != 1 || l.get(id).Outcome != model.NetBoxPartly {
		t.Fatalf("%d runs, %+v", n, l.get(id))
	}
	if n := l.looked(byHand); n != 0 {
		t.Errorf("one with no interval was read %d times", n)
	}
	for _, step := range []struct {
		after time.Duration
		want  int64
	}{{time.Minute, 1}, {23 * time.Hour, 1}, {time.Hour, 2}} {
		l.now = l.now.Add(step.after)
		if n := l.looked(id); n != step.want {
			t.Errorf("after %v more there are %d runs, want %d", step.after, n, step.want)
		}
	}
	var actor string
	if err := l.st.Read().QueryRow("SELECT actor FROM audit WHERE action = 'netbox.run'").Scan(&actor); err != nil || actor != "NetBox Main" {
		t.Errorf("the run is by %q (%v)", actor, err)
	}
	// It stops answering: tried again in an hour, and not every few seconds.
	nb.Auth = "Bearer of another"
	l.now = l.now.Add(24 * time.Hour)
	if n := l.looked(id); n != 3 || l.get(id).Error != "auth" {
		t.Errorf("%d runs, %+v", n, l.get(id))
	}
	l.now = l.now.Add(59 * time.Minute)
	if n := l.looked(id); n != 3 {
		t.Errorf("tried again too soon: %d", n)
	}
	l.now = l.now.Add(time.Minute)
	if n := l.looked(id); n != 4 {
		t.Errorf("not tried again: %d", n)
	}
}

// A run that could not even be stored leaves the NetBox due, and is not begun again every few seconds.
func TestScheduleDoesNotHurry(t *testing.T) {
	l := newLab(t)
	nb := netboxtest.Serve(t)
	id := l.add("Main", nb.URL, 1)
	// As after a run whose end was lost: it was begun just now, and the NetBox knows nothing of it.
	l.e.tried[id] = try{l.now, l.get(id).Version}
	if n := l.looked(id); n != 0 {
		t.Errorf("%d runs", n)
	}
	l.now = l.now.Add(triedGap)
	if n := l.looked(id); n != 1 {
		t.Errorf("%d runs after a while", n)
	}
	// With other settings it is due at once.
	l.now = l.now.Add(time.Hour)
	if n := l.looked(id); n != 2 {
		t.Errorf("%d runs", n)
	}
}

// hold stands before a NetBox: at the first request it closes asked and answers only after release.
func hold(t *testing.T, nb *netboxtest.NetBox, asked, release chan struct{}) string {
	var once sync.Once
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() {
			close(asked)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		nb.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// slow is a NetBox whose first answer waits until it is let go.
func slow(t *testing.T, l *lab) (id int64, asked, release chan struct{}) {
	nb := netboxtest.Serve(t)
	asked, release = make(chan struct{}), make(chan struct{})
	front := hold(t, nb, asked, release)
	return l.add("Slow", front, 0), asked, release
}

// One NetBox has one run at a time, and one that someone stops is kept as that.
func TestStopARun(t *testing.T) {
	l := newLab(t)
	id, asked, _ := slow(t, l)
	job, err := l.e.Run(context.Background(), id, By{Actor: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	if _, err := l.e.Run(context.Background(), id, By{}); !errors.Is(err, ErrRunning) {
		t.Errorf("a second run: %v", err)
	}
	if err := l.jobs.Cancel(job); err != nil {
		t.Fatal(err)
	}
	l.idle(id)
	n := l.get(id)
	if n.Outcome != model.NetBoxFailed || n.Error != "stopped" || n.LastRun.Actor != "ops" {
		t.Errorf("%+v %+v", n, n.LastRun)
	}
}

// What was read with settings that have changed since is not stored.
func TestChangedWhileItIsRead(t *testing.T) {
	l := newLab(t)
	id, asked, release := slow(t, l)
	job, err := l.e.Run(context.Background(), id, By{})
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	n := l.get(id)
	if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
		f := n.NetBoxFields
		f.Differences = model.NetBoxAdd
		return l.st.UpdateNetBox(context.Background(), tx, id, n.Version, &f)
	}); err != nil {
		t.Fatal(err)
	}
	close(release)
	l.idle(id)
	var devices int
	if err := l.st.Read().QueryRow("SELECT count(*) FROM devices").Scan(&devices); err != nil || devices != 0 {
		t.Errorf("%d devices (%v)", devices, err)
	}
	if n := l.get(id); n.LastRun != nil || n.Outcome != "" {
		t.Errorf("%+v", n)
	}
	for range 100 {
		j, err := l.st.GetJob(context.Background(), l.st.Read(), job)
		if err != nil {
			t.Fatal(err)
		}
		if j.State == "failed" {
			b, _ := json.Marshal(j)
			if !strings.Contains(string(b), "was changed while it was read") {
				t.Errorf("%s", b)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the job did not fail")
}

// Whoever may write to the NetBox chooses where a device is, and with that where its credentials go. An
// admin confirms that for each device, or once for the whole NetBox.
func TestAddressesWaitForAnAdmin(t *testing.T) {
	for name, trusted := range map[string]bool{"each": false, "once": true} {
		t.Run(name, func(t *testing.T) {
			l := newLab(t)
			id := l.add("Main", netboxtest.Serve(t).URL, 1)
			n := l.get(id)
			if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
				f := n.NetBoxFields
				f.TrustAddresses = trusted
				return l.st.UpdateNetBox(context.Background(), tx, id, n.Version, &f)
			}); err != nil {
				t.Fatal(err)
			}
			l.looked(id)
			var devices, waiting int
			var who string
			if err := l.st.Read().QueryRow("SELECT count(*), coalesce(sum(reach_unconfirmed), 0), max(reach_changed_by) FROM devices WHERE host_ip IS NOT NULL").Scan(&devices, &waiting, &who); err != nil || devices == 0 {
				t.Fatalf("%d devices with an address (%v)", devices, err)
			}
			if trusted && waiting != 0 || !trusted && (waiting != devices || who != "NetBox Main") {
				t.Errorf("%d of %d devices wait, changed by %q", waiting, devices, who)
			}
		})
	}
}

// The runs do not pile up.
func TestRunsKept(t *testing.T) {
	l := newLab(t)
	id := l.add("Main", "https://netbox.example.net", 1)
	for i := range 205 {
		if err := l.st.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := l.st.EndNetBoxRun(context.Background(), tx, 1, &model.NetBoxRun{NetBoxID: id, StartedAt: model.Millis(i), FinishedAt: model.Millis(i), Outcome: model.NetBoxDone}, "", true, []byte("{}"))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	list, total, err := l.st.ListNetBoxRuns(context.Background(), l.st.Read(), id, 1, 199)
	if err != nil || total != 200 || list[0].StartedAt != 5 {
		t.Errorf("%d runs, the oldest %+v (%v)", total, list, err)
	}
}

// A NetBox whose proxy sends the token back, in an answer without end, fails as any other: the job has
// its end, and neither it nor the run has the token.
func TestRunThatFailsAtLength(t *testing.T) {
	l := newLab(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"detail": "bad header " + r.Header.Get("Authorization") + strings.Repeat("x", 20<<20)})
	}))
	defer srv.Close()
	id := l.add("Main", srv.URL, 1)
	job, err := l.e.Run(context.Background(), id, By{})
	if err != nil {
		t.Fatal(err)
	}
	l.idle(id)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		j, err := l.st.GetJob(context.Background(), l.st.Read(), job)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(j); j.State == "failed" {
			if len(b) > 2000 || strings.Contains(string(b), netboxtest.Token) || !strings.Contains(string(b), "[hidden]") {
				t.Errorf("a job of %d bytes: %.600s", len(b), b)
			}
			break
		} else if time.Now().After(end) {
			t.Fatalf("the job is %s", j.State)
		}
	}
	if n := l.get(id); n.Error != string(collect.AuthFailed) || strings.Contains(n.Detail, netboxtest.Token) {
		t.Errorf("%s: %.600s", n.Error, n.Detail)
	}
}
