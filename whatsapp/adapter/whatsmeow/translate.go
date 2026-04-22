package whatsmeowadapter

import (
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	waHistorySync "go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/whatsapp"
)

// rawEventHandler is registered with whatsmeow.Client.AddEventHandler at New() time.
// It translates every whatsmeow event into a domain whatsapp.Event and forwards it
// to the registered handler installed via SetEventHandler.
//
// Pitfall 5: *events.Message entries whose Message contains a
// SenderKeyDistributionMessage are silently skipped — these are an internal
// protocol detail that never belongs at the domain boundary.
func (a *Adapter) rawEventHandler(raw any) {
	var evt whatsapp.Event
	switch v := raw.(type) {
	case *events.Message:
		if v.Message.GetSenderKeyDistributionMessage() != nil {
			a.log.Debugf("skipping sender key distribution message")
			return
		}
		// MSG-12: status broadcasts arrive as *events.Message with
		// Chat.Server == "broadcast". Translate via the standard path, then
		// stamp the type + canonical chat JID so the domain side creates a
		// single status@broadcast chat row instead of one-per-sender.
		if v.Info.Chat.Server == types.BroadcastServer {
			msg := a.enrichIncomingMessage(a.translateMessage(v), v)
			msg.MessageType = "status"
			msg.ChatJID = wrapJID(types.StatusBroadcastJID)
			msg.IsGroup = false
			a.emit(msg)
			return
		}
		// MSG-03: reactions ride on *events.Message but are not "new messages" —
		// detect first so the standard translateMessage path doesn't treat them
		// as [Reaction] placeholders (pre-Phase-5 behaviour).
		if rm := v.Message.GetReactionMessage(); rm != nil {
			a.emit(whatsapp.ReactionEvent{
				TargetID:  rm.GetKey().GetID(),
				ChatJID:   wrapJID(v.Info.Chat),
				SenderJID: wrapJID(v.Info.Sender),
				Emoji:     rm.GetText(),
				Timestamp: v.Info.Timestamp,
			})
			return
		}
		// MSG-02: revokes arrive as ProtocolMessage(type=REVOKE). whatsmeow does
		// NOT set IsEdit for these — we must sniff the raw ProtocolMessage.
		if pm := v.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_REVOKE {
			a.emit(whatsapp.MessageRevoke{
				TargetID:  pm.GetKey().GetID(),
				ChatJID:   wrapJID(v.Info.Chat),
				SenderJID: wrapJID(v.Info.Sender),
				RevokedAt: v.Info.Timestamp,
			})
			return
		}
		// MSG-04: poll creation + poll votes. Detect before the edit/standard
		// message path so polls don't fall through to the translateMessage
		// fallback (which would emit an IncomingMessage with a "[Poll]"
		// placeholder). Votes are decrypted adapter-side; index resolution
		// happens in the domain handler against stored poll_options.
		if pc := v.Message.GetPollCreationMessage(); pc != nil {
			a.emit(translatePollCreation(v, pc.GetName(), pc.GetOptions()))
			return
		}
		if pc3 := v.Message.GetPollCreationMessageV3(); pc3 != nil {
			a.emit(translatePollCreation(v, pc3.GetName(), pc3.GetOptions()))
			return
		}
		if pu := v.Message.GetPollUpdateMessage(); pu != nil {
			evt, err := a.decryptAndTranslatePollVote(v, pu)
			if err != nil {
				a.log.Warnf("decrypt poll vote: %v", err)
				return
			}
			a.emit(evt)
			return
		}
		// MSG-01: edits — whatsmeow unwraps EditedMessage into v.Message and
		// sets v.IsEdit. The target message id lives on the RawMessage's
		// ProtocolMessage key.
		if v.IsEdit {
			targetID := ""
			if v.RawMessage != nil {
				if raw := v.RawMessage.GetProtocolMessage(); raw != nil {
					targetID = raw.GetKey().GetID()
				}
			}
			a.emit(whatsapp.MessageEdit{
				ID:         v.Info.ID,
				TargetID:   targetID,
				ChatJID:    wrapJID(v.Info.Chat),
				SenderJID:  wrapJID(v.Info.Sender),
				NewContent: extractText(v.Message),
				EditedAt:   v.Info.Timestamp,
			})
			return
		}
		evt = a.enrichIncomingMessage(a.translateMessage(v), v)
	case *events.HistorySync:
		evt = a.translateHistorySync(v)
	case *events.Contact:
		evt = whatsapp.ContactUpdate{
			JID:       wrapJID(v.JID),
			FullName:  v.Action.GetFullName(),
			FirstName: v.Action.GetFirstName(),
		}
	case *events.PushName:
		evt = whatsapp.PushNameUpdate{
			JID:         wrapJID(v.JID),
			NewPushName: v.NewPushName,
		}
	case *events.GroupInfo:
		a.fanOutGroupInfo(v)
		return
	case *events.JoinedGroup:
		// *events.JoinedGroup has no Timestamp field (its embedded
		// types.GroupInfo is the static metadata struct, not the
		// events.GroupInfo sibling which does carry a timestamp). Mint
		// an emit-time wall clock so the domain contract stays uniform
		// with the other group.* events.
		groupJID := wrapJID(v.JID)
		actorJID := whatsapp.JID{}
		if v.Sender != nil {
			actorJID = wrapJID(*v.Sender)
		}
		a.emit(whatsapp.GroupMemberEvent{
			GroupJID:  groupJID,
			ActorJID:  actorJID,
			Timestamp: time.Now().UTC(),
			Action:    "joined",
			Members:   []whatsapp.JID{},
		})
		return
	case *events.Picture:
		groupJID := wrapJID(v.JID)
		actor := whatsapp.JID{}
		if !v.Author.IsEmpty() {
			actor = wrapJID(v.Author)
		}
		changeVal := "changed"
		if v.Remove {
			changeVal = "removed"
		}
		a.emit(whatsapp.GroupMetaEvent{
			GroupJID:   groupJID,
			ActorJID:   actor,
			Timestamp:  v.Timestamp,
			ChangeType: "picture",
			NewValue:   changeVal,
		})
		return
	case *events.Connected:
		// Pitfall 1: Store.ID may still be nil right after connect — emit a
		// zero SelfJID and let the domain fall back to OwnJID(ctx) lazily.
		selfJID := whatsapp.JID{}
		if a.wa.Store.ID != nil {
			selfJID = wrapJID(a.wa.Store.ID.ToNonAD())
		}
		// EVENT-04: primary lifecycle emission flows through ConnectionEvent;
		// the legacy Connected variant stays emitted for the Phase-3 log-only
		// dispatch path in client.go.
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "connected", SelfJID: selfJID})
		a.emit(whatsapp.Connected{SelfJID: selfJID})
		return
	case *events.Disconnected:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "disconnected"})
		a.emit(whatsapp.Disconnected{})
		return
	case *events.QR:
		// D-06 completeness — the actual QR bytes flow through GetQRChannel.
		evt = whatsapp.QRCode{}
	case *events.PairSuccess:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "paired"})
		a.emit(whatsapp.PairSuccess{})
		return
	case *events.LoggedOut:
		a.emit(whatsapp.ConnectionEvent{
			Timestamp: time.Now().UTC(),
			Kind:      "logged_out",
			Reason:    v.Reason.String(),
		})
		return
	case *events.TemporaryBan:
		// EVENT-10: surface BanCode + BanExpires so MCP can expose degradation.
		a.emit(whatsapp.ConnectionEvent{
			Timestamp:  time.Now().UTC(),
			Kind:       "temp_banned",
			BanCode:    int(v.Code),
			BanExpires: time.Now().UTC().Add(v.Expire),
		})
		return
	case *events.StreamReplaced:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "stream_replaced"})
		return
	case *events.StreamError:
		a.emit(whatsapp.ConnectionEvent{
			Timestamp: time.Now().UTC(),
			Kind:      "stream_error",
			Reason:    v.Code,
		})
		return
	case *events.ConnectFailure:
		a.emit(whatsapp.ConnectionEvent{
			Timestamp: time.Now().UTC(),
			Kind:      "connect_failure",
			Reason:    v.Reason.String(),
		})
		return
	case *events.KeepAliveTimeout:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "keepalive_timeout"})
		return
	case *events.KeepAliveRestored:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "keepalive_restored"})
		return
	case *events.ClientOutdated:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "client_outdated"})
		return
	case *events.ManualLoginReconnect:
		a.emit(whatsapp.ConnectionEvent{Timestamp: time.Now().UTC(), Kind: "manual_reconnect_needed"})
		return
	case *events.Receipt:
		evt = translateReceipt(v)
		if evt == nil {
			return // silently drop sender/retry/server-error/inactive/peer_msg/hist_sync
		}
	case *events.Presence:
		evt = whatsapp.PresenceUpdate{
			FromJID:     wrapJID(v.From),
			Unavailable: v.Unavailable,
			LastSeen:    v.LastSeen,
		}
	case *events.ChatPresence:
		evt = translatePresence(v)
	case *events.CallOffer:
		evt = callEventFromBasic(v.BasicCallMeta, "offer", "")
	case *events.CallAccept:
		evt = callEventFromBasic(v.BasicCallMeta, "accept", "")
	case *events.CallTerminate:
		evt = callEventFromBasic(v.BasicCallMeta, "terminate", v.Reason)
	case *events.CallReject:
		evt = callEventFromBasic(v.BasicCallMeta, "reject", "")
	case *events.CallOfferNotice:
		evt = callEventFromBasic(v.BasicCallMeta, "offer_notice", "")
	case *events.CallRelayLatency:
		evt = callEventFromBasic(v.BasicCallMeta, "relay_latency", "")
	case *events.CallPreAccept, *events.CallTransport, *events.UnknownCallEvent:
		// Internal call-protocol detail; not surfaced as a domain event.
		return

	// ---- App-state sync events (EVENT-06, D-10). All fan out as a.emit(...)
	// directly and return so the trailing single-evt path is skipped.
	case *events.Pin:
		action := "pinned"
		if !v.Action.GetPinned() {
			action = "unpinned"
		}
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action})
		return
	case *events.Archive:
		action := "archived"
		if !v.Action.GetArchived() {
			action = "unarchived"
		}
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action})
		return
	case *events.Mute:
		action := "muted"
		if !v.Action.GetMuted() {
			action = "unmuted"
		}
		val := ""
		if v.Action.GetMuteEndTimestamp() != 0 {
			val = fmt.Sprintf("%d", v.Action.GetMuteEndTimestamp())
		}
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action, Value: val})
		return
	case *events.Star:
		action := "starred"
		if !v.Action.GetStarred() {
			action = "unstarred"
		}
		// Star is a per-message event; ChatJID (not JID) identifies the chat.
		// MessageID rides along in Value so consumers can locate the target.
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.ChatJID), Timestamp: v.Timestamp, Action: action, Value: v.MessageID})
		return
	case *events.DeleteForMe:
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.ChatJID), Timestamp: v.Timestamp, Action: "message_deleted_for_me", Value: v.MessageID})
		return
	case *events.MarkChatAsRead:
		action := "read_all"
		if !v.Action.GetRead() {
			action = "unread_all"
		}
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action})
		return
	case *events.ClearChat:
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: "cleared"})
		return
	case *events.DeleteChat:
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: "deleted"})
		return
	case *events.PushNameSetting:
		a.emit(whatsapp.AppStateEvent{Timestamp: v.Timestamp, Action: "push_name_changed", Value: v.Action.GetName()})
		return
	case *events.UnarchiveChatsSetting:
		a.emit(whatsapp.AppStateEvent{Timestamp: v.Timestamp, Action: "unarchive_setting_changed", Value: fmt.Sprintf("%t", v.Action.GetUnarchiveChats())})
		return
	case *events.UserStatusMute:
		action := "status_muted"
		if !v.Action.GetMuted() {
			action = "status_unmuted"
		}
		a.emit(whatsapp.AppStateEvent{ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action})
		return

	// ---- Label events (EVENT-06, label sub-tree).
	case *events.LabelEdit:
		a.emit(whatsapp.LabelEvent{
			LabelID:    v.LabelID,
			Timestamp:  v.Timestamp,
			Action:     "edited",
			LabelName:  v.Action.GetName(),
			LabelColor: fmt.Sprintf("%d", v.Action.GetColor()),
		})
		return
	case *events.LabelAssociationChat:
		action := "chat_labeled"
		if !v.Action.GetLabeled() {
			action = "chat_unlabeled"
		}
		a.emit(whatsapp.LabelEvent{LabelID: v.LabelID, ChatJID: wrapJID(v.JID), Timestamp: v.Timestamp, Action: action})
		return
	case *events.LabelAssociationMessage:
		action := "message_labeled"
		if !v.Action.GetLabeled() {
			action = "message_unlabeled"
		}
		a.emit(whatsapp.LabelEvent{LabelID: v.LabelID, ChatJID: wrapJID(v.JID), MessageID: v.MessageID, Timestamp: v.Timestamp, Action: action})
		return

	// ---- Blocklist (EVENT-07). One domain emission per whatsmeow event; the
	// Changes slice carries per-JID block/unblock transitions verbatim.
	case *events.Blocklist:
		changes := make([]whatsapp.BlocklistChange, 0, len(v.Changes))
		for _, c := range v.Changes {
			changes = append(changes, whatsapp.BlocklistChange{
				JID:    wrapJID(c.JID),
				Action: string(c.Action),
			})
		}
		a.emit(whatsapp.BlocklistUpdate{Timestamp: time.Now().UTC(), Changes: changes})
		return

	// ---- Identity + Privacy (EVENT-08). *events.IdentityChange already carries
	// its own timestamp; *events.PrivacySettings does not, so we mint emit-time
	// UTC to keep the domain contract uniform.
	case *events.IdentityChange:
		a.emit(whatsapp.IdentityChange{
			JID:       wrapJID(v.JID),
			Timestamp: v.Timestamp,
			Implicit:  v.Implicit,
		})
		return
	case *events.PrivacySettings:
		changed := map[string]string{}
		if v.GroupAddChanged {
			changed["group_add"] = string(v.NewSettings.GroupAdd)
		}
		if v.LastSeenChanged {
			changed["last_seen"] = string(v.NewSettings.LastSeen)
		}
		if v.StatusChanged {
			changed["status"] = string(v.NewSettings.Status)
		}
		if v.ProfileChanged {
			changed["profile"] = string(v.NewSettings.Profile)
		}
		if v.ReadReceiptsChanged {
			changed["read_receipts"] = string(v.NewSettings.ReadReceipts)
		}
		if v.OnlineChanged {
			changed["online"] = string(v.NewSettings.Online)
		}
		if v.CallAddChanged {
			changed["call_add"] = string(v.NewSettings.CallAdd)
		}
		a.emit(whatsapp.PrivacySettingsChange{Timestamp: time.Now().UTC(), Changed: changed})
		return

	// ---- Newsletter (EVENT-09, D-09 stub-and-route). Four whatsmeow sub-events
	// collapse onto a single NewsletterEvent whose EventKind discriminator carries
	// the original sub-event kind. T-05-20: EventKind values come from this closed
	// set only — no consumer input.
	case *events.NewsletterJoin:
		a.emit(whatsapp.NewsletterEvent{
			NewsletterJID: wrapJID(v.ID),
			Timestamp:     time.Now().UTC(),
			EventKind:     "join",
		})
		return
	case *events.NewsletterLeave:
		a.emit(whatsapp.NewsletterEvent{
			NewsletterJID: wrapJID(v.ID),
			Timestamp:     time.Now().UTC(),
			EventKind:     "leave",
		})
		return
	case *events.NewsletterMuteChange:
		a.emit(whatsapp.NewsletterEvent{
			NewsletterJID: wrapJID(v.ID),
			Timestamp:     time.Now().UTC(),
			EventKind:     "mute_change",
		})
		return
	case *events.NewsletterLiveUpdate:
		a.emit(whatsapp.NewsletterEvent{
			NewsletterJID: wrapJID(v.JID),
			Timestamp:     v.Time,
			EventKind:     "live_update",
		})
		return

	default:
		// unhandled whatsmeow event — intentional no-op for Phase 3.
		return
	}

	if evt == nil {
		return
	}
	a.emit(evt)
}

