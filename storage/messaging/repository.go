// Package messaging provides the messaging domain's storage boundary.
// Upper layers (mcp/, whatsapp/, webhook/) depend on the Repository interface
// defined here — never on *sql.DB or sqlcgen types directly.
package messaging

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"whatsapp-mcp/storage/messaging/sqlcgen"
)

// ErrMessageNotFound is returned (wrapped) by lookups that can distinguish
// "row absent" from "query failed". Note: the historical convention for
// GetMessageByID / GetOldestMessage / GetChatByJID / GetMediaMetadata is to
// return (nil, nil) on sql.ErrNoRows, which is preserved here for backward
// compat — callers that want an explicit not-found error can wrap themselves
// via fmt.Errorf("%w: ...", messaging.ErrMessageNotFound). Introduced with
// plan 04-08 alongside the webhooks domain sentinels.
var ErrMessageNotFound = errors.New("messaging: message not found")

// Message represents a WhatsApp message.
// Field shape mirrors the legacy storage.Message for caller compatibility.
//
// Phase 5 plan 09 adds the MSG-01/MSG-02/MSG-05/MSG-06/MSG-07 columns
// (QuotedMessageID, IsViewOnce, IsEphemeral, EphemeralExpiration, DeletedAt).
// All are zero-valued on legacy rows — callers that don't set them get the
// same persistence behaviour as Phase 2.
type Message struct {
	ID                  string
	ChatJID             string // Canonical JID
	SenderJID           string // Canonical JID
	Text                string
	Timestamp           time.Time
	IsFromMe            bool
	MessageType         string
	QuotedMessageID     string
	IsViewOnce          bool
	IsEphemeral         bool
	EphemeralExpiration uint32
	DeletedAt           *time.Time
	// Phase 5 plan 10 MSG-08 / MSG-09 additive columns. Zero value means
	// "not set" and yields SQL NULL in the underlying row.
	VCardContent    string
	LocationLat     float64
	LocationLng     float64
	LocationName    string
	LocationAddress string
}

// MessageWithNames represents a message with sender and chat names from the database view.
// Field shape mirrors the legacy storage.MessageWithNames for caller compatibility.
type MessageWithNames struct {
	Message
	SenderPushName    string         // Current WhatsApp display name (from push_names table)
	SenderContactName string         // Current saved contact name (from chats table)
	ChatName          string         // Current chat name (for display)
	MediaMetadata     *MediaMetadata // Associated media metadata (null if no media)
}

// Chat represents a WhatsApp conversation.
// Field shape mirrors the legacy storage.Chat for caller compatibility.
type Chat struct {
	JID             string // canonical JID (required)
	PushName        string // sender's WhatsApp display name
	ContactName     string // saved contact name
	LastMessageTime time.Time
	UnreadCount     int
	IsGroup         bool
}

// MediaMetadata represents metadata for a media file attached to a message.
// Field shape mirrors the legacy storage.MediaMetadata for caller compatibility.
type MediaMetadata struct {
	MessageID         string
	FilePath          string // relative path from data/media/ (empty if not downloaded)
	FileName          string
	FileSize          int64
	MimeType          string
	Width             *int
	Height            *int
	Duration          *int
	MediaKey          []byte
	DirectPath        string
	FileSHA256        []byte // capitalized SHA to match legacy shape
	FileEncSHA256     []byte
	DownloadStatus    string // pending, downloaded, failed, expired
	DownloadTimestamp *time.Time
	DownloadError     string
	CreatedAt         time.Time
}

// Receipt represents a delivered/read/played/read-self receipt for a single
// (message_id, recipient_jid, receipt_type) triple (EVENT-01). Rows are
// written via SaveReceipt (INSERT OR IGNORE on the unique index, so retries
// are idempotent) and read back by GetReceiptsForMessage.
type Receipt struct {
	ID           int64
	MessageID    string
	ChatJID      string
	RecipientJID string
	ReceiptType  string // "delivered" | "read" | "played" | "read-self"
	ReceivedAt   time.Time
}

// CallLogEntry is one persisted call lifecycle event (EVENT-05). Rows are
// keyed by CallID; writes are UPSERT so subsequent transitions (offer ->
// accept -> terminate) for the same call overwrite the prior row rather
// than duplicate. EventType is one of: "offer" | "accept" | "terminate" |
// "reject" | "offer_notice" | "relay_latency". Reason is populated only on
// terminate (whatsmeow supplies the hangup reason there).
type CallLogEntry struct {
	CallID    string
	ChatJID   string
	CallerJID string
	EventType string
	Reason    string
	Timestamp time.Time
}

// Reaction is one reactor's emoji on a target message (MSG-03). Rows are
// written via SaveReaction (UPSERT on the UNIQUE(target_message_id,
// sender_jid) index so re-reacting overwrites) and removed via
// DeleteReaction when the reactor un-reacts (empty-emoji ReactionEvent).
type Reaction struct {
	ID              int64
	TargetMessageID string
	ChatJID         string
	SenderJID       string
	Emoji           string
	Timestamp       time.Time
}

// EditHistoryEntry is one row of a message's edit timeline (MSG-01, D-05).
// Each accepted MessageEdit event appends one row. OldContent captures the
// pre-edit text so the timeline is self-contained; NewContent duplicates
// messages.text after the UPDATE for a given EditedAt.
type EditHistoryEntry struct {
	ID         int64
	MessageID  string
	EditedAt   time.Time
	OldContent string
	NewContent string
}

// PollOption is one option of a poll-creation message (MSG-04). OptionHash
// = SHA-256(OptionName) — stored so later encrypted votes (which carry only
// option-name hashes) can be resolved back to 0-based OptionIndex values.
type PollOption struct {
	ID            int64
	PollMessageID string
	OptionIndex   int
	OptionName    string
	OptionHash    []byte
}

// PollVote is one voter's selection on a poll (MSG-04). SelectedIndices are
// 0-based indices into the original poll's Options slice; they are stored
// as a JSON-encoded integer array under the hood so the repo layer can
// accept/return a plain []int.
type PollVote struct {
	ID              int64
	PollMessageID   string
	VoterJID        string
	SelectedIndices []int
	VotedAt         time.Time
}

