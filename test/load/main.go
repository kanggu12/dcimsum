// Command load puts a dcimsum server under the loads a busy or hostile network brings, and
// prints what it measured: the answers, how long they took, and the server's memory. It sets the
// server up when it is new. scripts/load.sh runs it in a throwaway container beside a server.
//
//	load -url http://127.0.0.1:8740 -data DIR -pid PID [scenario...]
//
// Scenarios: logins, events, writes, body, slow; with none, it runs these. And two that need the
// script around it: full fills the disk of the data folder and empties it again, and crash kills
// the server in the middle of writes, for aftercrash to check once it is started again.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	base = flag.String("url", "http://127.0.0.1:8740", "the server")
	data = flag.String("data", "", "the server's data folder, for the setup code")
	pid  = flag.Int("pid", 0, "the server's process, for its memory")
	n    = flag.Int("n", 0, "how many at once, in place of each scenario's own number")
)

func main() {
	flag.Parse()
	admin, err := signIn()
	if err != nil {
		fail(err)
	}
	all := map[string]func(*client){"logins": logins, "events": eventStreams, "writes": writes, "body": bigBody, "slow": slowHeaders,
		"full": fullDisk, "crash": crash, "aftercrash": afterCrash}
	order := []string{"logins", "events", "writes", "body", "slow"}
	run := flag.Args()
	if len(run) == 0 {
		run = order
	}
	for _, name := range run {
		f, ok := all[name]
		if !ok {
			fail(fmt.Errorf("no scenario %q", name))
		}
		fmt.Printf("== %s\n", name)
		f(admin)
		if name == "crash" {
			continue
		}
		if !alive() {
			fmt.Println("SERVER GONE")
			os.Exit(1)
		}
	}
	if failed {
		os.Exit(1)
	}
}

// failed is set by a scenario whose answers were not the ones it needs.
var failed bool

func fail(err error) {
	fmt.Fprintln(os.Stderr, "load:", err)
	os.Exit(1)
}

func many(def int) int {
	if *n > 0 {
		return *n
	}
	return def
}

// client is a signed-in browser: its cookie and its CSRF value.
type client struct {
	http *http.Client
	csrf string
}

func (c *client) do(method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, *base+"/api/v1"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, err
}

func newClient() *client {
	jar, _ := cookiejar.New(nil)
	return &client{http: &http.Client{Jar: jar, Timeout: 2 * time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}}
}

// signIn sets the server up when it is new, with the setup code from its data folder, and
// signs in as its admin.
func signIn() (*client, error) {
	c := newClient()
	for range 100 {
		if alive() {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	code, err := os.ReadFile(filepath.Join(*data, "setup-code"))
	if err == nil {
		st, b, err := c.do("POST", "/setup/admin", map[string]any{"code": strings.TrimSpace(string(code)), "username": "admin", "password": "load test password"})
		if err != nil || st != 200 {
			return nil, fmt.Errorf("setup: %d %s %v", st, b, err)
		}
		var me struct{ CSRF string }
		json.Unmarshal(b, &me)
		c.csrf = me.CSRF
		c.do("PUT", "/setup/install", map[string]any{"name": "Load", "timezone": "UTC"})
		if st, b, err := c.do("POST", "/setup/finish", map[string]any{"start": "empty"}); err != nil || st != 200 {
			return nil, fmt.Errorf("setup finish: %d %s %v", st, b, err)
		}
		return c, nil
	}
	st, b, err := c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "load test password"})
	if err != nil || st != 200 {
		return nil, fmt.Errorf("sign in: %d %s %v", st, b, err)
	}
	var me struct{ CSRF string }
	json.Unmarshal(b, &me)
	c.csrf = me.CSRF
	return c, nil
}

// alive is whether the server answers /info within a second.
func alive() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", *base+"/api/v1/info", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// memory reads the server's resident memory in MiB, and how many files it has open.
func memory() (rss float64, fds int) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", *pid))
	if err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "VmRSS:"); ok {
				kb, _ := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")))
				rss = float64(kb) / 1024
			}
		}
	}
	ents, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", *pid))
	return rss, len(ents)
}