// emit forwards a single translated domain event to the registered handler,
// if any. Extracted from rawEventHandler so that multi-emit cases (e.g.
// *events.GroupInfo, which may fan out into several GroupMemberEvent /
// GroupMetaEvent values per whatsmeow event) can deliver each variant
// directly without routing through the single-assignment evt path.
func (a *Adapter) emit(evt whatsapp.Event) {
	a.mu.Lock()
	fn := a.onEvt
	a.mu.Unlock()
	if fn != nil && evt != nil {
		fn(evt)
	}
}

// fanOutGroupInfo expands a single *events.GroupInfo whatsmeow event into
// zero-or-more domain GroupMemberEvent / GroupMetaEvent emissions covering
// every populated sub-field (Name, Topic, Locked, Announce, Ephemeral,
// Join, Leave, Promote, Demote). For back-compat with the Phase 3
// handleGroupInfo path, a GroupInfoChange event is also emitted whenever
// Name is present. See 05-04-groups-PLAN for the full event→webhook
// mapping (EVENT-03).
func (a *Adapter) fanOutGroupInfo(v *events.GroupInfo) {
	groupJID := wrapJID(v.JID)
	actorJID := whatsapp.JID{}
	if v.Sender != nil {
		actorJID = wrapJID(*v.Sender)
	}
	ts := v.Timestamp

	if v.Name != nil {
		a.emit(whatsapp.GroupMetaEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, ChangeType: "name", NewValue: v.Name.Name})
	}
	if v.Topic != nil {
		a.emit(whatsapp.GroupMetaEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, ChangeType: "description", NewValue: v.Topic.Topic})
	}
	if v.Locked != nil {
		a.emit(whatsapp.GroupMetaEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, ChangeType: "locked", NewValue: boolStr(v.Locked.IsLocked)})
	}
	if v.Announce != nil {
		a.emit(whatsapp.GroupMetaEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, ChangeType: "announce", NewValue: boolStr(v.Announce.IsAnnounce)})
	}
	if v.Ephemeral != nil {
		a.emit(whatsapp.GroupMetaEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, ChangeType: "ephemeral", NewValue: fmt.Sprintf("%d", v.Ephemeral.DisappearingTimer)})
	}
	if len(v.Join) > 0 {
		a.emit(whatsapp.GroupMemberEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, Action: "added", Members: wrapJIDs(v.Join)})
	}
	if len(v.Leave) > 0 {
		a.emit(whatsapp.GroupMemberEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, Action: "removed", Members: wrapJIDs(v.Leave)})
	}
	if len(v.Promote) > 0 {
		a.emit(whatsapp.GroupMemberEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, Action: "promoted", Members: wrapJIDs(v.Promote)})
	}
	if len(v.Demote) > 0 {
		a.emit(whatsapp.GroupMemberEvent{GroupJID: groupJID, ActorJID: actorJID, Timestamp: ts, Action: "demoted", Members: wrapJIDs(v.Demote)})
	}

	// BACK-COMPAT: still emit GroupInfoChange for name changes so the Phase-3
	// handleGroupInfo path keeps working unchanged.
	if v.Name != nil {
		a.emit(whatsapp.GroupInfoChange{JID: groupJID, Name: v.Name.Name, Timestamp: ts})
	}
}