// PendingMutation is a staged edit/revoke/reaction/poll-vote whose target
// message has not yet been stored (MSG-13). The orphan-mutation drain
// mechanism looks entries up by TargetMessageID on every SaveMessage call
// and on history-sync-complete; the TTL sweep
// (PurgeStalePendingMutations) removes truly orphaned rows.
//
// MutationType is one of: "edit" | "revoke" | "reaction" | "poll_vote".
// Payload is a JSON blob whose shape depends on MutationType — decoding is
// the drain handler's responsibility (plan 05-09).
type PendingMutation struct {
	ID              int64
	MutationType    string
	TargetMessageID string
	ChatJID         string
	SenderJID       string
	Payload         string
	ReceivedAt      time.Time
	ExpiresAt       time.Time
}

// Repository is the messaging domain's storage boundary.
// Upper layers (mcp/, whatsapp/, webhook/) depend on this interface — never on *sql.DB or sqlcgen types.
type Repository interface {
	// Message CRUD
	SaveMessage(ctx context.Context, msg Message) error
	SaveBulk(ctx context.Context, msgs []Message) error
	GetMessageByID(ctx context.Context, id string) (*Message, error)
	GetOldestMessage(ctx context.Context, chatJID string) (*Message, error)
	GetChatMessages(ctx context.Context, chatJID string, limit, offset int) ([]Message, error)
	GetChatMessagesOlderThan(ctx context.Context, chatJID string, t time.Time, limit int) ([]MessageWithNames, error)
	GetChatMessagesWithNames(ctx context.Context, chatJID string, limit, offset int) ([]MessageWithNames, error)
	SearchMessages(ctx context.Context, q string, limit int) ([]Message, error)
	SearchMessagesWithNames(ctx context.Context, q string, limit int) ([]MessageWithNames, error)
	// Chat CRUD
	GetChatByJID(ctx context.Context, jid string) (*Chat, error)
	SaveChat(ctx context.Context, c Chat) error
	ListChats(ctx context.Context, limit int) ([]Chat, error)
	SearchChats(ctx context.Context, search string, limit int) ([]Chat, error)
	// Push names
	SavePushNames(ctx context.Context, names map[string]string) error
	GetPushName(ctx context.Context, jid string) (string, error)
	LoadAllPushNames(ctx context.Context) (map[string]string, error)
	// Media metadata
	SaveMediaMetadata(ctx context.Context, m MediaMetadata) error
	GetMediaMetadata(ctx context.Context, msgID string) (*MediaMetadata, error)
	UpdateDownloadStatus(ctx context.Context, msgID, status string, filePath *string, downloadErr error) error
	ListMediaByType(ctx context.Context, mimePrefix string, limit int) ([]MediaMetadata, error)
	GetMediaByChat(ctx context.Context, chatJID string, limit int) ([]MediaMetadata, error)
	DeleteMediaMetadata(ctx context.Context, msgID string) error
	// Dynamic (hand-written — STORAGE-04 exception in dynamic.go)
	GetChatMessagesWithNamesFiltered(ctx context.Context, chatJID string, limit int, before, after *time.Time, senderJID string) ([]MessageWithNames, error)
	SearchMessagesWithNamesFiltered(ctx context.Context, query string, useGlob bool, senderJID string, limit int) ([]MessageWithNames, error)
	SearchChatsFiltered(ctx context.Context, search string, useGlob bool, limit int) ([]Chat, error)
	// Receipts (EVENT-01)
	SaveReceipt(ctx context.Context, r Receipt) error
	GetReceiptsForMessage(ctx context.Context, messageID string) ([]Receipt, error)
	// Call log (EVENT-05)
	SaveCallEvent(ctx context.Context, e CallLogEntry) error
	ListCallLog(ctx context.Context, chatJID string, limit int) ([]CallLogEntry, error)
	// Reactions (MSG-03)
	SaveReaction(ctx context.Context, r Reaction) error
	DeleteReaction(ctx context.Context, targetMessageID, senderJID string) error
	GetReactionsForMessage(ctx context.Context, targetMessageID string) ([]Reaction, error)
	// Edit history (MSG-01)
	SaveEditHistory(ctx context.Context, e EditHistoryEntry) error
	GetEditHistory(ctx context.Context, messageID string) ([]EditHistoryEntry, error)
	// Message mutations (MSG-01 / MSG-02)
	UpdateMessageText(ctx context.Context, messageID, text string) error
	MarkMessageDeleted(ctx context.Context, messageID string, at time.Time) error
	// Poll options (MSG-04) — populated when a poll-creation message arrives.
	SavePollOption(ctx context.Context, o PollOption) error
	GetPollOptions(ctx context.Context, pollMessageID string) ([]PollOption, error)
	// Poll votes (MSG-04, D-11) — populated after adapter-side decryption.
	SavePollVote(ctx context.Context, v PollVote) error
	GetPollVotes(ctx context.Context, pollMessageID string) ([]PollVote, error)
	// Pending mutations (MSG-13 — orphan edit/revoke/reaction/poll_vote storage)
	SavePendingMutation(ctx context.Context, m PendingMutation) error
	DrainPendingMutationsForTarget(ctx context.Context, targetMessageID string) ([]PendingMutation, error)
	ListAllPendingMutations(ctx context.Context) ([]PendingMutation, error)
	DeletePendingMutation(ctx context.Context, id int64) error
	PurgeStalePendingMutations(ctx context.Context, before time.Time) (int64, error)
}

type repository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewRepository creates a new messaging repository backed by the given database.
func NewRepository(db *sql.DB) Repository {
	return &repository{db: db, q: sqlcgen.New(db)}
}

// Struct-wrap per D-21: sqlcgen field casing diverges (e.g. Sha vs SHA, Jid vs JID) and
// Timestamp needs time.Unix() translation from Unix seconds. fromRow helpers keep the wrap
// shallow — no translation-helpers package (D-09's anti-bloat intent preserved).

