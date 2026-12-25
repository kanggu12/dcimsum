package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
)

// Readings that are made at a gateway. A reading over SNMP or IPMI asks one question after the other, some hundred of
// them, and each waits for the line there and back. Made where the devices are, by the same code, it is one request and
// what came of it.

// ReadRequest is a reading that a gateway is to make: one of SNMP and IPMI is set. The secret of the device is in it, and
// is held at the gateway for as long as the reading takes.
type ReadRequest struct {
	SNMP *collect.SNMPTarget `json:"snmp,omitempty"`
	IPMI *collect.BMCTarget  `json:"ipmi,omitempty"`
	// Scope is of IPMI; a target of SNMP has its own.
	Scope collect.Scope `json:"scope,omitempty"`
	// WithinMS is how long whoever asks will wait.
	WithinMS int64 `json:"within_ms"`
}

// ReadAnswer is what came of it: a result, a failure, or both for one that broke off half way.
type ReadAnswer struct {
	Result *collect.Result `json:"result,omitempty"`
	Error  *ReadError      `json:"error,omitempty"`
}

// ReadError is a *collect.Error as it goes over the line.
type ReadError struct {
	Class  string `json:"class"`
	Detail string `json:"detail"`
}

// What the answers of a gateway may take of the memory here, whoever holds its token. A chassis with 4,000 ports and
// 50,000 addresses comes to 15 MB of JSON with 340,000 values in it, 10 MB of which are the raw output, and a switch of
// 48 ports to 250 KB with 3,800; the readers give up at 8,192 ports and 100,000 addresses.
const (
	maxAnswer = 24 << 20
	maxValues = 700_000
	// smallAnswer and smallValues are up to where any number of answers are unpacked at once. Of larger ones a gateway has
	// one in memory at a time, until it is stored.
	smallAnswer = 512 << 10
	smallValues = 10_000
	// storedWithin is how long the next large one waits for that at the most.
	storedWithin = time.Minute
)

// unpack reads a packed JSON text of at most so many bytes and values, and gives how many it has. held is what it takes
// before it goes on with a large one, nil for whoever reads one at a time.
func unpack(r io.Reader, most, values int, held func() error) ([]byte, int, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, 0, err
	}
	var b bytes.Buffer
	if _, err := io.Copy(&b, io.LimitReader(z, smallAnswer)); err != nil {
		return nil, 0, err
	}
	large := b.Len() == smallAnswer
	if large && held != nil {
		if err := held(); err != nil {
			return nil, 0, err
		}
	}
	if _, err := io.Copy(&b, io.LimitReader(z, int64(most-b.Len()+1))); err != nil {
		return nil, 0, err
	}
	n := 0
	if b.Len() <= most {
		n = bound.Values(b.Bytes(), values+1)
	}
	if b.Len() > most || n > values {
		return nil, 0, errTooMuch
	}
	if !large && n > smallValues && held != nil {
		if err := held(); err != nil {
			return nil, 0, err
		}
	}
	return b.Bytes(), n, nil
}

// errTooMuch is for more than any device says.
var errTooMuch = errors.New("the gateway sent more than a reading has")

// reader makes readings at a gateway (collect.GatewayReader).
type reader struct {
	h *Hub
	g *collect.Gateway
}

func (r reader) ReadSNMP(ctx context.Context, t collect.SNMPTarget) (*collect.Result, error) {
	return r.h.read(ctx, r.g, ReadRequest{SNMP: &t})
}

