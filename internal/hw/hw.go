// Package hw reads BMCs: over Redfish where the BMC has it, else over IPMI. It is the BMC side
// of collection; the collect package calls it through collect.BMCReader.
package hw

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/hw/ipmi"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
	"github.com/kanggu12/dcimsum/internal/kvm"
)

// Reader picks the protocol for each BMC and reads it.
type Reader struct {
	log     *slog.Logger
	redfish *redfish.Reader
	ipmi    *ipmi.Reader
}

// New makes a reader that logs to log.
func New(log *slog.Logger) collect.BMCReader {
	return NewReader(log)
}

// NewReader is New with the concrete type, for callers that set the readers' test hooks.
func NewReader(log *slog.Logger) *Reader {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reader{log: log, redfish: redfish.New(log), ipmi: ipmi.New(log)}
}

// Redfish and IPMI are the two readers, for tests that watch them.
func (r *Reader) Redfish() *redfish.Reader { return r.redfish }

// IPMI is the IPMI reader.
func (r *Reader) IPMI() *ipmi.Reader { return r.ipmi }

// Read reads a BMC with the protocol the target asks for. In auto mode Redfish comes first,
// and IPMI only when no Redfish service is there: a refused password or a changed certificate
// on Redfish is the answer, and trying IPMI after it would only add a failed login.
func (r *Reader) Read(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (string, *collect.Result, error) {
	switch t.Protocol {
	case "redfish":
		res, err := r.redfish.Read(ctx, t, scope)
		return "redfish", res, err
	case "ipmi":
		res, err := r.overIPMI(ctx, t, scope)
		return "ipmi", res, err
	case "", "auto":
		// Below.
	default:
		return "", nil, collect.Errorf(collect.NotConfigured, "unknown BMC protocol %q", t.Protocol)
	}
	res, err := r.redfish.Read(ctx, t, scope)
	if err == nil || !errors.Is(err, redfish.ErrNoService) {
		return "redfish", res, err
	}
	if perr := r.pinned(ctx, t, err); perr != nil {
		return "redfish", nil, perr
	}
	r.log.Debug("no Redfish on a BMC, trying IPMI", "device", t.Name, "err", err)
	res, ierr := r.overIPMI(ctx, t, scope)
	if ierr == nil {
		return "ipmi", res, nil
	}
	if collect.ClassOf(ierr) != collect.Unreachable && !errors.Is(ierr, ipmi.ErrNoJumpHost) {
		// IPMI answered (refused the password, the cipher suites, or stopped half way): its
		// failure is the one that counts.
		return "ipmi", nil, ierr
	}
	// Neither answered. The Redfish failure leads, as Redfish is what auto mode looks for
	// first, and the detail says what IPMI did.
	rf := &collect.Error{Class: collect.Unreachable, Detail: err.Error()}
	errors.As(err, &rf)
	detail := ierr.Error()
	var ip *collect.Error
	if errors.As(ierr, &ip) && ip.Detail != "" {
		detail = ip.Detail
	}
	cause := rf.Err
	if cause == nil {
		cause = err
	}
	return "redfish", nil, &collect.Error{Class: rf.Class, Detail: rf.Detail + "; IPMI: " + detail, Err: cause}
}

// overIPMI reads a BMC over IPMI: at the gateway that the way to it begins at, where that makes readings. IPMI asks for
// one sensor after the other, and a reading of a server goes back and forth some hundred times.
func (r *Reader) overIPMI(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (*collect.Result, error) {
	if t.Gateway != nil && t.Gateway.Reader != nil {
		return t.Gateway.Reader.ReadIPMI(ctx, t, scope)
	}
	return r.ipmi.Read(ctx, t, scope)
}

// pinKnower is a certificate check that can tell whether it has a certificate to compare with.
type pinKnower interface {
	Known(ctx context.Context, address string, port int) (bool, error)
}

// pinned is why a BMC that did not answer Redfish (err) is not asked over IPMI: nil when it may be.
// A certificate trusted there says that the BMC has Redfish. Gone now, it is down, or someone on
// the way keeps it from answering to be asked the weaker way, where no certificate is checked.
func (r *Reader) pinned(ctx context.Context, t collect.BMCTarget, err error) error {
	k, ok := t.Pins.(pinKnower)
	if !ok || t.TLS != "pin" {
		return nil
	}
	a, aerr := bmc.ParseAddress(t.Address)
	if aerr != nil || a.Scheme == "http" {
		return nil
	}
	known, kerr := k.Known(ctx, a.Host, a.PortOr(443))
	if kerr != nil {
		return &collect.Error{Class: collect.Internal, Detail: "checking the certificate", Err: kerr}
	}
	if !known {
		return nil
	}
	rf := &collect.Error{Class: collect.Unreachable, Detail: err.Error()}
	errors.As(err, &rf)
	return &collect.Error{Class: rf.Class, Detail: rf.Detail + "; IPMI is not tried, as a certificate is trusted there", Err: rf.Err}
}

// Look reads what a BMC says over Redfish without signing in; nil when it has no Redfish.
func (r *Reader) Look(ctx context.Context, address string, dial collect.Dialer) (*redfish.Service, error) {
	return r.redfish.Look(ctx, address, dial)
}

// Open signs in to a BMC for an order, with the protocol picked as Read picks it.
func (r *Reader) Open(ctx context.Context, t collect.BMCTarget, o collect.Order) (collect.BMCSession, error) {
	overIPMI := func() (collect.BMCSession, error) {
		s, err := r.ipmi.Open(ctx, t, o)
		if err != nil {
			return nil, err
		}
		return s, nil
	}
	if t.Protocol == "ipmi" {
		return overIPMI()
	}
	if t.Protocol != "redfish" && t.Protocol != "" && t.Protocol != "auto" {
		return nil, collect.Errorf(collect.NotConfigured, "unknown BMC protocol %q", t.Protocol)
	}
	s, err := r.redfish.Open(ctx, t)
	if err == nil {
		return s, nil
	}
	if t.Protocol == "redfish" || !errors.Is(err, redfish.ErrNoService) {
		return nil, err
	}
	if perr := r.pinned(ctx, t, err); perr != nil {
		return nil, perr
	}
	i, ierr := overIPMI()
	if ierr == nil || (collect.ClassOf(ierr) != collect.Unreachable && !errors.Is(ierr, ipmi.ErrNoJumpHost)) {
		return i, ierr
	}
	// Neither answered: Redfish's failure leads, as in Read.
	return nil, err
}

// Serial opens the machine's serial port, which BMCs pass on over IPMI whatever else they speak.
func (r *Reader) Serial(ctx context.Context, t collect.BMCTarget, force bool) (collect.Terminal, error) {
	return r.ipmi.Serial(ctx, t, force)
}

// Graphical opens the BMC's graphical console: plain VNC on a TCP port, 5900 unless the way says
// another, or OpenBMC's websocket on the HTTPS port of the BMC's address, whose certificate is
// checked as Redfish checks it. Both go through the BMC's access path.
func (r *Reader) Graphical(ctx context.Context, t collect.BMCTarget, way collect.KVMWay) (io.ReadWriteCloser, error) {
	a, err := bmc.ParseAddress(t.Address)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "the BMC address of %s is not an address", t.Name)
	}
	k := kvm.Target{Way: way.Kind, Host: a.Host, Port: way.Port, Username: t.Username, Password: t.Password, Dial: t.Dial}
	switch way.Kind {
	case kvm.VNC:
		if k.Port == 0 {
			k.Port = kvm.DefaultPort
		}
	case kvm.WebSocket:
		// The port of a URL or of a bare address is that of Redfish, which is the same server.
		https := 443
		if t.Protocol != "ipmi" || a.Scheme != "" {
			https = a.PortOr(443)
		}
		if k.Port == 0 {
			k.Port = https
		}
		if k.Port != https {
			// The account goes with the request, and a pin is trusted at first sight: another port
			// is one whose certificate was trusted already, or none, as where the BMC's address is a
			// host of many it may be another machine's.
			known, err := knownPin(ctx, t, a.Host, k.Port)
			if err != nil {
				return nil, err
			}
			if !known {
				return nil, collect.Errorf(collect.NotConfigured, "the KVM's websocket is opened on the BMC's HTTPS port %d, or on a port whose certificate dcimsum trusts already; port %d is neither", https, k.Port)
			}
		}
		if k.TLS, err = redfish.TLSConfig(t, a.Host, k.Port); err != nil {
			return nil, err
		}
	}
	return kvm.Open(ctx, k)
}

