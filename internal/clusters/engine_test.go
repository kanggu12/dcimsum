package clusters

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// bench is an engine with a clock of its own and a Prometheus that answers as the test says.
type bench struct {
	*Engine
	t     *testing.T
	st    *store.Store
	at    time.Time
	asked atomic.Int64
	// answer is the status the Prometheus answers with.
	answer atomic.Int64
	url    string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, st: st, at: time.Now()}
	b.answer.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b.asked.Add(1)
		w.WriteHeader(int(b.answer.Load()))
		fmt.Fprint(w, `{"status":"success","data":{"alerts":[{"labels":{"alertname":"HostDown","instance":"cn001:9100"},"annotations":{},"state":"firing","activeAt":"2026-12-20T16:10:00Z","value":"0"}]}}`)
	}))
	t.Cleanup(srv.Close)
	b.url = srv.URL
	b.Engine = New(Options{Store: st, Vault: v, Log: storetest.Log(t), ThisHost: true})
	b.now = func() time.Time { return b.at }
	return b
}

// write changes the store.
func (b *bench) write(do func(tx *sql.Tx) error) {
	b.t.Helper()
	if err := b.st.Write(context.Background(), do); err != nil {
		b.t.Fatal(err)
	}
}

// add stores a cluster at the test's own Prometheus.
func (b *bench) add(name string, enabled bool) int64 {
	b.t.Helper()
	var id int64
	b.write(func(tx *sql.Tx) (err error) {
		id, err = b.st.CreateCluster(context.Background(), tx, &model.ClusterFields{Name: name, Kind: "prometheus", URL: b.url, Enabled: enabled, Issues: true})
		return err
	})
	return id
}

// after looks once that much later, waits for the readings it starts, and gives how often the
// Prometheus was asked.
func (b *bench) after(d time.Duration) int64 {
	b.t.Helper()
	b.at = b.at.Add(d)
	before := b.asked.Load()
	if err := b.look(context.Background()); err != nil {
		b.t.Fatal(err)
	}
	b.wg.Wait()
	return b.asked.Load() - before
}

func (b *bench) get(id int64) *model.Cluster {
	b.t.Helper()
	c, err := b.st.GetCluster(context.Background(), b.st.Read(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	return c
}

// A cluster is read once a minute, at once when it is added or changed, and not while it is off.
func TestEveryMinute(t *testing.T) {
	b := newBench(t)
	id, off := b.add("a", true), b.add("off", false)
	if n := b.after(0); n != 1 {
		t.Fatalf("asked %d times when it was added", n)
	}
	if n := b.after(30 * time.Second); n != 0 {
		t.Errorf("asked %d times half a minute later", n)
	}
	if n := b.after(31 * time.Second); n != 1 {
		t.Errorf("asked %d times a minute later", n)
	}
	b.write(func(tx *sql.Tx) error {
		c := b.get(id)
		c.Description = "changed"
		_, err := b.st.UpdateCluster(context.Background(), tx, id, c.Version, &c.ClusterFields)
		return err
	})
	if n := b.after(time.Second); n != 1 {
		t.Errorf("asked %d times after a change", n)
	}
	if c := b.get(id); c.Nodes.Firing != 1 || c.Error != "" || c.AnsweredAt == nil {
		t.Errorf("%+v", c)
	}
	if c := b.get(off); c.AskedAt != nil {
		t.Errorf("one that is off was read: %+v", c)
	}
	// By hand it is.
	if err := b.ReadNow(context.Background(), off); err != nil || b.get(off).Nodes.Firing != 1 {
		t.Errorf("%v %+v", err, b.get(off))
	}
}

// One that does not answer keeps what it said, and says why. Refused sign-ins are not repeated every
// minute, as that locks accounts.
func TestFailures(t *testing.T) {
	b := newBench(t)
	id := b.add("a", true)
	b.after(0)
	answered := *b.get(id).AnsweredAt
	b.answer.Store(http.StatusBadGateway)
	if n := b.after(time.Minute); n == 0 {
		t.Fatal("not asked")
	}
	if c := b.get(id); c.Error != "protocol" || !strings.Contains(c.Detail, "502") || c.Nodes.Firing != 1 || *c.AnsweredAt != answered {
		t.Errorf("%+v", c)
	}
	b.answer.Store(http.StatusUnauthorized)
	for range refusals {
		if n := b.after(time.Minute); n == 0 {
			t.Fatal("not asked again after a refusal")
		}
	}
	if c := b.get(id); c.Error != "auth" {
		t.Errorf("%+v", c)
	}
	if n := b.after(5 * time.Minute); n != 0 {
		t.Errorf("a refused sign-in was tried %d times more within the wait", n)
	}
	b.answer.Store(http.StatusOK)
	if n := b.after(11 * time.Minute); n != 1 {
		t.Errorf("asked %d times after the wait", n)
	}
	if c := b.get(id); c.Error != "" || c.Detail != "" {
		t.Errorf("%+v", c)
	}
}

// Stopping cuts a reading off, and stores nothing of it.
func TestStopCutsOff(t *testing.T) {
	b := newBench(t)
	held := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(held)
		<-r.Context().Done()
	}))
	defer slow.Close()
	b.url = slow.URL
	id := b.add("slow", true)
	b.Start(context.Background())
	<-held
	b.Stop()
	if c := b.get(id); c.Error != "" || c.AskedAt != nil {
		t.Errorf("%+v", c)
	}
}

// The commands that the page gives to copy make what the install guide says: the rights that
// scripts/clustertest.sh tries against a real Kubernetes are those of the guide.
func TestReaderCommands(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	guide := regexp.MustCompile("(?s)# dcimsum-reader.yaml\n(.*?)```").FindStringSubmatch(read("docs/connections.md"))
	page := regexp.MustCompile("(?s)const manifest = `(.*?)`;").FindStringSubmatch(read("web/src/pages/clusters/reader.ts"))
	if guide == nil || page == nil || guide[1] != page[1] {
		t.Errorf("the guide has\n%v\nand the page\n%v", guide, page)
	}
}
