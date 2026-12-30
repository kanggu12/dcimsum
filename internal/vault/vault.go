// Package vault seals credentials with a key that lives beside the database, not in it: a copy of
// the database alone (a backup sent somewhere, a stolen disk image of the database file) does not
// give away a single password.
//
// Sealing is AES-256-GCM. A sealed secret is a version byte, the 12-byte nonce and the
// ciphertext with its tag. The id of the credential is bound in as extra data, so a sealed secret
// moved to another credential's row does not open.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Vault seals and opens secrets with one key.
type Vault struct {
	aead cipher.AEAD
	// root is what other keys are made of (see Derive).
	root []byte
}

// format is the first byte of every sealed secret; another key format later gets another byte.
const format = 1

// ErrKeyMismatch is for a secret sealed with another key: the data folder's key file was replaced
// or the database came from another installation.
var ErrKeyMismatch = errors.New("the secret was sealed with another key than this installation's")

// Load reads the key from path, making a new random key there first when there is none. A key
// given in env (base64) wins over the file, for those who keep it in a secret store.
func Load(path, env string) (*Vault, error) {
	var key []byte
	if v := strings.TrimSpace(env); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(k) != 32 {
			return nil, errors.New("the secret key that was given is not 32 bytes of base64")
		}
		key = k
	} else {
		k, err := readOrMake(path)
		if err != nil {
			return nil, err
		}
		key = k
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	root := hmac.New(sha256.New, key)
	root.Write([]byte("dcimsum: other keys"))
	return &Vault{aead: aead, root: root.Sum(nil)}, nil
}

// Derive makes a key for another purpose. Whoever has the secret key makes the same, and it says
// nothing of that one.
func (v *Vault) Derive(purpose string) []byte {
	h := hmac.New(sha256.New, v.root)
	h.Write([]byte(purpose))
	return h.Sum(nil)
}

// readOrMake reads a key file, or writes a new one only readable by this user. A file that is
// there but not a key is an error, never replaced: replacing it would lose every secret.
func readOrMake(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	// An empty file is no key: it is what a start that was cut off, or that met a full disk, left
	// behind in versions that wrote the key in place. There is nothing in it to lose, and refusing
	// it kept such an installation from ever starting again.
	if err == nil && len(b) > 0 {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(k) != 32 {
			return nil, fmt.Errorf("%s is not a dcimsum secret key (32 bytes of base64)", path)
		}
		return k, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Written beside its place and moved there when it is whole and on the disk. Only one process
	// makes it: whoever calls this holds the data folder alone.
	f, err := os.CreateTemp(filepath.Dir(path), ".secret-*.key")
	if err != nil {
		return nil, err
	}
	// Gone after the move; on a failure before it, nothing half written stays.
	defer os.Remove(f.Name())
	// CreateTemp makes the file for this user only (0600), which the move keeps.
	_, werr := f.WriteString(base64.StdEncoding.EncodeToString(k) + "\n")
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return nil, fmt.Errorf("writing a new secret key: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return nil, err
	}
	return k, nil
}

// NewKey makes a new key in a file of its own, which must not be there yet.
func NewKey(path string) error {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(base64.StdEncoding.EncodeToString(k) + "\n")
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
		return fmt.Errorf("writing a new secret key: %w", err)
	}
	return nil
}

// ReadKey is the key in a file, in base64. Unlike Load it makes none.
func ReadKey(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(b))
	if k, err := base64.StdEncoding.DecodeString(text); err != nil || len(k) != 32 {
		return "", fmt.Errorf("%s is not a dcimsum secret key (32 bytes of base64)", path)
	}
	return text, nil
}

// Owner is what kind of thing a sealed secret belongs to.
type Owner string