// watch samples the server's memory and the time /info takes until stop is closed, and
// reports the peaks.
func watch(stop <-chan struct{}) func() string {
	var mu sync.Mutex
	peak, peakFD := 0.0, 0
	var info []time.Duration
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(20 * time.Millisecond)
		defer t.Stop()
		probe := time.NewTicker(250 * time.Millisecond)
		defer probe.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				r, f := memory()
				mu.Lock()
				peak, peakFD = max(peak, r), max(peakFD, f)
				mu.Unlock()
			case <-probe.C:
				go func() {
					start := time.Now()
					ok := alive()
					d := time.Since(start)
					if !ok {
						d = time.Hour
					}
					mu.Lock()
					info = append(info, d)
					mu.Unlock()
				}()
			}
		}
	}()
	return func() string {
		<-done
		mu.Lock()
		defer mu.Unlock()
		return fmt.Sprintf("server peak %.0f MiB, %d open files; /info while it ran: %s", peak, peakFD, spread(info))
	}
}

// spread is the median, 99th percentile and slowest of times, with an hour standing for no
// answer.
func spread(ds []time.Duration) string {
	if len(ds) == 0 {
		return "none"
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	gone := 0
	for _, d := range s {
		if d == time.Hour {
			gone++
		}
	}
	q := func(p float64) string {
		d := s[min(len(s)-1, int(p*float64(len(s))))]
		if d == time.Hour {
			return "none"
		}
		return d.Round(time.Millisecond).String()
	}
	return fmt.Sprintf("p50 %s p99 %s max %s, %d of %d unanswered", q(.5), q(.99), q(1), gone, len(s))
}

// tally counts answers by status, and errors by kind.
type tally struct {
	mu    sync.Mutex
	codes map[string]int
	times []time.Duration
}

func (t *tally) add(code int, err error, d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.codes == nil {
		t.codes = map[string]int{}
	}
	k := strconv.Itoa(code)
	if err != nil {
		k = "error"
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			k = "timeout"
		}
	}
	t.codes[k]++
	t.times = append(t.times, d)
}

func (t *tally) String() string {
	keys := make([]string, 0, len(t.codes))
	for k := range t.codes {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s x%d ", k, t.codes[k])
	}
	return b.String() + "; took " + spread(t.times)
}

// logins: many sign-ins at once with names that do not exist, from one address, as a
// password-guessing script or a flood would send them.
func logins(*client) {
	k := many(300)
	stop := make(chan struct{})
	report := watch(stop)
	var t tally
	var wg sync.WaitGroup
	start := time.Now()
	for i := range k {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := newClient()
			s := time.Now()
			st, _, err := c.do("POST", "/auth/login", map[string]any{"username": fmt.Sprintf("nobody%d", i), "password": "not a password"})
			t.add(st, err, time.Since(s))
		}()
	}
	wg.Wait()
	close(stop)
	fmt.Printf("%d sign-ins at once in %s: %s\n%s\n", k, time.Since(start).Round(time.Millisecond), &t, report())
	if t.codes["401"]+t.codes["503"] != k {
		fmt.Println("FAILED: a sign-in was neither checked nor turned away")
		failed = true
	}
}

// tabs is how many pages each person has open in eventStreams: far more than people have, and fewer
// than the server lets one person have.
const tabs = 50

// people adds and signs in as many viewers as it takes to open k pages.
func people(admin *client, k int) []*client {
	var out []*client
	for i := range (k + tabs - 1) / tabs {
		who := map[string]any{"username": fmt.Sprintf("viewer-%d-%d", time.Now().UnixNano(), i), "password": "load test password", "role": "viewer"}
		if st, b, err := admin.do("POST", "/users", who); err != nil || st != 201 {
			fail(fmt.Errorf("adding a viewer: %d %s %v", st, b, err))
		}
		c := newClient()
		delete(who, "role")
		if st, b, err := c.do("POST", "/auth/login", who); err != nil || st != 200 {
			fail(fmt.Errorf("signing a viewer in: %d %s %v", st, b, err))
		}
		// A stream lasts as long as the scenario; the time out of the other requests would end it.
		c.http.Timeout = 0
		out = append(out, c)
	}
	return out
}

