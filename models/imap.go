package models

import (
	"errors"
	"net"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
)

const DefaultIMAPFolder = "INBOX"
const DefaultIMAPFreq = 60 // Every 60 seconds

// IMAP contains the attributes needed to handle logging into an IMAP server to check
// for reported emails
type IMAP struct {
	UserId                      int64     `json:"-" gorm:"column:user_id"`
	Enabled                     bool      `json:"enabled"`
	Host                        string    `json:"host"`
	Port                        uint16    `json:"port,string,omitempty"`
	Username                    string    `json:"username"`
	Password                    string    `json:"password"`
	TLS                         bool      `json:"tls"`
	IgnoreCertErrors            bool      `json:"ignore_cert_errors"`
	Folder                      string    `json:"folder"`
	RestrictDomain              string    `json:"restrict_domain"`
	DeleteReportedCampaignEmail bool      `json:"delete_reported_campaign_email"`
	LastLogin                   time.Time `json:"last_login,omitempty"`
	ModifiedDate                time.Time `json:"modified_date"`
	IMAPFreq                    uint32    `json:"imap_freq,string,omitempty"`
	// AuthType is empty for a username and password, or AuthGoogle or
	// AuthMicrosoft, as for a sending profile.
	AuthType          string `json:"auth_type"`
	OAuthClientID     string `json:"oauth_client_id,omitempty" gorm:"column:oauth_client_id"`
	OAuthClientSecret string `json:"oauth_client_secret,omitempty" gorm:"column:oauth_client_secret"`
	OAuthTenant       string `json:"oauth_tenant,omitempty" gorm:"column:oauth_tenant"`
	// Whether the owner of the account has allowed it, see OAuthGrant
	OAuthConnected bool   `json:"oauth_connected" gorm:"-"`
	OAuthAccount   string `json:"oauth_account,omitempty" gorm:"-"`
}

// ErrIMAPHostNotSpecified is thrown when there is no Host specified
// in the IMAP configuration
var ErrIMAPHostNotSpecified = errors.New("No IMAP Host specified")

// ErrIMAPPortNotSpecified is thrown when there is no Port specified
// in the IMAP configuration
var ErrIMAPPortNotSpecified = errors.New("No IMAP Port specified")

// ErrInvalidIMAPHost indicates that the IMAP server string is invalid
var ErrInvalidIMAPHost = errors.New("Invalid IMAP server address")

// ErrInvalidIMAPPort indicates that the IMAP Port is invalid
var ErrInvalidIMAPPort = errors.New("Invalid IMAP Port")

// ErrIMAPUsernameNotSpecified is thrown when there is no Username specified
// in the IMAP configuration
var ErrIMAPUsernameNotSpecified = errors.New("No Username specified")

// ErrIMAPPasswordNotSpecified is thrown when there is no Password specified
// in the IMAP configuration
var ErrIMAPPasswordNotSpecified = errors.New("No Password specified")

// ErrInvalidIMAPFreq is thrown when the frequency for polling the
// IMAP server is invalid
var ErrInvalidIMAPFreq = errors.New("Invalid polling frequency")

// TableName specifies the database tablename for Gorm to use
func (im IMAP) TableName() string {
	return "imap"
}

// Validate ensures that IMAP configs/connections are valid
func (im *IMAP) Validate() error {
	switch {
	case im.Host == "":
		return ErrIMAPHostNotSpecified
	case im.Port == 0:
		return ErrIMAPPortNotSpecified
	case im.Username == "":
		return ErrIMAPUsernameNotSpecified
	case im.Password == "" && im.AuthType == "":
		return ErrIMAPPasswordNotSpecified
	case im.AuthType != "" && !im.TLS:
		return ErrOAuthTLS
	}
	if err := im.login().validate(im.IgnoreCertErrors); err != nil {
		return err
	}

	// Set the default value for Folder
	if im.Folder == "" {
		im.Folder = DefaultIMAPFolder
	}

	// Make sure im.Host is an IP or hostname. NB will fail if unable to resolve the hostname.
	ip := net.ParseIP(im.Host)
	_, err := net.LookupHost(im.Host)
	if ip == nil && err != nil {
		return ErrInvalidIMAPHost
	}

	// Make sure 1 >= port <= 65535
	if im.Port < 1 || im.Port > 65535 {
		return ErrInvalidIMAPPort
	}

	// Make sure the polling frequency is between every 30 seconds and every year
	// If not set it to the default
	if im.IMAPFreq < 30 || im.IMAPFreq > 31540000 {
		im.IMAPFreq = DefaultIMAPFreq
	}

	return nil
}

// GetIMAP returns the IMAP server owned by the given user.
func GetIMAP(uid int64) ([]IMAP, error) {
	im := []IMAP{}
	err := db.Where("user_id=?", uid).Find(&im).Error

	if err != nil {
		log.Error(err)
		return im, err
	}
	for i := range im {
		if im[i].OAuthConnected, im[i].OAuthAccount, err = im[i].login().connectedTo(); err != nil {
			log.Error(err)
			return im, err
		}
	}
	return im, nil
}

// PostIMAP updates IMAP settings for a user in the database.
func PostIMAP(im *IMAP, uid int64) error {
	err := im.Validate()
	if err != nil {
		log.Error(err)
		return err
	}

	im.UserId = uid
	im.dropUnusedAuth()
	err = db.Transaction(func(tx *gorm.DB) error {
		old := []IMAP{}
		if err := tx.Where("user_id=?", uid).Find(&old).Error; err != nil {
			return err
		}
		if len(old) == 0 || !old[0].login().sameAccount(im.login()) {
			if err := deleteGrant(tx, KindReports, uid); err != nil {
				return err
			}
		}
		// IMAP has no primary key, so this is always an INSERT; GORM v2 Save
		// would try an UPDATE without a WHERE clause instead.
		if err := tx.Where("user_id=?", uid).Delete(&IMAP{}).Error; err != nil {
			return err
		}
		return tx.Create(im).Error
	})
	if err != nil {
		log.Error("Unable to save to database: ", err.Error())
	}
	return err
}

// DeleteIMAP deletes the existing IMAP in the database.
func DeleteIMAP(uid int64) error {
	err := deleteGrant(db, KindReports, uid)
	if err == nil {
		err = db.Where("user_id=?", uid).Delete(&IMAP{}).Error
	}
	if err != nil {
		log.Error(err)
	}
	return err
}

func SuccessfulLogin(im *IMAP) error {
	err := db.Model(&IMAP{}).Where("user_id = ?", im.UserId).Update("last_login", time.Now().UTC()).Error
	if err != nil {
		log.Error("Unable to update database: ", err.Error())
	}
	return err
}