// knownPin tells whether the certificate of a port of the BMC's host was trusted already, through the
// BMC's access path.
func knownPin(ctx context.Context, t collect.BMCTarget, host string, port int) (bool, error) {
	k, ok := t.Pins.(interface {
		Known(ctx context.Context, address string, port int) (bool, error)
	})
	if !ok {
		// A store that cannot say has trusted nothing.
		return false, nil
	}
	known, err := k.Known(ctx, host, port)
	if err != nil {
		return false, &collect.Error{Class: collect.Internal, Detail: "reading the trusted certificates", Err: err}
	}
	return known, nil
}

// Answers tells whether a BMC answers the protocol it was last talked to with, without signing
// in to it.
func (r *Reader) Answers(ctx context.Context, t collect.BMCTarget, source string) bool {
	if source == "ipmi" {
		return r.ipmi.Answers(ctx, t)
	}
	return r.redfish.Answers(ctx, t)
}

// Keys are the facts a read of a scope reports or notes as missing. A status read covers the
// machine's state only; the manager must not take the inventory facts that a status read
// leaves out as gone.
func Keys(scope collect.Scope) []string { return bmc.Keys(scope) }

// Owns tells whether a read of a scope is responsible for a fact.
func Owns(scope collect.Scope, key string) bool { return bmc.Owns(scope, key) }

// Ways are where the protocols of a recorded BMC address listen: HTTPS for Redfish, UDP 623 for
// IPMI, both in auto mode. A port written after a bare address is for whichever protocol is
// used; the port of a URL is for Redfish only, as Read takes it.
func (r *Reader) Ways(address, protocol string) ([]collect.Way, error) {
	a, err := bmc.ParseAddress(address)
	if err != nil {
		return nil, err
	}
	var out []collect.Way
	if protocol != "ipmi" {
		port := 443
		if a.Scheme == "http" {
			port = 80
		}
		out = append(out, collect.Way{Source: "redfish", Network: "tcp", Host: a.Host, Port: a.PortOr(port)})
	}
	if protocol != "redfish" {
		port := 623
		if a.Scheme == "" {
			port = a.PortOr(port)
		}
		out = append(out, collect.Way{Source: "ipmi", Network: "udp", Host: a.Host, Port: port})
	}
	return out, nil
}
