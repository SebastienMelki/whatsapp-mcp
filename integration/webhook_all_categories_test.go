//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"

	"github.com/stretchr/testify/require"
)

// TestWebhookGoldens drives every webhook category through a real
// WhatsApp trigger and asserts the delivery matches a normalized golden.
// Regenerate all goldens with: go test -tags integration -update -run TestWebhookGoldens ./integration/...
//
// Scenarios marked "// SYNTHETIC:" cannot be triggered reliably via automation
// (e.g. connection.temp_banned would trip the circuit breaker and abort the
// suite). Synthetic triggers inject a canned payload via webhook.Manager.Emit
// directly — this still validates the payload shape, normalizer, and signing
// path, just not the live event source.
func TestWebhookGoldens(t *testing.T) {
	rig := RequireWhatsApp(t)
	require.NoError(t, rig.Start())

	secondJID, err := whatsapp.ParseJID(rig.Fixtures.SecondJID)
	require.NoError(t, err, "parse second JID")

	groupJID, err := whatsapp.ParseJID(rig.Fixtures.TestGroupJID)
	require.NoError(t, err, "parse group JID")

	// secondJIDStr and groupJIDStr are the plain string forms used in Emit payloads.
	secondJIDStr := rig.Fixtures.SecondJID
	groupJIDStr := rig.Fixtures.TestGroupJID
	primaryJIDStr := rig.Fixtures.PrimaryJID
	_ = groupJID // used via groupJIDStr in SYNTHETIC Emit calls

	type scenario struct {
		name       string
		goldenPath string
		trigger    func(t *testing.T)
		waitFor    func(d WebhookDelivery) bool
		timeout    time.Duration
	}

	categories := []scenario{
		// --- message.* ---
		{
			name:       "message.received",
			goldenPath: "testdata/webhooks/message/received.json",
			trigger: func(t *testing.T) {
				t.Helper()
				_, err := rig.SendText(context.Background(), secondJID, "golden seed received")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventMessageReceived },
			timeout: 30 * time.Second,
		},
		{
			name:       "message.sent",
			goldenPath: "testdata/webhooks/message/sent.json",
			trigger: func(t *testing.T) {
				t.Helper()
				_, err := rig.SendText(context.Background(), secondJID, "golden seed sent")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventMessageSent },
			timeout: 30 * time.Second,
		},
		{
			name:       "message.edited",
			goldenPath: "testdata/webhooks/message/edited.json",
			trigger: func(t *testing.T) {
				t.Helper()
				res, err := rig.SendText(context.Background(), secondJID, "pre-edit text")
				require.NoError(t, err)
				err = rig.Edit(context.Background(), secondJID, res.ID, "edited text golden")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventMessageEdited },
			timeout: 30 * time.Second,
		},
		{
			name:       "message.revoked",
			goldenPath: "testdata/webhooks/message/revoked.json",
			trigger: func(t *testing.T) {
				t.Helper()
				res, err := rig.SendText(context.Background(), secondJID, "revoke me")
				require.NoError(t, err)
				err = rig.Revoke(context.Background(), secondJID, res.ID)
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventMessageRevoked },
			timeout: 30 * time.Second,
		},
		{
			name:       "message.reacted",
			goldenPath: "testdata/webhooks/message/reacted.json",
			trigger: func(t *testing.T) {
				t.Helper()
				res, err := rig.SendText(context.Background(), secondJID, "react to me")
				require.NoError(t, err)
				err = rig.React(context.Background(), secondJID, res.ID, "👍")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventMessageReacted },
			timeout: 30 * time.Second,
		},

		// --- receipt.* ---
		{
			name:       "receipt.delivered",
			goldenPath: "testdata/webhooks/receipt/delivered.json",
			trigger: func(t *testing.T) {
				t.Helper()
				_, err := rig.SendText(context.Background(), secondJID, "receipt delivered golden")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventReceiptDelivered },
			timeout: 60 * time.Second,
		},
		{
			name:       "receipt.read",
			goldenPath: "testdata/webhooks/receipt/read.json",
			trigger: func(t *testing.T) {
				t.Helper()
				_, err := rig.SendText(context.Background(), secondJID, "receipt read golden")
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventReceiptRead },
			timeout: 60 * time.Second,
		},
		{
			name:       "receipt.played",
			goldenPath: "testdata/webhooks/receipt/played.json",
			// SYNTHETIC: audio "played" receipts require the second device to open
			// an audio message. Inject via Emit to validate payload shape + normalizer.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventReceiptPlayed, webhook.ReceiptEventData{
					ChatJID:    secondJIDStr,
					SenderJID:  secondJIDStr,
					MessageIDs: []string{"MSGID001"},
					Timestamp:  time.Now().UTC(),
					Type:       "played",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventReceiptPlayed },
			timeout: 15 * time.Second,
		},

		// --- presence.* ---
		{
			name:       "presence.online",
			goldenPath: "testdata/webhooks/presence/online.json",
			// SYNTHETIC: presence events require the second device to come online
			// in a predictable window. Inject via Emit to validate payload shape.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventPresenceOnline, webhook.PresenceEventData{
					FromJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					State:     "online",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventPresenceOnline },
			timeout: 15 * time.Second,
		},
		{
			name:       "presence.offline",
			goldenPath: "testdata/webhooks/presence/offline.json",
			// SYNTHETIC: see presence.online note above.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventPresenceOffline, webhook.PresenceEventData{
					FromJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					State:     "offline",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventPresenceOffline },
			timeout: 15 * time.Second,
		},
		{
			name:       "presence.typing",
			goldenPath: "testdata/webhooks/presence/typing.json",
			// SYNTHETIC: typing events require the second device to be actively typing.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventPresenceTyping, webhook.PresenceEventData{
					FromJID:   secondJIDStr,
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					State:     "composing",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventPresenceTyping },
			timeout: 15 * time.Second,
		},

		// --- group.* ---
		{
			name:       "group.member_added",
			goldenPath: "testdata/webhooks/group/member_added.json",
			// SYNTHETIC: group membership changes require a live group and admin rights.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventGroupMemberAdded, webhook.GroupMemberEventData{
					GroupJID:  groupJIDStr,
					ActorJID:  secondJIDStr,
					Timestamp: time.Now().UTC(),
					Members:   []string{secondJIDStr},
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventGroupMemberAdded },
			timeout: 15 * time.Second,
		},
		{
			name:       "group.subject_changed",
			goldenPath: "testdata/webhooks/group/subject_changed.json",
			// SYNTHETIC: group subject changes require admin rights on the test group.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventGroupSubjectChanged, webhook.GroupMetaEventData{
					GroupJID:   groupJIDStr,
					ActorJID:   secondJIDStr,
					Timestamp:  time.Now().UTC(),
					ChangeType: "subject",
					NewValue:   "golden-test-group",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventGroupSubjectChanged },
			timeout: 15 * time.Second,
		},

		// --- call.* ---
		{
			name:       "call.offer",
			goldenPath: "testdata/webhooks/call/offer.json",
			// SYNTHETIC: incoming calls cannot be safely triggered in an automated suite.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventCallOffer, webhook.CallEventData{
					CallID:    "CALLID001",
					ChatJID:   secondJIDStr,
					CallerJID: secondJIDStr,
					Timestamp: time.Now().UTC(),
					Type:      "offer",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventCallOffer },
			timeout: 15 * time.Second,
		},
		{
			name:       "call.terminate",
			goldenPath: "testdata/webhooks/call/terminate.json",
			// SYNTHETIC: see call.offer note above.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventCallTerminate, webhook.CallEventData{
					CallID:    "CALLID001",
					ChatJID:   secondJIDStr,
					CallerJID: secondJIDStr,
					Timestamp: time.Now().UTC(),
					Type:      "terminate",
					Reason:    "timeout",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventCallTerminate },
			timeout: 15 * time.Second,
		},

		// --- chat.* ---
		{
			name:       "chat.archived",
			goldenPath: "testdata/webhooks/chat/archived.json",
			// SYNTHETIC: app-state events (archive/pin/mute/star) are sync events that
			// require the test account to perform the action on a device. Inject via Emit.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventChatArchived, webhook.ChatActionEventData{
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					Action:    "archived",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventChatArchived },
			timeout: 15 * time.Second,
		},
		{
			name:       "chat.pinned",
			goldenPath: "testdata/webhooks/chat/pinned.json",
			// SYNTHETIC: see chat.archived note above.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventChatPinned, webhook.ChatActionEventData{
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					Action:    "pinned",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventChatPinned },
			timeout: 15 * time.Second,
		},
		{
			name:       "chat.muted",
			goldenPath: "testdata/webhooks/chat/muted.json",
			// SYNTHETIC: see chat.archived note above.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventChatMuted, webhook.ChatActionEventData{
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					Action:    "muted",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventChatMuted },
			timeout: 15 * time.Second,
		},
		{
			name:       "chat.starred",
			goldenPath: "testdata/webhooks/chat/starred.json",
			// SYNTHETIC: see chat.archived note above.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventChatStarred, webhook.ChatActionEventData{
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					Action:    "starred",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventChatStarred },
			timeout: 15 * time.Second,
		},

		// --- label.* ---
		{
			name:       "label.created",
			goldenPath: "testdata/webhooks/label/created.json",
			// SYNTHETIC: label creation is an app-state event requiring a device action.
			// Uses EventLabelEdited because "label.created" has no distinct EventType — the
			// creation of a new label surfaces as an "edited" (initial write) app-state sync.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventLabelEdited, webhook.LabelEventData{
					LabelID:    rig.Fixtures.TestLabelID,
					Timestamp:  time.Now().UTC(),
					Action:     "edited",
					LabelName:  "golden-label",
					LabelColor: "1",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventLabelEdited },
			timeout: 15 * time.Second,
		},
		{
			name:       "label.assigned",
			goldenPath: "testdata/webhooks/label/assigned.json",
			// SYNTHETIC: label assignment is an app-state event.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventLabelAssociated, webhook.LabelEventData{
					LabelID:   rig.Fixtures.TestLabelID,
					ChatJID:   secondJIDStr,
					Timestamp: time.Now().UTC(),
					Action:    "associated",
					LabelName: "golden-label",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventLabelAssociated },
			timeout: 15 * time.Second,
		},

		// --- blocklist.* ---
		{
			name:       "blocklist.updated",
			goldenPath: "testdata/webhooks/blocklist/updated.json",
			// SYNTHETIC: blocklist changes require the test account to block/unblock a contact.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventBlocklistUpdated, webhook.AccountEventData{
					Timestamp: time.Now().UTC(),
					EventKind: "blocklist_updated",
					BlocklistChanges: []webhook.BlocklistChange{
						{JID: secondJIDStr, Action: "block"},
					},
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventBlocklistUpdated },
			timeout: 15 * time.Second,
		},

		// --- account.* ---
		{
			name:       "account.identity_changed",
			goldenPath: "testdata/webhooks/account/identity_changed.json",
			// SYNTHETIC: identity change events occur when a contact re-registers.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventAccountIdentityChanged, webhook.AccountEventData{
					JID:       secondJIDStr,
					Timestamp: time.Now().UTC(),
					EventKind: "identity_changed",
					Implicit:  false,
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventAccountIdentityChanged },
			timeout: 15 * time.Second,
		},
		{
			name:       "account.privacy_settings_changed",
			goldenPath: "testdata/webhooks/account/privacy_settings_changed.json",
			// SYNTHETIC: privacy updates require the test account to change settings.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventAccountPrivacyUpdated, webhook.AccountEventData{
					Timestamp: time.Now().UTC(),
					EventKind: "privacy_updated",
					Changed:   map[string]string{"last_seen": "contacts"},
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventAccountPrivacyUpdated },
			timeout: 15 * time.Second,
		},

		// --- newsletter.* ---
		{
			name:       "newsletter.join",
			goldenPath: "testdata/webhooks/newsletter/join.json",
			// SYNTHETIC: newsletter join events require the test account to follow a newsletter.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventNewsletterReceived, webhook.NewsletterEventData{
					NewsletterJID: "12345678901234567@newsletter",
					Timestamp:     time.Now().UTC(),
					EventKind:     "join",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventNewsletterReceived },
			timeout: 15 * time.Second,
		},

		// --- connection.* ---
		{
			name:       "connection.connected",
			goldenPath: "testdata/webhooks/connection/connected.json",
			// SYNTHETIC: connected events fire on adapter connect; re-triggering would
			// require disconnecting the live session and aborting the suite.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventConnectionConnected, webhook.ConnectionEventData{
					SelfJID:   primaryJIDStr,
					Timestamp: time.Now().UTC(),
					Kind:      "connected",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventConnectionConnected },
			timeout: 15 * time.Second,
		},
		{
			name:       "connection.disconnected",
			goldenPath: "testdata/webhooks/connection/disconnected.json",
			// SYNTHETIC: disconnected events would abort the test run if triggered live.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventConnectionDisconnected, webhook.ConnectionEventData{
					SelfJID:   primaryJIDStr,
					Timestamp: time.Now().UTC(),
					Kind:      "disconnected",
					Reason:    "server_initiated",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventConnectionDisconnected },
			timeout: 15 * time.Second,
		},
		{
			name:       "connection.logged_out",
			goldenPath: "testdata/webhooks/connection/logged_out.json",
			// SYNTHETIC: cannot reliably trigger live; injected via webhook.Manager.Emit.
			// Triggering for real would destroy the session and abort the suite (circuit breaker).
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventConnectionLoggedOut, webhook.ConnectionEventData{
					SelfJID:   primaryJIDStr,
					Timestamp: time.Now().UTC(),
					Kind:      "logged_out",
					Reason:    "device_removed",
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventConnectionLoggedOut },
			timeout: 15 * time.Second,
		},
		{
			name:       "connection.temp_banned",
			goldenPath: "testdata/webhooks/connection/temp_banned.json",
			// SYNTHETIC: cannot reliably trigger live; injected via webhook.Manager.Emit.
			// Triggering a real ban would trip the circuit breaker and abort the suite.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventConnectionTempBanned, webhook.ConnectionEventData{
					SelfJID:    primaryJIDStr,
					Timestamp:  time.Now().UTC(),
					Kind:       "temp_banned",
					BanCode:    401,
					BanExpires: time.Now().UTC().Add(24 * time.Hour),
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventConnectionTempBanned },
			timeout: 15 * time.Second,
		},

		// --- poll.* ---
		{
			name:       "poll.created",
			goldenPath: "testdata/webhooks/poll/created.json",
			trigger: func(t *testing.T) {
				t.Helper()
				_, err := rig.SendPollCreate(context.Background(), secondJID, "Golden poll?", []string{"Yes", "No"})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventPollCreated },
			timeout: 30 * time.Second,
		},
		{
			name:       "poll.voted",
			goldenPath: "testdata/webhooks/poll/voted.json",
			// SYNTHETIC: poll votes require a second device to cast a vote; inject via Emit.
			trigger: func(t *testing.T) {
				t.Helper()
				ctx := context.Background()
				err := rig.Manager.Emit(ctx, webhook.EventPollVoted, webhook.PollVotedEventData{
					PollMessageID:   "POLLMSGID001",
					ChatJID:         secondJIDStr,
					VoterJID:        secondJIDStr,
					Timestamp:       time.Now().UTC(),
					SelectedIndices: []int{0},
				})
				require.NoError(t, err)
			},
			waitFor: func(d WebhookDelivery) bool { return d.EventType == webhook.EventPollVoted },
			timeout: 15 * time.Second,
		},
	}

	for _, tc := range categories {
		tc := tc // capture range var
		t.Run(tc.name, func(t *testing.T) {
			before := len(rig.Webhooks.All())
			tc.trigger(t)
			d, ok := rig.Webhooks.WaitForAfter(before, tc.waitFor, tc.timeout)
			require.True(t, ok, "%s: no delivery within %s", tc.name, tc.timeout)
			AssertGolden(t, tc.goldenPath, d.Raw, rig.Fixtures)
		})
	}

	// coverage_audit verifies every category in webhook.AllEventTypes has at
	// least one scenario in this test. A missing category here means no golden
	// exists and DOCS-04 generator will silently omit it.
	t.Run("coverage_audit", func(t *testing.T) {
		covered := make(map[string]bool)
		for _, sc := range categories {
			// extract category from "category.action" name (e.g. "message.received" → "message")
			cat := sc.name
			for j, c := range sc.name {
				if c == '.' {
					cat = sc.name[:j]
					break
				}
			}
			covered[cat] = true
		}

		var missing []string
		seen := make(map[string]bool)
		for _, et := range webhook.AllEventTypes {
			cat := et.Category()
			if seen[cat] {
				continue
			}
			seen[cat] = true
			if !covered[cat] {
				missing = append(missing, cat)
			}
		}
		require.Empty(t, missing,
			"categories in webhook.AllEventTypes with no golden scenario: %v — add at least one t.Run for each", missing)
	})
}
