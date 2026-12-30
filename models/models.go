package models

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"strings"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"github.com/OppressionBreedsResistance/gophish-ng/config"
	mysql "github.com/go-sql-driver/mysql"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	goose "github.com/pressly/goose/v3"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

var db *gorm.DB
var conf *config.Config

const MaxDatabaseConnectionAttempts int = 10

// DefaultAdminUsername is the default username for the administrative user
const DefaultAdminUsername = "admin"

// InitialAdminPassword is the environment variable that specifies which
// password to use for the initial root login instead of generating one
// randomly
const InitialAdminPassword = "GOPHISH_INITIAL_ADMIN_PASSWORD"

// InitialAdminApiToken is the environment variable that specifies the
// API token to seed the initial root login instead of generating one
// randomly
const InitialAdminApiToken = "GOPHISH_INITIAL_ADMIN_API_TOKEN"

const (
	CampaignInProgress string = "In progress"
	CampaignQueued     string = "Queued"
	CampaignCreated    string = "Created"
	CampaignEmailsSent string = "Emails Sent"
	CampaignComplete   string = "Completed"
	CampaignTypeEmail  string = "email"
	CampaignTypeSMS    string = "sms"
	EventSent          string = "Email Sent"
	EventSendingError  string = "Error Sending Email"
	EventOpened        string = "Email Opened"
	EventClicked       string = "Clicked Link"
	EventDataSubmit    string = "Submitted Data"
	EventReported      string = "Email Reported"
	EventAttachment    string = "Clicked Attachment"
	EventProxyRequest  string = "Proxied request"
	StatusSuccess      string = "Success"
	StatusQueued       string = "Queued"
	StatusSending      string = "Sending"
	StatusUnknown      string = "Unknown"
	StatusScheduled    string = "Scheduled"
	StatusRetry        string = "Retrying"
	Error              string = "Error"
)

// Flash is used to hold flash information for use in templates.
type Flash struct {
	Type    string
	Message string
}

// Response contains the attributes found in an API response
type Response struct {
	Message string      `json:"message"`
	Success bool        `json:"success"`
	Data    interface{} `json:"data"`
}

// Copy of auth.GenerateSecureKey to prevent cyclic import with auth library
func generateSecureKey() string {
	k := make([]byte, 32)
	io.ReadFull(rand.Reader, k)
	return fmt.Sprintf("%x", k)
}

// chooseDBDialect returns the goose dialect for the given database name.
func chooseDBDialect(name string) string {
	if name == "mysql" {
		return "mysql"
	}
	// Default database is sqlite3
	return "sqlite3"
}

func createTemporaryPassword(u *User) error {
	var temporaryPassword string
	if envPassword := os.Getenv(InitialAdminPassword); envPassword != "" {
		temporaryPassword = envPassword
	} else {
		// This will result in a 16 character password which could be viewed as an
		// inconvenience, but it should be ok for now.
		temporaryPassword = auth.GenerateSecureKey(auth.MinPasswordLength)
	}
	hash, err := auth.GeneratePasswordHash(temporaryPassword)
	if err != nil {
		return err
	}
	u.Hash = hash
	// Anytime a temporary password is created, we will force the user
	// to change their password
	u.PasswordChangeRequired = true
	// Only the user row is written, never the associated Role.
	err = db.Omit(clause.Associations).Save(u).Error
	if err != nil {
		return err
	}
	log.Infof("Please login with the username admin and the password %s", temporaryPassword)
	return nil
}

