package bots

import (
	"errors"
	"strings"
	"time"
	_ "time/tzdata"

	"project/internal/models"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	Queued    = "queued"
	Running   = "running"
	Completed = "completed"
	Failed    = "failed"
	Cancelled = "cancelled"
)

var ErrInvalid = errors.New("invalid input")
var ErrConflict = errors.New("resource is busy")
var ErrDuplicate = errors.New("name already exists")

type Store struct{ DB *gorm.DB }

type BotForm struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
}

func (f *BotForm) normalize() bool {
	f.Name = strings.TrimSpace(f.Name)
	f.Description = strings.TrimSpace(f.Description)
	return f.Name != "" && len([]rune(f.Name)) <= 100 && len([]rune(f.Description)) <= 8000 && len(f.Color) <= 16 && len(f.Icon) <= 24
}

func (s Store) Bot(user uint64, id string) (models.Bot, error) {
	var bot models.Bot
	err := s.DB.Where("user_id = ? AND id = ? AND deleting = ?", user, id, false).First(&bot).Error
	return bot, err
}

func (s Store) List(user uint64) ([]models.Bot, error) {
	result := []models.Bot{}
	if err := s.DB.Where("user_id = ? AND deleting = ?", user, false).Order("updated_at DESC").Find(&result).Error; err != nil || len(result) == 0 {
		return result, err
	}
	var latest []models.BotMessage
	lastIDs := s.DB.Model(&models.BotMessage{}).Select("MAX(id)").Where("user_id = ?", user).Group("bot_id")
	if err := s.DB.Where("user_id = ? AND id IN (?)", user, lastIDs).Find(&latest).Error; err != nil {
		return nil, err
	}
	if err := s.attachMessages(user, latest); err != nil {
		return nil, err
	}
	messages := make(map[string]*models.BotMessage, len(latest))
	for i := range latest {
		latest[i].Content = clip(latest[i].Content, 200)
		messages[latest[i].BotID] = &latest[i]
	}
	var runs []models.BotRun
	nextIDs := s.DB.Model(&models.BotRun{}).Select("MIN(message_id)").Where("user_id = ? AND status IN ?", user, []string{Queued, Running}).Group("bot_id")
	if err := s.DB.Where("user_id = ? AND message_id IN (?)", user, nextIDs).Find(&runs).Error; err != nil {
		return nil, err
	}
	pending := make(map[string]*models.BotRun, len(runs))
	for i := range runs {
		pending[runs[i].BotID] = &runs[i]
	}
	for i := range result {
		result[i].LastMessage = messages[result[i].ID]
		result[i].PendingRun = pending[result[i].ID]
	}
	return result, nil
}

func (s Store) Create(user uint64, form BotForm) (models.Bot, error) {
	if !form.normalize() {
		return models.Bot{}, ErrInvalid
	}
	var existing int64
	if err := s.DB.Model(&models.Bot{}).Where("user_id = ? AND deleting = ? AND LOWER(name) = LOWER(?)", user, false, form.Name).Count(&existing).Error; err != nil {
		return models.Bot{}, err
	}
	if existing > 0 {
		return models.Bot{}, ErrDuplicate
	}
	bot := models.Bot{ID: uuid.NewString(), UserID: user, Name: form.Name, Description: form.Description, Color: form.Color, Icon: form.Icon}
	err := s.DB.Create(&bot).Error
	return bot, err
}

func (s Store) Update(user uint64, id string, form BotForm) (models.Bot, error) {
	if !form.normalize() {
		return models.Bot{}, ErrInvalid
	}
	var existing int64
	if err := s.DB.Model(&models.Bot{}).Where("user_id = ? AND deleting = ? AND id <> ? AND LOWER(name) = LOWER(?)", user, false, id, form.Name).Count(&existing).Error; err != nil {
		return models.Bot{}, err
	}
	if existing > 0 {
		return models.Bot{}, ErrDuplicate
	}
	result := s.DB.Model(&models.Bot{}).Where("user_id = ? AND id = ? AND deleting = ?", user, id, false).Updates(map[string]any{
		"name": form.Name, "description": form.Description, "color": form.Color, "icon": form.Icon,
	})
	if result.Error != nil {
		return models.Bot{}, result.Error
	}
	if result.RowsAffected == 0 {
		return models.Bot{}, gorm.ErrRecordNotFound
	}
	return s.Bot(user, id)
}