// boolStr renders a bool as the canonical "true"/"false" string used in
// GroupMetaEvent.NewValue wire payloads.
func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// wrapJIDs maps a slice of whatsmeow types.JID to domain whatsapp.JID,
// preserving order. Returns a non-nil slice even for empty input so JSON
// serialization of GroupMemberEvent.Members stays consistent.
func wrapJIDs(js []types.JID) []whatsapp.JID {
	out := make([]whatsapp.JID, len(js))
	for i, j := range js {
		out[i] = wrapJID(j)
	}
	return out
}

// translateMessage converts *events.Message to whatsapp.IncomingMessage.
// When extractText returns empty, falls back to messageLabel(); if that is
// also empty, warns and falls back to "[Unknown message type]" (D-15).
//
// This is the ONE call site in Plan 03 for messageLabel. The domain copies
// in whatsapp/handlers_*.go retain their inline ladders until Plan 06
// collapses them (D-13, distinct commit).
func (a *Adapter) translateMessage(v *events.Message) whatsapp.IncomingMessage {
	text := extractText(v.Message)
	if text == "" {
		if label := messageLabel(v.Message); label != "" {
			text = label
		} else {
			a.log.Warnf("unknown message type: %v", v.Message)
			text = "[Unknown message type]"
		}
	}
	return whatsapp.IncomingMessage{
		ID:          v.Info.ID,
		Text:        text,
		MessageType: getMessageType(v.Message, a.log),
		PushName:    v.Info.PushName,
		ChatJID:     wrapJID(v.Info.Chat),
		SenderJID:   wrapJID(v.Info.Sender),
		Timestamp:   v.Info.Timestamp,
		IsFromMe:    v.Info.IsFromMe,
		IsGroup:     v.Info.Chat.Server == types.GroupServer,
		Media:       extractMediaRef(v.Message, v.Info.ID),
	}
}

