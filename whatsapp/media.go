package whatsapp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"whatsapp-mcp/storage/messaging"
)

// shortID returns the first up-to-8 runes of a message ID, used to build
// display-friendly filenames without risking an index-out-of-range panic when
// the ID is shorter than 8 bytes (e.g. synthetic events, test fixtures).
func shortID(id string) string {
	return id[:min(8, len(id))]
}

// getInitialDownloadStatus determines the initial download status based on auto-download configuration.
func (c *Client) getInitialDownloadStatus(mediaType string, fileSize int64, fromHistory bool) string {
	if fromHistory && !c.mediaConfig.AutoDownloadFromHistory {
		return "skipped"
	}
	if c.shouldAutoDownload(mediaType, fileSize) {
		return "pending"
	}
	return "skipped"
}

// mediaMetadataFromRef converts a domain MediaRef + media config into a
// storage-layer MediaMetadata. Derives DownloadStatus from shouldAutoDownload,
// generates a display filename, and leaves file-system paths empty (populated
// post-download by downloadMediaFromBytes).
//
// Replaces the old extractMediaMetadata(*waE2E.Message, ...) — the whatsmeow-
// typed protobuf walk now lives in the adapter's extractMediaRef.
func (c *Client) mediaMetadataFromRef(ref MediaRef, fromHistory bool) *messaging.MediaMetadata {
	if ref.MessageID == "" {
		return nil
	}

	mediaTypeStr := ref.MediaType.String()
	fileName := generateFileName(ref, mediaTypeStr)

	return &messaging.MediaMetadata{
		MessageID:      ref.MessageID,
		FileName:       fileName,
		FileSize:       ref.FileLength,
		MimeType:       ref.MimeType,
		MediaKey:       ref.MediaKey,
		DirectPath:     ref.DirectPath,
		FileSHA256:     ref.FileSHA256,
		FileEncSHA256:  ref.FileEncSHA256,
		DownloadStatus: c.getInitialDownloadStatus(mediaTypeStr, ref.FileLength, fromHistory),
	}
}

// generateFileName produces a display filename for a MediaRef. The adapter
// strips the whatsmeow-specific filename fields during translation, so the
// domain derives something sensible from the media type + message ID + MIME.
func generateFileName(ref MediaRef, mediaTypeStr string) string {
	switch ref.MediaType {
	case MediaImage:
		return fmt.Sprintf("image_%s.jpg", shortID(ref.MessageID))
	case MediaVideo:
		return fmt.Sprintf("video_%s.mp4", shortID(ref.MessageID))
	case MediaAudio:
		return fmt.Sprintf("%s_audio.ogg", shortID(ref.MessageID))
	case MediaSticker:
		return fmt.Sprintf("sticker_%s.webp", shortID(ref.MessageID))
	case MediaDocument:
		name := fmt.Sprintf("document_%s", shortID(ref.MessageID))
		if ext := mimeToExtension(ref.MimeType); ext != "" {
			name += ext
		}
		return name
	default:
		if ext := mimeToExtension(ref.MimeType); ext != "" {
			return fmt.Sprintf("%s_%s%s", mediaTypeStr, shortID(ref.MessageID), ext)
		}
		return fmt.Sprintf("%s_%s", mediaTypeStr, shortID(ref.MessageID))
	}
}

// shouldAutoDownload checks whether media should be automatically downloaded based on type and size filters.
func (c *Client) shouldAutoDownload(mediaType string, fileSize int64) bool {
	if !c.mediaConfig.AutoDownloadEnabled {
		return false
	}
	if !c.mediaConfig.AutoDownloadTypes[mediaType] {
		c.log.Debugf("Media type %s not in auto-download types", mediaType)
		return false
	}
	if c.mediaConfig.AutoDownloadMaxSize > 0 && fileSize > c.mediaConfig.AutoDownloadMaxSize {
		c.log.Debugf("Media size %d bytes exceeds max %d bytes", fileSize, c.mediaConfig.AutoDownloadMaxSize)
		return false
	}
	return true
}

