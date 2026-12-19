package parse

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"strings"
	"time"
)

// maxNames is how many of a certificate's names are kept: a shared one can carry hundreds.
const maxNames = 20

// parseCertificates reads the certificates of the TLS ports, each under a line naming its port.
func parseCertificates(r *run) {
	s, ok := r.ok("certs")
	if !ok {
		r.fail([]string{"tls.certificates"}, "certs")
		return
	}
	rows := table{}
	add := func(endpoint string, l []string) {
		// A port that did not answer, or not over TLS, has nothing under its line.
		block, _ := pem.Decode([]byte(strings.Join(l, "\n") + "\n"))
		if block == nil {
			return
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return
		}
		names := append([]string{}, c.DNSNames...)
		for _, ip := range c.IPAddresses {
			names = append(names, ip.String())
		}
		if len(names) > maxNames {
			names = append(names[:maxNames], "...")
		}
		subject := nameOf(c.Subject)
		if subject == "" && len(names) > 0 {
			// Newer certificates leave the subject empty and only have the list of names.
			subject = names[0]
		}
		rows = append(rows, row{"endpoint": endpoint, "subject": subject, "issuer": nameOf(c.Issuer),
			"issued": c.NotBefore.UTC().Format(time.RFC3339), "expires": c.NotAfter.UTC().Format(time.RFC3339), "names": strings.Join(names, ", ")})
	}
	endpoint, from := "", 0
	all := lines(s.Out)
	for i, line := range all {
		name, found := strings.CutPrefix(line, "==> ")
		if !found {
			continue
		}
		if endpoint != "" {
			add(endpoint, all[from:i])
		}
		endpoint, from = strings.TrimSuffix(name, " <=="), i+1
	}
	if endpoint != "" {
		add(endpoint, all[from:])
	}
	sortRows(rows, "endpoint")
	r.set("tls.certificates", []any(rows))
}

// nameOf is what a certificate's subject or issuer is called: its common name, or else the
// organization.
func nameOf(n pkix.Name) string {
	if n.CommonName != "" {
		return n.CommonName
	}
	return strings.Join(n.Organization, ", ")
}
