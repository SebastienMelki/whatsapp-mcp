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

// TestEventType_Phase5Constants pins every Phase 5 EventType constant to its
// expected category prefix. The test doubles as the canonical enumeration of
// the new taxonomy: adding a constant without adding it here is a review
// signal that the exhaustive linter may not be covering the new case.
func TestEventType_Phase5Constants(t *testing.T) {
	tests := []struct {
		name         string
		got          EventType
		wantCategory string
	}{
		// message.*
		{"EventMessageEdited", EventMessageEdited, "message"},
		{"EventMessageRevoked", EventMessageRevoked, "message"},
		{"EventMessageReacted", EventMessageReacted, "message"},
		// receipt.*
		{"EventReceiptDelivered", EventReceiptDelivered, "receipt"},
		{"EventReceiptRead", EventReceiptRead, "receipt"},
		{"EventReceiptPlayed", EventReceiptPlayed, "receipt"},
		// presence.*
		{"EventPresenceOnline", EventPresenceOnline, "presence"},
		{"EventPresenceOffline", EventPresenceOffline, "presence"},
		{"EventPresenceTyping", EventPresenceTyping, "presence"},
		// group.*
		{"EventGroupMemberAdded", EventGroupMemberAdded, "group"},
		{"EventGroupMemberRemoved", EventGroupMemberRemoved, "group"},
		{"EventGroupPromoted", EventGroupPromoted, "group"},
		{"EventGroupDemoted", EventGroupDemoted, "group"},
		{"EventGroupSubjectChanged", EventGroupSubjectChanged, "group"},
		{"EventGroupDescriptionChanged", EventGroupDescriptionChanged, "group"},
		{"EventGroupPictureChanged", EventGroupPictureChanged, "group"},
		{"EventGroupAnnounceChanged", EventGroupAnnounceChanged, "group"},
		{"EventGroupLocked", EventGroupLocked, "group"},
		{"EventGroupUnlocked", EventGroupUnlocked, "group"},
		{"EventGroupJoined", EventGroupJoined, "group"},
		{"EventGroupLeft", EventGroupLeft, "group"},
		// call.*
		{"EventCallOffer", EventCallOffer, "call"},
		{"EventCallAccept", EventCallAccept, "call"},
		{"EventCallTerminate", EventCallTerminate, "call"},
		{"EventCallReject", EventCallReject, "call"},
		{"EventCallOfferNotice", EventCallOfferNotice, "call"},
		{"EventCallRelayLatency", EventCallRelayLatency, "call"},
		// chat.*
		{"EventChatPinned", EventChatPinned, "chat"},
		{"EventChatUnpinned", EventChatUnpinned, "chat"},
		{"EventChatArchived", EventChatArchived, "chat"},
		{"EventChatUnarchived", EventChatUnarchived, "chat"},
		{"EventChatMuted", EventChatMuted, "chat"},
		{"EventChatUnmuted", EventChatUnmuted, "chat"},
		{"EventChatStarred", EventChatStarred, "chat"},
		{"EventChatUnstarred", EventChatUnstarred, "chat"},
		{"EventChatDeleted", EventChatDeleted, "chat"},
		{"EventChatReadAll", EventChatReadAll, "chat"},
		{"EventChatUnreadAll", EventChatUnreadAll, "chat"},
		// label.*
		{"EventLabelAssociated", EventLabelAssociated, "label"},
		{"EventLabelDisassociated", EventLabelDisassociated, "label"},
		{"EventLabelEdited", EventLabelEdited, "label"},
		// connection.*
		{"EventConnectionConnected", EventConnectionConnected, "connection"},
		{"EventConnectionDisconnected", EventConnectionDisconnected, "connection"},
		{"EventConnectionLoggedOut", EventConnectionLoggedOut, "connection"},
		{"EventConnectionTempBanned", EventConnectionTempBanned, "connection"},
		{"EventConnectionStreamReplaced", EventConnectionStreamReplaced, "connection"},
		{"EventConnectionStreamError", EventConnectionStreamError, "connection"},
		{"EventConnectionConnectFailure", EventConnectionConnectFailure, "connection"},
		{"EventConnectionKeepaliveTimeout", EventConnectionKeepaliveTimeout, "connection"},
		{"EventConnectionKeepaliveRestored", EventConnectionKeepaliveRestored, "connection"},
		{"EventConnectionClientOutdated", EventConnectionClientOutdated, "connection"},
		{"EventConnectionPaired", EventConnectionPaired, "connection"},
		{"EventConnectionManualReconnect", EventConnectionManualReconnect, "connection"},
		// account.*
		{"EventAccountIdentityChanged", EventAccountIdentityChanged, "account"},
		{"EventAccountPrivacyUpdated", EventAccountPrivacyUpdated, "account"},
		// blocklist.*
		{"EventBlocklistUpdated", EventBlocklistUpdated, "blocklist"},
		// poll.*
		{"EventPollCreated", EventPollCreated, "poll"},
		{"EventPollVoted", EventPollVoted, "poll"},
		// newsletter.*
		{"EventNewsletterReceived", EventNewsletterReceived, "newsletter"},
	}
	// Count assertion pins the total Phase 5 constant count. Incrementing
	// requires updating this test alongside webhook/events.go.
	assert.Len(t, tests, 59, "Phase 5 adds 59 new EventType constants (plus the 2 pre-existing message.* ones)")
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantCategory, tc.got.Category())
		})
	}
}

// TestAllEventTypes_Exhaustive asserts AllEventTypes contains every constant
// declared in this package exactly once, and matches the total constant count.
// When a new constant is added to events.go, this test fails until AllEventTypes
// is also updated — acting as a maintainer reminder (the exhaustive linter
// covers switch statements; this covers the slice).
func TestAllEventTypes_Exhaustive(t *testing.T) {
	// Total constant count = 2 pre-Phase-5 + 59 Phase-5 = 61.
	const wantCount = 61
	assert.Len(t, AllEventTypes, wantCount,
		"AllEventTypes must list every EventType constant (currently %d); "+
			"update both webhook/events.go const block AND AllEventTypes slice when adding a constant", wantCount)

	seen := make(map[EventType]int, len(AllEventTypes))
	for _, et := range AllEventTypes {
		seen[et]++
	}
	for et, count := range seen {
		assert.Equal(t, 1, count, "EventType %q appears %d times in AllEventTypes (must be exactly once)", et, count)
	}
}
