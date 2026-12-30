package auth

import (
	"encoding/base32"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The codes of RFC 6238, appendix B, for SHA-1. The document has them with eight digits; six are their end.
func TestCodesOfTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := codeAt(secret, at/stepSeconds); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

// A code is taken in its own 30 seconds and in those before and after, and the step it was of is told so that it is
// taken once.
func TestCodeIsTakenOnceAndAround(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111111, 0)
	step := now.Unix() / stepSeconds
	for off := int64(-1); off <= 1; off++ {
		got, err := CheckCode(secret, codeAt(secret, step+off), now, 0)
		if err != nil || got != step+off {
			t.Errorf("%d steps off: %d, %v", off, got, err)
		}
	}
	for _, off := range []int64{-2, 2} {
		if _, err := CheckCode(secret, codeAt(secret, step+off), now, 0); err != ErrWrongCode {
			t.Errorf("%d steps off: %v", off, err)
		}
	}
	// Once it is taken, neither it nor an earlier one is; the next is.
	for _, off := range []int64{-1, 0} {
		if _, err := CheckCode(secret, codeAt(secret, step+off), now, step); err != ErrUsedCode {
			t.Errorf("a code %d steps off after it was used: %v", off, err)
		}
	}
	if _, err := CheckCode(secret, codeAt(secret, step+1), now, step); err != nil {
		t.Errorf("the next code: %v", err)
	}
	// As apps show it, with a space in the middle.
	c := codeAt(secret, step)
	if _, err := CheckCode(secret, " "+c[:3]+" "+c[3:]+" ", now, 0); err != nil {
		t.Errorf("with spaces: %v", err)
	}
	for _, not := range []string{"", "12345", "1234567", "abcdef", "12 45 6x"} {
		if _, err := CheckCode(secret, not, now, 0); err != ErrWrongCode {
			t.Errorf("%q: %v", not, err)
		}
	}
}

// Setting it up with a clock that is off fails with every code. How far off it is can be told from the code.
func TestClockOff(t *testing.T) {
	secret := NewSecondSecret()
	now := time.Unix(1111111111, 0)
	step := now.Unix() / stepSeconds
	if off, ok := ClockOff(secret, codeAt(secret, step+10), now); !ok || off != 5*time.Minute {
		t.Errorf("five minutes ahead: %v %v", off, ok)
	}
	if off, ok := ClockOff(secret, codeAt(secret, step-4), now); !ok || off != -2*time.Minute {
		t.Errorf("two minutes behind: %v %v", off, ok)
	}
	if _, ok := ClockOff(secret, codeAt(secret, step+1000), now); ok {
		t.Error("eight hours ahead was found, which any wrong code would be then")
	}
}

// The address that an app reads out of the picture: what is in it and how it is written are the app makers' rules.
func TestSecondAddress(t *testing.T) {
	secret := []byte("12345678901234567890")
	u, err := url.Parse(SecondAddress(secret, "Rack Room: B & C", "ann@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "otpauth" || u.Host != "totp" || q.Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || q.Get("issuer") != "Rack Room  B & C" {
		t.Errorf("%s", u)
	}
	// The colon parts the issuer from the account, so neither may have one of its own.
	if u.Path != "/Rack Room  B & C:ann@example.com" {
		t.Errorf("label %q", u.Path)
	}
	// Some apps show a plus sign where the address has one for a space.
	if s := u.String(); strings.Contains(s, "+") {
		t.Errorf("%s has a plus sign", s)
	}
	if s := SecondText(secret); s != "GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ" {
		t.Errorf("to type: %s", s)
	}
}

// Each recovery code is one of its own, is known by its hash alone, and is the same however it is typed.
func TestRecoveryCodes(t *testing.T) {
	codes := RecoveryCodes()
	if len(codes) != 10 {
		t.Fatalf("%d codes", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 19 || strings.Count(c, "-") != 3 {
			t.Fatalf("%q is not four groups of four", c)
		}
		h, ok := RecoveryHash(c)
		if !ok || seen[h] || strings.Contains(h, c[:4]) {
			t.Fatalf("%q: %q %v", c, h, ok)
		}
		seen[h] = true
		if again, ok := RecoveryHash(" " + strings.ToLower(strings.ReplaceAll(c, "-", " "))); !ok || again != h {
			t.Errorf("%q typed another way is another code", c)
		}
	}
	// A code of the app is none, nor is anything shorter.
	for _, not := range []string{"123456", "", "ABCD-EFGH"} {
		if _, ok := RecoveryHash(not); ok {
			t.Errorf("%q was taken for a recovery code", not)
		}
	}
}

func TestSecretIsLongEnough(t *testing.T) {
	a, b := NewSecondSecret(), NewSecondSecret()
	if len(a) != 20 || string(a) == string(b) {
		t.Fatalf("%x %x", a, b)
	}
	if _, err := base32.StdEncoding.DecodeString(strings.ReplaceAll(SecondText(a), " ", "")); err != nil {
		t.Error(err)
	}
}