// downloadMediaFromBytes downloads media bytes via the adapter (c.wa.Download)
// and writes them to disk. Returns the relative file path on success.
func (c *Client) downloadMediaFromBytes(ctx context.Context, ref MediaRef, meta *messaging.MediaMetadata) (string, error) {
	if meta == nil {
		return "", fmt.Errorf("nil metadata")
	}

	data, err := c.wa.Download(ctx, ref)
	if err != nil {
		return "", err
	}

	filePath, err := c.generateMediaFilePath(meta)
	if err != nil {
		return "", fmt.Errorf("failed to generate file path: %w", err)
	}

	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	file, err := os.Create(filePath)
	if err != nil {
		return "", fmt.Errorf("failed to create file: %w", err)
	}
	defer file.Close()

	if _, err := file.Write(data); err != nil {
		os.Remove(filePath)
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	if err := c.verifyDownload(filePath, meta); err != nil {
		os.Remove(filePath)
		return "", fmt.Errorf("verification failed: %w", err)
	}

	relPath, err := filepath.Rel(c.mediaConfig.StoragePath, filePath)
	if err != nil {
		os.Remove(filePath)
		return "", fmt.Errorf("failed to compute relative media path: %w", err)
	}

	c.log.Infof("Downloaded media %s to %s (%d bytes)", meta.MessageID, relPath, meta.FileSize)
	return relPath, nil
}

// generateMediaFilePath creates a unique file path based on media metadata.
func (c *Client) generateMediaFilePath(meta *messaging.MediaMetadata) (string, error) {
	var subdir string
	switch {
	case strings.HasPrefix(meta.MimeType, "image/"):
		subdir = "images"
	case strings.HasPrefix(meta.MimeType, "video/"):
		subdir = "videos"
	case strings.HasPrefix(meta.MimeType, "audio/"):
		subdir = "audio"
	default:
		subdir = "documents"
	}

	timestamp := time.Now().Format("20060102_150405")
	safeName := sanitizeFilename(meta.FileName)
	if safeName == "" {
		ext := mimeToExtension(meta.MimeType)
		safeName = fmt.Sprintf("media_%s%s", timestamp, ext)
	}

	fileName := fmt.Sprintf("%s_%s_%s", shortID(meta.MessageID), timestamp, safeName)
	return filepath.Join(c.mediaConfig.StoragePath, subdir, fileName), nil
}

// verifyDownload checks file integrity after download.
// Note: the adapter's Download path (whatsmeow) already validates HMAC, encrypted
// SHA256, and decrypted SHA256. This function only performs basic sanity checks
// on the written file.
func (c *Client) verifyDownload(filePath string, meta *messaging.MediaMetadata) error {
	stat, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf("file not accessible: %w", err)
	}

	if stat.Size() == 0 {
		return fmt.Errorf("downloaded file is empty")
	}

	if stat.Size() != meta.FileSize {
		c.log.Debugf("File size differs from metadata: wrote %d bytes, metadata claimed %d bytes",
			stat.Size(), meta.FileSize)
	}

	return nil
}

// downloadMediaWithRetry downloads media with retry logic for transient failures.
// It returns the relative file path on success. ErrMediaExpired is not retried
// (the domain sentinel is mapped from whatsmeow 404/410 by the adapter — D-12).
func (c *Client) downloadMediaWithRetry(ctx context.Context, ref MediaRef, meta *messaging.MediaMetadata) (string, error) {
	maxRetries := 3
	backoff := time.Second
	var allErrors []string

	for attempt := 1; attempt <= maxRetries; attempt++ {
		filePath, err := c.downloadMediaFromBytes(ctx, ref, meta)
		if err == nil {
			return filePath, nil
		}

		allErrors = append(allErrors, fmt.Sprintf("attempt %d: %v", attempt, err))

		// expired/deleted media — don't retry
		if errors.Is(err, ErrMediaExpired) {
			return "", err
		}

		c.log.Warnf("Download attempt %d/%d failed: %v", attempt, maxRetries, err)

		if attempt < maxRetries {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(backoff):
				backoff *= 2
			}
		}
	}

	return "", fmt.Errorf("download failed after %d attempts: %s", maxRetries, strings.Join(allErrors, "; "))
}

// sanitizeFilename removes unsafe characters from a filename and truncates it to a safe length.
func sanitizeFilename(name string) string {
	if name == "" {
		return ""
	}

	var result []rune
	for _, r := range name {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			result = append(result, '_')
		} else if unicode.IsPrint(r) {
			result = append(result, r)
		}
	}

	filename := string(result)

	const maxFilenameLen = 200
	runes := []rune(filename)
	if len(runes) > maxFilenameLen {
		ext := filepath.Ext(filename)
		extRunes := []rune(ext)

		if len(extRunes) >= maxFilenameLen {
			filename = string(runes[:maxFilenameLen])
		} else {
			baseLen := maxFilenameLen - len(extRunes)
			filename = string(runes[:baseLen]) + ext
		}
	}

	return filename
}

// mimeToExtension converts a MIME type to a file extension.
func mimeToExtension(mime string) string {
	extensions := map[string]string{
		"image/jpeg":      ".jpg",
		"image/jpg":       ".jpg",
		"image/png":       ".png",
		"image/gif":       ".gif",
		"image/webp":      ".webp",
		"video/mp4":       ".mp4",
		"video/3gpp":      ".3gp",
		"video/quicktime": ".mov",
		"audio/ogg":       ".ogg",
		"audio/mpeg":      ".mp3",
		"audio/mp4":       ".m4a",
		"audio/aac":       ".aac",
		"application/pdf": ".pdf",
		"application/zip": ".zip",
		"text/plain":      ".txt",
	}

	if ext, ok := extensions[mime]; ok {
		return ext
	}

	parts := strings.Split(mime, "/")
	if len(parts) == 2 {
		return "." + parts[1]
	}

	return ""
}

// hashFile computes the SHA256 hash of a file.
func hashFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return nil, err
	}

	return hasher.Sum(nil), nil
}
