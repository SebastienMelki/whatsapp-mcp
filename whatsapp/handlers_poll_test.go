package whatsapp_test

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"whatsapp-mcp/whatsapp"
	"whatsapp-mcp/whatsapp/whatsapptest"

	"github.com/stretchr/testify/require"
)

// hashOption is the test-side mirror of adapter-side SHA-256(option_name) —
// kept in the test package so fixtures can build PollVoted RawHashes that
// match what the real adapter would produce.
func hashOption(name string) []byte {
	sum := sha256.Sum256([]byte(name))
	return sum[:]
}

func TestHandlePollCreated_PersistsOptionsAndEmitsWebhook(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	ts := time.Unix(1_700_010_000, 0).UTC()
	options := []string{"Red", "Green", "Blue"}

	mock.Emit(whatsapptest.NewPollCreated("POLL_1", chatJID, senderJID, "Favorite color?", options, ts))

	got, err := repo.GetPollOptions(ctx, "POLL_1")
	require.NoError(t, err)
	require.Len(t, got, 3)
	for i, o := range got {
		require.Equal(t, i, o.OptionIndex, "option_index")
		require.Equal(t, options[i], o.OptionName, "option_name")
		require.Equal(t, hashOption(options[i]), o.OptionHash, "option_hash")
	}

	e := waitForEmittedType(t, webhooks, "poll.created")
	p, ok := e.Payload.(whatsapp.PollCreatedWebhookPayload)
	require.True(t, ok, "payload type: %T", e.Payload)
	require.Equal(t, "POLL_1", p.MessageID)
	require.Equal(t, "Favorite color?", p.Question)
	require.Equal(t, options, p.Options)
}

func TestHandlePollVoted_HappyPath(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	voterJID := "5559999@s.whatsapp.net"
	ts := time.Unix(1_700_011_000, 0).UTC()
	options := []string{"Cats", "Dogs", "Birds"}

	mock.Emit(whatsapptest.NewPollCreated("POLL_HP", chatJID, senderJID, "Pet?", options, ts))

	vote := whatsapptest.NewPollVoted("POLL_HP", chatJID, voterJID, nil, ts.Add(time.Second))
	vote.RawHashes = [][]byte{hashOption("Cats"), hashOption("Birds")}
	mock.Emit(vote)

	got, err := repo.GetPollVotes(ctx, "POLL_HP")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, voterJID, got[0].VoterJID)
	require.Equal(t, []int{0, 2}, got[0].SelectedIndices)

	e := waitForEmittedType(t, webhooks, "poll.voted")
	p, ok := e.Payload.(whatsapp.PollVotedWebhookPayload)
	require.True(t, ok, "payload type: %T", e.Payload)
	require.Equal(t, "POLL_HP", p.PollMessageID)
	require.Equal(t, []int{0, 2}, p.SelectedIndices)
}

func TestHandlePollVoted_VoteBeforePoll(t *testing.T) {
	_, mock, repo, webhooks := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	voterJID := "5559999@s.whatsapp.net"
	ts := time.Unix(1_700_012_000, 0).UTC()
	options := []string{"Tea", "Coffee"}

	// Vote arrives first — poll not yet in DB.
	vote := whatsapptest.NewPollVoted("POLL_ORPHAN", chatJID, voterJID, nil, ts)
	vote.RawHashes = [][]byte{hashOption("Coffee")}
	mock.Emit(vote)

	// Must be stashed in pending_mutations.
	require.Equal(t, 1, pendingMutationCount(t, ctx, repo))
	pending, err := repo.ListAllPendingMutations(ctx)
	require.NoError(t, err)
	require.Equal(t, "poll_vote", pending[0].MutationType)
	require.Equal(t, "POLL_ORPHAN", pending[0].TargetMessageID)

	// Nothing persisted on poll_votes yet.
	votes, err := repo.GetPollVotes(ctx, "POLL_ORPHAN")
	require.NoError(t, err)
	require.Empty(t, votes)

	// Poll-creation arrival drains the orphan vote.
	mock.Emit(whatsapptest.NewPollCreated("POLL_ORPHAN", chatJID, senderJID, "Hot drink?", options, ts.Add(time.Second)))

	// Pending row gone.
	require.Equal(t, 0, pendingMutationCount(t, ctx, repo))

	// Vote now resolved.
	votes, err = repo.GetPollVotes(ctx, "POLL_ORPHAN")
	require.NoError(t, err)
	require.Len(t, votes, 1)
	require.Equal(t, []int{1}, votes[0].SelectedIndices)

	_ = waitForEmittedType(t, webhooks, "poll.voted")
}

func TestHandlePollVoted_UnknownHashDropped(t *testing.T) {
	_, mock, repo, _ := newTestBench(t)
	ctx := context.Background()

	chatJID := "5551234@s.whatsapp.net"
	senderJID := chatJID
	voterJID := "5558888@s.whatsapp.net"
	ts := time.Unix(1_700_013_000, 0).UTC()
	options := []string{"A", "B"}

	mock.Emit(whatsapptest.NewPollCreated("POLL_MIX", chatJID, senderJID, "Pick", options, ts))

	vote := whatsapptest.NewPollVoted("POLL_MIX", chatJID, voterJID, nil, ts.Add(time.Second))
	// One known hash + one bogus hash (e.g. the attacker-crafted T-05-30 case).
	vote.RawHashes = [][]byte{hashOption("B"), hashOption("Z-not-an-option")}
	mock.Emit(vote)

	got, err := repo.GetPollVotes(ctx, "POLL_MIX")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, []int{1}, got[0].SelectedIndices, "only the matching hash should resolve")
}
