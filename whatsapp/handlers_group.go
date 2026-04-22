package whatsapp

import "whatsapp-mcp/storage/messaging"

// handleGroupInfo processes group info updates like name changes.
func (c *Client) handleGroupInfo(chg GroupInfoChange) {
	if chg.Name == "" {
		return
	}

	// Mint a correlation id at event ingress (D-5).
	ctx := WithCorrelationID(c.ctx, newCorrelationID())
	groupJID := c.normalizeJID(ctx, chg.JID).String()

	chat := messaging.Chat{
		JID:             groupJID,
		PushName:        chg.Name, // group name goes in PushName
		LastMessageTime: chg.Timestamp,
		IsGroup:         true,
	}

	if err := c.msgRepo.SaveChat(ctx, chat); err != nil {
		c.log.Errorf("Failed to update group name: %v", err)
		return
	}

	c.log.Infof("Updated group name: %s -> %s", chg.JID, chg.Name)
}
