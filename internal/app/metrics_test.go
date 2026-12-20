package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// /metrics and /mcp are the server's own paths and ask for a token, where an unknown path is the
// web app.
func TestOwnPathsAreServed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, &config.Config{Data: dir, DatabaseURL: storetest.URL(t, filepath.Join(dir, dbFile)), Listen: addr, NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
	}()
	defer func() {
		cancel()
		<-done
	}()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		res, err := http.Get("http://" + addr + "/metrics")
		if err != nil {
			if time.Now().After(end) {
				t.Fatal(err)
			}
			continue
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusUnauthorized || !strings.Contains(string(b), "API token") {
			t.Fatalf("%d %s", res.StatusCode, b)
		}
		break
	}
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"POST", "/mcp", 401},
		{"GET", "/mcp", 405},
		// Where a client refused at /mcp looks for a place to sign in: there is none.
		{"GET", "/.well-known/oauth-protected-resource/mcp", 404},
		{"GET", "/mcp-is-not-here", 200},
	} {
		req, _ := http.NewRequest(c.method, "http://"+addr+c.path, strings.NewReader("{}"))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != c.status {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, res.StatusCode, c.status)
		}
	}
}