// The kinds of things that have a secret.
const (
	OfCredential Owner = ""
	OfChannel    Owner = "alert channel "
	OfProvider   Owner = "identity provider "
	OfCluster    Owner = "cluster "
	OfNetBox     Owner = "netbox "
	OfOpenDCIM   Owner = "opendcim "
	OfStore      Owner = "secret store "
	// OfSAML is a key of dcimsum's own, which it signs requests to SAML providers with.
	OfSAML Owner = "saml key "
	// OfSecond is what a person's app and dcimsum work the codes of their second step out of; its id is the user's.
	OfSecond Owner = "second step "
)

func (o Owner) aad(id int64) []byte { return append([]byte(o), aad(id)...) }

// Reseal opens what is sealed with this vault's key and seals it with another's.
func (v *Vault) Reseal(to *Vault, of Owner, id int64, sealed []byte) ([]byte, error) {
	plain, err := v.open(of.aad(id), sealed)
	if err != nil {
		return nil, err
	}
	return to.seal(of.aad(id), plain)
}

// aad binds a sealed secret to the credential it belongs to.
func aad(id int64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(id))
	return b
}

// Seal seals the secret of credential id.
func (v *Vault) Seal(id int64, secret []byte) ([]byte, error) { return v.seal(aad(id), secret) }

// seal seals a secret for the owner that owner names.
func (v *Vault) seal(owner, secret []byte) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{format}, nonce...)
	return v.aead.Seal(out, nonce, secret, owner), nil
}

// Open opens what Seal sealed for credential id.
func (v *Vault) Open(id int64, sealed []byte) ([]byte, error) { return v.open(aad(id), sealed) }

// open opens what seal sealed for the same owner.
func (v *Vault) open(owner, sealed []byte) ([]byte, error) {
	n := v.aead.NonceSize()
	if len(sealed) < 1+n || sealed[0] != format {
		return nil, errors.New("the stored secret is not in a form this dcimsum knows")
	}
	plain, err := v.aead.Open(nil, sealed[1:1+n], sealed[1+n:], owner)
	if err != nil {
		return nil, ErrKeyMismatch
	}
	return plain, nil
}

// Secret is what a credential keeps sealed: the password or private key, and for a key that is
// itself encrypted, its passphrase. They are sealed together so that one cannot be swapped for
// another credential's.
type Secret struct {
	// Secret is the password, the private key in PEM, or the SNMP community.
	Secret string `json:"secret"`
	// Passphrase opens an encrypted private key; empty for anything else.
	Passphrase string `json:"passphrase,omitempty"`
}

// SealSecret seals a credential's secret for storing.
func (v *Vault) SealSecret(id int64, s Secret) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return v.Seal(id, b)
}

// OpenSecret opens a stored secret. An empty stored value is a credential with no secret yet,
// which is an empty Secret, not an error.
func (v *Vault) OpenSecret(id int64, sealed []byte) (Secret, error) {
	var s Secret
	if len(sealed) == 0 {
		return s, nil
	}
	b, err := v.Open(id, sealed)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// ChannelSecret is what an alert channel keeps sealed: the webhook's address, which is all anyone
// needs to write to a Slack or Teams channel, and the secret its messages are signed with, or the
// mail server's password.
type ChannelSecret struct {
	Address string `json:"address,omitempty"`
	Secret  string `json:"secret,omitempty"`
}

// channelAAD binds a sealed secret to its alert channel. It is longer than a credential's, so
// that what was sealed for credential 3 never opens as that of channel 3.
func channelAAD(id int64) []byte { return OfChannel.aad(id) }

// SealChannel seals an alert channel's address and secret for storing.
func (v *Vault) SealChannel(id int64, s ChannelSecret) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return v.seal(channelAAD(id), b)
}

