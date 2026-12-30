package bots

import (
	"errors"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Store) EnqueueWithAttachments(user uint64, id, content string, files []models.BotAttachment) (models.BotRun, error) {
	content = strings.TrimSpace(content)
	if (content == "" && len(files) == 0) || len([]rune(content)) > 16000 || len(files) > attachments.MaxFiles {
		return models.BotRun{}, ErrInvalid
	}
	var total int64
	for _, file := range files {
		if file.UserID != user || file.BotID != id || file.ID == "" || file.Size < 0 || file.Size > attachments.MaxFileSize {
			return models.BotRun{}, ErrInvalid
		}
		total += file.Size
	}
	if total > attachments.MaxMessageSize {
		return models.BotRun{}, ErrInvalid
	}
	var run models.BotRun
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		bot, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(user, id)
		if err != nil {
			return err
		}
		var active models.BotRun
		err = tx.Where("user_id = ? AND bot_id = ? AND status = ?", user, id, Running).Where("COALESCE(channel_id, '') = ''").Order("created_at, id").First(&active).Error
		switch {
		case err == nil:
			// A message sent while the Bot is working is delivered into the active run.
			message := models.BotMessage{Type: models.MessageTypeNormal, UserID: user, BotID: id, RunID: active.ID, Role: "user", Content: content}
			if err := tx.Create(&message).Error; err != nil {
				return err
			}
			for i := range files {
				files[i].RunID = active.ID
				files[i].MessageID = message.ID
				files[i].Position = i
			}
			if len(files) > 0 {
				if err := tx.Create(&files).Error; err != nil {
					return err
				}
			}
			run = active
			return tx.Model(&bot).Update("updated_at", time.Now()).Error
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		run, err = enqueue(tx, bot, content, "")
		if err != nil {
			return err
		}
		return saveRunAttachments(tx, run, files)
	})
	return run, err
}

func (s Store) Attachment(user uint64, botID, attachmentID string) (models.BotAttachment, error) {
	var item models.BotAttachment
	if _, err := s.Bot(user, botID); err != nil {
		return item, err
	}
	err := s.DB.Where("user_id = ? AND bot_id = ? AND id = ?", user, botID, attachmentID).First(&item).Error
	return item, err
}

func (s Store) RunAttachments(run models.BotRun) ([]models.BotAttachment, error) {
	files := []models.BotAttachment{}
	err := s.DB.Where("user_id = ? AND bot_id = ? AND run_id = ? AND message_id = ?", run.UserID, run.BotID, run.ID, run.MessageID).Order("message_id,position,created_at,id").Find(&files).Error
	return files, err
}

func (s Store) filesByMessage(user uint64, ids []uint64) (map[uint64][]models.BotAttachment, error) {
	grouped := map[uint64][]models.BotAttachment{}
	if len(ids) == 0 {
		return grouped, nil
	}
	var files []models.BotAttachment
	if err := s.DB.Where("user_id = ? AND message_id IN ?", user, ids).Order("message_id,position,created_at,id").Find(&files).Error; err != nil {
		return nil, err
	}
	for _, file := range files {
		grouped[file.MessageID] = append(grouped[file.MessageID], file)
	}
	return grouped, nil
}

func (s Store) attachMessages(user uint64, messages []models.BotMessage) error {
	if len(messages) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(messages))
	for _, message := range messages {
		ids = append(ids, message.ID)
	}
	grouped, err := s.filesByMessage(user, ids)
	if err != nil {
		return err
	}
	for i := range messages {
		messages[i].Attachments = grouped[messages[i].ID]
	}
	return nil
}

func (s Store) PublishAttachment(run models.BotRun, item models.BotAttachment) error {
	if item.UserID != run.UserID || item.BotID != run.BotID || item.ID == "" || item.Size < 0 || item.Size > attachments.MaxFileSize {
		return ErrInvalid
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(run.UserID, run.BotID); err != nil {
			return err
		}
		var active models.BotRun
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND bot_id = ? AND status = ?", run.ID, run.UserID, run.BotID, Running).First(&active).Error
		if err != nil {
			return err
		}
		var sent struct {
			Count int64
			Total int64
		}
		if err := tx.Table("bot_attachments AS a").
			Select("COUNT(*) AS count, COALESCE(SUM(a.size),0) AS total").
			Joins("JOIN bot_messages AS m ON m.id = a.message_id").
			Where("a.user_id = ? AND a.bot_id = ? AND a.run_id = ? AND a.message_id <> ? AND m.role = ?", run.UserID, run.BotID, run.ID, run.MessageID, "assistant").Scan(&sent).Error; err != nil {
			return err
		}
		if sent.Count >= attachments.MaxFiles || sent.Total+item.Size > attachments.MaxMessageSize {
			return ErrInvalid
		}
		message := models.BotMessage{Type: models.MessageTypeNormal, UserID: run.UserID, BotID: run.BotID, RunID: run.ID, Role: "assistant"}
		if err := tx.Create(&message).Error; err != nil {
			return err
		}
		item.RunID, item.MessageID = run.ID, message.ID
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		return tx.Model(&models.Bot{}).Where("user_id = ? AND id = ?", run.UserID, run.BotID).Update("updated_at", time.Now()).Error
	})
}

func saveRunAttachments(tx *gorm.DB, run models.BotRun, files []models.BotAttachment) error {
	for i := range files {
		files[i].RunID = run.ID
		files[i].MessageID = run.MessageID
		files[i].Position = i
	}
	if len(files) > 0 {
		return tx.Create(&files).Error
	}
	return nil
}
