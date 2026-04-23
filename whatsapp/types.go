package whatsapp

import "time"

// MediaType classifies media attached to an IncomingMessage.
type MediaType int

const (
	MediaUnknown MediaType = iota
	MediaImage
	MediaVideo
	MediaAudio
	MediaDocument
	MediaSticker
)

// String returns a lowercase label for the media type, matching the strings
// used elsewhere in the domain (e.g. MediaConfig.AutoDownloadTypes keys).
func (m MediaType) String() string {
	switch m {
	case MediaImage:
		return "image"
	case MediaVideo:
		return "video"
	case MediaAudio:
		return "audio"
	case MediaDocument:
		return "document"
	case MediaSticker:
		return "sticker"
	default:
		return "unknown"
	}
}

// Contact is the domain-shaped contact record returned by LookupContact.
type Contact struct {
	Found        bool
	PushName     string
	FullName     string
	FirstName    string
	BusinessName string
}

// GroupInfo is the domain-shaped group metadata returned by GroupInfo.
type GroupInfo struct {
	JID          JID
	Name         string
	Topic        string
	Participants []JID
}

// UserInfo is the domain-shaped per-user info returned by UserInfo.
type UserInfo struct {
	Status    string
	PictureID string
}

// ProfilePicture is the domain-shaped profile picture descriptor.
type ProfilePicture struct {
	URL string
	ID  string
}

// MyProfile is the composed own-identity profile, returned by the domain
// whatsapp.Client.GetMyInfo() orchestrator (Plan 04) by combining adapter calls.
type MyProfile struct {
	JID            JID
	PushName       string
	FullName       string
	FirstName      string
	BusinessName   string
	ProfilePicture ProfilePicture
	Status         string
}

// SendResult is the domain-shaped outcome of a SendText call.
type SendResult struct {
	ID        string
	Sender    JID
	Timestamp time.Time
}

// LastKnownMessage identifies the most-recent message the caller has seen for a chat.
// Used as the anchor for RequestHistorySync.
type LastKnownMessage struct {
	ID        string
	ChatJID   JID
	IsFromMe  bool
	Timestamp time.Time
}

// MediaRef carries the whatsmeow-independent subset of media-decryption fields
// needed for Download. Nil on an IncomingMessage means "not a media message".
type MediaRef struct {
	MessageID     string
	MediaType     MediaType
	MediaKey      []byte
	DirectPath    string
	FileSHA256    []byte
	FileEncSHA256 []byte
	MimeType      string
	FileLength    int64
}

// QRItem is one frame from the QR login stream returned by GetQRChannel.
type QRItem struct {
	Code  string
	Event string
}

// PollVoteResult is the plaintext decrypted payload of a poll-vote message,
// returned from WhatsAppClient.DecryptPollVote. PollMessageID identifies the
// original poll-creation message; SelectedIndices are 0-based indices into
// that poll's Options slice.
type PollVoteResult struct {
	PollMessageID   string
	SelectedIndices []int
}

// BlocklistChange is one per-JID change carried in a BlocklistUpdate event.
// Action is "block" or "unblock".
type BlocklistChange struct {
	JID    JID
	Action string
}

// MessageRef identifies a specific WhatsApp message for react/edit/revoke/reply
// targeting (D-02, D-07). Chat is required; ID is the WhatsApp message ID;
// FromMe disambiguates messages sent by the local user from inbound ones
// (needed for ContextInfo.Participant resolution in the adapter).
type MessageRef struct {
	Chat   JID
	ID     string
	FromMe bool
}

// TextSend is the send-side DTO for SendText (D-08 breaking change).
// Body is required; ReplyTo optionally quotes a prior message; Ephemeral
// non-zero sets per-send disappearing-message expiration (D-07, D-10).
type TextSend struct {
	Body      string
	ReplyTo   *MessageRef
	Ephemeral time.Duration
}

// MediaUpload is the send-side DTO for SendMedia (D-01, D-05..D-10).
// Type selects the protobuf variant; Data is the raw payload (adapter owns
// the upload step per D-06). Caption applies to image/video/document;
// FileName to document. ViewOnce wraps in ViewOnceMessage (D-09). ReplyTo
// and Ephemeral are uniform across all send DTOs (D-07, D-10).
type MediaUpload struct {
	Type      MediaType
	Data      []byte
	MIME      string
	Caption   string
	FileName  string
	ViewOnce  bool
	ReplyTo   *MessageRef
	Ephemeral time.Duration
}

// PollCreate is the send-side DTO for SendPollCreate (D-03).
// SelectableCount is the max number of options a voter may select (1 = single-choice).
type PollCreate struct {
	Name            string
	Options         []string
	SelectableCount int
	ReplyTo         *MessageRef
	Ephemeral       time.Duration
}

// PollVote is the send-side DTO for SendPollVote (D-03).
// OptionIndices are 0-based indices into the original poll's Options slice.
type PollVote struct {
	OptionIndices []int
	Ephemeral     time.Duration
}

// ContactSend is the send-side DTO for SendContact (D-04).
// Vcard is a complete vCard 3.0/4.0 string; DisplayName is the rendered label.
type ContactSend struct {
	DisplayName string
	Vcard       string
	ReplyTo     *MessageRef
	Ephemeral   time.Duration
}

// LocationSend is the send-side DTO for SendLocation (D-04).
// Latitude and Longitude are WGS84 decimal degrees; Name/Address are optional.
type LocationSend struct {
	Latitude  float64
	Longitude float64
	Name      string
	Address   string
	ReplyTo   *MessageRef
	Ephemeral time.Duration
}
