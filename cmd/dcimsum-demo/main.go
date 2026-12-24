//go:build js

// Command dcimsum-demo is the server of the demo on the web: dcimsum itself, compiled to WebAssembly, in a worker
// of the page (web/demo/worker.ts). What the pages ask comes through the worker, and there is no other way in
// or out. scripts/demo.sh builds it. Run on the machine that builds it, it makes the database that the demo begins
// with (make.go).
package main

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"syscall/js"
	"time"

	"github.com/kanggu12/dcimsum/internal/app"
)

func main() {
	// The worker's side: serve is given what answers, whole says that the weeks before are there, and failed why
	// nothing will.
	worker := js.Global().Get("dcimsumDemo")
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	database := make([]byte, worker.Get("database").Length())
	js.CopyBytesToGo(database, worker.Get("database"))
	d, err := app.NewDemo(context.Background(), "/demo", database, worker.Get("timezone").String(), log)
	if err != nil {
		worker.Call("failed", err.Error())
		return
	}
	worker.Call("serve", js.FuncOf(func(_ js.Value, args []js.Value) any { return answer(d, args[0], args[1]) }))
	<-d.Whole
	worker.Call("whole")
	// The server goes on for as long as the page is there.
	select {}
}

// answer begins to answer a request {method, url, headers, body} and gives a function that calls it off. to is
// told as {head(status, headers), data(bytes), end()}.
func answer(h http.Handler, ask, to js.Value) any {
	var body []byte
	if b := ask.Get("body"); b.Truthy() {
		body = make([]byte, b.Length())
		js.CopyBytesToGo(body, b)
	}
	ctx, stop := context.WithCancel(context.Background())
	off := js.FuncOf(func(js.Value, []js.Value) any { stop(); return nil })
	r, err := http.NewRequestWithContext(ctx, ask.Get("method").String(), ask.Get("url").String(), bytes.NewReader(body))
	if err != nil {
		// An address that the browser itself took.
		r, _ = http.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/", nil)
	}
	for headers, i := ask.Get("headers"), 0; i < headers.Length(); i++ {
		r.Header.Add(headers.Index(i).Index(0).String(), headers.Index(i).Index(1).String())
	}
	r.Host = r.Header.Get("Host")
	// An address of the ranges for documentation, as those of the example's machines are.
	r.RemoteAddr = "192.0.2.200:443"
	// Not here: while this runs the worker hears nothing.
	go func() {
		defer func() {
			stop()
			off.Release()
		}()
		w := &writer{header: http.Header{}, to: to}
		w.out = bufio.NewWriterSize(pieces{to}, 64<<10)
		defer w.end()
		defer func() {
			// What an operation runs into ends that request, as with any other server, and not the whole demo.
			if why := recover(); why != nil && why != http.ErrAbortHandler {
				slog.Error("an operation failed", "path", r.URL.Path, "why", why, "stack", string(debug.Stack()))
				if !w.sent {
					w.WriteHeader(http.StatusInternalServerError)
				}
			}
		}()
		h.ServeHTTP(w, r)
	}()
	return off
}

// writer hands an answer to the worker, in pieces of a size that is worth the way.
type writer struct {
	header http.Header
	to     js.Value
	out    *bufio.Writer
	sent   bool
}

// pieces are the parts of a body on their way.
type pieces struct{ to js.Value }

func (p pieces) Write(b []byte) (int, error) {
	bytes := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(bytes, b)
	p.to.Call("data", bytes)
	return len(b), nil
}

func (w *writer) Header() http.Header { return w.header }

func (w *writer) WriteHeader(status int) {
	// What comes before the answer, as a hint of what to load, is of no use here.
	if w.sent || status < 200 {
		return
	}
	w.sent = true
	headers := js.Global().Get("Array").New()
	for name, values := range w.header {
		for _, v := range values {
			headers.Call("push", []any{name, v})
		}
	}
	w.to.Call("head", status, headers)
}

func (w *writer) Write(b []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	return w.out.Write(b)
}

func (w *writer) Flush() { w.out.Flush() }

// SetWriteDeadline is for a client that does not take what it is sent, which the page is not.
func (w *writer) SetWriteDeadline(time.Time) error { return nil }

func (w *writer) end() {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	w.out.Flush()
	w.to.Call("end")
}
