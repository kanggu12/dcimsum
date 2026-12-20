package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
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
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	m := &member{url: "http://" + addr, dir: t.TempDir(), stop: cancel, ended: make(chan error, 1)}
	go func() {
		m.ended <- Run(ctx, &config.Config{Data: m.dir, DatabaseURL: where, SecretKey: key, Listen: addr, NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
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

// Of two servers on one database one works and the other stands by, says so to whoever asks, and
// takes over when the first is gone.
func TestStandsBy(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	a := start(t, where, key)
	a.becomes(t, "ok", 200)
	b := start(t, where, key)
	b.becomes(t, "standby", 503)
	for path, want := range map[string]int{"/": 503, "/api/v1/devices": 503, "/mcp": 503, "/metrics": 503, "/api/v1/info": 503, "/api/v1/info?standby=ok": 200} {
		res, err := http.Get(b.url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want || !strings.Contains(string(body), "stand") {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
	// The one at work answers the same probe.
	if res, err := http.Get(a.url + "/api/v1/info?standby=ok"); err != nil || res.StatusCode != 200 {
		t.Errorf("%v, %v", res, err)
	}
	// One whose key is another would only find out on the day it is needed.
	c := start(t, where, "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=")
	select {
	case err := <-c.ended:
		if err == nil || !strings.Contains(err.Error(), "key") {
			t.Errorf("another key: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("a server with another key stands by")
	}
	a.end(t)
	b.becomes(t, "ok", 200)
	// And the other way round, with the first one started anew.
	a = start(t, where, key)
	a.becomes(t, "standby", 503)
	b.end(t)
	a.becomes(t, "ok", 200)
	a.end(t)
}

// The server that finds its database taken over ends, so that what starts it again makes it one
// that stands by.
func TestEndsWhenTakenOver(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	a := start(t, where, "")
	a.becomes(t, "ok", 200)
	// As another server does it, without the lock that the first one still has.
	st, err := store.OpenAsIs(ctx, where)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Read().ExecContext(ctx, "UPDATE meta SET value = 'another' WHERE key = 'writer'"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-a.ended:
		if !errors.Is(err, store.ErrLost) {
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
