package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// member is one of several servers on a database, with a folder of its own.
type member struct {
	url, dir string
	stop     context.CancelFunc
	ended    chan error
}

func start(t *testing.T, where, key string) *member {
	t.Helper()
	return startWith(t, where, key, true)
}

func startWith(t *testing.T, where, key string, idle bool) *member {
	t.Helper()
	return startIn(t, t.TempDir(), where, key, idle)
}

func startIn(t *testing.T, dir, where, key string, idle bool) *member {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	m := &member{url: "http://" + addr, dir: dir, stop: cancel, ended: make(chan error, 1)}
	go func() {
		m.ended <- Run(ctx, &config.Config{Data: m.dir, DatabaseURL: where, SecretKey: key, Listen: addr, NoCollect: idle}, slog.New(slog.DiscardHandler), io.Discard)
	}()
	t.Cleanup(cancel)
	return m
}

// health is what the server says of itself, "" when it does not answer.
func (m *member) health() (status string, code int) {
	res, err := http.Get(m.url + "/api/v1/health")
	if err != nil {
		return "", 0
	}
	defer res.Body.Close()
	var h struct{ Status string }
	json.NewDecoder(res.Body).Decode(&h)
	return h.Status, res.StatusCode
}

func (m *member) becomes(t *testing.T, status string, code int) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		s, c := m.health()
		if s == status && c == code {
			return
		}
		select {
		case err := <-m.ended:
			t.Fatalf("it ended with %v", err)
		default:
		}
		if time.Now().After(end) {
			t.Fatalf("it says %q with a %d, want %q", s, c, status)
		}
	}
}

