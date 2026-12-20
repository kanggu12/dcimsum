package collect

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/kanggu12/dcimsum/internal/outbound"
)

// OfWeb is why a request over HTTP got no answer, as a class, with the reason in words. The address
// is not in them: whoever shows them has it already.
func OfWeb(err error) (class, why string) {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	if closed, ok := outbound.Refused(err); ok {
		return NotConfigured, closed.Error()
	}
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var ne net.Error
	class = Unreachable
	switch {
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &verify):
		class = Certificate
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		class = Protocol
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		class = Timeout
	}
	return class, err.Error()
}
