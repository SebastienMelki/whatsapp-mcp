package whatsapp

import (
	"go.mau.fi/whatsmeow/types/events"

	"whatsapp-mcp/storage/messaging"
)

// handleGroupInfo processes group info updates like name changes.
func (c *Client) handleGroupInfo(evt *events.GroupInfo) {
	// update group name if changed
	if evt.Name != nil {
		groupJID := c.normalizeJID(evt.JID)

		chat := messaging.Chat{
			JID:             groupJID,
			PushName:        evt.Name.Name, // group name goes in PushName
			LastMessageTime: evt.Timestamp,
			IsGroup:         true,
		}

		if err := c.msgRepo.SaveChat(c.ctx, chat); err != nil {
			c.log.Errorf("Failed to update group name: %v", err)
			return
		}

		c.log.Infof("Updated group name: %s -> %s", evt.JID, evt.Name.Name)
	}
}