func fromRowMessage(row sqlcgen.GetMessageByIDRow) Message {
	m := Message{
		ID:              row.ID,
		ChatJID:         row.ChatJid,
		SenderJID:       row.SenderJid,
		Text:            row.Text.String, // sql.NullString → string (empty if null)
		Timestamp:       time.Unix(row.Timestamp, 0),
		IsFromMe:        row.IsFromMe,
		MessageType:     row.MessageType,
		QuotedMessageID: row.QuotedMessageID.String,
		IsViewOnce:      row.IsViewOnce.Bool,
		IsEphemeral:     row.IsEphemeral.Bool,
	}
	if row.EphemeralExpiration.Valid {
		// Stored as INTEGER in SQLite (int64) but the wire type on the
		// whatsmeow side is uint32 seconds. Clamp to avoid G115 and
		// negative-time nonsense; anything outside uint32 range is bogus
		// data we refuse to surface as a valid expiration.
		v := row.EphemeralExpiration.Int64
		if v > 0 && v <= int64(^uint32(0)) {
			m.EphemeralExpiration = uint32(v) //nolint:gosec // bounds checked
		}
	}
	if row.DeletedAt.Valid {
		t := time.Unix(row.DeletedAt.Int64, 0)
		m.DeletedAt = &t
	}
	m.VCardContent = row.VcardContent.String
	if row.LocationLat.Valid {
		m.LocationLat = row.LocationLat.Float64
	}
	if row.LocationLng.Valid {
		m.LocationLng = row.LocationLng.Float64
	}
	m.LocationName = row.LocationName.String
	m.LocationAddress = row.LocationAddress.String
	return m
}

func fromRowMessageSimple(id, chatJID, senderJID, messageType string, text sql.NullString, timestamp int64, isFromMe bool) Message {
	return Message{
		ID:          id,
		ChatJID:     chatJID,
		SenderJID:   senderJID,
		Text:        text.String,
		Timestamp:   time.Unix(timestamp, 0),
		IsFromMe:    isFromMe,
		MessageType: messageType,
	}
}

func fromRowChat(jid string, pushName, contactName sql.NullString, lastMessageTime sql.NullInt64, unreadCount sql.NullInt64, isGroup sql.NullBool) Chat {
	var lmt time.Time
	if lastMessageTime.Valid {
		lmt = time.Unix(lastMessageTime.Int64, 0)
	}
	return Chat{
		JID:             jid,
		PushName:        pushName.String,
		ContactName:     contactName.String,
		LastMessageTime: lmt,
		UnreadCount:     int(unreadCount.Int64),
		IsGroup:         isGroup.Bool,
	}
}

func fromRowMessageWithNames(
	id, chatJID, senderJID string,
	senderPushName, senderContactName, chatName string,
	text sql.NullString,
	timestamp int64,
	isFromMe bool,
	messageType string,
	mediaFilePath, mediaFileName, mediaMimeType sql.NullString,
	mediaFileSize, mediaWidth, mediaHeight, mediaDuration sql.NullInt64,
	mediaDownloadStatus, mediaDownloadError sql.NullString,
	mediaDownloadTimestamp sql.NullInt64,
	// Phase 5 additive columns projected through the messages_with_names view
	// (migration 009). Empty/null on legacy rows — callers see zero values.
	quotedMessageID sql.NullString,
	isViewOnce, isEphemeral sql.NullBool,
	ephemeralExpiration, deletedAt sql.NullInt64,
) MessageWithNames {
	msg := MessageWithNames{
		Message: Message{
			ID:          id,
			ChatJID:     chatJID,
			SenderJID:   senderJID,
			Text:        text.String,
			Timestamp:   time.Unix(timestamp, 0),
			IsFromMe:    isFromMe,
			MessageType: messageType,
		},
		SenderPushName:    senderPushName,
		SenderContactName: senderContactName,
		ChatName:          chatName,
	}

	// Phase 5 enrichment fields (MSG-02 / MSG-05 / MSG-06 / MSG-07).
	if quotedMessageID.Valid {
		msg.QuotedMessageID = quotedMessageID.String
	}
	if isViewOnce.Valid {
		msg.IsViewOnce = isViewOnce.Bool
	}
	if isEphemeral.Valid {
		msg.IsEphemeral = isEphemeral.Bool
	}
	if ephemeralExpiration.Valid {
		// Mirror fromRowMessage bounds check: clamp int64→uint32 conversion to
		// reject negatives and out-of-range values that would otherwise wrap.
		if v := ephemeralExpiration.Int64; v > 0 && v <= int64(^uint32(0)) {
			msg.EphemeralExpiration = uint32(v) //nolint:gosec // bounds checked
		}
	}
	if deletedAt.Valid {
		t := time.Unix(deletedAt.Int64, 0)
		msg.DeletedAt = &t
	}

	// populate media metadata if present (file_name + mime_type both required to be valid)
	if mediaFileName.Valid && mediaMimeType.Valid {
		meta := &MediaMetadata{
			MessageID:      id,
			FileName:       mediaFileName.String,
			MimeType:       mediaMimeType.String,
			FileSize:       mediaFileSize.Int64,
			DownloadStatus: "pending",
		}
		if mediaFilePath.Valid {
			meta.FilePath = mediaFilePath.String
		}
		if mediaWidth.Valid {
			w := int(mediaWidth.Int64)
			meta.Width = &w
		}
		if mediaHeight.Valid {
			h := int(mediaHeight.Int64)
			meta.Height = &h
		}
		if mediaDuration.Valid {
			d := int(mediaDuration.Int64)
			meta.Duration = &d
		}
		if mediaDownloadStatus.Valid {
			meta.DownloadStatus = mediaDownloadStatus.String
		}
		if mediaDownloadTimestamp.Valid {
			ts := time.Unix(mediaDownloadTimestamp.Int64, 0)
			meta.DownloadTimestamp = &ts
		}
		if mediaDownloadError.Valid {
			meta.DownloadError = mediaDownloadError.String
		}
		msg.MediaMetadata = meta
	}

	return msg
}

