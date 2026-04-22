package webhook

import "time"

// GroupMemberEventData carries membership-change details for
// group.member_added / group.member_removed / group.promoted / group.demoted /
// group.joined / group.left events.
//
// JSON tags are stable (additive-only).
type GroupMemberEventData struct {
	GroupJID  string    `json:"group_jid"`
	ActorJID  string    `json:"actor_jid,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	Members   []string  `json:"members"` // affected participant JIDs
}

// GroupMetaEventData carries metadata-change details for group.subject_changed,
// group.description_changed, group.picture_changed, group.announce_changed,
// group.locked, group.unlocked events.
type GroupMetaEventData struct {
	GroupJID   string    `json:"group_jid"`
	ActorJID   string    `json:"actor_jid,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	ChangeType string    `json:"change_type"` // "subject"|"description"|"picture"|"announce"|"locked"
	NewValue   string    `json:"new_value,omitempty"`
}

type GroupMemberAddedPayload   = GroupMemberEventData
type GroupMemberRemovedPayload = GroupMemberEventData
type GroupPromotedPayload      = GroupMemberEventData
type GroupDemotedPayload       = GroupMemberEventData
type GroupJoinedPayload        = GroupMemberEventData
type GroupLeftPayload          = GroupMemberEventData

type GroupSubjectChangedPayload     = GroupMetaEventData
type GroupDescriptionChangedPayload = GroupMetaEventData
type GroupPictureChangedPayload     = GroupMetaEventData
type GroupAnnounceChangedPayload    = GroupMetaEventData
type GroupLockedPayload             = GroupMetaEventData
type GroupUnlockedPayload           = GroupMetaEventData
