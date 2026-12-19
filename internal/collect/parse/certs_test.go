package parse

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// made is a certificate made for the test, as openssl prints one.
func made(t *testing.T, c x509.Certificate) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c.SerialNumber = big.NewInt(7)
	c.NotBefore, c.NotAfter = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	der, err := x509.CreateCertificate(rand.Reader, &c, &c, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestCertificates(t *testing.T) {
	out := "==> *:443 <==\n" + made(t, x509.Certificate{Subject: pkix.Name{CommonName: "www.example.net"}, DNSNames: []string{"www.example.net", "example.net"}}) +
		// A port that speaks something else answers with nothing.
		"==> *:9090 <==\n" +
		// No subject: the first of its names stands for it.
		"==> 192.0.2.7:8443 <==\n" + made(t, x509.Certificate{DNSNames: []string{"only.example.net"}}) +
		"==> 192.0.2.8:8443 <==\n-----BEGIN CERTIFICATE-----\nbm90IG9uZQ==\n-----END CERTIFICATE-----\n"
	res := Parse(build("no", true, sec{"certs", "0", out}))
	checkContract(t, "certificates", res)
	r := rows(t, res, "tls.certificates")
	if len(r) != 2 {
		t.Fatalf("certificates %v", r)
	}
	c := find(r, "endpoint", "*:443")
	if c["subject"] != "www.example.net" || c["issuer"] != "www.example.net" || c["names"] != "www.example.net, example.net" || c["issued"] != "2026-01-02T03:04:05Z" || c["expires"] != "2027-01-02T03:04:05Z" {
		t.Errorf("certificate %v", c)
	}
	if c := find(r, "endpoint", "192.0.2.7:8443"); c["subject"] != "only.example.net" {
		t.Errorf("no subject %v", c)
	}
	// Without openssl the fact is missing and says why.
	if res := Parse(build("no", true, sec{"certs", "absent", ""})); res.Missing["tls.certificates"] == "" || res.Facts["tls.certificates"] != nil {
		t.Errorf("absent: %v", res.Missing["tls.certificates"])
	}
}