func fromRowMediaMetadata(row sqlcgen.MediaMetadatum) MediaMetadata {
	meta := MediaMetadata{
		MessageID:      row.MessageID,
		FileName:       row.FileName,
		FileSize:       row.FileSize,
		MimeType:       row.MimeType,
		MediaKey:       row.MediaKey,
		FileSHA256:     row.FileSha256,     // map FileSha256 → FileSHA256 (D-21 casing fix)
		FileEncSHA256:  row.FileEncSha256,  // map FileEncSha256 → FileEncSHA256 (D-21 casing fix)
		DownloadStatus: row.DownloadStatus,
	}
	if row.FilePath.Valid {
		meta.FilePath = row.FilePath.String
	}
	if row.DirectPath.Valid {
		meta.DirectPath = row.DirectPath.String
	}
	if row.Width.Valid {
		w := int(row.Width.Int64)
		meta.Width = &w
	}
	if row.Height.Valid {
		h := int(row.Height.Int64)
		meta.Height = &h
	}
	if row.Duration.Valid {
		d := int(row.Duration.Int64)
		meta.Duration = &d
	}
	if row.DownloadTimestamp.Valid {
		ts := time.Unix(row.DownloadTimestamp.Int64, 0)
		meta.DownloadTimestamp = &ts
	}
	if row.DownloadError.Valid {
		meta.DownloadError = row.DownloadError.String
	}
	if row.CreatedAt.Valid {
		meta.CreatedAt = row.CreatedAt.Time
	}
	return meta
}

// ============================================================================
// Message methods
// ============================================================================

func (r *repository) SaveMessage(ctx context.Context, msg Message) error {
	if err := r.q.SaveMessageExt(ctx, saveMessageExtParams(msg)); err != nil {
		return fmt.Errorf("messaging: save message: %w", err)
	}
	return nil
}

// saveMessageExtParams builds SaveMessageExtParams from a domain Message,
// mapping empty / zero-value fields to SQL NULLs so the generated row is
// identical to what a Phase-2 legacy caller would produce when they don't
// populate the Phase-5 additive columns.
func saveMessageExtParams(msg Message) sqlcgen.SaveMessageExtParams {
	return sqlcgen.SaveMessageExtParams{
		ID:                  msg.ID,
		ChatJid:             msg.ChatJID,
		SenderJid:           msg.SenderJID,
		Text:                sql.NullString{String: msg.Text, Valid: msg.Text != ""},
		Timestamp:           msg.Timestamp.Unix(),
		IsFromMe:            msg.IsFromMe,
		MessageType:         msg.MessageType,
		QuotedMessageID:     sql.NullString{String: msg.QuotedMessageID, Valid: msg.QuotedMessageID != ""},
		IsViewOnce:          sql.NullBool{Bool: msg.IsViewOnce, Valid: true},
		IsEphemeral:         sql.NullBool{Bool: msg.IsEphemeral, Valid: true},
		EphemeralExpiration: sql.NullInt64{Int64: int64(msg.EphemeralExpiration), Valid: msg.EphemeralExpiration != 0},
		VcardContent:        sql.NullString{String: msg.VCardContent, Valid: msg.VCardContent != ""},
		LocationLat:         sql.NullFloat64{Float64: msg.LocationLat, Valid: msg.LocationLat != 0 || msg.LocationLng != 0},
		LocationLng:         sql.NullFloat64{Float64: msg.LocationLng, Valid: msg.LocationLat != 0 || msg.LocationLng != 0},
		LocationName:        sql.NullString{String: msg.LocationName, Valid: msg.LocationName != ""},
		LocationAddress:     sql.NullString{String: msg.LocationAddress, Valid: msg.LocationAddress != ""},
	}
}

