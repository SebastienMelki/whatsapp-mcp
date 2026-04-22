package whatsapp

// Logger is the minimal domain logging interface.
// The whatsmeow adapter's fileLogger implements both this and waLog.Logger.
type Logger interface {
	Errorf(format string, args ...any)
	Warnf(format string, args ...any)
	Infof(format string, args ...any)
	Debugf(format string, args ...any)
}