func (s Store) Timeline(user uint64, id string, before uint64) ([]models.BotMessage, error) {
	if _, err := s.Bot(user, id); err != nil {
		return nil, err
	}
	result := []models.BotMessage{}
	query := s.DB.Where("user_id = ? AND bot_id = ?", user, id)
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	err := query.Order("id DESC").Limit(100).Find(&result).Error
	if err == nil {
		err = s.attachMessages(user, result)
	}
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result, err
}

func enqueue(tx *gorm.DB, bot models.Bot, content, routineID string) (models.BotRun, error) {
	run := models.BotRun{ID: uuid.NewString(), UserID: bot.UserID, BotID: bot.ID, RoutineID: routineID, Status: Queued}
	messageType := models.MessageTypeNormal
	if routineID != "" {
		messageType = models.MessageTypeRoutine
	}
	message := models.BotMessage{Type: messageType, UserID: bot.UserID, BotID: bot.ID, RunID: run.ID, Role: "user", Content: content}
	if err := tx.Create(&message).Error; err != nil {
		return run, err
	}
	run.MessageID = message.ID
	if err := tx.Create(&run).Error; err != nil {
		return run, err
	}
	return run, tx.Model(&bot).Update("updated_at", time.Now()).Error
}

func (s Store) Enqueue(user uint64, id, content string) (models.BotRun, error) {
	return s.EnqueueWithAttachments(user, id, content, nil)
}

func (s Store) Run(user uint64, botID, runID string) (models.BotRun, error) {
	var run models.BotRun
	if _, err := s.Bot(user, botID); err != nil {
		return run, err
	}
	err := s.DB.Where("user_id = ? AND bot_id = ? AND id = ?", user, botID, runID).First(&run).Error
	return run, err
}

func (s Store) Runs(user uint64, id string) ([]models.BotRun, error) {
	result := []models.BotRun{}
	if _, err := s.Bot(user, id); err != nil {
		return result, err
	}
	err := s.DB.Where("user_id = ? AND bot_id = ?", user, id).Order("created_at DESC").Limit(100).Find(&result).Error
	return result, err
}

func (s Store) Cancel(user uint64, id, runID string) error {
	return s.cancelWithReply(user, id, runID, "")
}

func (s Store) cancelWithReply(user uint64, id, runID, reply string) error {
	return s.cancelWithReplies(user, id, runID, []ReplySegment{{Content: reply}})
}

func (s Store) cancelWithReplies(user uint64, id, runID string, replies []ReplySegment) error {
	if _, err := s.Bot(user, id); err != nil {
		return err
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ? AND id = ? AND status IN ?", user, id, runID, []string{Queued, Running}).Updates(map[string]any{"status": Cancelled, "finished_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return saveAssistantReplies(tx, models.BotRun{ID: runID, UserID: user, BotID: id}, replies)
	})
}

func saveAssistantReply(tx *gorm.DB, run models.BotRun, content string) error {
	return saveAssistantReplies(tx, run, []ReplySegment{{Content: content}})
}

func saveAssistantReplies(tx *gorm.DB, run models.BotRun, contents []ReplySegment) error {
	for _, segment := range contents {
		if strings.TrimSpace(segment.Content) == "" {
			continue
		}
		if err := tx.Create(&models.BotMessage{Type: models.MessageTypeNormal, UserID: run.UserID, BotID: run.BotID, RunID: run.ID, Role: "assistant", Content: segment.Content, CreatedAt: segment.CreatedAt}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s Store) MarkDeleting(user uint64, id string) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Bot{}).Where("user_id = ? AND id = ?", user, id).Update("deleting", true)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ? AND status IN ?", user, id, []string{Queued, Running}).Updates(map[string]any{"status": Cancelled, "finished_at": time.Now()}).Error
	})
}

