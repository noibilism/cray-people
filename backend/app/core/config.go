// Package core is the platform layer of Happy People: configuration, errors,
// tenant-aware database access, authentication, authorisation, auditing,
// cryptography and the module framework. Modules build on this package and
// must not bypass it (see docs/MODULE-GUIDE.md).
package core

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Env returns an environment variable or the default.
func Env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// EnvInt parses an integer environment variable.
func EnvInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

// EnvBool parses a boolean environment variable.
func EnvBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return def
}

// EnvDuration parses a Go duration (for example "15m") or a bare number of seconds.
func EnvDuration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	return def
}

// EnvList parses a comma separated list, trimming blanks.
func EnvList(key string) []string {
	var out []string
	for _, p := range strings.Split(os.Getenv(key), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// LoadDotEnv loads KEY=VALUE pairs from the nearest .env file (searching upwards
// from dir) without overriding variables that are already set. Missing file is fine.
func LoadDotEnv(dir string) {
	for d := dir; ; d = filepath.Dir(d) {
		p := filepath.Join(d, ".env")
		if f, err := os.Open(p); err == nil { // #nosec G304 -- reads the operator supplied .env path at boot, not user input
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				k, v, ok := strings.Cut(line, "=")
				if !ok {
					continue
				}
				k = strings.TrimSpace(k)
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				if _, set := os.LookupEnv(k); !set {
					_ = os.Setenv(k, v)
				}
			}
			_ = f.Close()
			return
		}
		if filepath.Dir(d) == d {
			return
		}
	}
}

// Config is the process configuration, built from environment variables only.
type Config struct {
	AppName     string
	Env         string // local | test | staging | production
	AppURL      string
	WebURL      string // public URL of the web app, used in emails
	AppDomain   string // base domain for {slug}.<domain> tenant hosts
	Port        string
	Host        string
	Debug       bool
	LogLevel    string
	AutoMigrate bool
	Seed        bool
	SeedProd    bool

	// Database (runtime role: must be neither superuser nor BYPASSRLS).
	DBHost, DBPort, DBName, DBUser, DBPass string
	DBSSLMode                              string
	DBURL                                  string // optional full URL, wins over parts (Railway)
	DBMigrateURL                           string // optional owner/migration URL
	DBMaxOpen, DBMaxIdle                   int
	DBConnMaxLife, DBConnMaxIdle           time.Duration
	DBStatementTimeout                     time.Duration
	AllowUnsafeDBRole                      bool

	// Secrets.
	JWTSecret      string
	JWTSecretPrev  string
	PasswordPepper string
	DataKeys       []DataKey // first is active
	CSRFSecret     string

	// Tokens.
	AccessTTL      time.Duration
	RefreshTTL     time.Duration
	MFATokenTTL    time.Duration
	ResetTokenTTL  time.Duration
	AuthCacheTTL   time.Duration
	ImpersonateMax time.Duration

	// Argon2id.
	ArgonMemoryKB uint32
	ArgonTime     uint32
	ArgonThreads  uint8

	// HTTP.
	CORSOrigins    []string
	BodyLimitBytes int64
	TrustedHops    int
	CookieSecure   bool
	CookieDomain   string
	RateLimitIP    int // requests per minute per IP, global default
	// Per-account login budget (attempts per window). Defaults are the secure values; a larger budget is honoured only
	// outside production-like environments (dev/e2e stacks log the same persona in dozens of times).
	LoginAttemptsPerAccount int
	LoginAccountWindow      time.Duration
	RequestTimeout          time.Duration
	GzipMinBytes            int

	// Dev conveniences.
	DevTOTPSecret    string
	SeedDemoPassword string
	MailLogBody      bool
	MailDriver       string
	SMTPAddr         string
	SMTPUser         string
	SMTPPass         string
	MailFrom         string
}

// DataKey is one entry in the field-encryption keyring.
type DataKey struct {
	ID  string
	Key []byte
}

// IsProd is true for production-like environments where dev shortcuts are disabled.
func (c *Config) IsProd() bool { return c.Env == "production" || c.Env == "staging" }

// IsDev is true for local and test environments.
func (c *Config) IsDev() bool { return c.Env == "local" || c.Env == "test" }

// LoadConfig reads configuration from the environment and validates it.
func LoadConfig() (*Config, error) {
	c := &Config{
		AppName:     Env("APP_NAME", "Happy People"),
		Env:         strings.ToLower(Env("APP_ENV", "production")),
		AppURL:      Env("APP_URL", "http://localhost:3000"),
		WebURL:      Env("WEB_URL", "http://localhost:3001"),
		AppDomain:   strings.ToLower(Env("APP_DOMAIN", "")),
		Host:        Env("APP_HOST", "0.0.0.0"),
		Debug:       EnvBool("APP_DEBUG", false),
		LogLevel:    strings.ToLower(Env("LOG_LEVEL", "info")),
		AutoMigrate: EnvBool("AUTO_MIGRATE", false),
		Seed:        EnvBool("SEED", false),
		SeedProd:    EnvBool("SEED_PROD", false),

		DBHost:             Env("DB_HOST", "127.0.0.1"),
		DBPort:             Env("DB_PORT", "5432"),
		DBName:             Env("DB_DATABASE", "cray_people"),
		DBUser:             Env("DB_USERNAME", "cray"),
		DBPass:             os.Getenv("DB_PASSWORD"),
		DBSSLMode:          Env("DB_SSLMODE", "disable"),
		DBURL:              os.Getenv("DATABASE_URL"),
		DBMigrateURL:       os.Getenv("DATABASE_MIGRATE_URL"),
		DBMaxOpen:          EnvInt("DB_MAX_OPEN", 25),
		DBMaxIdle:          EnvInt("DB_MAX_IDLE", 10),
		DBConnMaxLife:      EnvDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute),
		DBConnMaxIdle:      EnvDuration("DB_CONN_MAX_IDLETIME", 5*time.Minute),
		DBStatementTimeout: EnvDuration("DB_STATEMENT_TIMEOUT", 15*time.Second),
		AllowUnsafeDBRole:  EnvBool("ALLOW_UNSAFE_DB_ROLE", false),

		JWTSecret:      os.Getenv("JWT_SECRET"),
		JWTSecretPrev:  os.Getenv("JWT_SECRET_PREVIOUS"),
		PasswordPepper: os.Getenv("PASSWORD_PEPPER"),
		CSRFSecret:     os.Getenv("CSRF_SECRET"),

		AccessTTL:      EnvDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTTL:     EnvDuration("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		MFATokenTTL:    EnvDuration("MFA_TOKEN_TTL", 5*time.Minute),
		ResetTokenTTL:  EnvDuration("RESET_TOKEN_TTL", time.Hour),
		AuthCacheTTL:   EnvDuration("AUTH_CACHE_TTL", 5*time.Second),
		ImpersonateMax: 30 * time.Minute,

		ArgonMemoryKB: clampU32(EnvInt("ARGON_MEMORY_KB", 19456), 8),
		ArgonTime:     clampU32(EnvInt("ARGON_TIME", 2), 1),
		ArgonThreads:  clampU8(EnvInt("ARGON_THREADS", 1), 1),

		CORSOrigins:             EnvList("CORS_ALLOWED_ORIGINS"),
		BodyLimitBytes:          int64(EnvInt("BODY_LIMIT_KB", 1024)) << 10,
		CookieDomain:            os.Getenv("COOKIE_DOMAIN"),
		RateLimitIP:             EnvInt("RATE_LIMIT_IP_PER_MIN", 600),
		LoginAttemptsPerAccount: EnvInt("LOGIN_ATTEMPTS_PER_ACCOUNT", 10),
		LoginAccountWindow:      EnvDuration("LOGIN_ACCOUNT_WINDOW", 15*time.Minute),
		RequestTimeout:          EnvDuration("REQUEST_TIMEOUT", 30*time.Second),
		GzipMinBytes:            EnvInt("GZIP_MIN_BYTES", 1024),

		DevTOTPSecret:    os.Getenv("SEED_TOTP_SECRET"),
		SeedDemoPassword: os.Getenv("SEED_DEMO_PASSWORD"),
		MailLogBody:      EnvBool("MAIL_LOG_BODY", false),
		MailDriver:       strings.ToLower(Env("MAIL_DRIVER", "log")),
		SMTPAddr:         os.Getenv("SMTP_ADDR"),
		SMTPUser:         os.Getenv("SMTP_USERNAME"),
		SMTPPass:         os.Getenv("SMTP_PASSWORD"),
		MailFrom:         Env("MAIL_FROM_ADDRESS", "no-reply@cray-people.local"),
	}
	// PORT (Railway) wins over APP_PORT.
	// SEC-006: behind the web proxy (Railway) the socket peer is never the client; staging and production
	// default to one trusted hop. An explicit TRUSTED_PROXY_HOPS (including 0) always wins.
	c.TrustedHops = EnvInt("TRUSTED_PROXY_HOPS", DefaultTrustedHops(c.Env))
	c.Port = Env("PORT", Env("APP_PORT", "3000"))
	c.CookieSecure = EnvBool("COOKIE_SECURE", !c.IsDev())
	if c.DBPass == "" {
		c.DBPass = os.Getenv("PGPASSWORD")
	}
	keys, err := parseDataKeys(os.Getenv("DATA_KEY"), Env("DATA_KEY_ID", "k1"), os.Getenv("DATA_KEY_OLD"))
	if err != nil {
		return nil, err
	}
	c.DataKeys = keys
	if c.CSRFSecret == "" {
		c.CSRFSecret = c.JWTSecret
	}
	if c.IsDev() && len(c.CORSOrigins) == 0 {
		c.CORSOrigins = []string{"http://localhost:3000", "http://localhost:3001"} // dev convenience only
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func parseDataKeys(active, activeID, old string) ([]DataKey, error) {
	var out []DataKey
	if active != "" {
		k, err := decodeKey(active)
		if err != nil {
			return nil, fmt.Errorf("DATA_KEY: %w", err)
		}
		out = append(out, DataKey{ID: activeID, Key: k})
	}
	for _, part := range strings.Split(old, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, val, ok := strings.Cut(part, ":")
		if !ok {
			return nil, errors.New("DATA_KEY_OLD entries must be id:base64key")
		}
		k, err := decodeKey(val)
		if err != nil {
			return nil, fmt.Errorf("DATA_KEY_OLD %s: %w", id, err)
		}
		out = append(out, DataKey{ID: id, Key: k})
	}
	return out, nil
}

func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("must be 32 bytes, base64 encoded")
}

// clampU32 and clampU8 bound an environment integer so the narrowing conversions of the argon2
// parameters cannot wrap.
func clampU32(v, lo int) uint32 {
	return uint32(min(max(v, lo), math.MaxUint32)) // #nosec G115 -- clamped to the uint32 range on this line
}

func clampU8(v, lo int) uint8 {
	return uint8(min(max(v, lo), math.MaxUint8)) // #nosec G115 -- clamped to the uint8 range on this line
}

// DefaultTrustedHops is the number of trusted reverse proxies assumed when TRUSTED_PROXY_HOPS is unset.
func DefaultTrustedHops(env string) int {
	if env == "staging" || env == "production" {
		return 1
	}
	return 0
}

// Validate fails closed on missing or weak secrets.
func (c *Config) Validate() error {
	var problems []string
	if len(c.JWTSecret) < 32 {
		problems = append(problems, "JWT_SECRET must be at least 32 characters")
	}
	if len(c.PasswordPepper) < 16 {
		problems = append(problems, "PASSWORD_PEPPER must be at least 16 characters")
	}
	if len(c.DataKeys) == 0 {
		problems = append(problems, "DATA_KEY (base64, 32 bytes) is required")
	}
	if c.IsProd() {
		if c.AppDomain == "" {
			problems = append(problems, "APP_DOMAIN is required in production")
		}
		if len(c.CORSOrigins) == 0 {
			problems = append(problems, "CORS_ALLOWED_ORIGINS is required in production")
		}
		for _, o := range c.CORSOrigins {
			if o == "*" {
				problems = append(problems, "CORS_ALLOWED_ORIGINS must not contain *")
			}
		}
		if c.AllowUnsafeDBRole {
			problems = append(problems, "ALLOW_UNSAFE_DB_ROLE must not be set in production")
		}
		if !c.CookieSecure {
			problems = append(problems, "COOKIE_SECURE must be true in production")
		}
		if c.Debug {
			problems = append(problems, "APP_DEBUG must be false in production")
		}
	}
	if c.ArgonMemoryKB < 8 || c.ArgonTime < 1 || c.ArgonThreads < 1 {
		problems = append(problems, "invalid argon2 parameters")
	}
	if len(problems) > 0 {
		return errors.New("invalid configuration: " + strings.Join(problems, "; "))
	}
	return nil
}

// DSN builds the runtime connection string.
func (c *Config) DSN() string {
	if c.DBURL != "" {
		return c.DBURL
	}
	return buildDSN(c.DBHost, c.DBPort, c.DBName, c.DBUser, c.DBPass, c.DBSSLMode)
}

// MigrateDSN is the owner connection used for migrations (defaults to runtime DSN).
func (c *Config) MigrateDSN() string {
	if c.DBMigrateURL != "" {
		return c.DBMigrateURL
	}
	return c.DSN()
}
