package app

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The log of requests, at its most talkative, has no key of a calendar address, whatever became of the
// request: who reads the log could open the calendar with it.
func TestRequestLogHasNoCalendarKey(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	for _, status := range []int{200, 404, 500, 503} {
		h := logRequests(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if status == 503 {
				w.Header().Set("Retry-After", "5")
			}
			w.WriteHeader(status)
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/calendar/made-up-key/maintenance.ics", nil))
	}
	if n := strings.Count(out.String(), "/api/v1/calendar/.../maintenance.ics"); n != 4 || strings.Contains(out.String(), "made-up-key") {
		t.Errorf("%d lines in\n%s", n, out.String())
	}
}

// A request that the browser broke off, as when somebody goes on to the next page, is no warning; one that failed is.
func TestRequestLogOfOneBrokenOff(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo}))
	h := logRequests(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	ctx, stop := context.WithCancel(context.Background())
	stop()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/api/v1/racks", nil))
	if out.Len() != 0 {
		t.Errorf("one that was broken off: %s", out.String())
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/racks", nil))
	if !strings.Contains(out.String(), "level=WARN") {
		t.Errorf("one that failed: %q", out.String())
	}
}
