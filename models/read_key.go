package models

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// ErrNoReadKey is returned when passwords can't be encrypted, because the user
// has no read code.
var ErrNoReadKey = errors.New("Create a read code in Settings first. Passwords are only saved encrypted, and it is needed to read them") //nolint:staticcheck // shown to the user as it is

// ErrReadCode is returned for a read code that doesn't open what it should.
var ErrReadCode = errors.New("This read code doesn't match") //nolint:staticcheck // shown to the user as it is

// ReadKey encrypts the passwords people submit. The key that decrypts them is
// made from the read code, which only the user has. So neither the database
// nor the whole server is enough to read them.
type ReadKey struct {
	Id          int64
	UserId      int64
	PublicKey   string
	CreatedDate time.Time
}

// Sealed holds the encrypted fields of a submission.
type Sealed struct {
	// Id tells the submissions of a campaign apart.
	Id string `json:"id"`
	// Fields are the names of those that are on the landing page. The name of
	// any other field may itself be what someone typed, so these are counted.
	Fields []string `json:"fields"`
	Others int      `json:"others,omitempty"`
	// Key says which read code opens the data. Without it, the fields were not
	// saved.
	Key  string `json:"key,omitempty"`
	Data string `json:"data,omitempty"`
}

func readKEM() hpke.KEM { return hpke.DHKEM(ecdh.X25519()) }

// readCodeLength is the number of characters in a read code, with 5 random
// bits each.
const (
	readCodeLength     = 28
	readCodeCharacters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
)

// privateKey returns the key that belongs to a read code, however it is typed.
func privateKey(code string) (hpke.PrivateKey, error) {
	plain := strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, code)
	if len(plain) != readCodeLength || strings.Trim(plain, readCodeCharacters) != "" {
		return nil, ErrReadCode
	}
	seed := sha256.Sum256([]byte("gophish-ng read code v1\x00" + plain))
	return readKEM().DeriveKeyPair(seed[:])
}

// fingerprint is a short name for a public key.
func fingerprint(publicKey []byte) string {
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:8])
}

// sealedFor binds the data to a recipient, so that it can't be moved.
func sealedFor(campaignID int64, email string) []byte {
	return fmt.Appendf(nil, "gophish-ng passwords v1\x00%d\x00%s", campaignID, email)
}

// NewReadCode returns a random read code. It has no effect until UseReadCode,
// so that no password is encrypted for a code the user never saw.
func NewReadCode() string {
	random := rand.Text() + rand.Text()
	groups := []string{}
	for i := 0; i < readCodeLength; i += 4 {
		groups = append(groups, random[i:i+4])
	}
	return strings.Join(groups, "-")
}

// UseReadCode encrypts the passwords submitted to the user from now on for the
// code. The code itself is not stored. Passwords saved before still need the
// earlier code.
func UseReadCode(uid int64, code string) error {
	key, err := privateKey(code)
	if err != nil {
		return err
	}
	return db.Create(&ReadKey{
		UserId:      uid,
		PublicKey:   base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
		CreatedDate: time.Now().UTC(),
	}).Error
}

// LatestReadKey returns the key for the passwords submitted from now on.
func LatestReadKey(uid int64) (ReadKey, error) {
	k := ReadKey{}
	err := db.Where("user_id=?", uid).Last(&k).Error
	return k, notFoundAs(err, ErrNoReadKey)
}

// isReadKey checks that a key belongs to one of the user's read codes.
func isReadKey(uid int64, key hpke.PrivateKey) error {
	public := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	return notFoundAs(db.Where("user_id=? and public_key=?", uid, public).First(&ReadKey{}).Error, ErrReadCode)
}

// deleteReadKeys belongs to deleting a user.
func deleteReadKeys(tx *gorm.DB, uid int64) error {
	return tx.Where("user_id=?", uid).Delete(&ReadKey{}).Error
}

// sealedStep is what the size of the encrypted data is rounded up to.
const sealedStep = 512

// seal encrypts the values for whoever has the read code.
func (k ReadKey) seal(campaignID int64, email string, values url.Values) (*Sealed, error) {
	raw, err := base64.StdEncoding.DecodeString(k.PublicKey)
	if err != nil {
		return nil, err
	}
	public, err := readKEM().NewPublicKey(raw)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	// The size would tell how long the password is. JSON ignores the spaces.
	plain = append(plain, bytes.Repeat([]byte(" "), sealedStep-len(plain)%sealedStep)...)
	data, err := hpke.Seal(public, hpke.HKDFSHA256(), hpke.AES256GCM(), sealedFor(campaignID, email), plain)
	if err != nil {
		return nil, err
	}
	return &Sealed{Id: rand.Text(), Key: fingerprint(raw), Data: base64.StdEncoding.EncodeToString(data)}, nil
}

// openSealed decrypts what a recipient submitted.
func openSealed(code string, campaignID int64, email string, s *Sealed) (url.Values, error) {
	key, err := privateKey(code)
	if err != nil {
		return nil, err
	}
	return openWith(key, campaignID, email, s)
}

func openWith(key hpke.PrivateKey, campaignID int64, email string, s *Sealed) (url.Values, error) {
	if s.Key != fingerprint(key.PublicKey().Bytes()) {
		return nil, ErrReadCode
	}
	data, err := base64.StdEncoding.DecodeString(s.Data)
	if err != nil {
		return nil, err
	}
	plain, err := hpke.Open(key, hpke.HKDFSHA256(), hpke.AES256GCM(), sealedFor(campaignID, email), data)
	if err != nil {
		return nil, err
	}
	values := url.Values{}
	return values, json.Unmarshal(plain, &values)
}
