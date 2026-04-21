package webhook

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestContains exercises the unexported contains() helper using the
// repo's canonical table-driven + plain-TestXxx style. See docs/testing.md
// for the Phase 1 testing conventions this file establishes.
func TestContains(t *testing.T) {
	tests := []struct {
		name  string
		slice []string
		item  string
		want  bool
	}{
		{"empty slice", []string{}, "a", false},
		{"nil slice", nil, "a", false},
		{"found first", []string{"a", "b", "c"}, "a", true},
		{"found middle", []string{"a", "b", "c"}, "b", true},
		{"found last", []string{"a", "b", "c"}, "c", true},
		{"not found", []string{"a", "b", "c"}, "z", false},
		{"single element match", []string{"msg"}, "msg", true},
		{"single element mismatch", []string{"msg"}, "other", false},
		{"duplicate items", []string{"a", "a", "b"}, "a", true},
		{"empty string match", []string{"", "b"}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := contains(tc.slice, tc.item)
			assert.Equal(t, tc.want, got)
		})
	}
}

// stubLogger is the repo's canonical handwritten stub for webhook.Logger.
// It records every call for later assertion. Per TEST-02, Phase 1 has no
// mock framework — every stub is handwritten in the file that needs it.
// See docs/testing.md §Mock Strategy.
type stubLogger struct {
	lines []string
}

// Printf records the formatted message.
func (s *stubLogger) Printf(format string, v ...any) {
	s.lines = append(s.lines, fmt.Sprintf(format, v...))
}

// Println records the concatenated message.
func (s *stubLogger) Println(v ...any) {
	s.lines = append(s.lines, fmt.Sprint(v...))
}

// TestStubLogger_RecordsCalls verifies the handwritten stub itself —
// this is the testing-the-test idiom that confirms the stub's assertions
// will fire correctly when used in subsequent tests (e.g. Plan 05's
// race-fix regression test).
func TestStubLogger_RecordsCalls(t *testing.T) {
	var log Logger = &stubLogger{}
	log.Printf("hello %s", "world")
	log.Println("goodbye")

	s := log.(*stubLogger)
	assert.Equal(t, []string{"hello world", "goodbye"}, s.lines)
}
