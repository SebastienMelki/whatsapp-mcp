package whatsapp

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"whatsapp-mcp/config"

	"github.com/google/uuid"
)

// ctxKey is a package-private type used to key correlation IDs on
// context.Context. Using a bespoke struct type (not a bare string) prevents
// collisions with other packages' context keys.
type ctxKey struct{ name string }

var correlationIDKey = ctxKey{"correlation_id"}

// InitLogging installs a process-global slog default handler. Call once from
// main.go BEFORE spawning any goroutine — slog.SetDefault is not safe to race
// against concurrent slog.Default() readers (Pitfall 5).
//
// cfg.Format == "json" routes output to slog.NewJSONHandler; anything else
// (including "text" and empty) routes to slog.NewTextHandler. cfg.Level is
// parsed case-insensitively to a slog.Level; unknown values fall back to Info.
func InitLogging(cfg config.LogConfig) {
	var level slog.Level
	switch strings.ToLower(cfg.Level) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if strings.EqualFold(cfg.Format, "json") {
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(h))
}

// WithCorrelationID returns a context carrying the given correlation id.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, correlationIDKey, id)
}

// CorrelationIDFromContext returns the correlation id carried on ctx, or the
// empty string if none is present.
func CorrelationIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(correlationIDKey).(string)
	return v
}

// FromContext returns the process-default *slog.Logger with the
// "correlation_id" attribute attached when one is present on ctx. When no id
// is present, it returns a bare slog.Default().
func FromContext(ctx context.Context) *slog.Logger {
	l := slog.Default()
	if id := CorrelationIDFromContext(ctx); id != "" {
		return l.With("correlation_id", id)
	}
	return l
}

// NewCorrelationID is an exported wrapper around newCorrelationID for callers
// outside the whatsapp package (e.g. main.go, webhook/) that need to mint IDs
// at event ingress.
func NewCorrelationID() string { return newCorrelationID() }

// newCorrelationID returns a UUID v7 string — a 128-bit time-sortable
// identifier whose first 48 bits are the ms-precision Unix epoch. The
// lexicographic sort of v7 strings equals the temporal sort, which is the
// property D-5 (CONTEXT.md) requires of correlation IDs.
//
// Deviation from D-5 (ULID → UUID v7): UUID v7 and ULID both provide the
// time-sortable 128-bit guarantee. UUID v7 uses the already-vendored
// github.com/google/uuid dependency; ULID would add a new dep without
// changing behaviour. See 04-07-PLAN.md header comment for full rationale.
//
// On the vanishingly rare chance that uuid.NewV7 fails (it sources entropy
// from crypto/rand), fall back to uuid.NewString (v4). v4 loses the
// time-sortable property but still yields a unique correlation id so logs
// remain usable.
func newCorrelationID() string {
	if id, err := uuid.NewV7(); err == nil {
		return id.String()
	}
	return uuid.NewString()
}