// protectDatabase keeps other users of the computer from reading the database,
// which has passwords of mail servers and what people submitted. It creates the
// file if it doesn't exist. The group keeps its access.
func protectDatabase(path string) error {
	if path == ":memory:" || strings.HasPrefix(path, "file:") || strings.Contains(path, "?") {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if mode := info.Mode().Perm(); mode&0o007 != 0 {
		return f.Chmod(mode &^ 0o007)
	}
	return nil
}

// secureDelete makes SQLite overwrite what is deleted. Otherwise it stays in the
// file until something else needs the space. It is a setting of the connection,
// so it is part of the address, which every new connection uses. SQLite still
// leaves copies of rows it moves, for which there is cleanFile.
func secureDelete(path string) string {
	if strings.Contains(path, "?") {
		return path + "&_secure_delete=on"
	}
	return path + "?_secure_delete=on"
}

// cleanVersion is the user_version of a SQLite file that was written anew after
// personal data was last deleted. It is 0 in databases of earlier versions.
const cleanVersion = 1

func isSQLite() bool { return db.Name() == "sqlite" }

// markDeleted notes, together with the deletion, that the file has to be
// cleaned. If that fails or the server is stopped, the next start does it.
func markDeleted(tx *gorm.DB) error {
	if !isSQLite() {
		return nil
	}
	return tx.Exec("PRAGMA user_version=0").Error
}

// cleanFile writes the SQLite file anew if personal data was deleted, because
// parts of it may be left between the rows. It takes a while with a large
// database, and as much free disk space. Must not be called in a transaction.
func cleanFile() {
	if !isSQLite() {
		return
	}
	// One connection for all of it, so that nothing is deleted in between
	err := db.Connection(func(tx *gorm.DB) error {
		var version int
		if err := tx.Raw("PRAGMA user_version").Scan(&version).Error; err != nil || version == cleanVersion {
			return err
		}
		if err := tx.Exec("VACUUM").Error; err != nil {
			return err
		}
		return tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", cleanVersion)).Error
	})
	if err != nil {
		log.Errorf("Deleted personal data may still be in the database file. The next start tries to remove it again: %v", err)
	}
}

// Setup initializes the database and runs any needed migrations.
//
// First, it establishes a connection to the database, then runs any migrations
// newer than the version the database is on.
//
// Once the database is up-to-date, we create an admin user (if needed) that
// has a randomly generated API key and password.
func Setup(c *config.Config) error {
	// Setup the package-scoped config
	conf = c
	var err error

	// Register certificates for tls encrypted db connections
	if conf.DBSSLCaPath != "" {
		switch conf.DBName {
		case "mysql":
			rootCertPool := x509.NewCertPool()
			pem, err := ioutil.ReadFile(conf.DBSSLCaPath)
			if err != nil {
				log.Error(err)
				return err
			}
			if ok := rootCertPool.AppendCertsFromPEM(pem); !ok {
				log.Error("Failed to append PEM.")
				return err
			}
			mysql.RegisterTLSConfig("ssl_ca", &tls.Config{
				RootCAs: rootCertPool,
			})
			// Default database is sqlite3, which supports no tls, as connection
			// is file based
		default:
		}
	}

	if chooseDBDialect(conf.DBName) != "mysql" {
		if err = protectDatabase(conf.DBPath); err != nil {
			log.Warnf("other users of this computer may be able to read the database: %v", err)
		}
	}

	// Open our database connection
	var dialector gorm.Dialector
	if chooseDBDialect(conf.DBName) == "mysql" {
		dialector = gormmysql.Open(conf.DBPath)
	} else {
		dialector = sqlite.Open(secureDelete(conf.DBPath))
	}
	gormConfig := &gorm.Config{
		// Equivalent of the previous LogMode(false): GORM itself stays quiet,
		// errors are returned to and logged by the callers.
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	}
	i := 0
	for {
		db, err = gorm.Open(dialector, gormConfig)
		if err == nil {
			break
		}
		if err != nil && i >= MaxDatabaseConnectionAttempts {
			log.Error(err)
			return err
		}
		i += 1
		log.Warn("waiting for database to be up...")
		time.Sleep(5 * time.Second)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Error(err)
		return err
	}
	// One connection: SQLite (including :memory: in tests) must be seen as a
	// single database, and goose migrates through this same handle below.
	sqlDB.SetMaxOpenConns(1)
	// Migrate up to the latest version
	goose.SetLogger(log.Logger)
	if err = goose.SetDialect(chooseDBDialect(conf.DBName)); err != nil {
		log.Error(err)
		return err
	}
	err = goose.Up(sqlDB, conf.MigrationsPath)
	if err != nil {
		log.Error(err)
		return err
	}
	cleanFile()
	// Create the admin user if it doesn't exist
	var userCount int64
	var adminUser User
	db.Model(&User{}).Count(&userCount)
	adminRole, err := GetRoleBySlug(RoleAdmin)
	if err != nil {
		log.Error(err)
		return err
	}
	if userCount == 0 {
		adminUser := User{
			Username:               DefaultAdminUsername,
			Role:                   adminRole,
			RoleID:                 adminRole.ID,
			PasswordChangeRequired: true,
		}

		if envToken := os.Getenv(InitialAdminApiToken); envToken != "" {
			adminUser.ApiKey = envToken
		} else {
			adminUser.ApiKey = auth.GenerateSecureKey(auth.APIKeyLength)
		}

		// The admin Role already exists; only the user row is inserted.
		err = db.Omit(clause.Associations).Create(&adminUser).Error
		if err != nil {
			log.Error(err)
			return err
		}
	}
	// If this is the first time the user is installing Gophish, then we will
	// generate a temporary password for the admin user.
	//
	// We do this here instead of in the block above where the admin is created
	// since there's the chance the user executes Gophish and has some kind of
	// error, then tries restarting it. If they didn't grab the password out of
	// the logs, then they would have lost it.
	//
	// By doing the temporary password here, we will regenerate that temporary
	// password until the user is able to reset the admin password.
	if adminUser.Username == "" {
		adminUser, err = GetUserByUsername(DefaultAdminUsername)
		if err != nil {
			log.Error(err)
			return err
		}
	}
	if adminUser.PasswordChangeRequired {
		err = createTemporaryPassword(&adminUser)
		if err != nil {
			log.Error(err)
			return err
		}
	}
	return nil
}
