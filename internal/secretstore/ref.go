package secretstore

import (
	"context"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// A cluster's token, a NetBox's, the secret of an identity provider and that of an alert channel can be in a
// store too. Where one is then stands in the place of the secret itself, sealed as that would be:
//
//	store://Vault/secret/dc/kubernetes#token
//
// as people write it, and with the store's id as @3 where its name is, once it is kept: a store that gets
// another name is still the same.

const scheme = "store://"

// Ref is a place in a store that is named by its id, or by its name while a person has only typed it.
type Ref struct {
	Store int64
	Name  string
	Place
}

// IsRef is whether a secret says where it is.
func IsRef(secret string) bool { return strings.HasPrefix(secret, scheme) }

// ParseRef reads one with the store's id in it.
func ParseRef(secret string) (Ref, bool) {
	rest, ok := strings.CutPrefix(secret, scheme+"@")
	if !ok {
		return Ref{}, false
	}
	id, rest, ok := strings.Cut(rest, "/")
	n, err := strconv.ParseInt(id, 10, 64)
	at := strings.LastIndexByte(rest, '#')
	if !ok || err != nil || n <= 0 || at <= 0 {
		return Ref{}, false
	}
	return Ref{Store: n, Place: Place{Path: rest[:at], Field: rest[at+1:]}}, true
}

func (r Ref) String() string {
	return scheme + "@" + strconv.FormatInt(r.Store, 10) + "/" + r.Path + "#" + r.Field
}

// Keep is a reference as it is kept, of one that names its store, or as it is when it is one already. The
// stores are those there are; problem says what is wrong with it, empty when nothing is.
func Keep(secret string, stores []model.SecretStore) (kept, problem string) {
	r, ok := ParseRef(secret)
	rest := strings.TrimPrefix(secret, scheme)
	if !ok {
		// The longest name that it begins with: a name may have a slash in it.
		for _, s := range stores {
			if len(rest) > len(s.Name) && strings.EqualFold(rest[:len(s.Name)], s.Name) && rest[len(s.Name)] == '/' && len(s.Name) > len(r.Name) {
				r.Store, r.Name = s.ID, s.Name
			}
		}
		if r.Store == 0 {
			return "", "There is no secret store of this name."
		}
		place := rest[len(r.Name)+1:]
		at := strings.LastIndexByte(place, '#')
		if at < 0 {
			return "", "Say which field of the secret, after a #."
		}
		r.Path, r.Field = strings.Trim(place[:at], "/ "), strings.TrimSpace(place[at+1:])
	} else {
		there := false
		for _, s := range stores {
			there = there || s.ID == r.Store
		}
		if !there {
			return "", "There is no such secret store."
		}
	}
	if !strings.Contains(r.Path, "/") {
		return "", "Give the secret with its mount in front, as secret/dc/kubernetes."
	}
	if r.Field == "" {
		return "", "Say which field of the secret, after a #."
	}
	return r.String(), ""
}

// Real is the secret itself, of one that was opened: what it is, or what is at the place that it names.
func (k *Keeper) Real(ctx context.Context, secret string) (string, error) {
	if !IsRef(secret) {
		return secret, nil
	}
	r, ok := ParseRef(secret)
	if !ok {
		return "", collect.Errorf(collect.NotConfigured, "it says that it is in a secret store, and not where")
	}
	st, err := k.Store.GetSecretStore(ctx, k.Store.Read(), r.Store)
	if err != nil {
		return "", collect.Errorf(collect.NotConfigured, "secret store %d does not exist", r.Store)
	}
	c := &model.Credential{StoreName: st.Name, SecretPlace: model.SecretPlace{StoreID: &r.Store, Path: r.Path, Field: r.Field}}
	c.Name = r.Path
	k.Fetch(ctx, c)
	var v vault.Secret
	v, known, err := k.Secret(ctx, k.Store.Read(), c)
	if err != nil {
		return "", err
	}
	if !known {
		return "", collect.Errorf(collect.SecretStore, "the secret store %s was not read", st.Name)
	}
	return v.Secret, nil
}