func (m *member) end(t *testing.T) {
	t.Helper()
	m.stop()
	select {
	case err := <-m.ended:
		if err != nil {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it did not end")
	}
}

// signIn gives a client that is signed in at a server and what its writes take beside the cookie.
func (m *member) signIn(t *testing.T, c *http.Client) (csrf string) {
	t.Helper()
	res, err := c.Post(m.url+"/api/v1/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"correct horse battery"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var me struct{ CSRF string }
	if json.NewDecoder(res.Body).Decode(&me); res.StatusCode != 200 || me.CSRF == "" {
		t.Fatalf("sign in at %s: %d", m.url, res.StatusCode)
	}
	return me.CSRF
}

// ask sends a request to a server and gives its answer.
func (m *member) ask(t *testing.T, c *http.Client, csrf, method, path, body string, into any) int {
	t.Helper()
	req, _ := http.NewRequest(method, m.url+"/api/v1"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-CSRF-Token", csrf)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if into != nil {
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatalf("%s %s: %d %.300s", method, path, res.StatusCode, b)
		}
	}
	if res.StatusCode >= 400 {
		t.Logf("%s %s at %s: %d %.300s", method, path, m.url, res.StatusCode, b)
	}
	return res.StatusCode
}

// Three servers on one database all answer and store, tell each other what changed, pass on what only
// the leader does, and go on when that one is gone.
func TestServersTogether(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	// All at once, on a database without a table.
	servers := []*member{start(t, where, key), start(t, where, key), start(t, where, key)}
	for _, m := range servers {
		m.becomes(t, "ok", 200)
	}
	// Any of them sets the installation up, with the code that each has printed.
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	code, err := SetupCode(servers[1].dir)
	if err != nil || code == "" {
		t.Fatalf("%q, %v", code, err)
	}
	for _, m := range servers {
		if other, _ := SetupCode(m.dir); other != code {
			t.Errorf("another code: %q and %q", other, code)
		}
	}
	var me struct{ CSRF string }
	if got := servers[2].ask(t, c, "", "POST", "/setup/admin", `{"code":"`+code+`","username":"admin","password":"correct horse battery"}`, &me); got != 200 && got != 201 {
		t.Fatal(got)
	}
	if got := servers[0].ask(t, c, me.CSRF, "PUT", "/setup/install", `{"name":"Lab","timezone":"UTC"}`, nil); got >= 300 {
		t.Fatal(got)
	}
	if got := servers[1].ask(t, c, me.CSRF, "POST", "/setup/finish", `{"start":"empty"}`, nil); got >= 300 {
		t.Fatal(got)
	}
	// The session is good at each of them, and each knows the others.
	var list struct{ Items []model.Server }
	leader := -1
	for i, m := range servers {
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			if got := m.ask(t, c, "", "GET", "/servers", "", &list); got != 200 {
				t.Fatal(got)
			}
			if len(list.Items) == 3 || time.Now().After(end) {
				break
			}
		}
		at := slices.IndexFunc(list.Items, func(v model.Server) bool { return v.Self })
		if len(list.Items) != 3 || at < 0 || !list.Items[at].Alive {
			t.Fatalf("%+v", list.Items)
		}
		if list.Items[at].Leads {
			leader = i
		}
	}
	if leader < 0 {
		t.Fatal("nobody leads")
	}
	a, b := servers[(leader+1)%3], servers[(leader+2)%3]

	// What is stored at one is told to who looks at another.
	req, _ := http.NewRequest("GET", b.url+"/api/v1/events", nil)
	stream, err := c.Do(req)
	if err != nil || stream.StatusCode != 200 {
		t.Fatalf("%v, %v", stream, err)
	}
	defer stream.Body.Close()
	lines := make(chan string, 100)
	go func() {
		s := bufio.NewScanner(stream.Body)
		for s.Scan() {
			lines <- s.Text()
		}
	}()
	csrf := a.signIn(t, c)
	// The first server knows of the last one within its next round.
	time.Sleep(1500 * time.Millisecond)
	from := time.Now()
	var site struct{ ID int64 }
	if got := a.ask(t, c, csrf, "POST", "/sites", `{"name":"North"}`, &site); got != 201 {
		t.Fatal(got)
	}
	want := fmt.Sprintf(`"entity":"site","id":%d`, site.ID)
	for told := false; !told; {
		select {
		case l := <-lines:
			told = strings.Contains(l, want)
		case <-time.After(5 * time.Second):
			t.Fatal("the other server's pages were not told")
		}
	}
	if d := time.Since(from); d > 2*time.Second {
		t.Errorf("they were told after %v", d)
	}

	// The settings too, which each server keeps in its memory.
	res, err := c.Get(a.url + "/api/v1/settings")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	put, _ := http.NewRequest("PUT", a.url+"/api/v1/settings", strings.NewReader(`{"values":{"install.name":"Two halls"}}`))
	put.Header.Set("Content-Type", "application/json")
	put.Header.Set("X-CSRF-Token", csrf)
	put.Header.Set("If-Match", res.Header.Get("ETag"))
	if res, err = c.Do(put); err != nil || res.StatusCode != 200 {
		t.Fatalf("%v, %v", res, err)
	}
	res.Body.Close()
	var info struct{ Name string }
	// At once: the page of whoever stored it may ask any of them next.
	if b.ask(t, c, "", "GET", "/info", "", &info); info.Name != "Two halls" {
		t.Errorf("the other server has the setting as %+v", info)
	}

	// A backup is made and kept by the leader, whoever is asked, and read through any.
	if got := a.ask(t, c, csrf, "POST", "/backups", "", nil); got != 201 {
		t.Fatal(got)
	}
	var backups struct {
		Items  []struct{ Name, Server string }
		Folder string
	}
	if got := b.ask(t, c, "", "GET", "/backups", "", &backups); got != 200 || len(backups.Items) != 1 || !strings.HasPrefix(backups.Folder, servers[leader].dir) {
		t.Fatalf("%d %+v, the leader is at %s", got, backups, servers[leader].dir)
	}
	if res, err = c.Get(b.url + "/api/v1/backups/" + backups.Items[0].Name); err != nil || res.StatusCode != 200 {
		t.Fatalf("%v, %v", res, err)
	}
	head := make([]byte, 15)
	if _, err := io.ReadFull(res.Body, head); err != nil || string(head) != "SQLite format 3" {
		t.Errorf("the file: %q, %v", head, err)
	}
	res.Body.Close()
	// Who is not signed in is turned away by the leader as by any.
	if res, err = http.Get(b.url + "/api/v1/backups"); err != nil || res.StatusCode != 401 {
		t.Errorf("without signing in: %v, %v", res, err)
	}
	res.Body.Close()

	// The leader ends, and the two others go on at once, one of them as the leader.
	servers[leader].end(t)
	if got := b.ask(t, c, csrf, "POST", "/sites", `{"name":"South"}`, nil); got != 201 {
		t.Error(got)
	}
	if got := a.ask(t, c, csrf, "POST", "/backups", "", nil); got != 201 {
		t.Error("a backup with the leader gone: ", got)
	}
	// One that comes again is one of them as before.
	again := startIn(t, servers[leader].dir, where, key, true)
	again.becomes(t, "ok", 200)
	// Its backup is there beside that of the one that leads now, whoever is asked, and is read and
	// deleted through any of them. All three are on one machine here, and so of one name.
	var both struct {
		Items []struct{ Name, Server string }
		Away  []string
	}
	for end := time.Now().Add(10 * time.Second); len(both.Items) != 2; time.Sleep(200 * time.Millisecond) {
		if got := a.ask(t, c, "", "GET", "/backups", "", &both); got != 200 || time.Now().After(end) {
			t.Fatalf("%d %+v", got, both)
		}
	}
	if len(both.Away) != 0 || both.Items[1].Server != again.url || both.Items[0].Server == again.url {
		t.Errorf("%+v", both)
	}
	old := backups.Items[0].Name
	for _, m := range []*member{a, b, again} {
		if res, err := c.Get(m.url + "/api/v1/backups/" + old); err != nil || res.StatusCode != 200 {
			t.Errorf("%v, %v", res, err)
		} else {
			res.Body.Close()
		}
	}
	// Asked of a server that is not there, none is deleted in its place.
	for _, m := range []*member{a, again} {
		if got := m.ask(t, c, csrf, "DELETE", "/backups/"+old+"?server=nobody", "", nil); got != 404 {
			t.Error(got)
		}
	}
	// The other one may have the same name, made within the same second.
	if got := a.ask(t, c, csrf, "DELETE", "/backups/"+old+"?server="+url.QueryEscape(again.url), "", nil); got != 204 {
		t.Error(got)
	}
	if got := b.ask(t, c, "", "GET", "/backups", "", &both); got != 200 || len(both.Items) != 1 || both.Items[0].Server == again.url {
		t.Errorf("%d %+v", got, both)
	}
	a.end(t)
	b.end(t)
	again.end(t)
}