// translateHistorySync converts *events.HistorySync to whatsapp.HistorySyncBatch.
// Each message carries its own Media *MediaRef attached at the batch boundary
// (Pitfall 3 — no shared messageByID map crosses the domain boundary).
func (a *Adapter) translateHistorySync(v *events.HistorySync) whatsapp.HistorySyncBatch {
	isOnDemand := v.Data.GetSyncType() == waHistorySync.HistorySync_ON_DEMAND

	pushNames := make(map[string]string)
	for _, pn := range v.Data.GetPushnames() {
		if name := pn.GetPushname(); name != "" && name != "-" {
			pushNames[pn.GetID()] = name
		}
	}

	ownJID := types.JID{}
	if a.wa.Store.ID != nil {
		ownJID = a.wa.Store.ID.ToNonAD()
	}

	convs := make([]whatsapp.HistoryConversation, 0, len(v.Data.GetConversations()))
	for _, conv := range v.Data.GetConversations() {
		chatJID, err := types.ParseJID(conv.GetID())
		if err != nil {
			a.log.Debugf("history sync: skipping conversation with unparseable JID %q: %v", conv.GetID(), err)
			continue
		}
		msgs := make([]whatsapp.IncomingMessage, 0, len(conv.GetMessages()))
		for _, histMsg := range conv.GetMessages() {
			webMsg := histMsg.GetMessage()
			if webMsg == nil {
				continue
			}
			// Pitfall 5 in history too: skip internal protocol messages.
			if actual := webMsg.GetMessage(); actual != nil && actual.GetSenderKeyDistributionMessage() != nil {
				continue
			}
			im := a.parseHistoryMessage(ownJID, chatJID, webMsg, pushNames)
			if im == nil {
				continue
			}
			msgs = append(msgs, *im)
		}
		convs = append(convs, whatsapp.HistoryConversation{
			ChatJID:  wrapJID(chatJID),
			Messages: msgs,
		})
	}

	return whatsapp.HistorySyncBatch{
		IsOnDemand:    isOnDemand,
		Conversations: convs,
		PushNames:     pushNames,
	}
}

