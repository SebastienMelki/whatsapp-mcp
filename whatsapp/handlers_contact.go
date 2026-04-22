package whatsapp

import (
	"go.mau.fi/whatsmeow/types/events"
)

// handleContact processes contact info updates from app state sync.
func (c *Client) handleContact(evt *events.Contact) {
	c.log.Debugf("Contact info updated: %s (FullName: %s, FirstName: %s)",
		evt.JID, evt.Action.GetFullName(), evt.Action.GetFirstName())
	// contact info is automatically stored by whatsmeow in the contact store
	// no additional action needed - getChatInfo() will retrieve it
}

// handlePushName processes push name updates from WhatsApp.
func (c *Client) handlePushName(evt *events.PushName) {
	c.log.Debugf("Push name updated: %s -> %s", evt.JID, evt.NewPushName)
	// push name is automatically stored by whatsmeow in the contact store
	// no additional action needed - getChatInfo() will retrieve it
}
