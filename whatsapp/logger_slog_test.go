package whatsapp

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlogAdapter_RoutesToDefault(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })

	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))

	logger := NewSlogLogger()
	logger.Infof("hi %s", "world")
	logger.Errorf("boom %d", 42)
	logger.Warnf("careful %s", "now")
	logger.Debugf("ping %d", 1)

	s := buf.String()
	assert.Contains(t, s, "hi world")
	assert.Contains(t, s, "level=INFO")
	assert.Contains(t, s, "boom 42")
	assert.Contains(t, s, "level=ERROR")
	assert.Contains(t, s, "careful now")
	assert.Contains(t, s, "level=WARN")
	assert.Contains(t, s, "ping 1")
	assert.Contains(t, s, "level=DEBUG")
}

func TestSlogAdapter_ImplementsLogger(t *testing.T) {
	var _ Logger = NewSlogLogger()
	var _ Logger = slogAdapter{}
}