// translateReceipt converts *events.Receipt to whatsapp.ReceiptUpdate,
// returning nil for receipt types that the domain deliberately drops
// (sender, retry, server-error, inactive, peer_msg, hist_sync — see
// 05-RESEARCH.md EVENT-01 for the catalog).
func translateReceipt(v *events.Receipt) whatsapp.Event {
	var typ string
	switch v.Type {
	case types.ReceiptTypeDelivered:
		typ = "delivered"
	case types.ReceiptTypeRead:
		typ = "read"
	case types.ReceiptTypePlayed:
		typ = "played"
	case types.ReceiptTypeReadSelf:
		typ = "read-self"
	default:
		return nil
	}

	msgIDs := make([]string, len(v.MessageIDs))
	for i, id := range v.MessageIDs {
		msgIDs[i] = string(id)
	}
	return whatsapp.ReceiptUpdate{
		ChatJID:    wrapJID(v.Chat),
		SenderJID:  wrapJID(v.Sender),
		MessageIDs: msgIDs,
		Timestamp:  v.Timestamp,
		Type:       typ,
	}
}

// callEventFromBasic builds a domain whatsapp.CallEvent from the common
// types.BasicCallMeta carried by every whatsmeow call event (offer / accept /
// terminate / reject / offer_notice / relay_latency). The typ / reason args
// select the CallEvent.Type and optional Reason (populated only for
// terminate).
func callEventFromBasic(m types.BasicCallMeta, typ, reason string) whatsapp.CallEvent {
	return whatsapp.CallEvent{
		CallID:    m.CallID,
		ChatJID:   wrapJID(m.From),
		CallerJID: wrapJID(m.CallCreator),
		Timestamp: m.Timestamp,
		Type:      typ,
		Reason:    reason,
	}
}

