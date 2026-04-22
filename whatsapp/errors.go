package whatsapp

import "errors"

// Domain error sentinels. Callers use errors.Is to classify.
// The adapter wraps whatsmeow errors with these via fmt.Errorf("%w: %v", sentinel, whatsmeowErr).
var (
	ErrMediaExpired     = errors.New("whatsapp: media expired (404/410)")
	ErrMediaUnavailable = errors.New("whatsapp: media unavailable")
	ErrNotLoggedIn      = errors.New("whatsapp: not logged in")
)
