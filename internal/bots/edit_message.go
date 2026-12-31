package bots

import (
	"strings"
	"time"

	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EditAndResend replaces a user message and regenerates the conversation from it.
// Messages after the edited message and their files are removed.
func (s Store) EditAndResend(user uint64, botID string, messageID uint64, content string) (models.BotRun, []models.BotAttachment, error) {
	content = strings.TrimSpace(content)
	var run models.BotRun
	var removed []models.BotAttachment
	if len([]rune(content)) > 16000 {
		return run, removed, ErrInvalid
	}
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var bot models.Bot
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ? AND deleting = ?", user, botID, false).First(&bot).Error; err != nil {
			return err
		}
		var active int64
		if err := tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ? AND status IN ?", user, botID, []string{Queued, Running}).Count(&active).Error; err != nil {
			return err
		}
		if active > 0 {
			return ErrConflict
		}
		var message models.BotMessage
		if err := tx.Where("user_id = ? AND bot_id = ? AND id = ? AND role = ?", user, botID, messageID, "user").First(&message).Error; err != nil {
			return err
		}
		var attachmentCount int64
		if err := tx.Model(&models.BotAttachment{}).Where("user_id = ? AND bot_id = ? AND message_id = ?", user, botID, messageID).Count(&attachmentCount).Error; err != nil {
			return err
		}
		if content == "" && attachmentCount == 0 {
			return ErrInvalid
		}
		runSet := map[string]bool{}
		if message.RunID != "" {
			runSet[message.RunID] = true
		}
		var moreRunIDs []string
		if err := tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ? AND message_id >= ?", user, botID, messageID).Pluck("id", &moreRunIDs).Error; err != nil {
			return err
		}
		for _, id := range moreRunIDs {
			runSet[id] = true
		}
		var laterRunIDs []string
		if err := tx.Model(&models.BotMessage{}).Where("user_id = ? AND bot_id = ? AND id > ? AND run_id <> ''", user, botID, messageID).Distinct().Pluck("run_id", &laterRunIDs).Error; err != nil {
			return err
		}
		for _, id := range laterRunIDs {
			runSet[id] = true
		}
		runIDs := make([]string, 0, len(runSet))
		for id := range runSet {
			if id != "" {
				runIDs = append(runIDs, id)
			}
		}
		if len(runIDs) > 0 {
			if err := tx.Where("user_id = ? AND bot_id = ? AND run_id IN ?", user, botID, runIDs).Delete(&models.ChannelDelivery{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? AND bot_id = ? AND run_id IN ?", user, botID, runIDs).Delete(&models.BotToolEvent{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? AND bot_id = ? AND id IN ?", user, botID, runIDs).Delete(&models.BotRun{}).Error; err != nil {
				return err
			}
		}
		messageIDSet := map[uint64]bool{}
		var laterIDs []uint64
		if err := tx.Model(&models.BotMessage{}).Where("user_id = ? AND bot_id = ? AND id > ?", user, botID, messageID).Pluck("id", &laterIDs).Error; err != nil {
			return err
		}
		for _, id := range laterIDs {
			messageIDSet[id] = true
		}
		if len(runIDs) > 0 {
			var runMessageIDs []uint64
			if err := tx.Model(&models.BotMessage{}).Where("user_id = ? AND bot_id = ? AND run_id IN ? AND id <> ?", user, botID, runIDs, messageID).Pluck("id", &runMessageIDs).Error; err != nil {
				return err
			}
			for _, id := range runMessageIDs {
				messageIDSet[id] = true
			}
		}
		deleteIDs := make([]uint64, 0, len(messageIDSet))
		for id := range messageIDSet {
			deleteIDs = append(deleteIDs, id)
		}
		if len(deleteIDs) > 0 {
			if err := tx.Where("user_id = ? AND bot_id = ? AND message_id IN ?", user, botID, deleteIDs).Find(&removed).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? AND bot_id = ? AND message_id IN ?", user, botID, deleteIDs).Delete(&models.BotAttachment{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? AND bot_id = ? AND id IN ?", user, botID, deleteIDs).Delete(&models.BotMessage{}).Error; err != nil {
				return err
			}
		}
		run = models.BotRun{ID: uuid.NewString(), UserID: user, BotID: botID, MessageID: messageID, Status: Queued}
		now := time.Now()
		if err := tx.Model(&models.BotMessage{}).Where("user_id = ? AND bot_id = ? AND id = ?", user, botID, messageID).
			Updates(map[string]any{"type": models.MessageTypeNormal, "content": content, "run_id": run.ID, "created_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.BotAttachment{}).Where("user_id = ? AND bot_id = ? AND message_id = ?", user, botID, messageID).
			Update("run_id", run.ID).Error; err != nil {
			return err
		}
		updates := map[string]any{"updated_at": now}
		if bot.SummaryThrough >= messageID {
			updates["summary"] = ""
			updates["summary_through"] = 0
		}
		if err := tx.Model(&models.Bot{}).Where("user_id = ? AND id = ?", user, botID).Updates(updates).Error; err != nil {
			return err
		}
		return nil
	})
	return run, removed, err
}
