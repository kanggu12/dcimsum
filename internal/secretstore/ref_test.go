package secretstore

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

func TestKeep(t *testing.T) {
	store := func(id int64, name string) model.SecretStore {
		v := model.SecretStore{}
		v.ID, v.Name = id, name
		return v
	}
	stores := []model.SecretStore{store(1, "Vault"), store(2, "Vault/Busan"), store(3, "Bao")}
	for in, want := range map[string]string{
		"store://Vault/secret/dc/k8s#token":       "store://@1/secret/dc/k8s#token",
		"store://vault/secret/dc/k8s#token":       "store://@1/secret/dc/k8s#token",
		"store://Vault/Busan/secret/dc/k8s#a b":   "store://@2/secret/dc/k8s#a b",
		"store://@3/secret/dc/k8s#token":          "store://@3/secret/dc/k8s#token",
		"store://Bao/ secret/with#hash/x# token ": "store://@3/secret/with#hash/x#token",
		"store://Nowhere/secret/x#token":          "",
		"store://@9/secret/x#token":               "",
		"store://Vault/secret/x":                  "",
		"store://Vault/x#token":                   "",
		"store://Vault/secret/x#":                 "",
		"store://Vault":                           "",
		"store://":                                "",
	} {
		kept, problem := Keep(in, stores)
		if kept != want || (want == "") != (problem != "") {
			t.Errorf("%q: %q, %q", in, kept, problem)
		}
		if want == "" {
			continue
		}
		if r, ok := ParseRef(kept); !ok || r.String() != want {
			t.Errorf("%q is read as %+v", kept, r)
		}
	}
	for _, s := range []string{"hunter2", "", "store:/x", "https://vault/secret#x"} {
		if IsRef(s) {
			t.Errorf("%q is taken for a place", s)
		}
	}
}
