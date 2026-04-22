package webhook

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestEventType_Category_SplitsOnFirstDot verifies Category() returns the
// substring before the first '.' — NOT the last. "call.incoming.reject"
// must yield "call", not "call.incoming". Downstream matchesEventType
// relies on this semantics for dot-boundary prefix filtering.
func TestEventType_Category_SplitsOnFirstDot(t *testing.T) {
	tests := []struct {
		name string
		in   EventType
		want string
	}{
		{"message.received → message", EventType("message.received"), "message"},
		{"receipt.delivered → receipt", EventType("receipt.delivered"), "receipt"},
		{"call.incoming.reject → call (first dot only)", EventType("call.incoming.reject"), "call"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.in.Category())
		})
	}
}

// TestEventType_Category_NoDotReturnsWhole verifies the no-dot fallback
// path: Category() returns the whole string unchanged when no '.' is found.
func TestEventType_Category_NoDotReturnsWhole(t *testing.T) {
	tests := []struct {
		name string
		in   EventType
		want string
	}{
		{"bare category", EventType("message"), "message"},
		{"empty string", EventType(""), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.in.Category())
		})
	}
}

// TestEventType_Constants pins the two message event constants to their
// exact wire-format string values. Changing these values is a breaking
// change for every webhook consumer.
func TestEventType_Constants(t *testing.T) {
	tests := []struct {
		name string
		got  EventType
		want EventType
	}{
		{"EventMessageReceived", EventMessageReceived, EventType("message.received")},
		{"EventMessageSent", EventMessageSent, EventType("message.sent")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.got)
		})
	}
}

// TestEventType_IsNamedType guards against an accidental regression where
// EventType becomes an alias (`type EventType = string`) instead of a named
// type. Alias form breaks the exhaustive lint on switch statements and is
// explicitly forbidden by D-1.
func TestEventType_IsNamedType(t *testing.T) {
	assert.Equal(t, "EventType", reflect.TypeOf(EventType("")).Name())
}
