// Package whatsmeowadapter — fileLogger moved here from whatsapp/client.go.
// Tee-writes whatsmeow log output to stdout and a rotating log file.
// Implements both waLog.Logger (for whatsmeow) and whatsapp.Logger (domain).
package whatsmeowadapter

import (
	"fmt"
	"os"

	waLog "go.mau.fi/whatsmeow/util/log"
)

// fileLogger wraps a logger to write to both stdout and a file.
// It satisfies waLog.Logger via Errorf/Warnf/Infof/Debugf/Sub and,
// because the four formatting methods line up, it also structurally
// satisfies whatsapp.Logger.
type fileLogger struct {
	base waLog.Logger
	file *os.File
}

// Errorf logs an error message to both stdout and file.
func (l *fileLogger) Errorf(msg string, args ...any) {
	l.base.Errorf(msg, args...)
	fmt.Fprintf(l.file, "[ERROR] "+msg+"\n", args...)
}

// Warnf logs a warning message to both stdout and file.
func (l *fileLogger) Warnf(msg string, args ...any) {
	l.base.Warnf(msg, args...)
	fmt.Fprintf(l.file, "[WARN] "+msg+"\n", args...)
}

// Infof logs an info message to both stdout and file.
func (l *fileLogger) Infof(msg string, args ...any) {
	l.base.Infof(msg, args...)
	fmt.Fprintf(l.file, "[INFO] "+msg+"\n", args...)
}

// Debugf logs a debug message to both stdout and file.
func (l *fileLogger) Debugf(msg string, args ...any) {
	l.base.Debugf(msg, args...)
	fmt.Fprintf(l.file, "[DEBUG] "+msg+"\n", args...)
}

// Sub creates a sub-logger for a specific module.
func (l *fileLogger) Sub(module string) waLog.Logger {
	return &fileLogger{
		base: l.base.Sub(module),
		file: l.file,
	}
}
