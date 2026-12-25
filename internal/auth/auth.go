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
	"runtime"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Principal is who a request is from.
type Principal struct {
	UserID   int64
	Username string
	// Role is what the request may do: the user's role, or for a token the lower of the token's
	// scope and its owner's role now. For somebody who is given some places it is the highest that they
	// have in any of them.
	Role string
	// Access is where that holds.
	Access *store.Access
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

// Everywhere tells whether the principal's role reaches a required one in every place.
func (p *Principal) Everywhere(required string) bool {
	return p != nil && p.Access != nil && model.RoleRank(p.Access.Everywhere) >= model.RoleRank(required)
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

// ErrBusy is the answer when more password checks wait than the server lets wait: the caller
// is told to try again shortly, which the API says with 503 and Retry-After.
var ErrBusy = errors.New("too many password checks at once; try again in a moment")

// gate caps the password hashes that run at once. Each takes argonMemory, so a burst of
// sign-ins, made up or real, would otherwise take as much memory as it has requests: 300 at
// once took a machine with 1 GiB down. A few run, as many as the server has processors for (at
// most 8); up to 64 more wait their turn, and the rest are turned away at once. Of those running
// and waiting, 8 at most are of one address: more than people behind one address sign in with at
// the same moment, and few enough that a script at one address leaves the queue to the others.
var gate = NewGate(min(max(2, runtime.GOMAXPROCS(0)), 8), 64, 8)

// Address is where the request came from that a password is hashed for, which the places at the
// gate are shared out by; empty for dcimsum's own commands, which have no share to keep to. It is
// a type of its own so that a password is not passed in its place.
type Address string

// Gate lets a bounded number of callers through at once and a bounded number wait, of which a
// smaller number may come from one place.
type Gate struct {
	slots chan struct{}
	// queue is how many may wait, and share how many of one place may run or wait.
	queue, share int
	mu           sync.Mutex
	waiting      int
	// from is how many of each place run or wait; a place with none is not in it.
	from map[string]int
}

// NewGate makes a gate with slots at once and queue waiting, of which share may be of one address.
func NewGate(slots, queue, share int) *Gate {
	return &Gate{slots: make(chan struct{}, slots), queue: queue, share: share, from: map[string]int{}}
}

// Enter waits for a free place, or answers ErrBusy at once when the queue is full or a has its
// share of it.
func (g *Gate) Enter(a Address) error {
	k := Place(string(a))
	g.mu.Lock()
	if g.waiting >= g.queue || k != "" && g.from[k] >= g.share {
		g.mu.Unlock()
		return ErrBusy
	}
	g.waiting++
	g.from[k]++
	g.mu.Unlock()
	g.slots <- struct{}{}
	g.mu.Lock()
	g.waiting--
	g.mu.Unlock()
	return nil
}

// Leave gives the place back.
func (g *Gate) Leave(a Address) {
	<-g.slots
	k := Place(string(a))
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.from[k]--; g.from[k] <= 0 {
		delete(g.from, k)
	}
}

// derive is argon2id through the gate.
func derive(from Address, pw string, salt []byte, t, m uint32, p uint8, n uint32) ([]byte, error) {
	if err := gate.Enter(from); err != nil {
		return nil, err
	}
	defer gate.Leave(from)
	return argon2.IDKey([]byte(pw), salt, t, m, p, n), nil
}

// HashPassword hashes a password into the PHC string form that names its settings, so that
// changing the settings later does not break the hashes made before.
func HashPassword(from Address, pw string) (string, error) {
	if len(pw) > MaxPassword {
		return "", ErrWeakPassword
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := derive(from, pw, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword tells whether pw matches a hash HashPassword made, in time that does not tell
// how much of it matched. The error is ErrBusy only, when the check could not run.
func VerifyPassword(from Address, hash, pw string) (bool, error) {
	if len(pw) > MaxPassword {
		return false, nil
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, nil
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, nil
	}
	// Settings from a hash are bounded, so a planted hash cannot make one check take minutes.
	if m == 0 || m > 1<<20 || t == 0 || t > 10 || p == 0 || p > 16 {
		return false, nil
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, nil
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, nil
	}
	got, err := derive(from, pw, salt, t, m, p, uint32(len(want)))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHash is checked against when a username is unknown, so that an unknown name takes as long
// as a wrong password and the timing does not tell which names exist.
var dummyHash, _ = HashPassword("", "this-password-is-never-used-for-anything")

// VerifyNobody spends the time of one password check. The error is ErrBusy only.
func VerifyNobody(from Address, pw string) error {
	_, err := VerifyPassword(from, dummyHash, pw)
	return err
}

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
	return SetupCodeOf(b)
}

// SetupCodeOf is the code that is made of 20 bytes, for servers that have to print the same one.
func SetupCodeOf(b []byte) string {
	var s strings.Builder
	for i, c := range b[:20] {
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

// gatewayStart is the start of the token of a gateway. It is let in as that gateway and as nobody else, and neither kind
// is taken for the other.
const gatewayStart = "dcg_"

// prefixText writes a token's prefix: lowercase base32, which has no "_" to be taken for the
// separator and no "-", so that every character of the encoding stays. 7 bytes make 12
// characters, of which the prefix keeps 10 (50 random bits; the column is UNIQUE).
var prefixText = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewToken makes a token: the text to give its owner once, the prefix and the hash to keep.
func NewToken() (text, prefix, hash string) { return newToken(tokenStart) }

// NewGatewayToken makes the token of a gateway.
func NewGatewayToken() (text, prefix, hash string) { return newToken(gatewayStart) }

func newToken(start string) (text, prefix, hash string) {
	b := make([]byte, 7)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	prefix = strings.ToLower(prefixText.EncodeToString(b))[:10]
	secret := Random(32)
	return start + prefix + "_" + secret, prefix, HashToken(secret)
}

// ErrBadToken is for text that is not a token of this form.
var ErrBadToken = errors.New("not a dcimsum token")

// SplitToken reads a token's prefix and secret.
func SplitToken(text string) (prefix, secret string, err error) { return splitToken(tokenStart, text) }

// SplitGatewayToken is SplitToken for the token of a gateway.
func SplitGatewayToken(text string) (prefix, secret string, err error) {
	return splitToken(gatewayStart, text)
}

// LikeGatewayToken is whether a text begins as the token of a gateway does, and may be one that was cut off.
func LikeGatewayToken(text string) bool { return strings.HasPrefix(text, gatewayStart) }

func splitToken(start, text string) (prefix, secret string, err error) {
	rest, ok := strings.CutPrefix(text, start)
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
