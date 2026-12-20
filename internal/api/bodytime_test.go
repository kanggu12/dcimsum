package api

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// slowly sends a body in two halves with a pause between them and returns the status.
func (c *client) slowly(t *testing.T, path, body string, pause time.Duration) int {
	t.Helper()
	r, w := io.Pipe()
	go func() {
		io.WriteString(w, body[:len(body)/2])
		time.Sleep(pause)
		io.WriteString(w, body[len(body)/2:])
		w.Close()
	}()
	req, _ := http.NewRequest("POST", c.e.ts.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// A body that stops on its way is given up with 408, and one of the operations that take files may
// take longer: a spreadsheet had the same few seconds as a name, and did not get through a slow
// line.
func TestSlowBodies(t *testing.T) {
	ordinary, upload := BodyTime, uploadTime
	t.Cleanup(func() { BodyTime, uploadTime = ordinary, upload })
	BodyTime, uploadTime = 200*time.Millisecond, time.Minute
	e := newEnv(t)
	a := e.setup()
	if st := a.slowly(t, "/sites", `{"name": "Main"}`, 3*BodyTime); st != http.StatusRequestTimeout {
		t.Errorf("a name that took too long: %d, want 408", st)
	}
	if st := a.slowly(t, "/import/table", `{"filename": "a.csv", "file": "bmFtZQpuMQo="}`, 3*BodyTime); st != http.StatusOK {
		t.Errorf("a spreadsheet over a slow line: %d, want 200", st)
	}
}

// Every operation with a body has an end to wait for, and those that take more than a megabyte
// have the longer one: a new upload declared without it would break on slow lines only.
func TestEveryBodyHasItsTime(t *testing.T) {
	e := newEnv(t)
	large := 0
	for path, item := range e.srv.API().OpenAPI().Paths {
		for _, o := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
			if o == nil || o.RequestBody == nil {
				continue
			}
			want := BodyTime
			if o.MaxBodyBytes > 1<<20 {
				want = uploadTime
				large++
			}
			if o.BodyReadTimeout != want {
				t.Errorf("%s %s takes %d bytes in %s, want %s", o.Method, path, o.MaxBodyBytes, o.BodyReadTimeout, want)
			}
		}
	}
	if large < 5 {
		t.Errorf("%d operations take files or plans; the sizes were not read right", large)
	}
}
