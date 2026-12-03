package core

import (
	"context"
	"fmt"
	"os"
	"sync"
)

// Services are the process-wide singletons created by Init.
type Services struct {
	Cfg    *Config
	Crypto *Crypto
	Hasher *PasswordHasher
}

var (
	svcMu sync.RWMutex
	svc   *Services
)

// Svc returns the process services (panics before Init: programmer error).
func Svc() *Services {
	svcMu.RLock()
	defer svcMu.RUnlock()
	if svc == nil {
		panic("core: Init has not been called")
	}
	return svc
}

// Init wires configuration, logging, database pool, crypto, token signing and mail.
func Init(cfg *Config) error {
	InitLogger(cfg.LogLevel, os.Stdout)
	SetRateScale(cfg.IsProd(), EnvInt("PERF_RATE_LIMIT_MULTIPLIER", 1))
	cr, err := NewCrypto(cfg.DataKeys)
	if err != nil {
		return err
	}
	if err := InitDB(cfg); err != nil {
		return err
	}
	initSigner(cfg)
	pcache.ttl = cfg.AuthCacheTTL
	if cfg.MailDriver == "smtp" && cfg.SMTPAddr != "" {
		SetMailer(NewSMTPMailer(cfg.SMTPAddr, cfg.SMTPUser, cfg.SMTPPass, cfg.MailFrom))
	} else {
		if cfg.IsProd() && cfg.MailDriver != "smtp" {
			Log().Warn("MAIL_DRIVER is not smtp in a production-like environment: emails are only logged")
		}
		SetMailer(NewLogMailer(cfg.MailLogBody && cfg.IsDev()))
	}
	svcMu.Lock()
	svc = &Services{Cfg: cfg, Crypto: cr, Hasher: NewPasswordHasher(cfg.PasswordPepper, cfg.ArgonMemoryKB, cfg.ArgonTime, cfg.ArgonThreads)}
	svcMu.Unlock()
	return nil
}

// Bootstrap runs the boot-time database duties: role safety check, migrations
// (AUTO_MIGRATE) and seeding (SEED). Call after Init.
func Bootstrap(ctx context.Context) error {
	cfg := Svc().Cfg
	if cfg.AutoMigrate {
		if err := Migrate(ctx); err != nil {
			return err
		}
	}
	if err := CheckDBRole(ctx); err != nil {
		return err
	}
	if cfg.Seed {
		if err := RunSeed(ctx); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}
	return nil
}
