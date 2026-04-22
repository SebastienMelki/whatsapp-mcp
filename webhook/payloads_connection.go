package webhook

import "time"

// ConnectionEventData carries connection-lifecycle details for connection.*
// events.
//
// JSON tags are stable (additive-only). SelfJID is populated once pairing has
// succeeded. Reason / BanCode / BanExpires are set on the subset of events
// where the adapter can surface them (logged_out, connect_failure, temp_banned).
type ConnectionEventData struct {
	SelfJID    string    `json:"self_jid,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Kind       string    `json:"kind"`                  // "connected"|"disconnected"|...
	Reason     string    `json:"reason,omitempty"`      // logged_out, connect_failure
	BanCode    int       `json:"ban_code,omitempty"`    // temp_banned
	BanExpires time.Time `json:"ban_expires,omitempty"` // temp_banned
}

type ConnectionConnectedPayload         = ConnectionEventData
type ConnectionDisconnectedPayload      = ConnectionEventData
type ConnectionLoggedOutPayload         = ConnectionEventData
type ConnectionTempBannedPayload        = ConnectionEventData
type ConnectionStreamReplacedPayload    = ConnectionEventData
type ConnectionStreamErrorPayload       = ConnectionEventData
type ConnectionConnectFailurePayload    = ConnectionEventData
type ConnectionKeepaliveTimeoutPayload  = ConnectionEventData
type ConnectionKeepaliveRestoredPayload = ConnectionEventData
type ConnectionClientOutdatedPayload    = ConnectionEventData
type ConnectionPairedPayload            = ConnectionEventData
type ConnectionManualReconnectPayload   = ConnectionEventData
