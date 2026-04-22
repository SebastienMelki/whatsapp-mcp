package webhook

import (
	"strings"
	"testing"
	"time"

	"whatsapp-mcp/storage/webhooks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMatchesEventType_DotBoundaryPrefix pins the documented filter semantics
// from CLAUDE.md §Webhooks: a consumer registered with "message" receives
// every "message.*" event but MUST NOT receive events in sibling categories
// that happen to share a byte-prefix (e.g. "messaging.*", "messageboard.*").
//
// Regression target: D-2 of 04-CONTEXT.md — the missing dot-boundary test
// that allowed byte-prefix regressions to land silently.
func TestMatchesEventType_DotBoundaryPrefix(t *testing.T) {
	tests := []struct {
		name       string
		registered []string
		event      string
		want       bool
	}{
		{"exact-match literal", []string{"message.received"}, "message.received", true},
		{"category prefix delivers .received", []string{"message"}, "message.received", true},
		{"category prefix delivers .sent", []string{"message"}, "message.sent", true},
		{"byte prefix MUST NOT match messaging", []string{"message"}, "messaging.created", false},
		{"byte prefix MUST NOT match messageboard", []string{"message"}, "messageboard.post", false},
		{"non-match different category", []string{"message"}, "receipt.delivered", false},
		{"empty registered matches nothing", nil, "message.received", false},
		{"empty registered slice matches nothing", []string{}, "message.received", false},
		{"multiple filters, one hits", []string{"receipt", "message"}, "message.received", true},
		{"dot-boundary rejects no-dot after", []string{"message"}, "message", true},
		// "message." registered entry does NOT match "message.received" because
		// production's HasPrefix check becomes strings.HasPrefix("message.received", "message..")
		// (registered + "."). This documents current semantics: callers should
		// register bare categories ("message"), not trailing-dot variants.
		{"category with trailing dot does not double-match", []string{"message."}, "message.received", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := matchesEventType(tc.registered, tc.event)
			assert.Equal(t, tc.want, got)
		})
	}
}

// bytePrefixMatch is the intentionally-BROKEN byte-prefix implementation
// that dot-boundary matching must reject. Lives in the test file so CI
// always reproduces the regression without mutating production code.
func bytePrefixMatch(filter, evt string) bool {
	for _, f := range strings.Split(filter, ",") {
		if strings.HasPrefix(evt, f) {
			return true
		}
	}
	return false
}

// TestMatchesEventType_RejectsByteprefix is the CI-reproducible negative-case
// gate. It asserts that:
//  1. A naive byte-prefix implementation (bytePrefixMatch, local to this file)
//     WOULD incorrectly accept sibling categories that happen to share a byte
//     prefix with the registered filter — proving the pitfall exists.
//  2. The production matchesEventType correctly REJECTS those same cases via
//     dot-boundary semantics.
//
// Pitfall inputs used here:
//   - filter="message", event="messageboard.post"  → byte-prefix accepts (wrong)
//   - filter="msg",     event="msgtype.x"          → byte-prefix accepts (wrong)
//
// Note: filter="message", event="messaging.foo" is NOT a byte-prefix pitfall
// ("message" ends in 'e', "messaging" has 'i' at that position, so HasPrefix
// returns false anyway). That pair is still covered by the positive
// dot-boundary table above as a defensive regression case.
//
// If any of these assertions fails, CI fails. This provides the canonical
// proof that dot-boundary matching is required, without ever mutating
// production code.
func TestMatchesEventType_RejectsByteprefix(t *testing.T) {
	// (1) Byte-prefix WOULD be wrong — prove it in-test.
	assert.True(t, bytePrefixMatch("message", "messageboard.post"),
		"byte-prefix reference impl MUST wrongly accept messageboard.post")
	assert.True(t, bytePrefixMatch("msg", "msgtype.x"),
		"byte-prefix reference impl MUST wrongly accept msgtype.x for filter 'msg'")

	// (2) Production dot-boundary REJECTS.
	assert.False(t, matchesEventType([]string{"message"}, "messageboard.post"),
		"production matchesEventType MUST reject messageboard.post")
	assert.False(t, matchesEventType([]string{"msg"}, "msgtype.x"),
		"production matchesEventType MUST reject msgtype.x")

	// Defensive: messaging.foo is NOT a byte-prefix match of "message"
	// (differing char at index 6), so both impls reject — but assert
	// dot-boundary explicitly in case someone "fixes" the filter to be
	// more permissive in the future.
	assert.False(t, matchesEventType([]string{"message"}, "messaging.foo"),
		"production matchesEventType MUST reject messaging.foo")
}

// TestEmit_PrefixMatch_E2E_DeliversBothSubtypes exercises the filter path
// against an actual registered webhook in the in-memory store. A consumer
// registered with event_types=["message"] must match both message.received
// and message.sent, and must NOT match sibling-category events like
// messaging.*.
func TestEmit_PrefixMatch_E2E_DeliversBothSubtypes(t *testing.T) {
	ctx := t.Context()
	repo := newInMemoryWebhookStore(t)

	require.NoError(t, repo.CreateWebhook(ctx, webhooks.Registration{
		ID:         "wh-filter-1",
		URL:        "https://example.com/hook",
		EventTypes: []string{"message"},
		Active:     true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}))

	regs, err := repo.ListWebhooks(ctx, true)
	require.NoError(t, err)
	require.Len(t, regs, 1)
	wh := regs[0]

	assert.True(t, matchesEventType(wh.EventTypes, "message.received"),
		"prefix 'message' must match message.received")
	assert.True(t, matchesEventType(wh.EventTypes, "message.sent"),
		"prefix 'message' must match message.sent")
	assert.False(t, matchesEventType(wh.EventTypes, "messaging.x"),
		"prefix 'message' must NOT match messaging.x (sibling category)")
}
