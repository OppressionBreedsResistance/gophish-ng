package config

import (
	"encoding/json"
	"io/ioutil"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
)

// AdminServer represents the Admin server configuration details
type AdminServer struct {
	ListenURL            string   `json:"listen_url"`
	UseTLS               bool     `json:"use_tls"`
	CertPath             string   `json:"cert_path"`
	KeyPath              string   `json:"key_path"`
	CSRFKey              string   `json:"csrf_key"`
	AllowedInternalHosts []string `json:"allowed_internal_hosts"`
	TrustedOrigins       []string `json:"trusted_origins"`
	// TrustedProxies are the addresses or networks of proxies in front of the
	// server, besides those on the same computer
	TrustedProxies []string `json:"trusted_proxies"`
}

// PhishServer represents the Phish server configuration details
type PhishServer struct {
	ListenURL string `json:"listen_url"`
	UseTLS    bool   `json:"use_tls"`
	CertPath  string `json:"cert_path"`
	KeyPath   string `json:"key_path"`
	// TrustedProxies are the addresses or networks of proxies in front of the
	// server, besides those on the same computer and those of Cloudflare
	TrustedProxies []string `json:"trusted_proxies"`
}

// TurnstileConfig holds the Cloudflare Turnstile site/secret key pair.
// Leave both fields empty to disable Turnstile protection.
type TurnstileConfig struct {
	SiteKey   string `json:"site_key"`
	SecretKey string `json:"secret_key"`
}

// Config represents the configuration information.
type Config struct {
	AdminConf      AdminServer     `json:"admin_server"`
	PhishConf      PhishServer     `json:"phish_server"`
	DBName         string          `json:"db_name"`
	DBPath         string          `json:"db_path"`
	DBSSLCaPath    string          `json:"db_sslca_path"`
	MigrationsPath string          `json:"migrations_prefix"`
	TestFlag       bool            `json:"test_flag"`
	ContactAddress string          `json:"contact_address"`
	Logging        *log.Config     `json:"logging"`
	Turnstile      TurnstileConfig `json:"turnstile"`
}

// Version contains the current gophish version
var Version = ""

// ServerName is the server type that is returned in the transparency response.
const ServerName = "IGNORE"

// LoadConfig loads the configuration from the specified filepath
func LoadConfig(filepath string) (*Config, error) {
	// Get the config file
	configFile, err := ioutil.ReadFile(filepath)
	if err != nil {
		return nil, err
	}
	config := &Config{}
	err = json.Unmarshal(configFile, config)
	if err != nil {
		return nil, err
	}
	if config.Logging == nil {
		config.Logging = &log.Config{}
	}
	// Choosing the migrations directory based on the database used.
	config.MigrationsPath = config.MigrationsPath + config.DBName + "/migrations"
	// Explicitly set the TestFlag to false to prevent config.json overrides
	config.TestFlag = false
	return config, nil
}
