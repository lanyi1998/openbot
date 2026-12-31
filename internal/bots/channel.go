package bots

import (
	"time"

	"project/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
		run.ChannelID = binding.ID
		run.ChannelEvent = &in.Event
		run.ChannelRoute = in.Route
		if err := queueChannelReply(tx, run, in.Text); err != nil {
			return err
		}
	}
	return tx.Model(&run).Updates(updates).Error
}

// Resolve destinations at completion, regardless of which client created the
// routine. Normal replies remain tied to their original incoming message.
func queueChannelReply(tx *gorm.DB, run models.BotRun, reply string) error {
	if reply == "" {
		var count int64
		if err := replyFiles(tx, run.ID).Count(&count).Error; err != nil || count == 0 {
			return err
		}
	}
	var bindings []models.ChannelBinding
	query := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("bot_id = ? AND user_id = ?", run.BotID, run.UserID)
	if run.RoutineID != "" {
		query = query.Where("status = ?", "connected")
	} else {
		if run.ChannelEvent == nil || run.ChannelRoute == "" {
			return nil
		}
		query = query.Where("id = ? AND status IN ?", run.ChannelID, []string{"connected", "paused"})
	}
	if err := query.Find(&bindings).Error; err != nil {
		return err
	}
	if len(bindings) == 0 {
		return nil
	}
	now := time.Now()
	jobs := make([]models.ChannelDelivery, 0, len(bindings))
	for _, b := range bindings {
		job := models.ChannelDelivery{ChannelID: b.ID, UserID: run.UserID, BotID: run.BotID, RunID: run.ID, ChannelReply: reply, DeliveryAt: now}
		if run.RoutineID == "" {
			job.ChannelEvent, job.ChannelRoute = *run.ChannelEvent, run.ChannelRoute
		}
		jobs = append(jobs, job)
	}
	return tx.Create(&jobs).Error
}

// Only files explicitly published by the assistant may leave through a channel.
func replyFiles(tx *gorm.DB, runID string) *gorm.DB {
	messages := tx.Model(&models.BotMessage{}).Select("id").Where("run_id = ? AND role = ?", runID, "assistant")
	return tx.Model(&models.BotAttachment{}).Where("run_id = ? AND message_id IN (?)", runID, messages)
}

func (s Store) ChannelReplies(run models.ChannelDelivery) ([]models.BotAttachment, error) {
	var items []models.BotAttachment
	err := replyFiles(s.DB, run.RunID).Where("user_id = ? AND bot_id = ?", run.UserID, run.BotID).Order("message_id,position,id").Find(&items).Error
	return items, err
}
