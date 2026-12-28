package auth

import (
	"encoding/base32"
	"net/url"
	"testing"
	"time"
)

// The SHA-1 test vectors of RFC 6238, shortened to six digits.
func TestTOTPVectors(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for at, code := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		step, ok := CheckTOTP(secret, code, time.Unix(at, 0), 0)
		if !ok || step != at/30 {
			t.Errorf("%d: %v, step %d", at, ok, step)
		}
	}
}

func TestTOTPWindow(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Unix(1_700_000_010, 0)
	code := func(offset time.Duration) string {
		c, err := TOTPCode(secret, now.Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, offset := range []time.Duration{-30 * time.Second, 0, 30 * time.Second} {
		if _, ok := CheckTOTP(secret, code(offset), now, 0); !ok {
			t.Errorf("a clock that is %s off", offset)
		}
	}
	for _, offset := range []time.Duration{-90 * time.Second, 90 * time.Second} {
		if _, ok := CheckTOTP(secret, code(offset), now, 0); ok {
			t.Errorf("accepted a code from %s", offset)
		}
	}
	step, _ := CheckTOTP(secret, code(0), now, 0)
	if _, ok := CheckTOTP(secret, code(0), now, step); ok {
		t.Error("a code works twice")
	}
	spaced := code(0)[:3] + " " + code(0)[3:]
	if _, ok := CheckTOTP(secret, spaced, now, 0); !ok {
		t.Error("apps show the code with a space in it")
	}
	for _, bad := range []string{"", "12345", "abcdef", "1234567"} {
		if _, ok := CheckTOTP(secret, bad, now, 0); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, ok := CheckTOTP("", "000000", now, 0); ok {
		t.Error("accepted a code without a secret")
	}
}

func TestTOTPURI(t *testing.T) {
	u, err := url.Parse(TOTPURI("jan@example.com", "ABC234"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/gophish-ng:jan@example.com" || u.Query().Get("secret") != "ABC234" || u.Query().Get("issuer") != "gophish-ng" {
		t.Error(u)
	}
}
