package bots

import (
	"time"

	"project/internal/models"

	"gorm.io/gorm"
)

type ChannelInput struct {
	Event, Route, Text string
}

// EnqueueChannel runs inside the transaction that advances the receive cursor.
// Each external event owns a run, even if another endpoint is currently active.
func EnqueueChannel(tx *gorm.DB, binding models.ChannelBinding, in ChannelInput) error {
	bot, err := (Store{DB: tx}).Bot(binding.UserID, binding.BotID)
	if err != nil {
		return err
	}
	var count int64
	if err = tx.Model(&models.BotRun{}).Where("channel_event = ?", in.Event).Count(&count).Error; err != nil || count > 0 {
		return err
	}
	run, err := enqueue(tx, bot, in.Text, "")
	if err != nil {
		return err
	}
	return tx.Model(&run).Updates(map[string]any{"channel_id": binding.ID, "channel_event": in.Event, "channel_route": in.Route}).Error
}

// Unbinding clears the route even for queued and running tasks. A completion
// racing with unbind must never recreate that task's delivery.
func queueChannelReply(tx *gorm.DB, runID, reply string) error {
	if reply == "" {
		return nil
	}
	return tx.Model(&models.BotRun{}).Where("id = ? AND channel_route <> ''", runID).Updates(map[string]any{"channel_reply": reply, "delivery_at": time.Now()}).Error
}
