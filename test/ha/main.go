// Command ha works on several dcimsum servers at once while scripts/ha.sh ends some of them, or
// servers of their database, and says for how long anything was in the way and whether anything was
// lost. It stands where people and a load balancer would: a request goes to a server, and to the next
// when that one does not answer.
//
//	ha run -servers http://a:8740,http://b:8740 -code CODE   sets it up and works until it is told to end
//	ha leader                                                the name of the server that leads
//	ha mark TEXT                                             notes what is done now, and what came before is told
//	ha end                                                   ends it: what was stored is held against what was confirmed
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const control = "127.0.0.1:7070"

func main() {
	if len(os.Args) < 2 {
		fail(errors.New("say run, leader, mark or end"))
	}
	switch os.Args[1] {
	case "mark", "end", "leader":
		res, err := http.Post("http://"+control+"/"+os.Args[1], "text/plain", strings.NewReader(strings.Join(os.Args[2:], " ")))
		if err != nil {
			fail(err)
		}
		defer res.Body.Close()
		io.Copy(os.Stdout, res.Body)
		if res.StatusCode != 200 {
			os.Exit(1)
		}
	case "run":
		fs := flag.NewFlagSet("run", flag.ExitOnError)
		servers := fs.String("servers", "", "the servers, with commas")
		code := fs.String("code", "", "the setup code")
		fs.Parse(os.Args[2:])
		if err := run(strings.Split(*servers, ","), *code); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ha:", err)
	os.Exit(1)
}

// person is someone signed in, whose requests go to one server after the other until one answers.
type person struct {
	servers []string
	c       *http.Client
	csrf    string
	// cookie is the session, which a browser would send to any of them as they have one name.
	cookie string
	// at is the server that answered last, which is asked first.
	at int
}

func newPerson(servers []string, at int) *person {
	return &person{servers: servers, at: at, c: &http.Client{Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: time.Second}).DialContext, MaxIdleConnsPerHost: 2,
		// A server that is gone in the middle of an answer is given up as a load balancer gives it up.
		ResponseHeaderTimeout: 4 * time.Second,
	}}}
}

// patient is one who waits longer, for what takes its time.
func patient(p *person) *person {
	q := newPerson(p.servers, p.at)
	q.c.Transport.(*http.Transport).ResponseHeaderTimeout = time.Minute
	q.csrf, q.cookie = p.csrf, p.cookie
	return q
}

// refused is an answer that says no, and not that the server cannot.
type refused struct {
	status int
	body   string
}

func (r *refused) Error() string { return fmt.Sprintf("%d %.200s", r.status, r.body) }

// once asks one server.
func (p *person) once(server, method, path string, body, into any) error {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, server+"/api/v1"+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("Cookie", p.cookie)
	res, err := p.c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	for _, c := range res.Cookies() {
		p.cookie = c.Name + "=" + c.Value
	}
	text, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode >= 500:
		return fmt.Errorf("%s: %d %.200s", server, res.StatusCode, text)
	case res.StatusCode >= 400:
		return &refused{res.StatusCode, string(text)}
	}
	if into != nil {
		return json.Unmarshal(text, into)
	}
	return nil
}

// do asks one server after the other, each once.
func (p *person) do(method, path string, body, into any) (server string, err error) {
	for i := range p.servers {
		at := (p.at + i) % len(p.servers)
		err = p.once(p.servers[at], method, path, body, into)
		if err == nil || errors.As(err, new(*refused)) {
			p.at = at
			return p.servers[at], err
		}
	}
	return "", err
}

// settings changes settings, from the version they have.
func (p *person) settings(values map[string]any) (string, error) {
	req, _ := http.NewRequest("GET", p.servers[p.at]+"/api/v1/settings", nil)
	req.Header.Set("Cookie", p.cookie)
	res, err := p.c.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	b, _ := json.Marshal(map[string]any{"values": values})
	if req, err = http.NewRequest("PUT", p.servers[p.at]+"/api/v1/settings", bytes.NewReader(b)); err != nil {
		return "", err
	}
	req.Header.Set("Cookie", p.cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("If-Match", res.Header.Get("ETag"))
	if res, err = p.c.Do(req); err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		text, _ := io.ReadAll(res.Body)
		return "", fmt.Errorf("the settings: %d %.200s", res.StatusCode, text)
	}
	return "", nil
}

// gap is how long something that is done again and again was not possible.
type gap struct {
	name string
	mu   sync.Mutex
	last time.Time
	// worst is the longest time between two that worked since the last mark, and why what the last
	// one that did not work said.
	worst time.Duration
	why   string
	n     int
}

func (g *gap) worked() {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if d := now.Sub(g.last); !g.last.IsZero() && d > g.worst {
		g.worst = d
	}
	g.last = now
	g.n++
}

func (g *gap) failed(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.why = err.Error()
}

