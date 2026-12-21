package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/importer/opendcimtest"
)

// An openDCIM is tried, stored with its key sealed, previewed, taken in and taken in again; the key
// goes to that openDCIM and nowhere else, and only to the address and user it was given for.
func TestOpenDCIMs(t *testing.T) {
	o := opendcimtest.Serve(t, opendcimtest.APIKeys)
	e := newEnv(t)
	var logs bytes.Buffer
	e.srv.log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	a := e.setup()
	in := map[string]any{"name": "North", "url": o.URL + "/index.php", "auth": "key", "user": opendcimtest.User, "secret": opendcimtest.Key}

	// It changes the whole inventory: an admin's to do, and to see.
	op := e.user(a, "olga", "operator")
	op.do("POST", "/opendcims", in).want(t, 403)
	op.do("GET", "/opendcims", nil).want(t, 403)
	op.do("POST", "/opendcims/try", in).want(t, 403)

	// It stands on this host, which the server reads only when it was started to.
	if r := a.do("POST", "/opendcims/try", in).want(t, 422); r.field() != "url" || !strings.Contains(string(r.raw), "--allow-this-host") {
		t.Fatalf("%s", r.raw)
	}
	e.srv.cfg.AllowThisHost = true

	// Tried before it is stored: one request, and a wrong key or way of signing in is the field to fix.
	if r := a.do("POST", "/opendcims/try", in).want(t, 200); r.body["data_centers"] != 2.0 {
		t.Fatalf("%s", r.raw)
	}
	// The name keeps its small first letter where the message begins with it.
	wrong := map[string]any{"name": "North", "url": o.URL, "auth": "key", "user": opendcimtest.User, "secret": "of nobody"}
	if r := a.do("POST", "/opendcims/try", wrong).want(t, 422, "invalid"); r.field() != "secret" || strings.Contains(string(r.raw), "of nobody") || !strings.Contains(string(r.raw), `"openDCIM at `) {
		t.Fatalf("%s", r.raw)
	}
	wrong["auth"], wrong["secret"] = "basic", opendcimtest.Password
	if r := a.do("POST", "/opendcims/try", wrong).want(t, 422, "invalid"); r.field() != "auth" {
		t.Fatalf("%s", r.raw)
	}
	for _, missing := range []string{"secret", "url", "user", "name"} {
		half := map[string]any{"name": "North", "url": o.URL, "auth": "key", "user": opendcimtest.User, "secret": opendcimtest.Key}
		delete(half, missing)
		if r := a.do("POST", "/opendcims", half).want(t, 422); !strings.Contains(string(r.raw), missing) {
			t.Errorf("without %s: %s", missing, r.raw)
		}
	}
	a.do("POST", "/opendcims", map[string]any{"name": "x", "url": o.URL, "user": "u", "secret": "x", "ca": "no certificate"}).want(t, 422, "invalid")
	a.do("POST", "/opendcims", map[string]any{"name": "x", "url": o.URL, "user": "u", "secret": "x", "weights": "stone"}).want(t, 422)
	a.do("POST", "/opendcims", map[string]any{"name": "x", "url": "https://admin:pw@dcim.example.net", "user": "u", "secret": "x"}).want(t, 422, "invalid")

	made := a.do("POST", "/opendcims", in).want(t, 201)
	path := fmt.Sprintf("/opendcims/%v", made.body["id"])
	if made.body["url"] != o.URL || made.body["has_secret"] != true || made.body["weights"] != "lb" || made.body["imported_at"] != nil ||
		strings.Contains(string(made.raw), opendcimtest.Key) {
		t.Fatalf("%s", made.raw)
	}
	a.do("POST", "/opendcims", in).want(t, 409, "taken")
	if l := a.do("GET", "/opendcims", nil).want(t, 200); l.body["total"] != 1.0 {
		t.Fatalf("%s", l.raw)
	}

	// The preview stores nothing; the problem of the second device of a label stops the import.
	r := a.do("POST", path+"/import", map[string]any{"dry_run": true}).want(t, 200)
	res := r.body["result"].(map[string]any)
	if res["applied"] != false || len(res["problems"].([]any)) != 1 || r.body["read"].(map[string]any)["devices"] != 19.0 || len(r.body["notes"].([]any)) != 8 {
		t.Fatalf("%.2000s", r.raw)
	}
	if p := res["problems"].([]any)[0].(map[string]any); p["entity"] != "opendcim" || p["key"] != "device NRTH-R660-01 (id 14)" {
		t.Fatalf("%v", p)
	}
	a.do("POST", path+"/import", nil).want(t, 200)
	if n := e.do(a, "/overview")["devices"].(float64); n != 0 {
		t.Fatalf("%v devices stored with a problem", n)
	}
	// Leaving it out, the rest goes in, and the openDCIM says when.
	r = a.do("POST", path+"/import", map[string]any{"skip_problems": true}).want(t, 200)
	if res := r.body["result"].(map[string]any); res["applied"] != true || len(r.body["left_out"].([]any)) != 1 {
		t.Fatalf("%.2000s", r.raw)
	}
	if n := e.do(a, "/overview")["devices"].(float64); n != 18 {
		t.Fatalf("%v devices", n)
	}
	stored := a.do("GET", path, nil).want(t, 200)
	if stored.body["imported_at"] == nil || stored.body["version"] != 1.0 {
		t.Fatalf("%s", stored.raw)
	}
	if r := a.do("GET", "/devices?q=NRTH-SW01", nil).want(t, 200); !strings.Contains(string(r.raw), `"host_ip":"10.10.0.2"`) || !strings.Contains(string(r.raw), `"rack_name":"A01"`) {
		t.Fatalf("%s", r.raw)
	}
	// Again, to update: openDCIM has not changed, so nothing does.
	r = a.do("POST", path+"/import", map[string]any{"skip_problems": true, "mode": "update"}).want(t, 200)
	for entity, c := range r.body["result"].(map[string]any)["counts"].(map[string]any) {
		if c := c.(map[string]any); c["created"].(float64)+c["updated"].(float64) != 0 {
			t.Fatalf("%s changed on a second read: %v", entity, c)
		}
	}

	// The stored key goes with these settings only: another address, user, certificate authority
	// or check of the certificate needs it again, as the key would otherwise go to whoever takes
	// the address's name under TLS of their own.
	etagOf := func() string { return a.do("GET", path, nil).want(t, 200).header.Get("ETag") }
	same := map[string]any{"name": "North", "url": o.URL, "auth": "key", "user": opendcimtest.User, "description": "the north building", "id": made.body["id"]}
	if r := a.do("POST", "/opendcims/try", same).want(t, 200); r.body["data_centers"] != 2.0 {
		t.Fatalf("%s", r.raw)
	}
	for field, value := range map[string]any{"url": "http://dcim.example.net", "user": "dcim", "auth": "basic", "insecure_tls": true, "ca": testCA(t)} {
		moved := map[string]any{"name": "North", "url": o.URL, "auth": "key", "user": opendcimtest.User, "id": made.body["id"]}
		moved[field] = value
		if r := a.do("POST", "/opendcims/try", moved).want(t, 422, "required"); r.field() != "secret" {
			t.Errorf("%s: %s", field, r.raw)
		}
		delete(moved, "id")
		if r := a.do("PUT", path, moved, "If-Match", etagOf()).want(t, 422, "required"); r.field() != "secret" {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
	delete(same, "id")
	a.do("PUT", path, same, "If-Match", etagOf()).want(t, 200)
	a.do("PUT", path, same, "If-Match", `"1"`).want(t, 409, "version_conflict")

	// A key openDCIM no longer takes is the field to fix.
	same["secret"] = "an old key"
	a.do("PUT", path, same, "If-Match", etagOf()).want(t, 200)
	if r := a.do("POST", path+"/import", map[string]any{"dry_run": true}).want(t, 422, "invalid"); r.field() != "secret" {
		t.Fatalf("%s", r.raw)
	}
	a.do("DELETE", path, nil, "If-Match", etagOf()).want(t, 204)
	if e.do(a, "/overview")["devices"].(float64) != 18 {
		t.Error("what came from it went with it")
	}
	a.do("GET", path, nil).want(t, 404)

	// The key went to openDCIM and nowhere else: not to an answer, the audit log, the server's log or
	// a table in the clear.
	audit := a.do("GET", "/audit?limit=500", nil).want(t, 200)
	if !strings.Contains(string(audit.raw), "openDCIM North: ") {
		t.Fatalf("the import is not in the audit log: %.500s", audit.raw)
	}
	for name, text := range map[string]string{"audit log": string(audit.raw), "server log": logs.String()} {
		if strings.Contains(text, opendcimtest.Key) || strings.Contains(text, "an old key") {
			t.Fatalf("the key is in the %s", name)
		}
	}
	var n int
	for _, table := range []string{"opendcims", "audit"} {
		rows, err := e.st.Read().QueryContext(context.Background(), "SELECT * FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			row := make([]any, len(cols))
			for i := range row {
				row[i] = new(any)
			}
			if err := rows.Scan(row...); err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(row)
			if n++; strings.Contains(string(b), opendcimtest.Key) {
				t.Errorf("%s has the key: %s", table, b)
			}
		}
		rows.Close()
	}
	if n == 0 {
		t.Error("nothing was looked at")
	}
}

// Where the web server signs in, the user name and password go the same way, and a stored openDCIM
// whose secret was forgotten asks for it again.
func TestOpenDCIMPassword(t *testing.T) {
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	made := a.do("POST", "/opendcims", map[string]any{"name": "South", "url": o.URL, "user": opendcimtest.User, "secret": opendcimtest.Password, "weights": "kg"}).want(t, 201)
	path := fmt.Sprintf("/opendcims/%v", made.body["id"])
	if made.body["auth"] != "basic" || made.body["weights"] != "kg" {
		t.Fatalf("%s", made.raw)
	}
	if r := a.do("POST", path+"/import", map[string]any{"dry_run": true, "skip_problems": true}).want(t, 200); r.body["result"].(map[string]any)["applied"] != false ||
		r.body["read"].(map[string]any)["cabinets"] != 6.0 {
		t.Fatalf("%.1000s", r.raw)
	}
	// As forget-secrets leaves it, when the key that sealed it is lost.
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := e.st.ForgetSecrets(context.Background(), tx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := a.do("GET", path, nil).want(t, 200).body; v["has_secret"] != false {
		t.Fatalf("%v", v)
	}
	if r := a.do("POST", path+"/import", map[string]any{"dry_run": true}).want(t, 422, "required"); r.field() != "secret" {
		t.Fatalf("%s", r.raw)
	}
}

// testCA is the PEM of a certificate authority of nobody's, as an admin could give one of their own.
func testCA(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca.example.net"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
