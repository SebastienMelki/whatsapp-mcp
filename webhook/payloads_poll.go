package webhook

import "time"

// PollCreatedEventData carries poll-creation details for EventPollCreated.
//
// JSON tags are stable (additive-only).
type PollCreatedEventData struct {
	MessageID string    `json:"message_id"`
	ChatJID   string    `json:"chat_jid"`
	SenderJID string    `json:"sender_jid"`
	Timestamp time.Time `json:"timestamp"`
	Question  string    `json:"question"`
	Options   []string  `json:"options"`
}

// PollVotedEventData carries poll-vote details for EventPollVoted. Per D-11,
// votes are decrypted eagerly; SelectedIndices contains the plaintext option
// indices the voter selected (0-based).
type PollVotedEventData struct {
	PollMessageID   string    `json:"poll_message_id"`
	ChatJID         string    `json:"chat_jid"`
	VoterJID        string    `json:"voter_jid"`
	Timestamp       time.Time `json:"timestamp"`
	SelectedIndices []int     `json:"selected_indices"`
}

type PollCreatedPayload = PollCreatedEventData
type PollVotedPayload   = PollVotedEventData
