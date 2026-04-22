package whatsapp

import "time"

// Event is the sealed marker interface for the domain WhatsApp event union.
// Implementations are restricted to the 9 concrete variants declared in this
// package (D-06). The unexported marker method isWhatsAppEvent() prevents
// external packages from adding variants.
type Event interface {
	isWhatsAppEvent()
}

// IncomingMessage is the domain event for a received or sent-from-self WhatsApp message.
type IncomingMessage struct {
	ID          string
	Text        string
	MessageType string
	PushName    string
	ChatJID     JID
	SenderJID   JID
	Timestamp   time.Time
	IsFromMe    bool
	IsGroup     bool
	Media       *MediaRef
}

func (IncomingMessage) isWhatsAppEvent() {}

// HistoryConversation is one chat's slice of a HistorySyncBatch.
type HistoryConversation struct {
	ChatJID  JID
	Messages []IncomingMessage
}

// HistorySyncBatch carries a batch of history-sync messages delivered by WhatsApp.
type HistorySyncBatch struct {
	IsOnDemand    bool
	Conversations []HistoryConversation
	PushNames     map[string]string
}

func (HistorySyncBatch) isWhatsAppEvent() {}

// ContactUpdate is the domain event for a contact name update.
type ContactUpdate struct {
	JID       JID
	FullName  string
	FirstName string
}

func (ContactUpdate) isWhatsAppEvent() {}

// PushNameUpdate is the domain event for a push-name change.
type PushNameUpdate struct {
	JID         JID
	NewPushName string
}

func (PushNameUpdate) isWhatsAppEvent() {}

// GroupInfoChange is the domain event for a group metadata change.
type GroupInfoChange struct {
	JID       JID
	Name      string
	Timestamp time.Time
}

func (GroupInfoChange) isWhatsAppEvent() {}

// Connected is emitted when the adapter has established a WhatsApp session.
type Connected struct {
	SelfJID JID
}

func (Connected) isWhatsAppEvent() {}

// Disconnected is emitted when the adapter loses its WhatsApp session.
type Disconnected struct{}

func (Disconnected) isWhatsAppEvent() {}

// QRCode is emitted for each QR frame during unauthenticated pairing.
type QRCode struct {
	Code  string
	Event string
}

func (QRCode) isWhatsAppEvent() {}

// PairSuccess is emitted when device pairing completes successfully.
type PairSuccess struct{}

func (PairSuccess) isWhatsAppEvent() {}
