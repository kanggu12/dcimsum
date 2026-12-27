package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// wire is a client on the other end of standard input and output.
type wire struct {
	t    *testing.T
	in   *io.PipeWriter
	out  *bufio.Reader
	done chan error
}

// connect runs the server over pipes for an API.
func connect(t *testing.T, s *Server, api API, readOnly bool) *wire {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w := &wire{t: t, in: inW, out: bufio.NewReaderSize(outR, 1<<20), done: make(chan error, 1)}
	go func() {
		err := s.Serve(context.Background(), api, readOnly, nil, inR, outW)
		outW.Close()
		w.done <- err
	}()
	t.Cleanup(func() { inW.Close() })
	return w
}

func (w *wire) say(lines ...string) {
	w.t.Helper()
	for _, l := range lines {
		if _, err := io.WriteString(w.in, l+"\n"); err != nil {
			w.t.Fatal(err)
		}
	}
}

// hear reads the next line the server wrote, which has to be one message.
func (w *wire) hear() *answered {
	w.t.Helper()
	line, err := w.out.ReadString('\n')
	if err != nil {
		w.t.Fatalf("%v after %q", err, line)
	}
	a := &answered{raw: line}
	if line[0] != '[' {
		if err := json.Unmarshal([]byte(line), a); err != nil {
			w.t.Fatalf("%v: %.300s", err, line)
		}
	}
	return a
}

// tool calls a tool and waits for its answer.
func (w *wire) tool(name string, args obj) (string, bool) {
	w.t.Helper()
	w.say(request(name, "tools/call", obj{"name": name, "arguments": args}))
	a := w.hear()
	if a.ID != name || a.Error != nil {
		w.t.Fatalf("%.600s", a.raw)
	}
	return textOf(w.t, a.Result)
}

// end closes the input and waits for the server to end.
func (w *wire) end() error {
	w.t.Helper()
	w.in.Close()
	select {
	case err := <-w.done:
		return err
	case <-time.After(20 * time.Second):
		w.t.Fatal("the server did not end with its input")
		return nil
	}
}

