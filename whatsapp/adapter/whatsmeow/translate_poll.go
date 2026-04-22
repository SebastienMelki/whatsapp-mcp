package whatsmeowadapter

import (
	"context"
	"fmt"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/whatsapp"
)

// translatePollCreation builds a domain PollCreated event from a poll-creation
// proto (PollCreationMessage / PollCreationMessageV3). Options are surfaced as
// plain strings; the adapter does not persist anything — that happens in the
// domain handler (handlePollCreated), which also computes the per-option
// SHA-256 hashes used later for vote resolution.
func translatePollCreation(
	v *events.Message,
	name string,
	opts []*waE2E.PollCreationMessage_Option,
) whatsapp.PollCreated {
	options := make([]string, len(opts))
	for i, o := range opts {
		options[i] = o.GetOptionName()
	}
	return whatsapp.PollCreated{
		MessageID: v.Info.ID,
		ChatJID:   wrapJID(v.Info.Chat),
		SenderJID: wrapJID(v.Info.Sender),
		Timestamp: v.Info.Timestamp,
		Question:  name,
		Options:   options,
	}
}

// decryptAndTranslatePollVote decrypts a poll-update message via
// *whatsmeow.Client.DecryptPollVote (adapter-only — keeping the whatsmeow
// dependency isolated per the domain-boundary rule) and packages the
// plaintext option-name hashes into a domain PollVoted event.
//
// Per D-11, the adapter does NOT resolve hashes → indices here: it does not
// hold the messaging repository, so it cannot look up the poll's option_hash
// rows. Instead it attaches RawHashes on the PollVoted event; the domain
// handler (handlePollVoted) performs the lookup.
func (a *Adapter) decryptAndTranslatePollVote(
	v *events.Message,
	pu *waE2E.PollUpdateMessage,
) (whatsapp.PollVoted, error) {
	pollMessageID := pu.GetPollCreationMessageKey().GetID()

	decrypted, err := a.wa.DecryptPollVote(context.Background(), v)
	if err != nil {
		return whatsapp.PollVoted{}, fmt.Errorf("decrypt poll vote: %w", err)
	}

	return whatsapp.PollVoted{
		PollMessageID: pollMessageID,
		ChatJID:       wrapJID(v.Info.Chat),
		VoterJID:      wrapJID(v.Info.Sender),
		Timestamp:     v.Info.Timestamp,
		RawHashes:     decrypted.GetSelectedOptions(),
	}, nil
}

