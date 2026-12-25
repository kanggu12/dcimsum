package gateway

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"golang.org/x/crypto/ssh"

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

// maxAnswer is the most a reading may be once it is unpacked. The largest have the raw output of a switch with thousands
// of ports in them.
const maxAnswer = 64 << 20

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
		q.WithinMS = time.Until(end).Milliseconds()
	}
	var tried []*link
	for {
		l := h.first(to.ID, tried)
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
		return exchange(ctx, ch, q)
	}
}

// exchange sends a request down a channel and reads what comes of it. Closing the channel is what ends a reading that
// nobody waits for any more.
func exchange(ctx context.Context, ch ssh.Channel, q ReadRequest) (*collect.Result, error) {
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
	z, err := gzip.NewReader(ch)
	if err != nil {
		return nil, broke(err)
	}
	b, err := io.ReadAll(io.LimitReader(z, maxAnswer+1))
	if err != nil {
		return nil, broke(err)
	}
	if len(b) > maxAnswer {
		return nil, collect.Errorf(collect.Protocol, "the gateway sent more than a reading has")
	}
	var a ReadAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, &collect.Error{Class: collect.Protocol, Detail: "the gateway sent something that is no reading", Err: err}
	}
	if a.Result != nil && a.Result.Facts == nil {
		a.Result.Facts = map[string]any{}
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
