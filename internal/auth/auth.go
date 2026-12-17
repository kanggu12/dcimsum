// Package auth signs people in and tells who a request is from.
//
// Three rules come from how the earlier tool let anyone make an admin token without signing in:
//   - Who is signed in (Principal) and who is written in the audit log are separate questions;
//     a request with neither a valid session nor a valid token is nobody, never "the address it
//     came from".
//   - The routes that need no sign-in are listed one by one by the API, never matched by prefix.
//   - A token never has more rights than the person who made it, now or later: its scope is
//     capped by its owner's role when it is used, not only when it is made.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Principal is who a request is from.
type Principal struct {
	UserID   int64
	Username string
	// Role is what the request may do: the user's role, or for a token the lower of the token's
	// scope and its owner's role now.
	Role string
	// Via is "session" or "token".
	Via string
	// TokenID and TokenName are set for a token.
	TokenID   int64
	TokenName string
	// SessionHash and CSRF are set for a session: a write with a session cookie must carry the
	// CSRF value in a header, which another site's page cannot read.
	SessionHash string
	CSRF        string
}

// Can tells whether the principal's role reaches a required one.
func (p *Principal) Can(required string) bool {
	if p == nil {
		return false
	}
	have, need := model.RoleRank(p.Role), model.RoleRank(required)
	return have >= 0 && need >= 0 && have >= need
}

// Actor is the name the audit log shows for the principal.
func (p *Principal) Actor() string {
	if p == nil {
		return ""
	}
	if p.Via == "token" {
		return p.Username + " (token " + p.TokenName + ")"
	}
	return p.Username
}

// Lower is the lower of two roles; an unknown role is the lowest of all, no rights.
func Lower(a, b string) string {
	ra, rb := model.RoleRank(a), model.RoleRank(b)
	if ra < 0 || rb < 0 {
		return ""
	}
	if ra < rb {
		return a
	}
	return b
}

// Passwords are hashed with argon2id with OWASP's settings for it (19 MiB, two passes, one
// lane): strong enough, and a login burst does not take the server's memory.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
	saltLen      = 16
)

// Password lengths: at least 10 characters (a passphrase is easier than symbols to remember),
// at most 1024 so that hashing cannot be used to tie up the server.
const (
	MinPassword = 10
	MaxPassword = 1024
)

// ErrWeakPassword is for a password that is too short or too long.
var ErrWeakPassword = fmt.Errorf("a password has %d to %d characters", MinPassword, MaxPassword)

// CheckPassword says whether a new password can be used.
func CheckPassword(pw string) error {
	n := len([]rune(pw))
	if n < MinPassword || len(pw) > MaxPassword {
		return ErrWeakPassword
	}
	return nil
}

// HashPassword hashes a password into the PHC string form that names its settings, so that
// changing the settings later does not break the hashes made before.
func HashPassword(pw string) (string, error) {
	if len(pw) > MaxPassword {
		return "", ErrWeakPassword
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword tells whether pw matches a hash HashPassword made, in time that does not tell
// how much of it matched.
func VerifyPassword(hash, pw string) bool {
	if len(pw) > MaxPassword {
		return false
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	// Settings from a hash are bounded, so a planted hash cannot make one check take minutes.
	if m == 0 || m > 1<<20 || t == 0 || t > 10 || p == 0 || p > 16 {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is checked against when a username is unknown, so that an unknown name takes as long
// as a wrong password and the timing does not tell which names exist.
var dummyHash, _ = HashPassword("this-password-is-never-used-for-anything")

// VerifyNobody spends the time of one password check.
func VerifyNobody(pw string) { VerifyPassword(dummyHash, pw) }

// Random is n random bytes as URL-safe text.
func Random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// codeAlphabet is Crockford's base32 in lower case: digits and letters without i, l, o and u,
// so that a code read off a console screen and typed on another machine has no look-alikes.
const codeAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// SetupCode is a new code for making the first admin: 20 symbols (100 bits) in groups of four,
// such as "k7m2-x9qd-4hrt-0bvn-c3ws".
func SetupCode() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	var s strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			s.WriteByte('-')
		}
		// 256 is a multiple of 32, so every symbol is as likely as any other.
		s.WriteByte(codeAlphabet[c%32])
	}
	return s.String()
}

// NormalizeCode is a setup code as compared: lower case, without the dashes and spaces a person
// may type or leave out, and with the look-alikes read as Crockford reads them (o as 0, i and l
// as 1).
func NormalizeCode(code string) string {
	var s strings.Builder
	for _, r := range strings.ToLower(code) {
		switch r {
		case '-', ' ', '\t':
		case 'o':
			s.WriteByte('0')
		case 'i', 'l':
			s.WriteByte('1')
		default:
			s.WriteRune(r)
		}
	}
	return s.String()
}

// HashToken is how a session cookie or token secret is kept: a database copy then signs nobody
// in. SHA-256 is enough here; these are 256-bit random values, not passwords.
func HashToken(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Tokens look like dcs_<prefix>_<secret>: the prefix finds the row without scanning every hash,
// and the dcs_ start lets secret scanners recognise a leaked one.
const tokenStart = "dcs_"

// prefixText writes a token's prefix: lowercase base32, which has no "_" to be taken for the
// separator and no "-", so that every character of the encoding stays. 7 bytes make 12
// characters, of which the prefix keeps 10 (50 random bits; the column is UNIQUE).
var prefixText = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewToken makes a token: the text to give its owner once, the prefix and the hash to keep.
func NewToken() (text, prefix, hash string) {
	b := make([]byte, 7)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	prefix = strings.ToLower(prefixText.EncodeToString(b))[:10]
	secret := Random(32)
	return tokenStart + prefix + "_" + secret, prefix, HashToken(secret)
}

// ErrBadToken is for text that is not a token of this form.
var ErrBadToken = errors.New("not a dcimsum token")

// SplitToken reads a token's prefix and secret.
func SplitToken(text string) (prefix, secret string, err error) {
	rest, ok := strings.CutPrefix(text, tokenStart)
	if !ok {
		return "", "", ErrBadToken
	}
	prefix, secret, ok = strings.Cut(rest, "_")
	// The secret is exactly 32 random bytes in base64, 43 characters: a cut-off copy is refused
	// here instead of costing a database lookup.
	if !ok || len(prefix) != 10 || len(secret) != 43 {
		return "", "", ErrBadToken
	}
	return prefix, secret, nil
}

// SameHash compares two hex hashes in constant time.
func SameHash(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
