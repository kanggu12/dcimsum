package app

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// syncBuffer is what Run prints, read while it runs.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The server sends text gzip'ed to a client that takes it, and the event stream as it is, each
// event when it happens. Nothing was compressed: 764 KB of pages on a first load, megabytes of
// JSON for a large list.
func TestAnswersAreCompressed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, &config.Config{Data: dir, DatabaseURL: storetest.URL(t, filepath.Join(dir, dbFile)), Listen: addr, NoCollect: true}, slog.New(slog.DiscardHandler), out)
	}()
	defer func() {
		cancel()
		<-done
	}()
	base := "http://" + addr + "/api/v1"
	jar, _ := cookiejar.New(nil)
	// The transport's own gzip is off, so that the test sees the answer as it came.
	c := &http.Client{Jar: jar, Transport: &http.Transport{DisableCompression: true}, Timeout: 10 * time.Second}
	var code string
	for range 1200 {
		if m := regexp.MustCompile(`code=([A-Za-z0-9-]+)`).FindStringSubmatch(out.String()); m != nil {
			code = m[1]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code == "" {
		t.Fatalf("no setup code: %s", out.String())
	}
	send := func(method, path, csrf string, body any, gz bool) *http.Response {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+path, rd)
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		if gz {
			req.Header.Set("Accept-Encoding", "gzip, br")
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// The API's description, 147 KB of JSON: compressed when asked, and the same read back.
	plain := send("GET", "/openapi.json", "", nil, false)
	want, _ := io.ReadAll(plain.Body)
	plain.Body.Close()
	if plain.Header.Get("Content-Encoding") != "" || len(want) < 100_000 {
		t.Fatalf("without gzip asked: %q, %d bytes", plain.Header.Get("Content-Encoding"), len(want))
	}
	res := send("GET", "/openapi.json", "", nil, true)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(res.Header.Get("Vary"), "Accept-Encoding") {
		t.Fatalf("not compressed: %v", res.Header)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	t.Logf("the API's description: %d bytes, %d gzip'ed", len(want), len(raw))
	if !bytes.Equal(got, want) || len(raw) > len(want)/4 {
		t.Fatalf("compressed %d bytes to %d, read back the same: %v", len(want), len(raw), bytes.Equal(got, want))
	}

	// The event stream: not compressed, and an event arrives while the stream is open.
	r := send("POST", "/setup/admin", "", map[string]any{"code": code, "username": "admin", "password": "correct horse battery"}, false)
	var me struct {
		CSRF string `json:"csrf"`
	}
	json.NewDecoder(r.Body).Decode(&me)
	r.Body.Close()
	send("PUT", "/setup/install", me.CSRF, map[string]any{"name": "Lab", "timezone": "UTC"}, false).Body.Close()
	send("POST", "/setup/finish", me.CSRF, map[string]any{"start": "empty"}, false).Body.Close()
	stream := send("GET", "/events", "", nil, true)
	defer stream.Body.Close()
	if stream.Header.Get("Content-Encoding") != "" || !strings.HasPrefix(stream.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("event stream: %v", stream.Header)
	}
	if res := send("POST", "/sites", me.CSRF, map[string]any{"name": "North"}, false); res.StatusCode != 201 {
		t.Fatalf("making a site: %d", res.StatusCode)
	}
	line := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stream.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data:") {
				line <- sc.Text()
				return
			}
		}
	}()
	select {
	case l := <-line:
		if !strings.Contains(l, `"site"`) {
			t.Fatalf("first event: %s", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5 s: the stream is held back")
	}
}

// TestTakesGzip: the names of Accept-Encoding in any case, q=0 as a refusal, and gzip named
// outright over *.
func TestTakesGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"":                false,
		"identity":        false,
		"gzip":            true,
		"GZIP":            true,
		"x-gzip":          true,
		"br, gzip;q=0.5":  true,
		"gzip;q=0":        false,
		"gzip; Q=0.0":     false,
		"*":               true,
		"*;q=0, gzip":     true,
		"gzip;q=0, *":     false,
		"deflate, *;q=0":  false,
		"br;q=1, *;q=0.1": true,
	} {
		if got := takesGzip(header); got != want {
			t.Errorf("takesGzip(%q) = %v, want %v", header, got, want)
		}
	}
}
