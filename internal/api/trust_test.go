package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// Accepting a changed key or certificate trusts the one the admin looked at. When the address
// offers yet another one by the time they click, nothing is trusted and they are told.
func TestAcceptWhatWasSeen(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	var keyID, pinID int64
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO host_keys (address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at, state, offered_key, offered_fingerprint, offered_at)
			VALUES ('192.0.2.10', 22, 'ssh-ed25519', 'SHA256:first', ?, 1, 1, 'changed', ?, 'SHA256:second', 2)`, []byte{1}, []byte{2})
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO tls_pins (address, port, fingerprint, subject, first_seen_at, last_seen_at, state, offered_fingerprint, offered_subject, offered_at)
			VALUES ('192.0.2.11', 443, 'aa:aa', 'CN=bmc', 1, 1, 'changed', 'bb:bb', 'CN=bmc', 2)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, id := range map[string]*int64{"/host-keys": &keyID, "/tls-pins": &pinID} {
		*id = int64(a.do("GET", path, nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"].(float64))
	}
	// The admin saw an offer that is not the one waiting now.
	a.do("POST", fmt.Sprintf("/host-keys/%d/accept", keyID), map[string]any{"fingerprint": "SHA256:seen-earlier"}).want(t, 409, "offer_changed")
	a.do("POST", fmt.Sprintf("/tls-pins/%d/accept", pinID), map[string]any{"fingerprint": "cc:cc"}).want(t, 409, "offer_changed")
	if r := a.do("GET", "/host-keys", nil).want(t, 200); r.body["items"].([]any)[0].(map[string]any)["state"] != "changed" {
		t.Fatalf("a key that nobody looked at was trusted: %s", r.raw)
	}
	// The offer they saw.
	a.do("POST", fmt.Sprintf("/host-keys/%d/accept", keyID), map[string]any{"fingerprint": "SHA256:second"}).want(t, 204)
	a.do("POST", fmt.Sprintf("/tls-pins/%d/accept", pinID), map[string]any{"fingerprint": "bb:bb"}).want(t, 204)
	if r := a.do("GET", "/host-keys", nil).want(t, 200); r.body["items"].([]any)[0].(map[string]any)["fingerprint"] != "SHA256:second" {
		t.Fatalf("the key seen was not trusted: %s", r.raw)
	}
}
