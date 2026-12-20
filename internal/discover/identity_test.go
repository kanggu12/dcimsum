package discover

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// db01 is recorded at .10 with the host key K, and its address is not part of this scan. Another
// machine shows a key of its own and says it has db01's network card: the key that was expected is
// told with it. One that shows K is db01.
func TestClaimedIdentity(t *testing.T) {
	const card = "00:11:22:33:44:55"
	for key, want := range map[string]string{"K": "", "L": "K"} {
		f := osAt("198.51.100.66", "db01", "")
		f.MACs, f.SignIn, f.Fingerprint = model.Tags{card}, model.SignInOK, key
		ms := sortOut(&model.Scan{}, []model.ScanFind{f},
			[]store.Known{{ID: 1, Name: "db01", HostIP: text("192.0.2.10"), MACs: []string{card}}},
			[]store.TrustedKey{{Address: "192.0.2.10", Port: 22, Fingerprint: "K"}}, nil)
		if len(ms) != 1 || ms[0].State != StateMoved || ms[0].Trusted != want {
			t.Errorf("key %s: %+v", key, ms)
		}
	}
}
