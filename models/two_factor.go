package models

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// recoveryCodeCount is how many recovery codes a user gets at a time.
const recoveryCodeCount = 10

// ErrTwoFactorEnabled is returned when setting up two-factor authentication
// that is already on.
var ErrTwoFactorEnabled = errors.New("Two-factor authentication is already on") //nolint:staticcheck // shown to the user as it is

// ErrTwoFactorNotStarted is returned when confirming a setup that wasn't begun.
var ErrTwoFactorNotStarted = errors.New("Start setting up two-factor authentication again") //nolint:staticcheck // shown to the user as it is

// ErrTwoFactorCode is returned for a code that is wrong or was used before.
var ErrTwoFactorCode = errors.New("This code is not correct, or it was used already. Wait for the next one and try again") //nolint:staticcheck // shown to the user as it is

// TwoFactor holds what is needed to check the codes of a user's authenticator
// app. It is stored apart from the user, which is always saved as a whole and
// could bring back an old state.
type TwoFactor struct {
	UserId int64 `gorm:"primaryKey;autoIncrement:false"`
	Secret string
	// Enabled is false until the user has entered the first code.
	Enabled bool
	// LastStep is the time step of the last code, which must not work again.
	LastStep int64
}

// RecoveryCode replaces a code from the app once.
type RecoveryCode struct {
	Id     int64
	UserId int64
	Hash   string
}

func hashRecoveryCode(code string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, code)
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// loadTwoFactor fills in whether the users have two-factor authentication on.
func loadTwoFactor(us ...*User) error {
	ids := make([]int64, len(us))
	for i, u := range us {
		ids[i] = u.Id
	}
	fs := []TwoFactor{}
	if err := db.Where("user_id in ? and enabled=?", ids, true).Find(&fs).Error; err != nil {
		return err
	}
	for _, f := range fs {
		for _, u := range us {
			if u.Id == f.UserId {
				u.TwoFactorEnabled, u.TwoFactorSecret = true, f.Secret
			}
		}
	}
	return nil
}

// StartTwoFactor returns a new secret for the user's authenticator app. It
// isn't asked for until EnableTwoFactor.
func StartTwoFactor(uid int64) (string, error) {
	secret := auth.NewTOTPSecret()
	return secret, db.Transaction(func(tx *gorm.DB) error {
		var on int64
		if err := tx.Model(&TwoFactor{}).Where("user_id=? and enabled=?", uid, true).Count(&on).Error; err != nil {
			return err
		}
		if on > 0 {
			return ErrTwoFactorEnabled
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&TwoFactor{UserId: uid, Secret: secret}).Error
	})
}

// EnableTwoFactor turns two-factor authentication on once the user has proved
// that the app shows the right codes. It returns the recovery codes, which
// can't be read again.
func EnableTwoFactor(uid int64, code string) ([]string, error) {
	codes := []string{}
	err := db.Transaction(func(tx *gorm.DB) error {
		f := TwoFactor{}
		if err := tx.Where("user_id=?", uid).First(&f).Error; err != nil {
			return notFoundAs(err, ErrTwoFactorNotStarted)
		}
		if f.Enabled {
			return ErrTwoFactorEnabled
		}
		step, ok := auth.CheckTOTP(f.Secret, code, time.Now(), f.LastStep)
		if !ok {
			return ErrTwoFactorCode
		}
		if err := tx.Model(&f).Updates(map[string]interface{}{"enabled": true, "last_step": step}).Error; err != nil {
			return err
		}
		var err error
		codes, err = replaceRecoveryCodes(tx, uid)
		return err
	})
	return codes, err
}

// NewRecoveryCodes replaces the recovery codes of a user.
func NewRecoveryCodes(uid int64) ([]string, error) {
	codes := []string{}
	err := db.Transaction(func(tx *gorm.DB) (err error) {
		codes, err = replaceRecoveryCodes(tx, uid)
		return err
	})
	return codes, err
}

func replaceRecoveryCodes(tx *gorm.DB, uid int64) ([]string, error) {
	if err := tx.Where("user_id=?", uid).Delete(&RecoveryCode{}).Error; err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCodeCount)
	rows := make([]RecoveryCode, recoveryCodeCount)
	for i := range codes {
		c := rand.Text()[:12] // 60 random bits
		codes[i] = c[:4] + "-" + c[4:8] + "-" + c[8:]
		rows[i] = RecoveryCode{UserId: uid, Hash: hashRecoveryCode(c)}
	}
	return codes, tx.Create(&rows).Error
}

// RecoveryCodesLeft counts the recovery codes the user can still use.
func RecoveryCodesLeft(uid int64) (int64, error) {
	var n int64
	err := db.Model(&RecoveryCode{}).Where("user_id=?", uid).Count(&n).Error
	return n, err
}

// UseTwoFactorCode checks a code from the user's app, or a recovery code, and
// uses it up. It reports whether it was a recovery code.
func UseTwoFactorCode(uid int64, code string) (recovery bool, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		f := TwoFactor{}
		if err := tx.Where("user_id=? and enabled=?", uid, true).First(&f).Error; err != nil {
			return notFoundAs(err, ErrTwoFactorCode)
		}
		// The conditions of the changes make sure that only one of two
		// simultaneous requests gets through.
		if step, ok := auth.CheckTOTP(f.Secret, code, time.Now(), f.LastStep); ok {
			r := tx.Model(&TwoFactor{}).Where("user_id=? and last_step<?", uid, step).Update("last_step", step)
			return usedOnce(r)
		}
		recovery = true
		return usedOnce(tx.Where("user_id=? and hash=?", uid, hashRecoveryCode(code)).Delete(&RecoveryCode{}))
	})
	return recovery && err == nil, err
}

func usedOnce(r *gorm.DB) error {
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrTwoFactorCode
	}
	return r.Error
}

// DisableTwoFactor lets the user sign in with the password alone again.
func DisableTwoFactor(uid int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id=?", uid).Delete(&TwoFactor{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id=?", uid).Delete(&RecoveryCode{}).Error
	})
}
