package app

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
)

// shortBodyTime makes the time for a body short for a test.
func shortBodyTime(t *testing.T) {
	was := api.BodyTime
	api.BodyTime = 300 * time.Millisecond
	t.Cleanup(func() { api.BodyTime = was })
}

// A request whose body never comes is answered and its connection closed, also where nobody reads
// the body: the server reads what is left of it before it sends a refusal, and waited for that
// without an end.
func TestBodyThatNeverComesIsGivenUp(t *testing.T) {
	shortBodyTime(t)
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer(slog.New(slog.DiscardHandler), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Sign in first.", http.StatusUnauthorized)
	}))
	ts.Start()
	defer ts.Close()
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// A thousand bytes promised and one sent.
	fmt.Fprint(conn, "POST /api/v1/sites HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{")
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	res, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatalf("no answer while the body is waited for: %v", err)
	}
	io.Copy(io.Discard, res.Body)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", res.StatusCode)
	}
	// The rest of the body could still come and be taken for a request, so the connection ends.
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatalf("after the answer: %v, want the connection closed", err)
	}
}

// What lasts longer than a body may take goes on: an event stream, which has none, and an upload
// that was given more time. Over HTTP/2 the deadlines are kept another way, so both are tried.
func TestTheTimeForABodyEndsNothingElse(t *testing.T) {
	shortBodyTime(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": hello\n\n")
		http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
			// The server took the page for gone.
		case <-time.After(4 * api.BodyTime):
			fmt.Fprint(w, "data: later\n\n")
		}
	})
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		// As the operations that take files do, through every writer the server puts around its own.
		if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		b, err := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %v", b, err)
	})
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		ts := httptest.NewUnstartedServer(nil)
		ts.Config = newServer(slog.New(slog.DiscardHandler), mux)
		ts.EnableHTTP2 = proto == "HTTP/2.0"
		ts.StartTLS()
		defer ts.Close()
		res, err := ts.Client().Get(ts.URL + "/events")
		if err != nil {
			t.Fatal(err)
		}
		if res.Proto != proto {
			t.Fatalf("spoke %s, want %s", res.Proto, proto)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(b), "later") {
			t.Errorf("%s: the event stream was cut off: %q", proto, b)
		}
		body, send := io.Pipe()
		go func() {
			io.WriteString(send, "first ")
			time.Sleep(3 * api.BodyTime)
			io.WriteString(send, "second")
			send.Close()
		}()
		res, err = ts.Client().Post(ts.URL+"/upload", "application/json", body)
		if err != nil {
			t.Fatalf("%s: the upload: %v", proto, err)
		}
		b, _ = io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != "first second <nil>" {
			t.Errorf("%s: the upload came as %q", proto, b)
		}
	}
}

// A client that sends its whole file before it reads the answer, as Firefox does, still gets the refusal
// of one that is too large. Refused halfway, the connection was gone before the answer was read.
func TestATooLargeFileIsAnswered(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer(slog.New(slog.DiscardHandler), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		// As huma does before it writes the refusal: nothing more is read of a closed body.
		r.Body.Close()
		if err != nil {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		}
	}))
	ts.Start()
	defer ts.Close()
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	const size = 32 << 20
	fmt.Fprintf(conn, "POST /api/v1/import/table HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n", size)
	part := make([]byte, 64<<10)
	for sent := 0; sent < size; sent += len(part) {
		if _, err := conn.Write(part); err != nil {
			t.Fatalf("the connection ended after %d bytes: %v", sent, err)
		}
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no answer after the whole file: %v", err)
	}
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", res.StatusCode)
	}
}

// A client that asks before it sends a large body is told no at once, and sends none of it.
func TestARefusalBeforeTheBodyIsSent(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer(slog.New(slog.DiscardHandler), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Sign in first.", http.StatusUnauthorized)
	}))
	ts.Start()
	defer ts.Close()
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprint(conn, "POST /api/v1/import HTTP/1.1\r\nHost: x\r\nExpect: 100-continue\r\nContent-Length: 40000000\r\n\r\n")
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(line, "401") {
		t.Fatalf("%q, %v, want the refusal", line, err)
	}
}

// One that sends more than it may and stops halfway is not waited for longer than any other.
func TestATooLargeBodyThatStops(t *testing.T) {
	shortBodyTime(t)
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = newServer(slog.New(slog.DiscardHandler), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10)); err != nil {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		}
	}))
	ts.Start()
	defer ts.Close()
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "POST /api/v1/auth/login HTTP/1.1\r\nHost: x\r\nContent-Length: 4096\r\n\r\n%s", strings.Repeat("a", 2048))
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("%v, %v", res, err)
	}
}
