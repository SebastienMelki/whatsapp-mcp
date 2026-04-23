// Package-level file: dynamic.go
//
// STORAGE-04 EXCEPTION: Queries in this file are hand-written database/sql
// rather than sqlc-generated because their SQL text is built at runtime
// based on nil/non-nil filter arguments. Expressing each permutation as a
// static sqlc query would require 2^N variants — more maintenance than the
// current shape. If any query here becomes expressible as a single static
// query, move it to sql/queries/messaging.sql and delete from here.

package messaging

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// GetChatMessagesWithNamesFiltered retrieves chat messages with advanced filtering.
// Ported verbatim from storage/messages.go:247-293 with receiver changed to *repository
// and ctx threaded to QueryContext per CONTEXT.md D-10.
func (r *repository) GetChatMessagesWithNamesFiltered(
	ctx context.Context,
	chatJID string,
	limit int,
	beforeTimestamp *time.Time,
	afterTimestamp *time.Time,
	senderJID string,
) ([]MessageWithNames, error) {
	query := `
	SELECT id, chat_jid, sender_jid, sender_push_name, sender_contact_name, chat_name,
	       text, timestamp, is_from_me, message_type,
	       media_file_path, media_file_name, media_file_size, media_mime_type,
	       media_width, media_height, media_duration, media_download_status,
	       media_download_timestamp, media_download_error,
	       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
	FROM messages_with_names
	WHERE chat_jid = ?
	`

	args := []any{chatJID}

	// add timestamp filters
	if beforeTimestamp != nil {
		query += " AND timestamp < ?"
		args = append(args, beforeTimestamp.Unix())
	}

	if afterTimestamp != nil {
		query += " AND timestamp > ?"
		args = append(args, afterTimestamp.Unix())
	}

	// add sender filter
	if senderJID != "" {
		query += " AND sender_jid = ?"
		args = append(args, senderJID)
	}

	query += " ORDER BY timestamp DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("messaging: get chat messages with names filtered: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanMessagesWithNames(rows)
}

// SearchMessagesWithNamesFiltered searches messages with pattern matching and sender filtering.
// It uses GLOB patterns if useGlob is true, otherwise uses LIKE for fuzzy matching.
// Ported verbatim from storage/messages.go:325-375 with receiver changed to *repository.
func (r *repository) SearchMessagesWithNamesFiltered(
	ctx context.Context,
	query string,
	useGlob bool,
	senderJID string,
	limit int,
) ([]MessageWithNames, error) {
	var sqlQuery string
	var args []any

	// choose LIKE or GLOB based on pattern type
	if useGlob {
		sqlQuery = `
		SELECT id, chat_jid, sender_jid, sender_push_name, sender_contact_name, chat_name,
		       text, timestamp, is_from_me, message_type,
		       media_file_path, media_file_name, media_file_size, media_mime_type,
		       media_width, media_height, media_duration, media_download_status,
		       media_download_timestamp, media_download_error,
		       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
		FROM messages_with_names
		WHERE text GLOB ?
		`
		args = append(args, query)
	} else {
		sqlQuery = `
		SELECT id, chat_jid, sender_jid, sender_push_name, sender_contact_name, chat_name,
		       text, timestamp, is_from_me, message_type,
		       media_file_path, media_file_name, media_file_size, media_mime_type,
		       media_width, media_height, media_duration, media_download_status,
		       media_download_timestamp, media_download_error,
		       quoted_message_id, is_view_once, is_ephemeral, ephemeral_expiration, deleted_at
		FROM messages_with_names
		WHERE text LIKE ?
		`
		args = append(args, "%"+query+"%")
	}

	// add sender filter
	if senderJID != "" {
		sqlQuery += " AND sender_jid = ?"
		args = append(args, senderJID)
	}

	sqlQuery += " ORDER BY timestamp DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("messaging: search messages with names filtered: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanMessagesWithNames(rows)
}

