package sshx

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// authMethods are the ways to sign in with a credential: the key first, as a server that allows
// both counts a refused password as a failed attempt; then the password, and the same password
// as the answer to keyboard-interactive, which is how PAM-only servers ask for it.
func authMethods(a collect.Auth) ([]ssh.AuthMethod, error) {
	var m []ssh.AuthMethod
	if len(a.PrivateKey) > 0 {
		var s ssh.Signer
		var err error
		if len(a.Passphrase) > 0 {
			s, err = ssh.ParsePrivateKeyWithPassphrase(a.PrivateKey, a.Passphrase)
		} else {
			s, err = ssh.ParsePrivateKey(a.PrivateKey)
		}
		if err != nil {
			// A key that cannot be opened is a fault of the credential as stored, not a refusal
			// by the device: it must not count as a failed sign-in.
			var missing *ssh.PassphraseMissingError
			switch {
			case errors.As(err, &missing):
				return nil, collect.Errorf(collect.NotConfigured, "the private key is encrypted and the credential has no passphrase")
			case errors.Is(err, x509.IncorrectPasswordError):
				return nil, collect.Errorf(collect.NotConfigured, "the passphrase does not open the private key")
			}
			return nil, &collect.Error{Class: collect.NotConfigured, Detail: "the private key cannot be read", Err: err}
		}
		m = append(m, ssh.PublicKeys(s))
	}
	if a.Password != "" {
		pw := a.Password
		m = append(m, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			// Every question gets the password: PAM asks "Password:" in its own words.
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = pw
			}
			return answers, nil
		}))
	}
	if len(m) == 0 {
		return nil, collect.Errorf(collect.NotConfigured, "the credential has neither a password nor a private key")
	}
	return m, nil
}

// plainKeyAlgos are the host key algorithms asked for, in the library's own order of preference
// but without certificates: a certificate is re-issued now and then, and trusting the first one
// seen would make every re-issue look like a changed key.
var plainKeyAlgos = []string{
	ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA,
	ssh.KeyAlgoED25519,
}

// algosFor are the algorithms that give a key of one of the types: an RSA key ("ssh-rsa") is
// sent with any of three signature algorithms.
func algosFor(types []string) []string {
	want := map[string]bool{}
	for _, t := range types {
		want[t] = true
	}
	var out []string
	for _, a := range plainKeyAlgos {
		keyType := a
		if a == ssh.KeyAlgoRSASHA256 || a == ssh.KeyAlgoRSASHA512 {
			keyType = ssh.KeyAlgoRSA
		}
		if want[keyType] {
			out = append(out, a)
		}
	}
	return out
}

// hostKeyAlgos are the algorithms to ask an address for: those of the key types trusted for it
// when the store can say, otherwise all plain ones.
func hostKeyAlgos(ctx context.Context, keys collect.HostKeys, address string, port int) []string {
	if kt, ok := keys.(collect.HostKeyTypes); ok {
		if types, err := kt.KnownTypes(ctx, address, port); err == nil {
			if a := algosFor(types); len(a) > 0 {
				return a
			}
		}
	}
	return plainKeyAlgos
}

// hostKeyCheck checks a server's key against the store, under the address as configured (not
// the address a name resolved to, which may change while the machine does not).
func hostKeyCheck(ctx context.Context, keys collect.HostKeys, address string, port int) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if keys == nil {
			// Never connect without checking: a missing store is a fault of the program.
			return collect.Errorf(collect.Internal, "no host key store to check %s against", address)
		}
		return keys.Check(ctx, address, port, key.Type(), key.Marshal())
	}
}

// config is the client configuration for one host.
func config(ctx context.Context, user string, auth []ssh.AuthMethod, keys collect.HostKeys, address string, port int, algos []string) *ssh.ClientConfig {
	return &ssh.ClientConfig{
		User:              user,
		Auth:              auth,
		HostKeyCallback:   hostKeyCheck(ctx, keys, address, port),
		HostKeyAlgorithms: algos,
		// Shown in the server's log, so that an admin can tell these sign-ins from people's.
		ClientVersion: "SSH-2.0-dcimsum",
		// No Timeout: the dial is done by the caller, within dialTimeout.
	}
}

// hostPort is an address and port as a dial target.
func hostPort(address string, port int) string {
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(address, strconv.Itoa(port))
}

// noCommonHostKey tells whether a handshake failed because the server offers none of the key
// types asked for: its trusted key type is gone.
func noCommonHostKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no common algorithm for host key")
}
