package whatsmeowadapter

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"whatsapp-mcp/whatsapp"
)

// Download resolves a domain MediaRef back into a whatsmeow-downloadable message
// and decrypts it via whatsmeow.Client.Download. 404/410 responses are mapped
// to the domain whatsapp.ErrMediaExpired sentinel; unknown/unsupported media
// types return whatsapp.ErrMediaUnavailable.
//
// Pitfall 2: the sentinel is wrapped via %w so callers can use errors.Is,
// while the whatsmeow error message is preserved via %v (avoiding leaking
// the concrete whatsmeow type via errors.As).
func (a *Adapter) Download(ctx context.Context, ref whatsapp.MediaRef) ([]byte, error) {
	var dl whatsmeow.DownloadableMessage
	switch ref.MediaType {
	case whatsapp.MediaImage:
		dl = &waE2E.ImageMessage{
			DirectPath:    proto.String(ref.DirectPath),
			MediaKey:      ref.MediaKey,
			FileSHA256:    ref.FileSHA256,
			FileEncSHA256: ref.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(ref.FileLength)),
			Mimetype:      proto.String(ref.MimeType),
		}
	case whatsapp.MediaVideo:
		dl = &waE2E.VideoMessage{
			DirectPath:    proto.String(ref.DirectPath),
			MediaKey:      ref.MediaKey,
			FileSHA256:    ref.FileSHA256,
			FileEncSHA256: ref.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(ref.FileLength)),
			Mimetype:      proto.String(ref.MimeType),
		}
	case whatsapp.MediaAudio:
		dl = &waE2E.AudioMessage{
			DirectPath:    proto.String(ref.DirectPath),
			MediaKey:      ref.MediaKey,
			FileSHA256:    ref.FileSHA256,
			FileEncSHA256: ref.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(ref.FileLength)),
			Mimetype:      proto.String(ref.MimeType),
		}
	case whatsapp.MediaDocument:
		dl = &waE2E.DocumentMessage{
			DirectPath:    proto.String(ref.DirectPath),
			MediaKey:      ref.MediaKey,
			FileSHA256:    ref.FileSHA256,
			FileEncSHA256: ref.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(ref.FileLength)),
			Mimetype:      proto.String(ref.MimeType),
		}
	case whatsapp.MediaSticker:
		dl = &waE2E.StickerMessage{
			DirectPath:    proto.String(ref.DirectPath),
			MediaKey:      ref.MediaKey,
			FileSHA256:    ref.FileSHA256,
			FileEncSHA256: ref.FileEncSHA256,
			FileLength:    proto.Uint64(uint64(ref.FileLength)),
			Mimetype:      proto.String(ref.MimeType),
		}
	default:
		return nil, whatsapp.ErrMediaUnavailable
	}

	data, err := a.wa.Download(ctx, dl)
	if err != nil {
		if errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) ||
			errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) {
			// %w keeps the domain sentinel in the chain for errors.Is;
			// %v preserves the whatsmeow error text without leaking its type.
			return nil, fmt.Errorf("%w: %v", whatsapp.ErrMediaExpired, err)
		}
		return nil, fmt.Errorf("download failed: %w", err)
	}
	return data, nil
}
