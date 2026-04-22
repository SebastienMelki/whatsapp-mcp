package whatsmeowadapter

import (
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
		evt = a.translateMessage(v)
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
		name := ""
		if v.Name != nil {
			name = v.Name.Name
		}
		evt = whatsapp.GroupInfoChange{
			JID:       wrapJID(v.JID),
			Name:      name,
			Timestamp: v.Timestamp,
		}
	case *events.Connected:
		// Pitfall 1: Store.ID may still be nil right after connect — emit a
		// zero SelfJID and let the domain fall back to OwnJID(ctx) lazily.
		selfJID := whatsapp.JID{}
		if a.wa.Store.ID != nil {
			selfJID = wrapJID(a.wa.Store.ID.ToNonAD())
		}
		evt = whatsapp.Connected{SelfJID: selfJID}
	case *events.Disconnected:
		evt = whatsapp.Disconnected{}
	case *events.QR:
		// D-06 completeness — the actual QR bytes flow through GetQRChannel.
		evt = whatsapp.QRCode{}
	case *events.PairSuccess:
		evt = whatsapp.PairSuccess{}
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
	default:
		// unhandled whatsmeow event — intentional no-op for Phase 3.
		return
	}

	a.mu.Lock()
	fn := a.onEvt
	a.mu.Unlock()
	if fn != nil && evt != nil {
		fn(evt)
	}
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