// tell gives the worst since the last mark and begins again.
func (g *gap) tell() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	worst := g.worst
	if g.last.IsZero() {
		return fmt.Sprintf("  %-34s never worked  last said: %s", g.name, g.why)
	}
	if d := time.Since(g.last); d > worst {
		worst = d
	}
	s := fmt.Sprintf("  %-34s %6.1f s  (%d done)", g.name, worst.Seconds(), g.n)
	if g.why != "" && worst > time.Second {
		s += "  last said: " + g.why
	}
	g.worst, g.why, g.n = 0, "", 0
	return s
}

type id struct{ ID int64 }

func run(servers []string, code string) error {
	boss := newPerson(servers, 0)
	var me struct{ CSRF string }
	if _, err := boss.do("POST", "/setup/admin", map[string]any{"code": code, "username": "admin", "password": "correct horse battery"}, &me); err != nil {
		return fmt.Errorf("the first admin: %w", err)
	}
	boss.csrf = me.CSRF
	for _, s := range []struct {
		method, path string
		body         any
	}{{"PUT", "/setup/install", map[string]any{"name": "HA", "timezone": "UTC"}}, {"POST", "/setup/finish", map[string]any{"start": "example"}}} {
		if _, err := patient(boss).do(s.method, s.path, s.body, nil); err != nil {
			return fmt.Errorf("%s: %w", s.path, err)
		}
	}
	// Read every minute, so that somewhere a machine is read every second or two.
	if _, err := boss.settings(map[string]any{"collect.ssh_status_interval_min": 1, "collect.bmc_status_interval_min": 1}); err != nil {
		return err
	}
	var site, room, rack id
	if _, err := boss.do("POST", "/sites", map[string]any{"name": "HA"}, &site); err != nil {
		return err
	}
	if _, err := boss.do("POST", "/rooms", map[string]any{"site_id": site.ID, "name": "Hall", "width_mm": 20000, "depth_mm": 20000}, &room); err != nil {
		return err
	}
	if _, err := boss.do("POST", "/racks", map[string]any{"room_id": room.ID, "name": "R1", "x_mm": 1200, "y_mm": 1200, "width_mm": 600, "depth_mm": 1200, "height_u": 60, "status": "active"}, &rack); err != nil {
		return err
	}
	people := make([]*person, 3)
	for i := range people {
		p := newPerson(servers, i%len(servers))
		if _, err := p.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}, &me); err != nil {
			return fmt.Errorf("signing in: %w", err)
		}
		p.csrf = me.CSRF
		people[i] = p
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var work sync.WaitGroup
	var mu sync.Mutex
	confirmed := map[string]bool{}
	writes, reads, leads, collects := &gap{name: "storing a change"}, &gap{name: "opening the list of devices"}, &gap{name: "a page that only the leader answers"}, &gap{name: "a device read on the schedule"}
	loop := func(every time.Duration, fn func()) {
		work.Add(1)
		go func() {
			defer work.Done()
			for ctx.Err() == nil {
				fn()
				time.Sleep(every)
			}
		}()
	}
	// One name each that nobody else gives: what was confirmed has to be there at the end.
	var n atomic.Int64
	for i, p := range people {
		loop(50*time.Millisecond, func() {
			name := fmt.Sprintf("ha-%d-%06d", i, n.Add(1))
			_, err := p.do("POST", "/devices", newDevice(name, nil, 0), nil)
			var no *refused
			switch {
			case err == nil:
				writes.worked()
				mu.Lock()
				confirmed[name] = true
				mu.Unlock()
			case errors.As(err, &no) && strings.Contains(no.body, "taken"):
				// The answer to the first try was lost with the server, and what it stored was not.
				writes.worked()
			default:
				writes.failed(err)
			}
		})
	}
	reader := newPerson(servers, 0)
	if _, err := reader.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}, nil); err != nil {
		return err
	}
	loop(100*time.Millisecond, func() {
		if _, err := reader.do("GET", "/devices?limit=50", nil, nil); err != nil {
			reads.failed(err)
			return
		}
		reads.worked()
	})
	asker := newPerson(servers, 1%len(servers))
	if _, err := asker.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}, nil); err != nil {
		return err
	}
	loop(200*time.Millisecond, func() {
		if _, err := asker.do("GET", "/consoles", nil, nil); err != nil {
			leads.failed(err)
			return
		}
		leads.worked()
	})
	// Three people put a device into one unit of a rack at the same moment, each at another server.
	// One of them gets it.
	var twice atomic.Int64
	work.Add(1)
	go func() {
		defer work.Done()
		for unit := int64(1); ctx.Err() == nil; unit = unit%60 + 1 {
			var got atomic.Int64
			var both sync.WaitGroup
			for i, p := range people {
				both.Add(1)
				go func() {
					defer both.Done()
					var d id
					q := newPerson(p.servers, i%len(servers))
					q.cookie, q.csrf = p.cookie, p.csrf
					if err := q.once(q.servers[q.at], "POST", "/devices", newDevice(fmt.Sprintf("race-%d-%06d", i, n.Add(1)), &rack.ID, unit), &d); err == nil {
						got.Add(1)
					}
				}()
			}
			both.Wait()
			if got.Load() > 1 {
				twice.Add(1)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	// The schedule: the example's machines answer the leader, and the newest time one was read moves on.
	var seen string
	loop(time.Second, func() {
		var list struct {
			Items []struct {
				Observed struct {
					SSHSeenAt string `json:"ssh_seen_at"`
				}
			}
		}
		if _, err := reader.do("GET", "/devices?limit=200&q=cn0", nil, &list); err != nil {
			collects.failed(err)
			return
		}
		newer := false
		for _, d := range list.Items {
			if d.Observed.SSHSeenAt > seen {
				seen, newer = d.Observed.SSHSeenAt, true
			}
		}
		if newer {
			collects.worked()
		}
	})

	// What each server says of who leads, looked at all the time: never two at the same moment.
	var most, none atomic.Int64
	ledBy := func() map[string]bool {
		lead := map[string]bool{}
		for i := range servers {
			var list struct {
				Items []struct {
					ID           string
					Leads, Alive bool
				}
			}
			p := newPerson(servers, i)
			p.cookie = boss.cookie
			if p.once(servers[i], "GET", "/servers", nil, &list) == nil {
				for _, s := range list.Items {
					if s.Leads {
						lead[s.ID] = true
					}
				}
			}
		}
		return lead
	}
	loop(200*time.Millisecond, func() {
		lead := ledBy()
		if len(lead) > 1 {
			// They are asked one after the other, and the lead may have gone on in between: it is two
			// only when they still say so.
			lead = ledBy()
		}
		if int64(len(lead)) > most.Load() {
			most.Store(int64(len(lead)))
		}
		if len(lead) == 0 {
			none.Add(1)
		}
	})

	last := "at rest"
	ended := make(chan bool)
	mux := http.NewServeMux()
	tell := func(w io.Writer) {
		fmt.Fprintf(w, "%s:\n", last)
		for _, g := range []*gap{writes, reads, leads, collects} {
			fmt.Fprintln(w, g.tell())
		}
	}
	mux.HandleFunc("/leader", func(w http.ResponseWriter, _ *http.Request) {
		var list struct {
			Items []struct {
				Name  string
				Leads bool
			}
		}
		for range 100 {
			if _, err := boss.do("GET", "/servers", nil, &list); err == nil {
				for _, s := range list.Items {
					if s.Leads {
						fmt.Fprintln(w, s.Name)
						return
					}
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		w.WriteHeader(500)
	})
	mux.HandleFunc("/mark", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		tell(w)
		last = string(b)
	})
	mux.HandleFunc("/end", func(out http.ResponseWriter, _ *http.Request) {
		// Sent at the end, with whether it was as it should be.
		w := &bytes.Buffer{}
		tell(w)
		stop()
		work.Wait()
		ok := true
		there := map[string]bool{}
		places := map[int64][]string{}
		for offset := 0; ; offset += 500 {
			var page struct {
				Items []struct {
					Name      string
					RackID    *int64 `json:"rack_id"`
					PositionU *int64 `json:"position_u"`
				}
				Total int
			}
			if _, err := reader.do("GET", "/devices?"+url.Values{"limit": {"500"}, "offset": {fmt.Sprint(offset)}}.Encode(), nil, &page); err != nil {
				fmt.Fprintln(w, "the list at the end:", err)
				ok = false
				break
			}
			for _, d := range page.Items {
				there[d.Name] = true
				if d.RackID != nil && *d.RackID == rack.ID && d.PositionU != nil {
					places[*d.PositionU] = append(places[*d.PositionU], d.Name)
				}
			}
			if offset+500 >= page.Total {
				break
			}
		}
		var lost []string
		for name := range confirmed {
			if !there[name] {
				lost = append(lost, name)
			}
		}
		slices.Sort(lost)
		over := 0
		for _, names := range places {
			if len(names) > 1 {
				over++
			}
		}
		ok = ok && len(lost) == 0 && over == 0 && twice.Load() == 0 && most.Load() <= 1
		fmt.Fprintf(w, "%d changes confirmed, %d of them lost %v\n%d units with two devices, %d times two people got one unit\nat most %d led at once\n", len(confirmed), len(lost), lost[:min(5, len(lost))], over, twice.Load(), most.Load())
		if !ok {
			fmt.Fprintln(w, "FAILED")
			out.WriteHeader(http.StatusInternalServerError)
		}
		out.Write(w.Bytes())
		go func() { ended <- ok }()
	})
	go http.ListenAndServe(control, mux)
	fmt.Println("ready")
	if !<-ended {
		os.Exit(1)
	}
	time.Sleep(200 * time.Millisecond)
	return nil
}

func newDevice(name string, rack *int64, unit int64) map[string]any {
	d := map[string]any{"name": name, "kind": "server", "status": "planned", "height_u": 1, "face": "front", "full_depth": true, "ssh_port": 22, "bmc_protocol": "auto", "bmc_tls": "pin",
		"recorded_hostname": "", "recorded_manufacturer": "", "recorded_model": "", "recorded_serial": "", "asset_tag": "", "description": "", "tags": []string{}, "collect_enabled": false}
	if rack != nil {
		d["rack_id"], d["position_u"] = *rack, unit
	}
	return d
}
