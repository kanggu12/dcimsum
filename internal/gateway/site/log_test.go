package site

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// logAt opens the log of a folder, and says what goes wrong with it.
func logAt(t *testing.T, dir string) *keptLog {
	t.Helper()
	l, err := openLog(dir, storetest.Log(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.close)
	return l
}

// put keeps a reading of a device, of a moment.
func put(t *testing.T, l *keptLog, dev int64, at time.Time) {
	t.Helper()
	if err := l.add(collect.Kept{Side: collect.Side{Device: dev, Source: collect.SourceSNMP}, Run: "snmp", From: at.UnixMilli(), TookMS: 5,
		Result: &collect.Result{Facts: map[string]any{"pdu.power_watts": 120.5, "os.hostname": strings.Repeat("x", 100)}, Raw: []byte("never kept")}}); err != nil {
		t.Fatal(err)
	}
}

// numbers are those of the readings there are, in the order they are handed over in.
func numbers(l *keptLog) []int64 {
	list, _ := l.list()
	var out []int64
	for _, e := range list {
		out = append(out, e.N)
	}
	return out
}

// What was kept is there after a start, byte for byte, with the numbers going on; and what was handed over is gone with
// its files.
func TestLogKeeps(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gateway")
	l := logAt(t, dir)
	now := time.Now()
	for _, dev := range []int64{7, 3, 7, 3} {
		put(t, l, dev, now)
	}
	if got := numbers(l); !slices.Equal(got, []int64{2, 4, 1, 3}) {
		t.Errorf("not those of a device together, the oldest first: %v", got)
	}
	list, sides := l.list()
	if len(sides) != 2 || sides[0].Device != 3 || sides[0].Count != 2 || sides[1].Count != 2 {
		t.Errorf("%+v", sides)
	}
	want, err := l.frame(list[0])
	if err != nil {
		t.Fatal(err)
	}
	b, err := gateway.ReadFrame(bytes.NewReader(want))
	if err != nil || len(b) == 0 {
		t.Fatal(err)
	}
	stream := l.stream
	if _, err := openLog(dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "another gateway") {
		t.Errorf("two gateways write into one folder: %v", err)
	}
	l.close()

	l = logAt(t, dir)
	if l.stream != stream || l.next != 5 {
		t.Errorf("stream %s and then %s, next %d", stream, l.stream, l.next)
	}
	list, _ = l.list()
	if got, err := l.frame(list[0]); err != nil || !bytes.Equal(got, want) {
		t.Errorf("another reading than was kept: %v", err)
	}
	put(t, l, 3, now)
	// Since when is worked out from how long the machine is up, and may be off by the moment between the two clocks.
	if s := l.state(); s.Waiting != 5 || time.UnixMilli(s.WaitingFrom).Sub(now).Abs() > 100*time.Millisecond {
		t.Errorf("%+v, and not since %d", s, now.UnixMilli())
	}
	for _, f := range files(t, dir) {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("never kept")) {
			t.Error("the raw output is in the log")
		}
		if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
			t.Errorf("%s can be read by others: %s", f, st.Mode())
		}
	}
	l.done([]int64{1, 2, 3, 4, 5, 99})
	if len(files(t, dir)) != 0 || l.state().Waiting != 0 {
		t.Errorf("%v are left with nothing in them", files(t, dir))
	}
	l.close()
	// The numbers begin anew, and so does the name they are known under.
	if l = logAt(t, dir); l.stream == stream {
		t.Error("the numbers begin anew under the same name")
	}
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	list, err := filepath.Glob(filepath.Join(dir, "kept-*"))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// A number is never used twice under one name, also when the files that had the last ones are gone before a start.
func TestLogNumbersGoOn(t *testing.T) {
	dir := t.TempDir()
	l := logAt(t, dir)
	l.each = 600
	for dev := range int64(6) {
		put(t, l, dev, time.Now())
	}
	if n := len(files(t, dir)); n < 3 {
		t.Fatalf("%d files", n)
	}
	stream := l.stream
	// The one of the first device cannot be stored yet.
	l.done([]int64{2, 3, 4, 5, 6})
	l.close()
	l = logAt(t, dir)
	if l.stream != stream || l.next != 7 {
		t.Errorf("the next number is %d (the same name: %v)", l.next, l.stream == stream)
	}
	put(t, l, 1, time.Now())
	if got := numbers(l); !slices.Contains(got, 7) {
		t.Errorf("%v", got)
	}
	l.done([]int64{1, 2, 7})
	if len(files(t, dir)) != 0 {
		t.Errorf("%v are left", files(t, dir))
	}
}

