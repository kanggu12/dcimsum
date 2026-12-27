package mcp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
)

// atOnce is how many tools run at the same time for one client. More wait their turn.
const atOnce = 16

// goodbye is how long calls that still run have, once the client has closed the input.
const goodbye = 10 * time.Second

// Serve answers the messages on in, one on a line, on out, until in ends. Calls run beside each
// other, so a long one does not hold up the rest.
func (s *Server) Serve(ctx context.Context, api API, readOnly bool, parts []string, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := &pipe{server: s, caller: &caller{api: api, readOnly: readOnly, parts: parts}, out: out, stop: cancel,
		running: map[string]context.CancelFunc{}, turn: make(chan struct{}, atOnce)}
	r := bufio.NewReaderSize(in, 64<<10)
	for ctx.Err() == nil {
		line, err := readLine(r)
		switch {
		case errors.Is(err, errLongLine):
			p.write(failed(nil, codeRequest, "The message is over 4 MB."))
			continue
		case len(line) > 0:
			p.take(ctx, line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return err
			}
			break
		}
	}
	// The client is done. What runs is let end, so that a program that writes its questions and
	// closes the input has its answers, but not for long.
	done := make(chan struct{})
	go func() {
		p.calls.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(goodbye):
		cancel()
		<-done
	case <-ctx.Done():
		<-done
	}
	return p.failure()
}

// errLongLine is a line over maxMessage, which was passed over.
var errLongLine = errors.New("the line is too long")

// readLine reads one line without its end. The last one may have none, and comes with io.EOF.
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	long := false
	for {
		part, err := r.ReadSlice('\n')
		if long = long || len(line)+len(part) > maxMessage; !long {
			line = append(line, part...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if long && err == nil {
			return nil, errLongLine
		}
		return bytes.TrimSpace(line), err
	}
}

// pipe is one client on the other end of standard input and output.
type pipe struct {
	server *Server
	caller *caller
	stop   context.CancelFunc
	calls  sync.WaitGroup
	turn   chan struct{}

	// mu guards what follows: answers are written whole, one after another.
	mu  sync.Mutex
	out io.Writer
	err error
	// running are the calls that have no answer yet, by the id of their request.
	running map[string]context.CancelFunc
}

// take does what one line asks.
func (p *pipe) take(ctx context.Context, line []byte) {
	if line[0] == '[' {
		p.calls.Add(1)
		go func() {
			defer p.calls.Done()
			replies, bad := p.server.batch(ctx, p.caller, line)
			if bad != nil {
				p.write(bad)
			} else if len(replies) > 0 {
				p.write(replies)
			}
		}()
		return
	}
	m, in, bad := read(line)
	if bad != nil {
		p.write(bad)
		return
	}
	if !m.asks() {
		if m.Method == "notifications/cancelled" {
			p.cancel(string(bytes.TrimSpace(in.RequestID)))
		}
		return
	}
	modern := isModern(m, in)
	if modern {
		if bad := checkModern(m, in); bad != nil {
			p.write(bad)
			return
		}
	}
	if m.Method != "tools/call" {
		p.write(p.server.answer(ctx, p.caller, m, in, modern))
		return
	}
	id := string(m.ID)
	ctx, cancel := context.WithCancel(ctx)
	p.mu.Lock()
	p.running[id] = cancel
	p.mu.Unlock()
	p.calls.Add(1)
	go func() {
		defer p.calls.Done()
		defer cancel()
		select {
		case p.turn <- struct{}{}:
			defer func() { <-p.turn }()
		case <-ctx.Done():
		}
		r := p.server.answer(ctx, p.caller, m, in, modern)
		p.mu.Lock()
		_, wanted := p.running[id]
		delete(p.running, id)
		p.mu.Unlock()
		// One the client gave up gets no answer: it has forgotten the id.
		if wanted {
			p.write(r)
		}
	}()
}

// cancel ends the call of a request.
func (p *pipe) cancel(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if stop := p.running[id]; stop != nil {
		delete(p.running, id)
		stop()
	}
}

// write sends one message. Nothing else is ever written to the client.
func (p *pipe) write(v any) {
	b, err := marshal(v)
	if err != nil {
		p.server.log.Error("an answer could not be written", "error", err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return
	}
	if _, err := p.out.Write(slices.Concat(b, []byte("\n"))); err != nil {
		// Nobody listens any more.
		p.err = err
		p.stop()
	}
}

// failure is why answers could not be written, if they could not.
func (p *pipe) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}