func TestStdio(t *testing.T) {
	l := newLab(t)
	w := connect(t, l.mcp, l.remote(admin), false)
	w.say(request(1, "initialize", obj{"protocolVersion": "2025-06-18", "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}}))
	if a := w.hear(); a.ID != 1.0 || a.Result["protocolVersion"] != "2025-06-18" || a.Result["instructions"] != instructions {
		t.Fatal(a.raw)
	}
	// Nothing answers a notification, nor an empty line: the next line is of the next request.
	w.say(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", request("list", "tools/list", obj{}))
	if a := w.hear(); a.ID != "list" || len(a.Result["tools"].([]any)) != len(l.mcp.tools) {
		t.Fatalf("%.300s", a.raw)
	}
	if text, bad := w.tool("add_racks", obj{"room": "Hall B", "names": []string{"Z1"}}); bad || !strings.Contains(text, `"Z1"`) {
		t.Error(text)
	}
	if text, bad := w.tool("get_rack", obj{"rack": "nowhere"}); !bad || !strings.Contains(text, "nowhere") {
		t.Error(text)
	}

	// A client of the newest revision asks on the same wire, without a handshake.
	w.say(modern(2, "server/discover", nil))
	if a := w.hear(); a.ID != 2.0 || a.Result["resultType"] != "complete" {
		t.Error(a.raw)
	}
	w.say(modern(3, "tools/call", obj{"name": "get_overview"}))
	if a := w.hear(); a.ID != 3.0 || a.Result["resultType"] != "complete" || a.Result["isError"] != nil {
		t.Errorf("%.300s", a.raw)
	}
	w.say(strings.Replace(modern(4, "tools/list", nil), modernVersion, "2031-01-01", 1))
	if a := w.hear(); a.Error == nil || a.Error.Code != codeNotVersion {
		t.Error(a.raw)
	}

	// What is no message is said to be none, and the next one is read as before.
	w.say(`{"jsonrpc":`)
	if a := w.hear(); a.Error == nil || a.Error.Code != codeParse {
		t.Error(a.raw)
	}
	w.say(`{"jsonrpc":"2.0","id":5,"method":"ping","params":{"x":"` + strings.Repeat("a", maxMessage) + `"}}`)
	if a := w.hear(); a.Error == nil || a.Error.Code != codeRequest {
		t.Error(a.raw)
	}
	w.say("[" + request(6, "ping", obj{}) + "," + request(7, "ping", obj{}) + "]")
	if a := w.hear(); !strings.HasPrefix(a.raw, "[") || !strings.Contains(a.raw, `"id":7`) {
		t.Error(a.raw)
	}

	// Many at once: each has its answer, in any order.
	for i := range 60 {
		w.say(request(100+i, "tools/call", obj{"name": "search", "arguments": obj{"query": "cn001"}}))
	}
	seen := map[float64]bool{}
	for range 60 {
		a := w.hear()
		if text, bad := textOf(t, a.Result); bad || !strings.Contains(text, "cn001") {
			t.Errorf("%.300s", a.raw)
		}
		seen[a.ID.(float64)] = true
	}
	if len(seen) != 60 {
		t.Errorf("%d answers to 60 requests", len(seen))
	}

	// The last line may have no end, and has its answer still.
	if _, err := io.WriteString(w.in, request(8, "tools/call", obj{"name": "get_overview"})); err != nil {
		t.Fatal(err)
	}
	go w.in.Close()
	if a := w.hear(); a.ID != 8.0 || a.Result["isError"] != nil {
		t.Errorf("%.300s", a.raw)
	}
	if err := w.end(); err != nil {
		t.Error(err)
	}
}

// With readOnly the tools that read are there and no other, whatever the token may do.
func TestStdioReadOnly(t *testing.T) {
	l := newLab(t)
	w := connect(t, l.mcp, l.remote(admin), true)
	w.say(request(1, "tools/list", obj{}))
	for _, v := range w.hear().Result["tools"].([]any) {
		tool := v.(obj)
		if h := tool["annotations"].(obj); h["readOnlyHint"] != true || h["destructiveHint"] != false {
			t.Errorf("%s: %v", tool["name"], h)
		}
	}
	for _, tool := range l.mcp.tools {
		if !tool.reads {
			if text, bad := w.tool(tool.Name, obj{}); !bad || !strings.Contains(text, "only reads") {
				t.Errorf("%s: %s", tool.Name, text)
			}
		}
	}
	if text, bad := w.tool("api_call", obj{"operation": "createBackup"}); !bad || !strings.Contains(text, "only reads") {
		t.Error(text)
	}
	if text, bad := w.tool("list_backups", nil); bad || !strings.Contains(text, `"total":0`) {
		t.Error(text)
	}
}

// slow is an API that answers when it is told to, or when the call is given up.
type slow struct{ began, gone chan string }

func (s slow) Do(ctx context.Context, r *Request) (*Response, error) {
	s.began <- r.Path
	<-ctx.Done()
	s.gone <- r.Path
	return nil, ctx.Err()
}

// A call that the client gives up ends, and has no answer.
func TestCancel(t *testing.T) {
	api := slow{make(chan string, 9), make(chan string, 9)}
	w := connect(t, New("test", discard()), api, false)
	w.say(request("long", "tools/call", obj{"name": "list_issues"}))
	<-api.began
	// What names no call that runs is nothing.
	w.say(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"other"}}`, `{"jsonrpc":"2.0","method":"notifications/cancelled"}`)
	select {
	case <-api.gone:
		t.Fatal("another call was ended")
	case <-time.After(50 * time.Millisecond):
	}
	w.say(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"long","reason":"enough"}}`)
	<-api.gone
	w.say(request("next", "ping", obj{}))
	if a := w.hear(); a.ID != "next" {
		t.Errorf("an answer to what was given up: %s", a.raw)
	}
	if err := w.end(); err != nil {
		t.Error(err)
	}
}

// broken is an API that cannot be reached.
type broken struct{}

func (broken) Do(context.Context, *Request) (*Response, error) {
	return nil, errors.New("dial tcp 192.0.2.1:443: connect: no route to host")
}

// A server that is away is said to be, as the result of the tool.
func TestServerAway(t *testing.T) {
	w := connect(t, New("test", discard()), broken{}, false)
	for _, name := range []string{"list_issues", "api_search"} {
		if text, bad := w.tool(name, obj{"query": "x"}); !bad || !strings.Contains(text, "no route to host") {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// A client that went away without closing the input ends the server too.
func TestNobodyListens(t *testing.T) {
	inR, inW := io.Pipe()
	defer inW.Close()
	done := make(chan error, 1)
	go func() { done <- New("test", discard()).Serve(context.Background(), broken{}, false, nil, inR, deaf{}) }()
	io.WriteString(inW, request(1, "ping", obj{})+"\n")
	// The reader stands in a read until there is a line or an end, as with a real pipe.
	go io.WriteString(inW, request(2, "ping", obj{})+"\n")
	select {
	case err := <-done:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("it went on")
	}
}

// deaf is an output nobody reads.
type deaf struct{}

func (deaf) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
