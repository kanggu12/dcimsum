package outbound

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
)

// Trust trusts the system's authorities, and those of ca in PEM beside them.
func Trust(ca, name string) (*tls.Config, error) {
	c := &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}
	if ca == "" {
		return c, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM([]byte(ca)) {
		return nil, errors.New("there is no certificate in PEM in what is to be trusted")
	}
	c.RootCAs = pool
	return c, nil
}

// Pinned is c for one server, whose own certificate may be what is trusted: domain controllers have
// often made theirs by themselves, with no name in it that a certificate is checked by. One that is
// not exactly among those of ca has to be in order as any other.
func Pinned(c *tls.Config, ca, host string) *tls.Config {
	var own [][]byte
	for rest := []byte(ca); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		own = append(own, b.Bytes)
	}
	// What the library would check is checked below.
	c.InsecureSkipVerify = true
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("the server shows no certificate")
		}
		leaf := cs.PeerCertificates[0]
		if slices.ContainsFunc(own, func(b []byte) bool { return bytes.Equal(b, leaf.Raw) }) {
			return nil
		}
		between := x509.NewCertPool()
		for _, v := range cs.PeerCertificates[1:] {
			between.AddCert(v)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: c.RootCAs, Intermediates: between}); err != nil {
			return &tls.CertificateVerificationError{UnverifiedCertificates: cs.PeerCertificates, Err: err}
		}
		return nil
	}
	return c
}

// PEM is what a person pastes as a certificate to trust: PEM, or PEM in base64 once more, which is
// how a kubeconfig and the secrets of Kubernetes have it. Text that is neither comes back as it is,
// for Trust to refuse.
func PEM(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "-----BEGIN") {
		return text
	}
	b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
	if err != nil || !bytes.Contains(b, []byte("-----BEGIN")) {
		return text
	}
	return strings.TrimSpace(string(b))
}