// eventStreams: many pages open at once, those of a site with many people, each listening to the
// event stream while changes are made; every page should hear every change. With -n over what the
// server takes, the rest are refused and the others still hear everything.
func eventStreams(admin *client) {
	k := many(1000)
	viewers := people(admin, k)
	const changes = 20
	stop := make(chan struct{})
	report := watch(stop)
	var heard atomic.Int64
	var opened atomic.Int64
	var refused tally
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := range k {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequestWithContext(ctx, "GET", *base+"/api/v1/events", nil)
			res, err := viewers[i/tabs].http.Do(req)
			if err != nil {
				refused.add(0, err, 0)
				return
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				refused.add(res.StatusCode, nil, 0)
				return
			}
			opened.Add(1)
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "data:") && strings.Contains(sc.Text(), `"site"`) {
					heard.Add(1)
				}
			}
		}()
	}
	for i := 0; i < 100 && opened.Load() < int64(k); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	var writes tally
	for i := range changes {
		s := time.Now()
		st, _, err := admin.do("POST", "/sites", map[string]any{"name": fmt.Sprintf("Events %d %d", time.Now().UnixNano(), i)})
		writes.add(st, err, time.Since(s))
	}
	time.Sleep(2 * time.Second)
	cancel()
	wg.Wait()
	close(stop)
	fmt.Printf("%d streams asked, %d open (%v); %d changes (%v); heard %d of %d\n%s\n",
		k, opened.Load(), &refused, changes, &writes, heard.Load(), opened.Load()*changes, report())
	if heard.Load() != opened.Load()*changes {
		fmt.Println("FAILED: a page missed a change")
		failed = true
	}
	if *n == 0 && opened.Load() != int64(k) {
		fmt.Println("FAILED: a page of a site this size was not let listen")
		failed = true
	}
}

// writes: many writers at once, each making devices, as an import script per rack would.
func writes(admin *client) {
	k := many(64)
	const each = 25
	stop := make(chan struct{})
	report := watch(stop)
	var t tally
	var wg sync.WaitGroup
	start := time.Now()
	for w := range k {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				s := time.Now()
				st, _, err := admin.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("load-%d-%d-%d", start.UnixNano(), w, i), "kind": "server"})
				t.add(st, err, time.Since(s))
			}
		}()
	}
	wg.Wait()
	close(stop)
	d := time.Since(start)
	fmt.Printf("%d writers x %d devices in %s (%.0f a second): %s\n%s\n", k, each, d.Round(time.Millisecond), float64(k*each)/d.Seconds(), &t, report())
	if t.codes["201"] != k*each {
		fmt.Println("FAILED: not every device was made")
		failed = true
	}
}

// bigBody: requests with bodies far over any limit, at once.
func bigBody(admin *client) {
	k := many(20)
	body := bytes.Repeat([]byte("x"), 64<<20)
	stop := make(chan struct{})
	report := watch(stop)
	var t tally
	var wg sync.WaitGroup
	for range k {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", *base+"/api/v1/sites", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", admin.csrf)
			s := time.Now()
			res, err := admin.http.Do(req)
			st := 0
			if err == nil {
				st = res.StatusCode
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			t.add(st, err, time.Since(s))
		}()
	}
	wg.Wait()
	close(stop)
	fmt.Printf("%d bodies of 64 MiB at once: %s\n%s\n", k, &t, report())
	if t.codes["413"] != k {
		fmt.Println("FAILED: a body over the limit was not refused as too large")
		failed = true
	}
}

