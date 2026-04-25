package webhook

import "strings"

// EventType names a webhook event in "category.action" form (e.g. "message.received").
// It is a named string type (not an alias) so `exhaustive` lint can fire on switches
// over the declared constants. Category() returns the substring before the first '.'
// and is used by matchesEventType for dot-boundary prefix filtering.
type EventType string

// Phase 4 + Phase 5 event taxonomy. Grouped by category prefix; prefix-match
// subscription means a consumer registered for "message" receives every
// message.* event.
//
// Adding a new event type requires:
//   - appending it here (category.action form)
//   - adding a matching payload type alias in webhook/payloads_<category>.go
//   - extending any switch on EventType (the `exhaustive` linter enforces this)
const (
	// message.*
	EventMessageReceived EventType = "message.received"
	EventMessageSent     EventType = "message.sent"
	EventMessageEdited   EventType = "message.edited"
	EventMessageRevoked  EventType = "message.revoked"
	EventMessageReacted  EventType = "message.reacted"

	// receipt.*
	EventReceiptDelivered EventType = "receipt.delivered"
	EventReceiptRead      EventType = "receipt.read"
	EventReceiptPlayed    EventType = "receipt.played"

	// presence.*
	EventPresenceOnline  EventType = "presence.online"
	EventPresenceOffline EventType = "presence.offline"
	EventPresenceTyping  EventType = "presence.typing"

	// group.*
	EventGroupMemberAdded        EventType = "group.member_added"
	EventGroupMemberRemoved      EventType = "group.member_removed"
	EventGroupPromoted           EventType = "group.promoted"
	EventGroupDemoted            EventType = "group.demoted"
	EventGroupSubjectChanged     EventType = "group.subject_changed"
	EventGroupDescriptionChanged EventType = "group.description_changed"
	EventGroupPictureChanged     EventType = "group.picture_changed"
	EventGroupAnnounceChanged    EventType = "group.announce_changed"
	EventGroupLocked             EventType = "group.locked"
	EventGroupUnlocked           EventType = "group.unlocked"
	EventGroupJoined             EventType = "group.joined"
	EventGroupLeft               EventType = "group.left"

	// call.*
	EventCallOffer        EventType = "call.offer"
	EventCallAccept       EventType = "call.accept"
	EventCallTerminate    EventType = "call.terminate"
	EventCallReject       EventType = "call.reject"
	EventCallOfferNotice  EventType = "call.offer_notice"
	EventCallRelayLatency EventType = "call.relay_latency"

	// chat.* (app-state)
	EventChatPinned     EventType = "chat.pinned"
	EventChatUnpinned   EventType = "chat.unpinned"
	EventChatArchived   EventType = "chat.archived"
	EventChatUnarchived EventType = "chat.unarchived"
	EventChatMuted      EventType = "chat.muted"
	EventChatUnmuted    EventType = "chat.unmuted"
	EventChatStarred    EventType = "chat.starred"
	EventChatUnstarred  EventType = "chat.unstarred"
	EventChatDeleted    EventType = "chat.deleted"
	EventChatReadAll    EventType = "chat.read_all"
	EventChatUnreadAll  EventType = "chat.unread_all"

	// label.* (carried in payloads_chat.go per D-10 — label events are the
	// chat-axis tagging fallout of the same app-state stream)
	EventLabelAssociated    EventType = "label.associated"
	EventLabelDisassociated EventType = "label.disassociated"
	EventLabelEdited        EventType = "label.edited"

	// connection.*
	EventConnectionConnected         EventType = "connection.connected"
	EventConnectionDisconnected      EventType = "connection.disconnected"
	EventConnectionLoggedOut         EventType = "connection.logged_out"
	EventConnectionTempBanned        EventType = "connection.temp_banned"
	EventConnectionStreamReplaced    EventType = "connection.stream_replaced"
	EventConnectionStreamError       EventType = "connection.stream_error"
	EventConnectionConnectFailure    EventType = "connection.connect_failure"
	EventConnectionKeepaliveTimeout  EventType = "connection.keepalive_timeout"
	EventConnectionKeepaliveRestored EventType = "connection.keepalive_restored"
	EventConnectionClientOutdated    EventType = "connection.client_outdated"
	EventConnectionPaired            EventType = "connection.paired"
	EventConnectionManualReconnect   EventType = "connection.manual_reconnect_needed"

	// account.* (identity + privacy)
	EventAccountIdentityChanged EventType = "account.identity_changed"
	EventAccountPrivacyUpdated  EventType = "account.privacy_updated"

	// blocklist.*
	EventBlocklistUpdated EventType = "blocklist.updated"

	// poll.*
	EventPollCreated EventType = "poll.created"
	EventPollVoted   EventType = "poll.voted"

	// newsletter.*
	EventNewsletterReceived EventType = "newsletter.received"
)

// AllEventTypes lists every EventType constant declared in this package.
// Maintained by hand — when you add a new EventType constant above, append
// it here in the same relative order. The `exhaustive` linter catches
// switch-statement drift, but nothing enforces slice drift — a future task
// could add a //go:generate that re-derives this via go/ast.
var AllEventTypes = []EventType{
	EventMessageReceived, EventMessageSent, EventMessageEdited, EventMessageRevoked, EventMessageReacted,
	EventReceiptDelivered, EventReceiptRead, EventReceiptPlayed,
	EventPresenceOnline, EventPresenceOffline, EventPresenceTyping,
	EventGroupMemberAdded, EventGroupMemberRemoved, EventGroupPromoted, EventGroupDemoted,
	EventGroupSubjectChanged, EventGroupDescriptionChanged, EventGroupPictureChanged,
	EventGroupAnnounceChanged, EventGroupLocked, EventGroupUnlocked,
	EventGroupJoined, EventGroupLeft,
	EventCallOffer, EventCallAccept, EventCallTerminate, EventCallReject,
	EventCallOfferNotice, EventCallRelayLatency,
	EventChatPinned, EventChatUnpinned, EventChatArchived, EventChatUnarchived,
	EventChatMuted, EventChatUnmuted, EventChatStarred, EventChatUnstarred,
	EventChatDeleted, EventChatReadAll, EventChatUnreadAll,
	EventLabelAssociated, EventLabelDisassociated, EventLabelEdited,
	EventConnectionConnected, EventConnectionDisconnected, EventConnectionLoggedOut,
	EventConnectionTempBanned, EventConnectionStreamReplaced, EventConnectionStreamError,
	EventConnectionConnectFailure, EventConnectionKeepaliveTimeout,
	EventConnectionKeepaliveRestored, EventConnectionClientOutdated,
	EventConnectionPaired, EventConnectionManualReconnect,
	EventAccountIdentityChanged, EventAccountPrivacyUpdated,
	EventBlocklistUpdated,
	EventPollCreated, EventPollVoted,
	EventNewsletterReceived,
}

// Category returns the substring of e before the first '.'. Returns the whole
// string when no '.' is present.
func (e EventType) Category() string {
	s := string(e)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return s[:i]
	}
	return s
}