func (s Store) Remove(bot models.Bot) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var snapshot struct {
			TotalRuns    int64
			InputTokens  int64
			OutputTokens int64
		}
		if err := tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ?", bot.UserID, bot.ID).
			Select("COUNT(*) AS total_runs, COALESCE(SUM(input_tokens), 0) AS input_tokens, COALESCE(SUM(output_tokens), 0) AS output_tokens").
			Scan(&snapshot).Error; err != nil {
			return err
		}
		if err := tx.Create(&models.DeletedBotUsage{BotID: bot.ID, UserID: bot.UserID, Name: bot.Name, TotalRuns: snapshot.TotalRuns, InputTokens: snapshot.InputTokens, OutputTokens: snapshot.OutputTokens, DeletedAt: time.Now()}).Error; err != nil {
			return err
		}
		for _, model := range []any{&models.ChannelDelivery{}, &models.ChannelBinding{}, &models.BotAttachment{}, &models.BotMessage{}, &models.BotRun{}, &models.BotToolEvent{}, &models.BotMemory{}, &models.BotRoutine{}} {
			if err := tx.Where("user_id = ? AND bot_id = ?", bot.UserID, bot.ID).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("bot_id = ?", bot.ID).Delete(&models.GroupMember{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ? AND target_type = ? AND target_id = ?", bot.UserID, models.ShareTargetBot, bot.ID).Delete(&models.ChatShare{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.GroupChat{}).Where("user_id = ? AND coordinator_bot_id = ?", bot.UserID, bot.ID).Update("coordinator_bot_id", "").Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND id = ? AND deleting = ?", bot.UserID, bot.ID, true).Delete(&models.Bot{}).Error
	})
}

func (s Store) Memories(user uint64, id string) ([]models.BotMemory, error) {
	if _, err := s.Bot(user, id); err != nil {
		return nil, err
	}
	result := []models.BotMemory{}
	err := s.DB.Where("user_id = ? AND bot_id = ?", user, id).Order("updated_at DESC").Find(&result).Error
	return result, err
}

func (s Store) Remember(user uint64, id, topic, content string) error {
	topic, content = strings.TrimSpace(topic), strings.TrimSpace(content)
	if topic == "" || content == "" || len([]rune(topic)) > 120 || len([]rune(content)) > 4000 {
		return ErrInvalid
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(user, id); err != nil {
			return err
		}
		memory := models.BotMemory{ID: uuid.NewString(), UserID: user, BotID: id, Topic: topic, Content: content}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "bot_id"}, {Name: "topic"}}, DoUpdates: clause.AssignmentColumns([]string{"content", "updated_at"})}).Create(&memory).Error
	})
}

func (s Store) Forget(user uint64, id, memoryID string) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(user, id); err != nil {
			return err
		}
		result := tx.Where("user_id = ? AND bot_id = ? AND id = ?", user, id, memoryID).Delete(&models.BotMemory{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		// Summaries may have incorporated older memory; rebuild from conversation when necessary.
		return tx.Model(&models.Bot{}).Where("user_id = ? AND id = ?", user, id).Updates(map[string]any{"summary": "", "summary_through": 0}).Error
	})
}

func (s Store) Routines(user uint64, id string) ([]models.BotRoutine, error) {
	if _, err := s.Bot(user, id); err != nil {
		return nil, err
	}
	result := []models.BotRoutine{}
	err := s.DB.Where("user_id = ? AND bot_id = ?", user, id).Order("created_at").Find(&result).Error
	return result, err
}

type RoutineForm struct {
	Name            string `json:"name"`
	Prompt          string `json:"prompt"`
	Cron            string `json:"cron"`
	IntervalMinutes int    `json:"intervalMinutes"`
	Enabled         bool   `json:"enabled"`
}

func (s Store) SaveRoutine(user uint64, id, routineID string, f RoutineForm) (models.BotRoutine, error) {
	f.Name, f.Prompt = strings.TrimSpace(f.Name), strings.TrimSpace(f.Prompt)
	if f.Name == "" || len([]rune(f.Name)) > 100 || f.Prompt == "" || len([]rune(f.Prompt)) > 8000 {
		return models.BotRoutine{}, ErrInvalid
	}
	expression, err := s.routineCron(user, routineID, f.Cron)
	if err != nil {
		return models.BotRoutine{}, err
	}
	next, err := nextRoutineTime(expression, f.IntervalMinutes, time.Now())
	if err != nil {
		return models.BotRoutine{}, err
	}
	routine := models.BotRoutine{ID: routineID, UserID: user, BotID: id, Name: f.Name, Prompt: f.Prompt, Cron: expression, IntervalMinutes: f.IntervalMinutes, Enabled: f.Enabled, NextRunAt: next}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(user, id); err != nil {
			return err
		}
		if routineID == "" {
			routine.ID = uuid.NewString()
			return tx.Create(&routine).Error
		}
		result := tx.Model(&models.BotRoutine{}).Where("user_id = ? AND bot_id = ? AND id = ?", user, id, routineID).Updates(map[string]any{"name": f.Name, "prompt": f.Prompt, "cron": expression, "interval_minutes": f.IntervalMinutes, "enabled": f.Enabled, "next_run_at": routine.NextRunAt})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Where("user_id = ? AND bot_id = ? AND id = ?", user, id, routineID).First(&routine).Error
	})
	return routine, err
}