// SaveBulk saves multiple messages in a single transaction per D-04 (internal tx — not public).
func (r *repository) SaveBulk(ctx context.Context, messages []Message) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("messaging: begin bulk tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	qtx := r.q.WithTx(tx)
	for _, msg := range messages {
		if err := qtx.SaveMessageExt(ctx, saveMessageExtParams(msg)); err != nil {
			return fmt.Errorf("messaging: bulk insert message %s: %w", msg.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("messaging: commit bulk messages: %w", err)
	}
	return nil
}

func (r *repository) GetMessageByID(ctx context.Context, id string) (*Message, error) {
	row, err := r.q.GetMessageByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("messaging: get message by id: %w", err)
	}
	m := fromRowMessage(row)
	return &m, nil
}

func (r *repository) GetOldestMessage(ctx context.Context, chatJID string) (*Message, error) {
	row, err := r.q.GetOldestMessage(ctx, chatJID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("messaging: get oldest message: %w", err)
	}
	m := fromRowMessageSimple(row.ID, row.ChatJid, row.SenderJid, row.MessageType, row.Text, row.Timestamp, row.IsFromMe)
	return &m, nil
}

func (r *repository) GetChatMessages(ctx context.Context, chatJID string, limit, offset int) ([]Message, error) {
	rows, err := r.q.GetChatMessages(ctx, sqlcgen.GetChatMessagesParams{
		ChatJid: chatJID,
		Limit:   int64(limit),
		Offset:  int64(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: get chat messages: %w", err)
	}
	msgs := make([]Message, 0, len(rows))
	for _, row := range rows {
		msgs = append(msgs, fromRowMessageSimple(row.ID, row.ChatJid, row.SenderJid, row.MessageType, row.Text, row.Timestamp, row.IsFromMe))
	}
	return msgs, nil
}

func (r *repository) GetChatMessagesOlderThan(ctx context.Context, chatJID string, t time.Time, limit int) ([]MessageWithNames, error) {
	rows, err := r.q.GetChatMessagesOlderThan(ctx, sqlcgen.GetChatMessagesOlderThanParams{
		ChatJid:   chatJID,
		Timestamp: t.Unix(),
		Limit:     int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: get chat messages older than: %w", err)
	}
	result := make([]MessageWithNames, 0, len(rows))
	for _, row := range rows {
		result = append(result, fromRowMessageWithNames(
			row.ID, row.ChatJid, row.SenderJid,
			row.SenderPushName, row.SenderContactName, row.ChatName,
			row.Text, row.Timestamp, row.IsFromMe, row.MessageType,
			row.MediaFilePath, row.MediaFileName, row.MediaMimeType,
			row.MediaFileSize, row.MediaWidth, row.MediaHeight, row.MediaDuration,
			row.MediaDownloadStatus, row.MediaDownloadError, row.MediaDownloadTimestamp,
			row.QuotedMessageID, row.IsViewOnce, row.IsEphemeral, row.EphemeralExpiration, row.DeletedAt,
		))
	}
	return result, nil
}

func (r *repository) GetChatMessagesWithNames(ctx context.Context, chatJID string, limit, offset int) ([]MessageWithNames, error) {
	rows, err := r.q.GetChatMessagesWithNames(ctx, sqlcgen.GetChatMessagesWithNamesParams{
		ChatJid: chatJID,
		Limit:   int64(limit),
		Offset:  int64(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: get chat messages with names: %w", err)
	}
	result := make([]MessageWithNames, 0, len(rows))
	for _, row := range rows {
		result = append(result, fromRowMessageWithNames(
			row.ID, row.ChatJid, row.SenderJid,
			row.SenderPushName, row.SenderContactName, row.ChatName,
			row.Text, row.Timestamp, row.IsFromMe, row.MessageType,
			row.MediaFilePath, row.MediaFileName, row.MediaMimeType,
			row.MediaFileSize, row.MediaWidth, row.MediaHeight, row.MediaDuration,
			row.MediaDownloadStatus, row.MediaDownloadError, row.MediaDownloadTimestamp,
			row.QuotedMessageID, row.IsViewOnce, row.IsEphemeral, row.EphemeralExpiration, row.DeletedAt,
		))
	}
	return result, nil
}

func (r *repository) SearchMessages(ctx context.Context, q string, limit int) ([]Message, error) {
	rows, err := r.q.SearchMessages(ctx, sqlcgen.SearchMessagesParams{
		Text:  sql.NullString{String: "%" + q + "%", Valid: true},
		Limit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: search messages: %w", err)
	}
	msgs := make([]Message, 0, len(rows))
	for _, row := range rows {
		msgs = append(msgs, fromRowMessageSimple(row.ID, row.ChatJid, row.SenderJid, row.MessageType, row.Text, row.Timestamp, row.IsFromMe))
	}
	return msgs, nil
}

func (r *repository) SearchMessagesWithNames(ctx context.Context, q string, limit int) ([]MessageWithNames, error) {
	rows, err := r.q.SearchMessagesWithNames(ctx, sqlcgen.SearchMessagesWithNamesParams{
		Text:  sql.NullString{String: "%" + q + "%", Valid: true},
		Limit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: search messages with names: %w", err)
	}
	result := make([]MessageWithNames, 0, len(rows))
	for _, row := range rows {
		result = append(result, fromRowMessageWithNames(
			row.ID, row.ChatJid, row.SenderJid,
			row.SenderPushName, row.SenderContactName, row.ChatName,
			row.Text, row.Timestamp, row.IsFromMe, row.MessageType,
			row.MediaFilePath, row.MediaFileName, row.MediaMimeType,
			row.MediaFileSize, row.MediaWidth, row.MediaHeight, row.MediaDuration,
			row.MediaDownloadStatus, row.MediaDownloadError, row.MediaDownloadTimestamp,
			row.QuotedMessageID, row.IsViewOnce, row.IsEphemeral, row.EphemeralExpiration, row.DeletedAt,
		))
	}
	return result, nil
}

// ============================================================================
// Chat methods
// ============================================================================

func (r *repository) GetChatByJID(ctx context.Context, jid string) (*Chat, error) {
	row, err := r.q.GetChatByJID(ctx, jid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("messaging: get chat by jid: %w", err)
	}
	c := fromRowChat(row.Jid, row.PushName, row.ContactName, row.LastMessageTime, row.UnreadCount, row.IsGroup)
	return &c, nil
}

func (r *repository) SaveChat(ctx context.Context, c Chat) error {
	if c.JID == "" {
		return fmt.Errorf("messaging: chat JID cannot be empty")
	}
	if err := r.q.SaveChat(ctx, sqlcgen.SaveChatParams{
		Jid:             c.JID,
		PushName:        sql.NullString{String: c.PushName, Valid: c.PushName != ""},
		ContactName:     sql.NullString{String: c.ContactName, Valid: c.ContactName != ""},
		LastMessageTime: sql.NullInt64{Int64: c.LastMessageTime.Unix(), Valid: !c.LastMessageTime.IsZero()},
		UnreadCount:     sql.NullInt64{Int64: int64(c.UnreadCount), Valid: true},
		IsGroup:         sql.NullBool{Bool: c.IsGroup, Valid: true},
	}); err != nil {
		return fmt.Errorf("messaging: save chat: %w", err)
	}
	return nil
}

func (r *repository) ListChats(ctx context.Context, limit int) ([]Chat, error) {
	rows, err := r.q.ListChats(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("messaging: list chats: %w", err)
	}
	chats := make([]Chat, 0, len(rows))
	for _, row := range rows {
		chats = append(chats, fromRowChat(row.Jid, row.PushName, row.ContactName, row.LastMessageTime, row.UnreadCount, row.IsGroup))
	}
	return chats, nil
}

func (r *repository) SearchChats(ctx context.Context, search string, limit int) ([]Chat, error) {
	pattern := "%" + search + "%"
	rows, err := r.q.SearchChats(ctx, sqlcgen.SearchChatsParams{
		PushName:    sql.NullString{String: pattern, Valid: true},
		ContactName: sql.NullString{String: pattern, Valid: true},
		Jid:         pattern,
		Limit:       int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: search chats: %w", err)
	}
	chats := make([]Chat, 0, len(rows))
	for _, row := range rows {
		chats = append(chats, fromRowChat(row.Jid, row.PushName, row.ContactName, row.LastMessageTime, row.UnreadCount, row.IsGroup))
	}
	return chats, nil
}

// ============================================================================
// Push name methods
// ============================================================================

// SavePushNames saves multiple push names in a single transaction per D-04 (internal tx).
func (r *repository) SavePushNames(ctx context.Context, names map[string]string) error {
	if len(names) == 0 {
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("messaging: begin push names tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	qtx := r.q.WithTx(tx)
	now := time.Now().Unix()
	for jid, pushName := range names {
		if err := qtx.UpsertPushName(ctx, sqlcgen.UpsertPushNameParams{
			Jid:       jid,
			PushName:  pushName,
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("messaging: upsert push name for %s: %w", jid, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("messaging: commit bulk push names: %w", err)
	}
	return nil
}

func (r *repository) GetPushName(ctx context.Context, jid string) (string, error) {
	name, err := r.q.GetPushName(ctx, jid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil // not found — preserve legacy empty-string semantic
		}
		return "", fmt.Errorf("messaging: get push name: %w", err)
	}
	return name, nil
}

func (r *repository) LoadAllPushNames(ctx context.Context) (map[string]string, error) {
	rows, err := r.q.ListAllPushNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("messaging: load all push names: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.Jid] = row.PushName
	}
	return names, nil
}

// ============================================================================
// Media metadata methods
// ============================================================================

func (r *repository) SaveMediaMetadata(ctx context.Context, m MediaMetadata) error {
	var downloadTimestamp sql.NullInt64
	if m.DownloadTimestamp != nil {
		downloadTimestamp = sql.NullInt64{Int64: m.DownloadTimestamp.Unix(), Valid: true}
	}
	if err := r.q.SaveMediaMetadata(ctx, sqlcgen.SaveMediaMetadataParams{
		MessageID:         m.MessageID,
		FileName:          m.FileName,
		FileSize:          m.FileSize,
		MimeType:          m.MimeType,
		Width:             nullInt64PtrInt(m.Width),
		Height:            nullInt64PtrInt(m.Height),
		Duration:          nullInt64PtrInt(m.Duration),
		MediaKey:          m.MediaKey,
		DirectPath:        sql.NullString{String: m.DirectPath, Valid: m.DirectPath != ""},
		FileSha256:        m.FileSHA256,
		FileEncSha256:     m.FileEncSHA256,
		FilePath:          sql.NullString{String: m.FilePath, Valid: m.FilePath != ""},
		DownloadStatus:    m.DownloadStatus,
		DownloadTimestamp: downloadTimestamp,
		DownloadError:     sql.NullString{String: m.DownloadError, Valid: m.DownloadError != ""},
	}); err != nil {
		return fmt.Errorf("messaging: save media metadata: %w", err)
	}
	return nil
}

func (r *repository) GetMediaMetadata(ctx context.Context, msgID string) (*MediaMetadata, error) {
	row, err := r.q.GetMediaMetadata(ctx, msgID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("messaging: get media metadata: %w", err)
	}
	m := fromRowMediaMetadata(row)
	return &m, nil
}

func (r *repository) UpdateDownloadStatus(ctx context.Context, msgID, status string, filePath *string, downloadErr error) error {
	params := sqlcgen.UpdateDownloadStatusParams{
		MessageID:         msgID,
		DownloadStatus:    status,
		DownloadTimestamp: sql.NullInt64{Int64: time.Now().Unix(), Valid: true},
	}
	if filePath != nil {
		params.FilePath = sql.NullString{String: *filePath, Valid: true}
	}
	if downloadErr != nil {
		params.DownloadError = sql.NullString{String: downloadErr.Error(), Valid: true}
	}
	if err := r.q.UpdateDownloadStatus(ctx, params); err != nil {
		return fmt.Errorf("messaging: update download status: %w", err)
	}
	return nil
}

func (r *repository) ListMediaByType(ctx context.Context, mimePrefix string, limit int) ([]MediaMetadata, error) {
	rows, err := r.q.ListMediaByType(ctx, sqlcgen.ListMediaByTypeParams{
		MimeType: mimePrefix + "%",
		Limit:    int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: list media by type: %w", err)
	}
	result := make([]MediaMetadata, 0, len(rows))
	for _, row := range rows {
		meta := MediaMetadata{
			MessageID:      row.MessageID,
			FileName:       row.FileName,
			FileSize:       row.FileSize,
			MimeType:       row.MimeType,
			DownloadStatus: row.DownloadStatus,
		}
		if row.FilePath.Valid {
			meta.FilePath = row.FilePath.String
		}
		if row.Width.Valid {
			w := int(row.Width.Int64)
			meta.Width = &w
		}
		if row.Height.Valid {
			h := int(row.Height.Int64)
			meta.Height = &h
		}
		if row.Duration.Valid {
			d := int(row.Duration.Int64)
			meta.Duration = &d
		}
		if row.DownloadTimestamp.Valid {
			ts := time.Unix(row.DownloadTimestamp.Int64, 0)
			meta.DownloadTimestamp = &ts
		}
		if row.DownloadError.Valid {
			meta.DownloadError = row.DownloadError.String
		}
		result = append(result, meta)
	}
	return result, nil
}

func (r *repository) GetMediaByChat(ctx context.Context, chatJID string, limit int) ([]MediaMetadata, error) {
	rows, err := r.q.GetMediaByChat(ctx, sqlcgen.GetMediaByChatParams{
		ChatJid: chatJID,
		Limit:   int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: get media by chat: %w", err)
	}
	result := make([]MediaMetadata, 0, len(rows))
	for _, row := range rows {
		meta := MediaMetadata{
			MessageID:      row.MessageID,
			FileName:       row.FileName,
			FileSize:       row.FileSize,
			MimeType:       row.MimeType,
			DownloadStatus: row.DownloadStatus,
		}
		if row.FilePath.Valid {
			meta.FilePath = row.FilePath.String
		}
		if row.Width.Valid {
			w := int(row.Width.Int64)
			meta.Width = &w
		}
		if row.Height.Valid {
			h := int(row.Height.Int64)
			meta.Height = &h
		}
		if row.Duration.Valid {
			d := int(row.Duration.Int64)
			meta.Duration = &d
		}
		if row.DownloadTimestamp.Valid {
			ts := time.Unix(row.DownloadTimestamp.Int64, 0)
			meta.DownloadTimestamp = &ts
		}
		if row.DownloadError.Valid {
			meta.DownloadError = row.DownloadError.String
		}
		result = append(result, meta)
	}
	return result, nil
}

func (r *repository) DeleteMediaMetadata(ctx context.Context, msgID string) error {
	if err := r.q.DeleteMediaMetadata(ctx, msgID); err != nil {
		return fmt.Errorf("messaging: delete media metadata: %w", err)
	}
	return nil
}

// ============================================================================
// Helpers
// ============================================================================

// nullInt64PtrInt converts a *int to sql.NullInt64.
func nullInt64PtrInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

// ============================================================================
// Pending mutations (MSG-13)
// ============================================================================

// fromRowPendingMutation converts sqlc-generated row types to the domain
// PendingMutation. The Drain and ListAll rows have identical shape so we
// accept them via a small shared interface-free struct mirror.
func fromRowPendingMutation(id int64, mutationType, targetMessageID, chatJID, senderJID, payload string, receivedAt, expiresAt int64) PendingMutation {
	return PendingMutation{
		ID:              id,
		MutationType:    mutationType,
		TargetMessageID: targetMessageID,
		ChatJID:         chatJID,
		SenderJID:       senderJID,
		Payload:         payload,
		ReceivedAt:      time.Unix(receivedAt, 0),
		ExpiresAt:       time.Unix(expiresAt, 0),
	}
}

func (r *repository) SavePendingMutation(ctx context.Context, m PendingMutation) error {
	if err := r.q.SavePendingMutation(ctx, sqlcgen.SavePendingMutationParams{
		MutationType:    m.MutationType,
		TargetMessageID: m.TargetMessageID,
		ChatJid:         m.ChatJID,
		SenderJid:       m.SenderJID,
		Payload:         m.Payload,
		ReceivedAt:      m.ReceivedAt.Unix(),
		ExpiresAt:       m.ExpiresAt.Unix(),
	}); err != nil {
		return fmt.Errorf("messaging: save pending mutation: %w", err)
	}
	return nil
}

func (r *repository) DrainPendingMutationsForTarget(ctx context.Context, targetMessageID string) ([]PendingMutation, error) {
	rows, err := r.q.DrainPendingMutationsForTarget(ctx, targetMessageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: drain pending mutations for target: %w", err)
	}
	out := make([]PendingMutation, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRowPendingMutation(
			row.ID, row.MutationType, row.TargetMessageID,
			row.ChatJid, row.SenderJid, row.Payload,
			row.ReceivedAt, row.ExpiresAt,
		))
	}
	return out, nil
}

func (r *repository) ListAllPendingMutations(ctx context.Context) ([]PendingMutation, error) {
	rows, err := r.q.ListAllPendingMutations(ctx)
	if err != nil {
		return nil, fmt.Errorf("messaging: list pending mutations: %w", err)
	}
	out := make([]PendingMutation, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRowPendingMutation(
			row.ID, row.MutationType, row.TargetMessageID,
			row.ChatJid, row.SenderJid, row.Payload,
			row.ReceivedAt, row.ExpiresAt,
		))
	}
	return out, nil
}

func (r *repository) DeletePendingMutation(ctx context.Context, id int64) error {
	if err := r.q.DeletePendingMutationByID(ctx, id); err != nil {
		return fmt.Errorf("messaging: delete pending mutation: %w", err)
	}
	return nil
}

func (r *repository) PurgeStalePendingMutations(ctx context.Context, before time.Time) (int64, error) {
	n, err := r.q.PurgeStalePendingMutations(ctx, before.Unix())
	if err != nil {
		return 0, fmt.Errorf("messaging: purge stale pending mutations: %w", err)
	}
	return n, nil
}

// ============================================================================
// Receipts (EVENT-01)
// ============================================================================

// fromRowReceipt converts a sqlc GetReceiptsForMessageRow into the domain
// Receipt struct, translating the integer unix seconds column to time.Time.
func fromRowReceipt(row sqlcgen.GetReceiptsForMessageRow) Receipt {
	return Receipt{
		ID:           row.ID,
		MessageID:    row.MessageID,
		ChatJID:      row.ChatJid,
		RecipientJID: row.RecipientJid,
		ReceiptType:  row.ReceiptType,
		ReceivedAt:   time.Unix(row.ReceivedAt, 0),
	}
}

func (r *repository) SaveReceipt(ctx context.Context, rec Receipt) error {
	if err := r.q.SaveReceipt(ctx, sqlcgen.SaveReceiptParams{
		MessageID:    rec.MessageID,
		ChatJid:      rec.ChatJID,
		RecipientJid: rec.RecipientJID,
		ReceiptType:  rec.ReceiptType,
		ReceivedAt:   rec.ReceivedAt.Unix(),
	}); err != nil {
		return fmt.Errorf("messaging: save receipt: %w", err)
	}
	return nil
}

func (r *repository) GetReceiptsForMessage(ctx context.Context, messageID string) ([]Receipt, error) {
	rows, err := r.q.GetReceiptsForMessage(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: get receipts: %w", err)
	}
	out := make([]Receipt, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRowReceipt(row))
	}
	return out, nil
}

// ============================================================================
// Call log (EVENT-05)
// ============================================================================

// fromRowCallLog converts a sqlc ListCallLogRow into the domain CallLogEntry,
// translating Unix seconds to time.Time and the nullable reason to a plain
// string (empty when null).
func fromRowCallLog(row sqlcgen.ListCallLogRow) CallLogEntry {
	return CallLogEntry{
		CallID:    row.CallID,
		ChatJID:   row.ChatJid,
		CallerJID: row.CallerJid,
		EventType: row.EventType,
		Reason:    row.Reason.String,
		Timestamp: time.Unix(row.Timestamp, 0),
	}
}

func (r *repository) SaveCallEvent(ctx context.Context, e CallLogEntry) error {
	if err := r.q.SaveCallEvent(ctx, sqlcgen.SaveCallEventParams{
		CallID:    e.CallID,
		ChatJid:   e.ChatJID,
		CallerJid: e.CallerJID,
		EventType: e.EventType,
		Reason:    sql.NullString{String: e.Reason, Valid: e.Reason != ""},
		Timestamp: e.Timestamp.Unix(),
	}); err != nil {
		return fmt.Errorf("messaging: save call event: %w", err)
	}
	return nil
}

func (r *repository) ListCallLog(ctx context.Context, chatJID string, limit int) ([]CallLogEntry, error) {
	rows, err := r.q.ListCallLog(ctx, sqlcgen.ListCallLogParams{
		ChatJid: chatJID,
		Limit:   int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("messaging: list call log: %w", err)
	}
	out := make([]CallLogEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRowCallLog(row))
	}
	return out, nil
}

// ============================================================================
// Reactions (MSG-03)
// ============================================================================

func (r *repository) SaveReaction(ctx context.Context, rx Reaction) error {
	if err := r.q.SaveReaction(ctx, sqlcgen.SaveReactionParams{
		TargetMessageID: rx.TargetMessageID,
		ChatJid:         rx.ChatJID,
		SenderJid:       rx.SenderJID,
		Emoji:           rx.Emoji,
		Timestamp:       rx.Timestamp.Unix(),
	}); err != nil {
		return fmt.Errorf("messaging: save reaction: %w", err)
	}
	return nil
}

func (r *repository) DeleteReaction(ctx context.Context, targetMessageID, senderJID string) error {
	if err := r.q.DeleteReaction(ctx, sqlcgen.DeleteReactionParams{
		TargetMessageID: targetMessageID,
		SenderJid:       senderJID,
	}); err != nil {
		return fmt.Errorf("messaging: delete reaction: %w", err)
	}
	return nil
}

func (r *repository) GetReactionsForMessage(ctx context.Context, targetMessageID string) ([]Reaction, error) {
	rows, err := r.q.GetReactionsForMessage(ctx, targetMessageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: get reactions for message: %w", err)
	}
	out := make([]Reaction, 0, len(rows))
	for _, row := range rows {
		out = append(out, Reaction{
			ID:              row.ID,
			TargetMessageID: row.TargetMessageID,
			ChatJID:         row.ChatJid,
			SenderJID:       row.SenderJid,
			Emoji:           row.Emoji,
			Timestamp:       time.Unix(row.Timestamp, 0),
		})
	}
	return out, nil
}

// ============================================================================
// Edit history (MSG-01)
// ============================================================================

func (r *repository) SaveEditHistory(ctx context.Context, e EditHistoryEntry) error {
	if err := r.q.SaveEditHistory(ctx, sqlcgen.SaveEditHistoryParams{
		MessageID:  e.MessageID,
		EditedAt:   e.EditedAt.Unix(),
		OldContent: sql.NullString{String: e.OldContent, Valid: e.OldContent != ""},
		NewContent: sql.NullString{String: e.NewContent, Valid: e.NewContent != ""},
	}); err != nil {
		return fmt.Errorf("messaging: save edit history: %w", err)
	}
	return nil
}

func (r *repository) GetEditHistory(ctx context.Context, messageID string) ([]EditHistoryEntry, error) {
	rows, err := r.q.GetEditHistory(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: get edit history: %w", err)
	}
	out := make([]EditHistoryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, EditHistoryEntry{
			ID:         row.ID,
			MessageID:  row.MessageID,
			EditedAt:   time.Unix(row.EditedAt, 0),
			OldContent: row.OldContent.String,
			NewContent: row.NewContent.String,
		})
	}
	return out, nil
}

// ============================================================================
// Message mutations (MSG-01 edit text, MSG-02 revoke)
// ============================================================================

func (r *repository) UpdateMessageText(ctx context.Context, messageID, text string) error {
	if err := r.q.UpdateMessageText(ctx, sqlcgen.UpdateMessageTextParams{
		Text: sql.NullString{String: text, Valid: text != ""},
		ID:   messageID,
	}); err != nil {
		return fmt.Errorf("messaging: update message text: %w", err)
	}
	return nil
}

func (r *repository) MarkMessageDeleted(ctx context.Context, messageID string, at time.Time) error {
	if err := r.q.MarkMessageDeleted(ctx, sqlcgen.MarkMessageDeletedParams{
		DeletedAt: sql.NullInt64{Int64: at.Unix(), Valid: true},
		ID:        messageID,
	}); err != nil {
		return fmt.Errorf("messaging: mark message deleted: %w", err)
	}
	return nil
}

// ============================================================================
// Poll options + votes (MSG-04, D-11)
// ============================================================================

func (r *repository) SavePollOption(ctx context.Context, o PollOption) error {
	if err := r.q.SavePollOption(ctx, sqlcgen.SavePollOptionParams{
		PollMessageID: o.PollMessageID,
		OptionIndex:   int64(o.OptionIndex),
		OptionName:    o.OptionName,
		OptionHash:    o.OptionHash,
	}); err != nil {
		return fmt.Errorf("messaging: save poll option: %w", err)
	}
	return nil
}

func (r *repository) GetPollOptions(ctx context.Context, pollMessageID string) ([]PollOption, error) {
	rows, err := r.q.GetPollOptions(ctx, pollMessageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: get poll options: %w", err)
	}
	out := make([]PollOption, 0, len(rows))
	for _, row := range rows {
		out = append(out, PollOption{
			ID:            row.ID,
			PollMessageID: row.PollMessageID,
			OptionIndex:   int(row.OptionIndex),
			OptionName:    row.OptionName,
			OptionHash:    row.OptionHash,
		})
	}
	return out, nil
}

func (r *repository) SavePollVote(ctx context.Context, v PollVote) error {
	indices, err := marshalIntSlice(v.SelectedIndices)
	if err != nil {
		return fmt.Errorf("messaging: save poll vote: marshal indices: %w", err)
	}
	if err := r.q.SavePollVote(ctx, sqlcgen.SavePollVoteParams{
		PollMessageID:   v.PollMessageID,
		VoterJid:        v.VoterJID,
		SelectedIndices: indices,
		VotedAt:         v.VotedAt.Unix(),
	}); err != nil {
		return fmt.Errorf("messaging: save poll vote: %w", err)
	}
	return nil
}

func (r *repository) GetPollVotes(ctx context.Context, pollMessageID string) ([]PollVote, error) {
	rows, err := r.q.GetPollVotes(ctx, pollMessageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: get poll votes: %w", err)
	}
	out := make([]PollVote, 0, len(rows))
	for _, row := range rows {
		indices, err := unmarshalIntSlice(row.SelectedIndices)
		if err != nil {
			return nil, fmt.Errorf("messaging: get poll votes: unmarshal indices for %s: %w", row.VoterJid, err)
		}
		out = append(out, PollVote{
			ID:              row.ID,
			PollMessageID:   row.PollMessageID,
			VoterJID:        row.VoterJid,
			SelectedIndices: indices,
			VotedAt:         time.Unix(row.VotedAt, 0),
		})
	}
	return out, nil
}

// marshalIntSlice / unmarshalIntSlice encode SelectedIndices as a JSON array
// for storage under selected_indices TEXT. Empty input maps to the literal
// JSON "[]" so round-tripping preserves "voted but selected nothing" — a
// legal poll state whatsmeow can surface when the voter clears their vote.
func marshalIntSlice(xs []int) (string, error) {
	if xs == nil {
		xs = []int{}
	}
	b, err := json.Marshal(xs)
	if err != nil {
		return "", fmt.Errorf("json marshal: %w", err)
	}
	return string(b), nil
}

func unmarshalIntSlice(s string) ([]int, error) {
	if s == "" {
		return []int{}, nil
	}
	var out []int
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("json unmarshal: %w", err)
	}
	if out == nil {
		out = []int{}
	}
	return out, nil
}