// slowHeaders: connections that send their headers a byte at a time and never finish, as a
// slowloris attack does, while pages go on working.
func slowHeaders(*client) {
	k := many(500)
	u, _ := url.Parse(*base)
	stop := make(chan struct{})
	report := watch(stop)
	var held atomic.Int64
	var wg sync.WaitGroup
	for range k {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.Dial("tcp", u.Host)
			if err != nil {
				return
			}
			defer conn.Close()
			held.Add(1)
			conn.Write([]byte("GET /api/v1/info HTTP/1.1\r\nHost: x\r\n"))
			for range 15 {
				time.Sleep(time.Second)
				if _, err := conn.Write([]byte("X: y\r\n")); err != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	fmt.Printf("%d slow connections opened: %d\n%s\n", k, held.Load(), report())
}

// health is the status of /health.
func health() int {
	res, err := http.Get(*base + "/api/v1/health")
	if err != nil {
		return 0
	}
	res.Body.Close()
	return res.StatusCode
}

// fullDisk fills the disk the data folder is on, checks that writes are refused with a clear
// answer while reads and the server go on, then frees the space and checks that writes work
// again without a restart.
func fullDisk(admin *client) {
	filler := filepath.Join(*data, "filler")
	f, err := os.Create(filler)
	if err != nil {
		fail(err)
	}
	chunk := bytes.Repeat([]byte{1}, 1<<20)
	for {
		if _, err := f.Write(chunk); err != nil {
			break
		}
	}
	// The last bytes: whatever a smaller write still finds.
	for {
		if _, err := f.Write(chunk[:4096]); err != nil {
			break
		}
	}
	f.Close()
	// The database may still have room inside its own files (free pages, a journal it reuses):
	// writes go on until that is used up, and the first one refused must say why.
	made, first, answer := 0, 0, ""
	for i := range 20000 {
		st, b, err := admin.do("POST", "/sites", map[string]any{"name": fmt.Sprintf("Full %d %d", time.Now().UnixNano(), i)})
		if err != nil || st != 201 {
			first, answer = st, string(b)
			break
		}
		made++
	}
	time.Sleep(1100 * time.Millisecond)
	stRead, _, _ := admin.do("GET", "/sites", nil)
	h := health()
	fmt.Printf("disk full: %d writes went into room the database still had, then %d\n  answer %s\n  read %d, health %d\n", made, first, strings.TrimSpace(answer), stRead, h)
	if first != 507 || stRead != 200 || h != 503 {
		fmt.Println("FAILED: with the disk full, a write was not refused as such, a read failed or health did not say so")
		failed = true
	}
	os.Remove(filler)
	time.Sleep(1100 * time.Millisecond)
	st, b, err := admin.do("POST", "/sites", map[string]any{"name": fmt.Sprintf("After full %d", time.Now().UnixNano())})
	h = health()
	fmt.Printf("space again: write %d %v, health %d\n", st, err, h)
	if st != 201 || h != 200 {
		fmt.Printf("FAILED: writes did not come back once there was space: %s\n", b)
		failed = true
	}
}

// crash kills the server with SIGKILL while writers are making devices, and leaves in the data
// folder how many devices it was told were made.
func crash(admin *client) {
	var made atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	start := time.Now().UnixNano()
	for w := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ctx.Err() == nil; i++ {
				st, _, err := admin.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("crash-%d-%d-%d", start, w, i), "kind": "server"})
				if err != nil {
					return
				}
				if st == 201 {
					made.Add(1)
				}
			}
		}()
	}
	time.Sleep(700 * time.Millisecond)
	p, _ := os.FindProcess(*pid)
	p.Signal(os.Kill)
	cancel()
	wg.Wait()
	fmt.Printf("killed the server after %d devices were made\n", made.Load())
	os.WriteFile(filepath.Join(*data, "..", "crash-made"), []byte(strconv.FormatInt(made.Load(), 10)), 0o600)
}

// afterCrash checks the server that was started again after crash: it takes writes, and every
// device it said it made is there.
func afterCrash(admin *client) {
	b, err := os.ReadFile(filepath.Join(*data, "..", "crash-made"))
	if err != nil {
		fail(err)
	}
	want, _ := strconv.Atoi(string(b))
	st, body, err := admin.do("GET", "/devices?q=crash-&limit=1", nil)
	var list struct{ Total int }
	json.Unmarshal(body, &list)
	h := health()
	fmt.Printf("after the restart: health %d, %d crash devices kept (%d were confirmed), list %d %v\n", h, list.Total, want, st, err)
	if h != 200 || st != 200 || list.Total < want {
		fmt.Println("FAILED: a confirmed device was lost, or the server does not work after the crash")
		failed = true
	}
}
