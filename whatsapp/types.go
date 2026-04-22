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
