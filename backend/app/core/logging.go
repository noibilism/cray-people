package core

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
)

var (
	loggerOnce sync.Once
	logger     *slog.Logger
	logMu      sync.RWMutex
)

// sensitive keys are redacted wherever they appear as attribute names.
var sensitiveKeys = []string{"password", "passwd", "secret", "token", "authorization", "cookie", "api_key", "apikey", "otp", "totp", "pepper", "refresh", "csrf", "iban", "account_number", "bvn", "nin", "salary", "ssn"}

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	k := strings.ToLower(a.Key)
	for _, s := range sensitiveKeys {
		if strings.Contains(k, s) && k != "request_id" {
			return slog.String(a.Key, "[REDACTED]")
		}
	}
	return a
}

// InitLogger configures the process logger: JSON to stdout, redacting sensitive keys.
func InitLogger(level string, w *os.File) *slog.Logger {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "warning":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	if w == nil {
		w = os.Stdout
	}
	l := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lv, ReplaceAttr: redactAttr}))
	logMu.Lock()
	logger = l
	logMu.Unlock()
	slog.SetDefault(l)
	return l
}

// Log returns the process logger.
func Log() *slog.Logger {
	logMu.RLock()
	l := logger
	logMu.RUnlock()
	if l != nil {
		return l
	}
	loggerOnce.Do(func() { InitLogger("info", nil) })
	logMu.RLock()
	defer logMu.RUnlock()
	return logger
}

// LogFor returns a logger enriched with the request id and tenant of ctx.
func LogFor(ctx context.Context) *slog.Logger {
	l := Log()
	if st := stateFrom(ctx); st != nil {
		l = l.With("request_id", st.RequestID)
		if st.TenantID.String() != zeroUUID {
			l = l.With("tenant_id", st.TenantID.String())
		}
	}
	return l
}
