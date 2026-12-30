package models

import (
	"errors"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrModifyingOnlyAdmin occurs when there is an attempt to modify the only
// user account with the Admin role in such a way that there will be no user
// accounts left in Gophish with that role.
var ErrModifyingOnlyAdmin = errors.New("Cannot remove the only administrator")

// User represents the user model for gophish.
type User struct {
	Id       int64  `json:"id"`
	Username string `json:"username" gorm:"not null;unique"`
	Hash     string `json:"-"`
	ApiKey   string `json:"api_key" gorm:"not null;unique"`
	// Role is read with Preload("Role"); writes go through RoleID only and
	// every Save of a User omits associations, so a Role is never written
	// through (the v1 association_autoupdate/autocreate:false equivalent).
	Role                   Role      `json:"role"`
	RoleID                 int64     `json:"-"`
	PasswordChangeRequired bool      `json:"password_change_required"`
	AccountLocked          bool      `json:"account_locked"`
	LastLogin              time.Time `json:"last_login"`
	// Stored separately, see TwoFactor
	TwoFactorEnabled bool   `json:"two_factor_enabled" gorm:"-"`
	TwoFactorSecret  string `json:"-" gorm:"-"`
}

// GetUser returns the user that the given id corresponds to. If no user is found, an
// error is thrown.
func GetUser(id int64) (User, error) {
	u := User{}
	if err := db.Preload("Role").Where("id=?", id).First(&u).Error; err != nil {
		return u, err
	}
	return u, loadTwoFactor(&u)
}

// GetUsers returns the users registered in Gophish
func GetUsers() ([]User, error) {
	us := []User{}
	if err := db.Preload("Role").Find(&us).Error; err != nil {
		return us, err
	}
	all := make([]*User, len(us))
	for i := range us {
		all[i] = &us[i]
	}
	return us, loadTwoFactor(all...)
}

// GetUserByAPIKey returns the user that the given API Key corresponds to. If no user is found, an
// error is thrown.
func GetUserByAPIKey(key string) (User, error) {
	u := User{}
	if err := db.Preload("Role").Where("api_key = ?", key).First(&u).Error; err != nil {
		return u, err
	}
	return u, loadTwoFactor(&u)
}

// GetUserByUsername returns the user that the given username corresponds to. If no user is found, an
// error is thrown.
func GetUserByUsername(username string) (User, error) {
	u := User{}
	if err := db.Preload("Role").Where("username = ?", username).First(&u).Error; err != nil {
		return u, err
	}
	return u, loadTwoFactor(&u)
}

// PutUser updates the given user
func PutUser(u *User) error {
	err := db.Omit(clause.Associations).Save(u).Error
	return err
}

// UsernameTaken reports whether a user other than the given one has the name.
// Names that differ only in letter case are too easy to mix up.
func UsernameTaken(username string, except int64) (bool, error) {
	var n int64
	err := db.Model(&User{}).Where("lower(username)=lower(?) and id<>?", username, except).Count(&n).Error
	return n > 0, err
}

// EnsureEnoughAdmins ensures that somebody besides the given user can sign in
// with the Admin role. This function is meant to be called before modifying a
// user account with the Admin role in a non-revokable way.
func EnsureEnoughAdmins(except int64) error {
	role, err := GetRoleBySlug(RoleAdmin)
	if err != nil {
		return err
	}
	var adminCount int64
	err = db.Model(&User{}).Where("role_id=? and id<>? and coalesce(account_locked, 0)=0", role.ID, except).Count(&adminCount).Error
	if err != nil {
		return err
	}
	if adminCount == 0 {
		return ErrModifyingOnlyAdmin
	}
	return nil
}

// DeleteUser deletes the given user. To ensure that there is always at least
// one user account with the Admin role, this function will refuse to delete
// the last Admin.
func DeleteUser(id int64) error {
	existing, err := GetUser(id)
	if err != nil {
		return err
	}
	// If the user is an admin, we need to verify that it's not the last one.
	if existing.Role.Slug == RoleAdmin {
		err = EnsureEnoughAdmins(id)
		if err != nil {
			return err
		}
	}
	campaigns, err := GetCampaigns(id)
	if err != nil {
		return err
	}
	defer cleanFile()
	// Delete the campaigns
	log.Infof("Deleting campaigns for user ID %d", id)
	for _, campaign := range campaigns {
		err = deleteCampaign(campaign.Id)
		if err != nil {
			return err
		}
	}
	log.Infof("Deleting pages for user ID %d", id)
	// Delete the landing pages
	pages, err := GetPages(id)
	if err != nil {
		return err
	}
	for _, page := range pages {
		err = DeletePage(page.Id, id)
		if err != nil {
			return err
		}
	}
	// Delete the templates
	log.Infof("Deleting templates for user ID %d", id)
	templates, err := GetTemplates(id)
	if err != nil {
		return err
	}
	for _, template := range templates {
		err = DeleteTemplate(template.Id, id)
		if err != nil {
			return err
		}
	}
	// Delete the groups
	log.Infof("Deleting groups for user ID %d", id)
	groups, err := GetGroups(id)
	if err != nil {
		return err
	}
	for _, group := range groups {
		err = db.Transaction(func(tx *gorm.DB) error { return deleteGroup(tx, &group) })
		if err != nil {
			return err
		}
	}
	// Delete the sending profiles
	log.Infof("Deleting sending profiles for user ID %d", id)
	profiles, err := GetSMTPs(id)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		err = DeleteSMTP(profile.Id, id)
		if err != nil {
			return err
		}
	}
	if err = DisableTwoFactor(id); err != nil {
		return err
	}
	if err = deleteReadKeys(db, id); err != nil {
		return err
	}
	if err = DeleteIMAP(id); err != nil {
		return err
	}
	if err = deleteTestEmails(db, "user_id=?", id); err != nil {
		return err
	}
	// Finally, delete the user
	err = db.Where("id=?", id).Delete(&User{}).Error
	return err
}