// A power cut in the middle of a line costs that reading and none before it.
func TestLogCutOff(t *testing.T) {
	dir := t.TempDir()
	l := logAt(t, dir)
	for range 3 {
		put(t, l, 1, time.Now())
	}
	l.close()
	f := files(t, dir)[0]
	st, _ := os.Stat(f)
	if err := os.Truncate(f, st.Size()-10); err != nil {
		t.Fatal(err)
	}
	l = logAt(t, dir)
	if got := numbers(l); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("%v", got)
	}
	put(t, l, 1, time.Now())
	l.close()
	l = logAt(t, dir)
	list, _ := l.list()
	if len(list) != 3 {
		t.Fatalf("%v", numbers(l))
	}
	for _, e := range list {
		b, err := l.frame(e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gateway.ReadFrame(bytes.NewReader(b)); err != nil {
			t.Error(err)
		}
	}
	// A file that is no log at all is empty, and one of another name is left alone.
	l.close()
	other := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files(t, dir)[0], bytes.Repeat([]byte{0xff}, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	l = logAt(t, dir)
	if len(numbers(l)) != 0 {
		t.Error("there are readings in a file that has none")
	}
	put(t, l, 1, time.Now())
	if b, _ := os.ReadFile(other); string(b) != "mine" {
		t.Error("a file that is not the log's was changed")
	}
}

// The oldest go when there are too many or they are too old, with their files.
func TestLogLimits(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		var said bytes.Buffer
		l, err := openLog(dir, slog.New(slog.NewTextHandler(&said, nil)))
		if err != nil {
			t.Fatal(err)
		}
		l.each, l.most = 2000, 10000
		start, up := time.Now(), uptime()
		l.now, l.up = func() time.Time { return start }, func() gateway.Uptime { return up }
		for range 100 {
			put(t, l, 1, start)
		}
		got := numbers(l)
		if len(got) < 10 || len(got) > 60 || got[len(got)-1] != 100 || !slices.IsSorted(got) {
			t.Errorf("%q: %v", dir, got)
		}
		total := int64(0)
		for _, f := range l.files {
			total += f.size
		}
		if total > l.most {
			t.Errorf("%d bytes", total)
		}
		if n := strings.Count(said.String(), "no more room"); n != 1 {
			t.Errorf("said %d times", n)
		}
		put(t, l, 1, start.Add(23*time.Hour))
		// By the time that has passed, whatever the clock says by now.
		later := up
		later.Up += (25 * time.Hour).Milliseconds()
		l.up = func() gateway.Uptime { return later }
		if s := l.state(); s.Waiting != 1 {
			t.Errorf("%d are left of a day before", s.Waiting)
		}
		if dir != "" && len(files(t, dir)) != 1 {
			t.Errorf("%v", files(t, dir))
		}
		l.close()
	}
}

// Without a folder it can write to, a gateway starts and says so rather than losing its readings later.
func TestLogFolder(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openLog(filepath.Join(f, "gateway"), slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a log in a folder that cannot be made")
	}
}

// On a full disk the newest readings are kept and the oldest go, and what there is no more to let go of for is in memory;
// it is said once, and with room again they are on the disk again.
func TestLogOnAFullDisk(t *testing.T) {
	if os.Getenv("DCIMSUM_THROWAWAY") == "" {
		t.Skip("fills a disk, that of a throwaway container")
	}
	at, err := os.MkdirTemp("/dev/shm", "full")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(at)
	var said bytes.Buffer
	l, err := openLog(filepath.Join(at, "gateway"), slog.New(slog.NewTextHandler(&said, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	l.each = 64 << 10
	noise := make([]byte, 5000)
	keep := func(n int) {
		t.Helper()
		for range n {
			rand.Read(noise)
			if err := l.add(collect.Kept{Side: collect.Side{Device: 1, Source: collect.SourceSNMP}, Run: "snmp", From: time.Now().UnixMilli(), Result: &collect.Result{Facts: map[string]any{"os.name": hex.EncodeToString(noise)}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	keep(40)
	ballast, err := os.Create(filepath.Join(at, "ballast"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(ballast, zeros{}); err == nil {
		t.Fatal("the disk has no end")
	}
	ballast.Close()
	keep(100)
	got := numbers(l)
	if got[len(got)-1] != 140 || !slices.IsSorted(got) || len(got) < 20 {
		t.Errorf("%d are there, up to %d", len(got), got[len(got)-1])
	}
	for i, n := range got {
		if n != got[0]+int64(i) {
			t.Fatalf("one in the middle is gone: %v", got)
		}
	}
	list, _ := l.list()
	for _, e := range list {
		if b, err := l.frame(e); err != nil || len(b) == 0 {
			t.Errorf("reading %d: %v", e.N, err)
		}
	}
	if n := strings.Count(said.String(), "level="); n != 1 {
		t.Errorf("said %d times:\n%s", n, said.String())
	}
	if err := os.Remove(ballast.Name()); err != nil {
		t.Fatal(err)
	}
	keep(30)
	if last := l.files[len(l.files)-1]; last.f == nil {
		t.Error("it is still in memory with room on the disk")
	}
}

// zeros has no end.
type zeros struct{}

func (zeros) Read(b []byte) (int, error) { return len(b), nil }
