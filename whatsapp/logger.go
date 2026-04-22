package whatsapp

import (
	"fmt"
	"log/slog"
)

// Logger is the minimal domain logging interface.
// The whatsmeow adapter's fileLogger implements both this and waLog.Logger.
type Logger interface {
	Errorf(format string, args ...any)
	Warnf(format string, args ...any)
	Infof(format string, args ...any)
	Debugf(format string, args ...any)
}

// NewSlogLogger returns a Logger that routes Printf-style calls to
// slog.Default(). This lets existing callers (which hold a Logger interface
// reference) emit through the process-global slog handler installed by
// InitLogging.
func NewSlogLogger() Logger { return slogAdapter{} }

// slogAdapter implements Logger by forwarding each Printf-style call to
// slog.Default() at the corresponding level. Message formatting is done via
// fmt.Sprintf — slog structured attributes are not surfaced through the
// Printf-shaped interface; use FromContext(ctx).Info(msg, slog.String(...))
// directly at call sites that can pass structured fields.
type slogAdapter struct{}

func (slogAdapter) Errorf(format string, args ...any) {
	slog.Default().Error(fmt.Sprintf(format, args...))
}

func (slogAdapter) Warnf(format string, args ...any) {
	slog.Default().Warn(fmt.Sprintf(format, args...))
}

func (slogAdapter) Infof(format string, args ...any) {
	slog.Default().Info(fmt.Sprintf(format, args...))
}

func (slogAdapter) Debugf(format string, args ...any) {
	slog.Default().Debug(fmt.Sprintf(format, args...))
}