// One whose secret key is another than the database's does not start beside the others.
func TestAnotherKey(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	a := start(t, where, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	a.becomes(t, "ok", 200)
	c := start(t, where, "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=")
	select {
	case err := <-c.ended:
		if err == nil || !strings.Contains(err.Error(), "key") {
			t.Errorf("another key: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("a server with another key is at work")
	}
	a.end(t)
}

// A server waits while a command is at work that puts a backup back, says so, and then starts.
func TestWaitsForACommand(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	st, err := store.Open(ctx, where)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	release, err := st.Alone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := start(t, where, "")
	a.becomes(t, "waiting", 503)
	for path, want := range map[string]int{"/": 503, "/api/v1/devices": 503, "/mcp": 503, "/metrics": 503} {
		res, err := http.Get(a.url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want || !strings.Contains(string(body), "waits") {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
	release()
	a.becomes(t, "ok", 200)
	a.end(t)
}

// A server ends when a newer dcimsum has brought its database up to date: what starts it again says
// which version it takes.
func TestEndsWhenOutdated(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	a := start(t, where, "")
	a.becomes(t, "ok", 200)
	st, err := store.OpenAsIs(ctx, where)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Read().ExecContext(ctx, "UPDATE meta SET value = '99' WHERE key = 'schema'"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Read().ExecContext(ctx, "DELETE FROM meta WHERE key LIKE 'writes:%'"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-a.ended:
		if !errors.Is(err, store.ErrOutdated) {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it goes on")
	}
}

// A command is told when the server of a data folder keeps its data elsewhere, and a file of that
// name there is an old one.
func TestCheckDatabase(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, dbFile)
	if err := CheckDatabase(dir, file); err != nil {
		t.Fatal(err)
	}
	if err := noteDatabase(dir, "postgres://dcimsum:secret@db.example.com/dcim"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, lockFile)); strings.Contains(string(b), "secret") {
		t.Errorf("the password is in the folder: %s", b)
	}
	if err := noteDatabase(dir, "postgres://dcimsum:12/secret@db.example.com/dcim"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, lockFile)); strings.Contains(string(b), "secret") {
		t.Errorf("a password that is not written as it should be is in the folder: %s", b)
	}
	if err := noteDatabase(dir, "postgres://dcimsum:secret@db.example.com/dcim"); err != nil {
		t.Fatal(err)
	}
	if err := CheckDatabase(dir, file); err == nil || !strings.Contains(err.Error(), "postgres://db.example.com/dcim") {
		t.Errorf("%v", err)
	}
	if err := CheckDatabase(dir, "postgres://db.example.com/dcim"); err != nil {
		t.Error(err)
	}
	if err := noteDatabase(dir, file); err != nil {
		t.Fatal(err)
	}
	if err := CheckDatabase(dir, file); err != nil {
		t.Error(err)
	}
}

// Where the address comes from, and what is said of one that is not an address.
func TestDatabaseAddress(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := "postgres://dcimsum:pw@db.example.com/dcim"
	for _, c := range []struct {
		c          config.Config
		want, says string
	}{
		{config.Config{Data: "/data"}, "/data/dcimsum.db", ""},
		{config.Config{Data: "/data", DatabaseURL: good}, good, ""},
		{config.Config{DatabaseURLFile: write("good", good+"\n")}, good, ""},
		{config.Config{DatabaseURLFile: write("empty", "\n")}, "", "is empty"},
		{config.Config{DatabaseURLFile: filepath.Join(dir, "none")}, "", "reading the database's address"},
		{config.Config{DatabaseURL: "oracle://dcimsum:pw@db.example.com/dcim"}, "", "DCIMSUM_DATABASE_URL"},
		{config.Config{DatabaseURL: "db.example.com"}, "", "DCIMSUM_DATABASE_URL"},
		{config.Config{Data: "/data", DatabaseURL: good + "\n"}, good, ""},
		{config.Config{DatabaseURL: good, DatabaseURLFile: write("too", good)}, "", "give one of them"},
		{config.Config{DatabaseURLFile: write("lines", good+"\npw of another\n")}, "", "a line break in it"},
		// A password as it is, which cuts the address at another place.
		{config.Config{DatabaseURL: "postgres://dcimsum:12/pw@db.example.com/dcim"}, "", "%2F for /"},
		{config.Config{DatabaseURL: "postgres://dcimsum:12@pw@db.example.com/dcim"}, "", "%40 for @"},
		{config.Config{DatabaseURL: "postgres://dcimsum:12?pw@db.example.com/dcim"}, "", "%3F for ?"},
		{config.Config{DatabaseURL: "postgres://dcimsum:12#pw@db.example.com/dcim"}, "", "%23 for #"},
		{config.Config{DatabaseURL: "postgres://dcimsum:12%pw@db.example.com/dcim"}, "", "%25 for %"},
		{config.Config{DatabaseURL: "mysql://dcimsum:pw/12@db.example.com/dcim"}, "", "%2F for /"},
		{config.Config{DatabaseURL: "mariadb://dcimsum:12%40%2F%3A@db.example.com/dcim"}, "mariadb://dcimsum:12%40%2F%3A@db.example.com/dcim", ""},
		{config.Config{DatabaseURL: "postgres://dcimsum:12@34?pw@db.example.com/dcim"}, "", "%3F for ?"},
		{config.Config{DatabaseURL: "postgres://dcimsum:pw@db.example.com:99999/dcim"}, "", "from 1 to 65535"},
		{config.Config{DatabaseURL: "mysql://dcimsum:pw@db.example.com:pw/dcim"}, "", "from 1 to 65535"},
		{config.Config{DatabaseURL: "postgres://dcimsum:pw@db.example.com/dcim?sslmode=perhaps"}, "", "sslmode"},
	} {
		got, err := Database(&c.c)
		if got != c.want || (err == nil) != (c.says == "") || err != nil && (!strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "pw")) {
			t.Errorf("%+v: %q, %v", c.c, got, err)
		}
	}
}

// What lives in the memory of the leader works through a server that is not it: a console is a stream
// both ways, an order's job is told to its pages, and who looks at a room is one list.
func TestLeadersWorkThroughAnother(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	a := startWith(t, where, key, false)
	a.becomes(t, "ok", 200)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	code, _ := SetupCode(a.dir)
	var me struct{ CSRF string }
	a.ask(t, c, "", "POST", "/setup/admin", `{"code":"`+code+`","username":"admin","password":"correct horse battery"}`, &me)
	a.ask(t, c, me.CSRF, "PUT", "/setup/install", `{"name":"Lab","timezone":"UTC"}`, nil)
	b := startWith(t, where, key, false)
	b.becomes(t, "ok", 200)
	csrf := b.signIn(t, c)
	// The end of the setup, with the example, asked of the one that does not lead.
	if got := b.ask(t, c, csrf, "POST", "/setup/finish", `{"start":"example"}`, nil); got >= 300 {
		t.Fatal(got)
	}
	var found struct{ Items []struct{ ID int64 } }
	b.ask(t, c, "", "GET", "/devices?q=cn017&limit=1", "", &found)
	if len(found.Items) != 1 {
		t.Fatal("no cn017")
	}
	device := found.Items[0].ID

	var console struct{ ID string }
	if got := b.ask(t, c, csrf, "POST", fmt.Sprintf("/devices/%d/consoles", device), `{"kind":"ssh"}`, &console); got >= 300 {
		t.Fatal(got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, b.url+"/api/v1/consoles/"+console.ID+"/stream", &websocket.DialOptions{HTTPClient: c})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte("hostname\r")); err != nil {
		t.Fatal(err)
	}
	for said := ""; strings.Count(said, "cn017") < 2; {
		kind, m, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("%v after %q", err, said)
		}
		if kind == websocket.MessageBinary {
			said += string(m)
		}
	}
	// Both servers have the one list of what is open.
	for _, m := range []*member{a, b} {
		var open struct{ Items []struct{ ID string } }
		if m.ask(t, c, "", "GET", "/consoles", "", &open); len(open.Items) != 1 || open.Items[0].ID != console.ID {
			t.Errorf("%+v", open)
		}
	}

	// What a serial port prints is kept by the one that leads, and read through any.
	var other struct{ Items []struct{ ID, Version int64 } }
	b.ask(t, c, "", "GET", "/devices?q=cn018&limit=1", "", &other)
	if got := b.ask(t, c, csrf, "POST", "/devices/bulk", fmt.Sprintf(`{"items":[{"id":%d,"version":%d}],"set":{"serial_log":true}}`, other.Items[0].ID, other.Items[0].Version), nil); got >= 300 {
		t.Fatal("turning the serial log on: ", got)
	}
	type serial struct {
		Record *struct {
			On    bool
			Class string `json:"error_class"`
		}
		Lines []struct{ Text string }
	}
	kept := func(m *member, lines int) serial {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			var got serial
			if m.ask(t, c, "", "GET", fmt.Sprintf("/devices/%d/serial-log", other.Items[0].ID), "", &got); got.Record != nil && got.Record.On && len(got.Lines) > lines {
				return got
			}
			if time.Now().After(end) {
				t.Fatalf("the serial log: %+v", got)
			}
		}
	}
	before := kept(b, 0)

	// An order, given at one and followed at the other.
	time.Sleep(1500 * time.Millisecond)
	req, _ := http.NewRequest("GET", b.url+"/api/v1/events", nil)
	stream, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	var job struct {
		JobID int64 `json:"job_id"`
	}
	if got := b.ask(t, c, csrf, "POST", "/power", fmt.Sprintf(`{"device_ids":[%d],"action":"identify_on"}`, device), &job); got >= 300 || job.JobID == 0 {
		t.Fatalf("%d %+v", got, job)
	}
	done := make(chan bool, 1)
	go func() {
		s := bufio.NewScanner(stream.Body)
		for s.Scan() {
			if strings.Contains(s.Text(), fmt.Sprintf(`"type":"job","id":%d`, job.JobID)) && strings.Contains(s.Text(), `"state":"done"`) {
				done <- true
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Error("the pages of the other server were not told how the order went")
	}

	// The leader ends: its console ends with it, and the other server collects from then on. Orders that
	// come in between wait for it, whichever of the two they come to.
	over := make(chan struct{})
	go func() {
		defer close(over)
		a.end(t)
	}()
	for after := 0; after < 5; time.Sleep(20 * time.Millisecond) {
		select {
		case <-over:
			after++
		default:
		}
		// One that finds the last one still at work on the device is told so.
		if got := b.ask(t, c, csrf, "POST", "/power", fmt.Sprintf(`{"device_ids":[%d],"action":"identify_on"}`, device), nil); got >= 300 && got != 409 {
			t.Fatal("an order while the leader changes: ", got)
		}
	}
	if _, _, err := ws.Read(ctx); err == nil {
		for err == nil {
			_, _, err = ws.Read(ctx)
		}
	}
	var list struct{ Items []model.Server }
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if b.ask(t, c, "", "GET", "/servers", "", &list); len(list.Items) == 1 && list.Items[0].Leads {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%+v", list)
		}
	}
	if got := b.ask(t, c, csrf, "POST", "/collect", fmt.Sprintf(`{"device_ids":[%d]}`, device), nil); got >= 300 {
		t.Error("collecting at the new leader: ", got)
	}
	// The new one goes on with the port, whose machine says anew who it is, and what was kept before is there.
	kept(b, len(before.Lines))
	b.end(t)
}