// OpenChannel opens what SealChannel sealed. An empty stored value is a channel with neither.
func (v *Vault) OpenChannel(id int64, sealed []byte) (ChannelSecret, error) {
	var s ChannelSecret
	if len(sealed) == 0 {
		return s, nil
	}
	b, err := v.open(channelAAD(id), sealed)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// providerAAD binds a sealed secret to its identity provider.
func providerAAD(id int64) []byte { return OfProvider.aad(id) }

// SealProvider seals an identity provider's client secret or password for storing.
func (v *Vault) SealProvider(id int64, secret string) ([]byte, error) {
	return v.seal(providerAAD(id), []byte(secret))
}

// OpenProvider opens what SealProvider sealed. An empty stored value is a provider without one.
func (v *Vault) OpenProvider(id int64, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := v.open(providerAAD(id), sealed)
	return string(b), err
}

// clusterAAD binds a sealed secret to its cluster.
func clusterAAD(id int64) []byte { return OfCluster.aad(id) }

// SealCluster seals a cluster's token or password for storing.
func (v *Vault) SealCluster(id int64, secret string) ([]byte, error) {
	return v.seal(clusterAAD(id), []byte(secret))
}

// OpenCluster opens what SealCluster sealed. An empty stored value is a cluster without one.
func (v *Vault) OpenCluster(id int64, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := v.open(clusterAAD(id), sealed)
	return string(b), err
}

// netboxAAD binds a sealed token to its NetBox.
func netboxAAD(id int64) []byte { return OfNetBox.aad(id) }

// SealNetBox seals a NetBox's token for storing.
func (v *Vault) SealNetBox(id int64, token string) ([]byte, error) {
	return v.seal(netboxAAD(id), []byte(token))
}

// OpenNetBox opens what SealNetBox sealed. An empty stored value is a NetBox without one.
func (v *Vault) OpenNetBox(id int64, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := v.open(netboxAAD(id), sealed)
	return string(b), err
}

// opendcimAAD binds a sealed key or password to its openDCIM.
func opendcimAAD(id int64) []byte { return OfOpenDCIM.aad(id) }

// SealOpenDCIM seals an openDCIM's API key or password for storing.
func (v *Vault) SealOpenDCIM(id int64, secret string) ([]byte, error) {
	return v.seal(opendcimAAD(id), []byte(secret))
}

// OpenOpenDCIM opens what SealOpenDCIM sealed. An empty stored value is an openDCIM without one.
func (v *Vault) OpenOpenDCIM(id int64, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := v.open(opendcimAAD(id), sealed)
	return string(b), err
}

// SealSAML seals the private part of a key for SAML.
func (v *Vault) SealSAML(id int64, private []byte) ([]byte, error) {
	return v.seal(OfSAML.aad(id), private)
}

// OpenSAML opens what SealSAML sealed for the same key.
func (v *Vault) OpenSAML(id int64, sealed []byte) ([]byte, error) {
	return v.open(OfSAML.aad(id), sealed)
}

// SealSecond seals the secret of a user's second step.
func (v *Vault) SealSecond(user int64, secret []byte) ([]byte, error) {
	return v.seal(OfSecond.aad(user), secret)
}

// OpenSecond opens what SealSecond sealed for the same user.
func (v *Vault) OpenSecond(user int64, sealed []byte) ([]byte, error) {
	return v.open(OfSecond.aad(user), sealed)
}

// SealStore seals the token or the secret id that signs in to a secret store.
func (v *Vault) SealStore(id int64, secret string) ([]byte, error) {
	return v.seal(OfStore.aad(id), []byte(secret))
}

// OpenStore opens what SealStore sealed. An empty stored value is a store without one.
func (v *Vault) OpenStore(id int64, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := v.open(OfStore.aad(id), sealed)
	return string(b), err
}

// checkText is what the key check seals. Credential ids start at 1, so the check, sealed for id
// 0, can never be taken for a credential's secret or the other way round.
var checkText = []byte("dcimsum secret key check")

// MakeCheck seals a known text with this vault's key. Kept in the database, it lets a later start
// tell whether its key is the one the database's secrets were sealed with, before any of them is
// needed.
func (v *Vault) MakeCheck() ([]byte, error) {
	return v.Seal(0, checkText)
}

// Matches says whether check was made by MakeCheck with this vault's key.
func (v *Vault) Matches(check []byte) bool {
	plain, err := v.Open(0, check)
	return err == nil && string(plain) == string(checkText)
}