// SearchChatsFiltered searches chats with pattern matching.
// It uses GLOB patterns if useGlob is true, otherwise uses LIKE for fuzzy matching.
// Ported verbatim from storage/chats.go:125-178 with receiver changed to *repository.
func (r *repository) SearchChatsFiltered(ctx context.Context, search string, useGlob bool, limit int) ([]Chat, error) {
	var query string
	var searchPattern string

	// choose LIKE or GLOB based on pattern type
	if useGlob {
		query = `
		SELECT jid, push_name, contact_name, last_message_time, unread_count, is_group
		FROM chats
		WHERE push_name GLOB ? OR contact_name GLOB ? OR jid GLOB ?
		ORDER BY last_message_time DESC
		LIMIT ?
		`
		searchPattern = search
	} else {
		query = `
		SELECT jid, push_name, contact_name, last_message_time, unread_count, is_group
		FROM chats
		WHERE push_name LIKE ? OR contact_name LIKE ? OR jid LIKE ?
		ORDER BY last_message_time DESC
		LIMIT ?
		`
		searchPattern = "%" + search + "%"
	}

	rows, err := r.db.QueryContext(ctx, query, searchPattern, searchPattern, searchPattern, limit)
	if err != nil {
		return nil, fmt.Errorf("messaging: search chats filtered: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var chats []Chat
	for rows.Next() {
		var jid string
		var pushName, contactName sql.NullString
		var lastMsgUnix sql.NullInt64
		var unreadCount sql.NullInt64
		var isGroup sql.NullBool

		if err := rows.Scan(
			&jid,
			&pushName,
			&contactName,
			&lastMsgUnix,
			&unreadCount,
			&isGroup,
		); err != nil {
			return nil, fmt.Errorf("messaging: scan chat: %w", err)
		}
		chats = append(chats, fromRowChat(jid, pushName, contactName, lastMsgUnix, unreadCount, isGroup))
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("messaging: iterate chats: %w", err)
	}
	return chats, nil
}

// scanMessagesWithNames converts SQL rows (from messages_with_names view) into MessageWithNames objects.
// Used by the STORAGE-04 exception dynamic queries only. Static view-backed reads go through sqlcgen + fromRowMessageWithNames.
func scanMessagesWithNames(rows *sql.Rows) ([]MessageWithNames, error) {
	var messages []MessageWithNames

	for rows.Next() {
		var (
			id, chatJID, senderJID                      string
			senderPushName, senderContactName, chatName string
			text                                        sql.NullString
			timestampUnix                               int64
			isFromMe                                    bool
			messageType                                 string
			mediaFilePath, mediaFileName, mediaMimeType sql.NullString
			mediaFileSize                               sql.NullInt64
			mediaWidth, mediaHeight, mediaDuration      sql.NullInt64
			mediaDownloadStatus, mediaDownloadError     sql.NullString
			mediaDownloadTimestamp                      sql.NullInt64
			// Phase 5 additive columns projected via migration 009.
			quotedMessageID                sql.NullString
			isViewOnce, isEphemeral        sql.NullBool
			ephemeralExpiration, deletedAt sql.NullInt64
		)

		if err := rows.Scan(
			&id,
			&chatJID,
			&senderJID,
			&senderPushName,
			&senderContactName,
			&chatName,
			&text,
			&timestampUnix,
			&isFromMe,
			&messageType,
			&mediaFilePath,
			&mediaFileName,
			&mediaFileSize,
			&mediaMimeType,
			&mediaWidth,
			&mediaHeight,
			&mediaDuration,
			&mediaDownloadStatus,
			&mediaDownloadTimestamp,
			&mediaDownloadError,
			&quotedMessageID,
			&isViewOnce,
			&isEphemeral,
			&ephemeralExpiration,
			&deletedAt,
		); err != nil {
			return nil, fmt.Errorf("messaging: scan message with names: %w", err)
		}

		msg := fromRowMessageWithNames(
			id, chatJID, senderJID,
			senderPushName, senderContactName, chatName,
			text, timestampUnix, isFromMe, messageType,
			mediaFilePath, mediaFileName, mediaMimeType,
			mediaFileSize, mediaWidth, mediaHeight, mediaDuration,
			mediaDownloadStatus, mediaDownloadError, mediaDownloadTimestamp,
			quotedMessageID, isViewOnce, isEphemeral, ephemeralExpiration, deletedAt,
		)
		messages = append(messages, msg)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("messaging: iterate messages with names: %w", err)
	}
	return messages, nil
}