// enrichIncomingMessage copies the MSG-05 (quoted), MSG-06 (view-once),
// MSG-07 (ephemeral), MSG-08 (contact vCard) and MSG-09 (location) fields
// from the whatsmeow *events.Message onto the already-translated domain
// IncomingMessage. Kept separate from translateMessage so the Phase 3 shape
// of translateMessage stays minimal.
//
// EphemeralExpiration is sourced from v.RawMessage (pre-unwrap) because
// whatsmeow unwraps EphemeralMessage before the handler is called; the
// Expiration lives on the wrapper, not the unwrapped content.
func (a *Adapter) enrichIncomingMessage(msg whatsapp.IncomingMessage, v *events.Message) whatsapp.IncomingMessage {
	if ctx := extractQuotedContext(v.Message); ctx != nil {
		msg.QuotedMessageID = ctx.GetStanzaID()
	}
	msg.IsViewOnce = v.IsViewOnce || v.IsViewOnceV2 || v.IsViewOnceV2Extension
	msg.IsEphemeral = v.IsEphemeral
	// EphemeralExpiration: populated from ContextInfo on the unwrapped
	// message. whatsmeow propagates the wrapper's disappearing-message timer
	// onto the inner message's ContextInfo.Expiration (uint32 seconds).
	if ctx := extractQuotedContext(v.Message); ctx != nil && ctx.GetExpiration() != 0 {
		msg.EphemeralExpiration = ctx.GetExpiration()
	}
	if msg.IsViewOnce {
		// MSG-06: view-once messages must not persist their payload. Replace
		// whatever extractText produced with the neutral placeholder.
		msg.Text = "[View Once]"
	}
	// MSG-11: surface additional media-type labels. Lottie sticker and
	// DocumentWithCaption are carried as flags on *events.Message (the
	// whatsmeow unwrapper clears the outer wrapper before handlers run).
	// PTV = video with ViewOnce toggle set at the proto level; detect by
	// unwrapped VideoMessage.ViewOnce so ephemeral / view-once videos
	// aren't mis-labelled.
	if v.IsLottieSticker {
		msg.MessageType = "lottie_sticker"
	}
	if v.IsDocumentWithCaption {
		// Label stays "document"; the caption already rides on msg.Text via
		// extractText. Explicit set is a no-op for the common case but keeps
		// behaviour stable if getMessageType ever returns "" for the wrapper.
		msg.MessageType = "document"
	}
	if vm := v.Message.GetVideoMessage(); vm != nil && vm.GetViewOnce() {
		msg.MessageType = "ptv"
	}
	enrichContactLocation(&msg, v.Message)
	return msg
}

