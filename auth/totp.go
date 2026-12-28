package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // what RFC 6238 and the authenticator apps use
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Codes from an authenticator app (TOTP, RFC 6238), with the parameters all
// apps support: SHA-1, six digits, a new code every 30 seconds.

const totpPeriod = 30

// totpIssuer is the name authenticator apps show next to the account.
const totpIssuer = "gophish-ng"

var base32NoPadding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a random secret, in the form that can be typed into an
// authenticator app.
func NewTOTPSecret() string {
	secret := make([]byte, 20)
	_, _ = rand.Read(secret) // never fails
	return base32NoPadding.EncodeToString(secret)
}

// TOTPURI returns the content of the QR code that adds an account to an
// authenticator app.
func TOTPURI(username, secret string) string {
	u := url.URL{
		Scheme:   "otpauth",
		Host:     "totp",
		Path:     "/" + totpIssuer + ":" + username,
		RawQuery: "secret=" + url.QueryEscape(secret) + "&issuer=" + url.QueryEscape(totpIssuer),
	}
	return u.String()
}

// TOTPCode returns the code an authenticator app shows at the given time.
func TOTPCode(secret string, at time.Time) (string, error) {
	return totpAt(secret, at.Unix()/totpPeriod)
}

func totpAt(secret string, step int64) (string, error) {
	key, err := base32NoPadding.DecodeString(strings.TrimRight(secret, "="))
	if err != nil {
		return "", err
	}
	if len(key) == 0 {
		return "", fmt.Errorf("empty secret")
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0xf
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1_000_000), nil
}

// CheckTOTP checks a code, letting the clock of the phone be off by up to 30
// seconds. Codes up to the step after are refused: every code works only once,
// so the caller has to store the step that is returned.
func CheckTOTP(secret, code string, at time.Time, after int64) (step int64, ok bool) {
	code = strings.Join(strings.Fields(code), "")
	now := at.Unix() / totpPeriod
	for s := now - 1; s <= now+1; s++ {
		want, err := totpAt(secret, s)
		if err != nil {
			return 0, false
		}
		if s > after && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}