func (s Store) DeleteRoutine(user uint64, id, routineID string) error {
	if _, err := s.Bot(user, id); err != nil {
		return err
	}
	result := s.DB.Where("user_id = ? AND bot_id = ? AND id = ?", user, id, routineID).Delete(&models.BotRoutine{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s Store) Schedule(now time.Time) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var routines []models.BotRoutine
		if err := tx.Where("enabled = ? AND next_run_at <= ?", true, now).Order("next_run_at").Limit(50).Find(&routines).Error; err != nil {
			return err
		}
		for _, routine := range routines {
			bot, err := (Store{tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(routine.UserID, routine.BotID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			next, err := nextRoutineTime(routine.Cron, routine.IntervalMinutes, now)
			if err != nil {
				if err := tx.Model(&routine).Update("enabled", false).Error; err != nil {
					return err
				}
				continue
			}
			result := tx.Model(&models.BotRoutine{}).Where("id = ? AND enabled = ? AND next_run_at = ?", routine.ID, true, routine.NextRunAt).Update("next_run_at", next)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				continue
			}
			var count int64
			if err := tx.Model(&models.BotRun{}).Where("user_id = ? AND bot_id = ? AND routine_id = ? AND status IN ?", routine.UserID, routine.BotID, routine.ID, []string{Queued, Running}).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				if _, err := enqueue(tx, bot, "[Routine: "+routine.Name+"]\n"+routine.Prompt, routine.ID); err != nil {
					return err
				}
			}
		}
		return scheduleGroupRoutines(tx, now)
	})
}

// Pin new schedules to the user's zone. Existing unqualified schedules use UTC.
func (s Store) routineCron(user uint64, routineID, expression string) (string, error) {
	expression = strings.TrimSpace(expression)
	if strings.HasPrefix(expression, "CRON_TZ=") || strings.HasPrefix(expression, "TZ=") {
		if !strings.Contains(expression, " ") {
			return "", ErrInvalid
		}
		return expression, nil
	}
	if expression == "" || routineID != "" {
		return expression, nil
	}
	var account models.User
	if err := s.DB.Select("time_zone").Where("id = ?", user).Find(&account).Error; err != nil {
		return "", err
	}
	if account.TimeZone == "" {
		return expression, nil
	}
	return "CRON_TZ=" + account.TimeZone + " " + expression, nil
}

func nextRoutineTime(expression string, interval int, now time.Time) (time.Time, error) {
	if expression == "" {
		if interval < 1 || interval > 525600 {
			return time.Time{}, ErrInvalid
		}
		return now.Add(time.Duration(interval) * time.Minute), nil
	}
	if len(expression) > 120 {
		return time.Time{}, ErrInvalid
	}
	schedule, err := cron.ParseStandard(expression)
	if err != nil {
		return time.Time{}, ErrInvalid
	}
	next := schedule.Next(now.UTC())
	if next.IsZero() {
		return time.Time{}, ErrInvalid
	}
	return next, nil
}

func (s Store) ToolEvents(user uint64, botID, runID string) ([]models.BotToolEvent, error) {
	if _, err := s.Run(user, botID, runID); err != nil {
		return nil, err
	}
	events := []models.BotToolEvent{}
	err := s.DB.Where("user_id = ? AND bot_id = ? AND run_id = ?", user, botID, runID).Order("id").Find(&events).Error
	return events, err
}

func (s Store) ForgetTopic(user uint64, botID, topic string) error {
	var memory models.BotMemory
	err := s.DB.Where("user_id = ? AND bot_id = ? AND topic = ?", user, botID, strings.TrimSpace(topic)).First(&memory).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Forget(user, botID, memory.ID)
}