func (r reader) ReadIPMI(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (*collect.Result, error) {
	return r.h.read(ctx, r.g, ReadRequest{IPMI: &t, Scope: scope})
}

func (h *Hub) read(ctx context.Context, to *collect.Gateway, q ReadRequest) (*collect.Result, error) {
	q.WithinMS = (90 * time.Second).Milliseconds()
	if end, ok := ctx.Deadline(); ok {
		left := time.Until(end)
		if q.SNMP != nil {
			// What it has read by then is an answer too, and needs some of the time for its way.
			left -= min(max(left/10, time.Second), 5*time.Second, left/2)
		}
		q.WithinMS = left.Milliseconds()
	}
	var tried []*link
	for {
		// The secret goes to a program of this version alone, which reads the device as the server would.
		l := h.firstOf(to.ID, h.o.Version, tried)
		if l == nil {
			return nil, offline(to.Name)
		}
		ch, err := l.open(ctx, Read, nil)
		if errors.Is(err, errGone) {
			tried = append(tried, l)
			continue
		}
		if err != nil {
			return nil, l.told(err, to.Name, "udp", "")
		}
		res, err := l.g.exchange(ctx, ch, q)
		if e := (*collect.Error)(nil); errors.As(err, &e) && collect.NotAllowed(e.Class) {
			// It does not say its name, which is what the server calls it.
			if why, ok := strings.CutPrefix(e.Detail, "the gateway "); ok {
				e.Detail = "the gateway " + to.Name + " " + why
			}
		}
		return res, err
	}
}

// exchange sends a request down a channel and reads what comes of it. Closing the channel is what ends a reading that
// nobody waits for any more.
func (g *gate) exchange(ctx context.Context, ch ssh.Channel, q ReadRequest) (*collect.Result, error) {
	defer ch.Close()
	defer context.AfterFunc(ctx, func() { ch.Close() })()
	broke := func(err error) error {
		if ctx.Err() != nil {
			return &collect.Error{Class: collect.Timeout, Detail: "the reading at the gateway did not finish in its time", Err: ctx.Err()}
		}
		return &collect.Error{Class: collect.Unreachable, Detail: "the reading at the gateway broke off", Err: err}
	}
	if err := json.NewEncoder(ch).Encode(q); err != nil {
		return nil, broke(err)
	}
	if err := ch.CloseWrite(); err != nil {
		return nil, broke(err)
	}
	let := func() {}
	kept := false
	defer func() {
		if !kept {
			let()
		}
	}()
	b, _, err := unpack(ch, maxAnswer, maxValues, func() error {
		select {
		case g.large <- struct{}{}:
			let = sync.OnceFunc(func() { <-g.large })
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if errors.Is(err, errTooMuch) {
		return nil, &collect.Error{Class: collect.Protocol, Err: err}
	}
	if err != nil {
		return nil, broke(err)
	}
	var a ReadAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, &collect.Error{Class: collect.Protocol, Detail: "the gateway sent something that is no reading", Err: err}
	}
	if a.Result != nil {
		source := collect.SourceSNMP
		if q.IPMI != nil {
			source = collect.SourceBMC
		}
		a.Result.From(source)
		// Whoever stores it says so. Whoever only looks at it lets go of it before long.
		a.Result.UntilStored(let)
		time.AfterFunc(storedWithin, let)
		kept = true
	}
	if a.Error != nil {
		return a.Result, &collect.Error{Class: plain(a.Error.Class), Detail: plain(a.Error.Detail)}
	}
	if a.Result == nil {
		return nil, collect.Errorf(collect.Protocol, "the gateway sent a reading with nothing in it")
	}
	return a.Result, nil
}

// SendAnswer is the other end of exchange: what a reading came to goes back.
func SendAnswer(ch ssh.Channel, res *collect.Result, err error) error {
	a := ReadAnswer{Result: res}
	if err != nil {
		a.Error = &ReadError{Class: collect.ClassOf(err), Detail: err.Error()}
		var ce *collect.Error
		if errors.As(err, &ce) && ce.Detail != "" {
			a.Error.Detail = ce.Detail
			if ce.Err != nil {
				a.Error.Detail += ": " + ce.Err.Error()
			}
		}
	}
	z := gzip.NewWriter(ch)
	if err := json.NewEncoder(z).Encode(a); err != nil {
		return fmt.Errorf("sending a reading: %w", err)
	}
	if err := z.Close(); err != nil {
		return err
	}
	return ch.CloseWrite()
}
