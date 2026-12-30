package bots

import (
	"time"

	"project/internal/models"

	"gorm.io/gorm"
)

type ChannelInput struct {
	Event, Route, Text string
	Files              []models.BotAttachment
	Rejected           bool
}

// EnqueueChannel runs inside the transaction that advances the receive cursor.
// Each external event owns a run, even if another endpoint is currently active.
func EnqueueChannel(tx *gorm.DB, binding models.ChannelBinding, in ChannelInput) error {
	bot, err := (Store{DB: tx}).Bot(binding.UserID, binding.BotID)
	if err != nil {
		return err
	}
	run, err := enqueue(tx, bot, in.Text, "")
	if err != nil {
		return err
	}
	if err = saveRunAttachments(tx, run, in.Files); err != nil {
		return err
	}
	updates := map[string]any{"channel_id": binding.ID, "channel_event": in.Event, "channel_route": in.Route}
	if in.Rejected {
		updates["status"] = Failed
		updates["finished_at"] = time.Now()
		updates["error"] = in.Text
		updates["channel_reply"] = in.Text
		updates["delivery_at"] = time.Now()
	}
	return tx.Model(&run).Updates(updates).Error
}

// Unbinding clears the route even for queued and running tasks. A completion
// racing with unbind must never recreate that task's delivery.
func queueChannelReply(tx *gorm.DB, runID, reply string) error {
	if reply == "" {
		var count int64
		if err := replyFiles(tx, runID).Count(&count).Error; err != nil || count == 0 {
			return err
		}
	}
	return tx.Model(&models.BotRun{}).Where("id = ? AND channel_route <> ''", runID).Updates(map[string]any{"channel_reply": reply, "delivery_at": time.Now()}).Error
}

// Only files explicitly published by the assistant may leave through a channel.
func replyFiles(tx *gorm.DB, runID string) *gorm.DB {
	messages := tx.Model(&models.BotMessage{}).Select("id").Where("run_id = ? AND role = ?", runID, "assistant")
	return tx.Model(&models.BotAttachment{}).Where("run_id = ? AND message_id IN (?)", runID, messages)
}

func (s Store) ChannelReplies(run models.BotRun) ([]models.BotAttachment, error) {
	var items []models.BotAttachment
	err := replyFiles(s.DB, run.ID).Where("user_id = ? AND bot_id = ?", run.UserID, run.BotID).Order("message_id,position,id").Find(&items).Error
	return items, err
}
