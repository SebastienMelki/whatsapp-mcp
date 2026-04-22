package whatsapp

// handleContact processes contact info updates from app state sync.
func (c *Client) handleContact(upd ContactUpdate) {
	c.log.Debugf("Contact info updated: %s (FullName: %s, FirstName: %s)",
		upd.JID, upd.FullName, upd.FirstName)
	// contact info is stored in the adapter's contact cache — no additional
	// action needed here; getChatInfo() will retrieve it via LookupContact.
}

// handlePushName processes push name updates from WhatsApp.
func (c *Client) handlePushName(upd PushNameUpdate) {
	c.log.Debugf("Push name updated: %s -> %s", upd.JID, upd.NewPushName)
	// push name is stored in the adapter's contact cache — no additional
	// action needed here; getChatInfo() will retrieve it via LookupContact.
}
