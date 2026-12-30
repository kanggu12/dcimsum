package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The second step of a sign-in: a code of six digits that an app on the person's phone and dcimsum both work out of a
// secret they share and the time (RFC 6238). SHA-1, six digits and 30 seconds are what every such app takes; several
// read other values out of the picture and go on with these all the same, and their codes would never be right.
const (
	stepSeconds = 30
	codeDigits  = 6
	// around is how many steps before and after the present one a code may be of, for a clock that is a little off and
	// for the time that typing takes. The standard advises one.
	around = 1
	// clockSteps is how far off a clock is looked for when a first code is wrong: ten minutes each way.
	clockSteps = 20
	// secondSecretLen is the length that the standard asks for with SHA-1.
	secondSecretLen = 20
	// recoveryCodes is how many codes there are for when the phone is gone, and recoveryLen how many symbols one has:
	// 80 bits, so that a hash without salt is enough to keep one by.
	recoveryCodes = 10
	recoveryLen   = 16
)

var (
	// ErrWrongCode is for a code that is not right now.
	ErrWrongCode = errors.New("the code is wrong")
	// ErrUsedCode is for a right one that was taken already, or is older than the last one taken.
	ErrUsedCode = errors.New("the code was used already")
)

// NewSecondSecret is a new secret to share with an app.
func NewSecondSecret() []byte {
	b := make([]byte, secondSecretLen)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	return b
}

// codeAt is the code of a step (RFC 4226, section 5.3): four bytes of the hash from where its last half byte says, and
// of the number they make the last six digits.
func codeAt(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	mac.Write(b[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", codeDigits, n%1_000_000)
}

// plainCode is a code without the space that apps show in its middle; empty when it is not one.
func plainCode(code string) string {
	code = strings.Join(strings.Fields(code), "")
	if len(code) != codeDigits || strings.Trim(code, "0123456789") != "" {
		return ""
	}
	return code
}

// CheckCode tells which step a code is of, to be kept as the last one taken. One that is of the last step taken or of
// an earlier one is refused: whoever saw a code being typed has half a minute left otherwise.
func CheckCode(secret []byte, code string, now time.Time, last int64) (int64, error) {
	code = plainCode(code)
	if code == "" {
		return 0, ErrWrongCode
	}
	here, found := now.Unix()/stepSeconds, int64(0)
	for step := here - around; step <= here+around; step++ {
		// Each is worked out and compared whole, whichever is right.
		if subtle.ConstantTimeCompare([]byte(codeAt(secret, step)), []byte(code)) == 1 {
			found = step
		}
	}
	switch {
	case found == 0:
		return 0, ErrWrongCode
	case found <= last:
		return 0, ErrUsedCode
	}
	return found, nil
}

// ClockOff tells how far the clock that a code was made by is from this one, for a code that would be right at another
// time not far from now. A positive one is ahead. It is told while the step is being set up alone, to whoever holds the
// secret: at a sign-in it would say that a wrong code was nearly right.
func ClockOff(secret []byte, code string, now time.Time) (time.Duration, bool) {
	code = plainCode(code)
	if code == "" {
		return 0, false
	}
	here := now.Unix() / stepSeconds
	for off := int64(around + 1); off <= clockSteps; off++ {
		for _, o := range []int64{off, -off} {
			if codeAt(secret, here+o) == code {
				return time.Duration(o) * stepSeconds * time.Second, true
			}
		}
	}
	return 0, false
}

// base32Plain is how apps take a secret: base32 without the signs that fill it up.
var base32Plain = base32.StdEncoding.WithPadding(base32.NoPadding)

// SecondText is a secret to be typed into an app that cannot read the picture, in groups of four.
func SecondText(secret []byte) string {
	s := base32Plain.EncodeToString(secret)
	var out []string
	for ; len(s) > 4; s = s[4:] {
		out = append(out, s[:4])
	}
	return strings.Join(append(out, s), " ")
}

// SecondAddress is what the picture for the app holds: the secret, and the names the app lists it under. issuer is the
// installation's name, so that somebody with two of them can tell which code is whose.
func SecondAddress(secret []byte, issuer, username string) string {
	// A colon parts the two in the label.
	clean := func(s string) string { return strings.ReplaceAll(s, ":", " ") }
	issuer, username = clean(issuer), clean(username)
	// PathEscape, as apps show a plus sign that stands for a space as it is.
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(username) +
		"?secret=" + base32Plain.EncodeToString(secret) + "&issuer=" + strings.ReplaceAll(url.QueryEscape(issuer), "+", "%20")
}

// RecoveryCodes are new codes to sign in with when the phone is gone, as they are shown: once.
func RecoveryCodes() []string {
	out := make([]string, recoveryCodes)
	for i := range out {
		b := make([]byte, recoveryLen)
		if _, err := rand.Read(b); err != nil {
			panic("auth: no randomness: " + err.Error())
		}
		var s strings.Builder
		for j, c := range b {
			if j > 0 && j%4 == 0 {
				s.WriteByte('-')
			}
			// 256 is a multiple of 32, so every symbol is as likely as any other.
			s.WriteByte(codeAlphabet[c%32])
		}
		out[i] = s.String()
	}
	return out
}

// RecoveryHash is how a recovery code is kept, however it was typed; ok is false for what is not one.
func RecoveryHash(code string) (hash string, ok bool) {
	code = NormalizeCode(code)
	if len(code) != recoveryLen || strings.Trim(code, codeAlphabet) != "" {
		return "", false
	}
	return HashToken(code), true
}
