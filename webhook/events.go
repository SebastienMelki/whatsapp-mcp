package webhook

import "strings"

// EventType names a webhook event in "category.action" form (e.g. "message.received").
// It is a named string type (not an alias) so `exhaustive` lint can fire on switches
// over the declared constants. Category() returns the substring before the first '.'
// and is used by matchesEventType for dot-boundary prefix filtering.
type EventType string

const (
	EventMessageReceived EventType = "message.received"
	EventMessageSent     EventType = "message.sent"
)

// Category returns the substring of e before the first '.'. Returns the whole
// string when no '.' is present.
func (e EventType) Category() string {
	s := string(e)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return s[:i]
	}
	return s
}