// enrichContactLocation populates MSG-08 (contact / contact array) and
// MSG-09 (location / live location) fields onto msg. Operates on the
// unwrapped *waE2E.Message so history-sync callers can reuse it. ContactsArray
// concatenates per-contact vCards with '\n' — the intended display strategy
// per 05-RESEARCH; if text is empty, fall back to a "[Contact: Name]" label
// so the messages.text column is never blank when the payload is a contact.
func enrichContactLocation(msg *whatsapp.IncomingMessage, wa *waE2E.Message) {
	if wa == nil {
		return
	}
	if cm := wa.GetContactMessage(); cm != nil {
		msg.VCardContent = cm.GetVcard()
		if msg.Text == "" {
			if name := cm.GetDisplayName(); name != "" {
				msg.Text = "[Contact: " + name + "]"
			} else {
				msg.Text = "[Contact]"
			}
		}
		return
	}
	if cam := wa.GetContactsArrayMessage(); cam != nil {
		var combined string
		for i, c := range cam.GetContacts() {
			if i > 0 {
				combined += "\n"
			}
			combined += c.GetVcard()
		}
		msg.VCardContent = combined
		if msg.Text == "" {
			if name := cam.GetDisplayName(); name != "" {
				msg.Text = "[Contacts: " + name + "]"
			} else {
				msg.Text = "[Contacts]"
			}
		}
		return
	}
	if lm := wa.GetLocationMessage(); lm != nil {
		msg.LocationLat = lm.GetDegreesLatitude()
		msg.LocationLng = lm.GetDegreesLongitude()
		msg.LocationName = lm.GetName()
		msg.LocationAddress = lm.GetAddress()
		if msg.Text == "" {
			msg.Text = "[Location]"
		}
		return
	}
	if llm := wa.GetLiveLocationMessage(); llm != nil {
		msg.LocationLat = llm.GetDegreesLatitude()
		msg.LocationLng = llm.GetDegreesLongitude()
		msg.MessageType = "live_location"
		if msg.Text == "" {
			msg.Text = "[Live Location]"
		}
	}
}

// translatePresence converts *events.ChatPresence to whatsapp.TypingUpdate.
// State is either "composing" or "paused"; Media is "" for text composition
// or "audio" for voice-note recording. The embedded types.MessageSource
// supplies the chat and sender JIDs (see 05-RESEARCH.md EVENT-02).
func translatePresence(v *events.ChatPresence) whatsapp.TypingUpdate {
	return whatsapp.TypingUpdate{
		ChatJID: wrapJID(v.MessageSource.Chat),
		FromJID: wrapJID(v.MessageSource.Sender),
		State:   string(v.State),
		Media:   string(v.Media),
	}
}
