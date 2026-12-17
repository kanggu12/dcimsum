package redfish

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"syscall"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/stmcginnis/gofish/schemas"
)

// classify turns any error from talking to a BMC into an *collect.Error with the class the
// pages show and the manager acts on. what says what was being done, for the detail.
func classify(err error, what string) *collect.Error {
	var ce *collect.Error
	if errors.As(err, &ce) {
		var he *collect.HopError
		if errors.As(err, &he) {
			// A jump host on the way failed. Its class stays, and so does the host: the
			// manager counts a refused credential against the jump host's, not the BMC's.
			return &collect.Error{Class: ce.Class, Detail: what, Err: err}
		}
		// Already classified: a pin that changed, or an access path that failed.
		return ce
	}
	var se *schemas.Error
	if errors.As(err, &se) {
		// A reply with an HTTP error status, from gofish.
		return statusError(se.HTTPReturnedStatusCode, what)
	}
	var coll *schemas.CollectionError
	if errors.As(err, &coll) && len(coll.Failures) > 0 {
		// Some members of a collection failed. The worst of them decides: an auth
		// failure on one member is an auth failure.
		return worstOf(coll.Failures, what)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return &collect.Error{Class: collect.Timeout, Detail: what + ": no answer in time", Err: err}
	case errors.Is(err, context.Canceled):
		return &collect.Error{Class: collect.Timeout, Detail: what + ": stopped", Err: err}
	case errors.Is(err, syscall.ECONNREFUSED):
		return &collect.Error{Class: collect.Unreachable, Detail: what + ": connection refused", Err: err}
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return &collect.Error{Class: collect.Unreachable, Detail: what + ": no route to the BMC", Err: err}
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return &collect.Error{Class: collect.Unreachable, Detail: what + ": the name does not resolve", Err: err}
	}
	if isCertError(err) {
		// verify mode only: the certificate does not chain to a trusted root or does not
		// name the host. A setting to fix (pin it, or install the CA), not a network fault.
		return &collect.Error{Class: collect.Protocol, Detail: what + ": the BMC certificate is not trusted by this system", Err: err}
	}
	var rh tls.RecordHeaderError
	if errors.As(err, &rh) {
		// Something answered on the port, but not TLS.
		return &collect.Error{Class: collect.Unsupported, Detail: what + ": the port does not speak TLS", Err: err}
	}
	var alert tls.AlertError
	if errors.As(err, &alert) {
		// TLS, but no version or cipher both sides accept.
		return &collect.Error{Class: collect.Unsupported, Detail: what + ": the TLS handshake was refused", Err: err}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) {
		// The BMC hung up; small BMC web servers do this when busy.
		return &collect.Error{Class: collect.Unreachable, Detail: what + ": the BMC closed the connection", Err: err}
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syn) || errors.As(err, &typ) {
		return &collect.Error{Class: collect.Protocol, Detail: what + ": the BMC sent JSON that is not Redfish", Err: err}
	}
	if strings.Contains(strings.ToLower(err.Error()), "connection refused") {
		// Refused at the far end of an access path: the jump host's SSH server reports it
		// in its own words, not as a socket error.
		return &collect.Error{Class: collect.Unreachable, Detail: what + ": connection refused", Err: err}
	}
	var op *net.OpError
	if errors.As(err, &op) {
		// Any other socket failure.
		return &collect.Error{Class: collect.Unreachable, Detail: what, Err: err}
	}
	return &collect.Error{Class: collect.Protocol, Detail: what, Err: err}
}

// errForbidden marks a 403: the BMC knows the account and its role may not do this. Once
// signed in, that is about one resource, not about the credential.
var errForbidden = errors.New("the account's role may not read this")

// statusError is the failure an HTTP status means.
func statusError(status int, what string) *collect.Error {
	switch {
	case status == http.StatusForbidden:
		return &collect.Error{Class: collect.AuthFailed, Detail: fmt.Sprintf("%s: the BMC refused the credential (%d)", what, status), Err: errForbidden}
	case status == http.StatusUnauthorized:
		return collect.Errorf(collect.AuthFailed, "%s: the BMC refused the credential (%d)", what, status)
	case status == http.StatusServiceUnavailable || status == http.StatusTooManyRequests:
		return collect.Errorf(collect.Protocol, "%s: the BMC is busy (%d)", what, status)
	default:
		return collect.Errorf(collect.Protocol, "%s: the BMC answered %d", what, status)
	}
}

// worstOf classifies the failures of a collection and keeps the one that matters most.
func worstOf(failures map[string]error, what string) *collect.Error {
	// Sorted, so the same failures give the same detail every time.
	links := make([]string, 0, len(failures))
	for l := range failures {
		links = append(links, l)
	}
	sort.Strings(links)
	rank := map[string]int{collect.AuthFailed: 5, collect.TLSPinChanged: 5, collect.Timeout: 4, collect.Unreachable: 3}
	var worst *collect.Error
	for _, l := range links {
		e := classify(failures[l], fmt.Sprintf("%s (%s)", what, l))
		if worst == nil || rank[e.Class] > rank[worst.Class] {
			worst = e
		}
	}
	return worst
}

// isTimeout reports a network timeout.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// isCertError reports a certificate that failed verification.
func isCertError(err error) bool {
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	return errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &invalid) || errors.As(err, &verify)
}

// absent says a failure means no Redfish here, so auto mode should try IPMI: nothing
// answered, or what answered is not a Redfish service. A changed pin, an untrusted
// certificate or a refused password mean Redfish is there and IPMI is not the answer.
func absent(e *collect.Error) bool {
	switch e.Class {
	case collect.Unreachable, collect.Timeout, collect.Unsupported:
		return true
	}
	return false
}

// fatal says a failure while reading one part should end the whole read: once the
// credential is refused or the BMC stopped answering, the other parts would fail the same
// way, and trying them only adds failed logins or waiting.
func fatal(e *collect.Error) bool {
	switch e.Class {
	case collect.AuthFailed, collect.TLSPinChanged, collect.Timeout, collect.Unreachable:
		return true
	}
	return false
}
