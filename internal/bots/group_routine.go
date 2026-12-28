package bots

import (
	"errors"
	"strings"
	"time"

	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Store) GroupRoutines(user uint64, groupID string) ([]models.GroupRoutine, error) {
	if _, err := s.Group(user, groupID); err != nil {
		return nil, err
	}
	result := []models.GroupRoutine{}
	err := s.DB.Where("user_id = ? AND group_id = ?", user, groupID).Order("created_at").Find(&result).Error
	return result, err
}

func (s Store) SaveGroupRoutine(user uint64, groupID, routineID string, f RoutineForm) (models.GroupRoutine, error) {
	f.Name, f.Prompt = strings.TrimSpace(f.Name), strings.TrimSpace(f.Prompt)
	if f.Name == "" || len([]rune(f.Name)) > 100 || f.Prompt == "" || len([]rune(f.Prompt)) > 8000 {
		return models.GroupRoutine{}, ErrInvalid
	}
	expression, err := s.routineCron(user, routineID, f.Cron)
	if err != nil {
		return models.GroupRoutine{}, err
	}
	next, err := nextRoutineTime(expression, f.IntervalMinutes, time.Now())
	if err != nil {
		return models.GroupRoutine{}, err
	}
	routine := models.GroupRoutine{ID: routineID, UserID: user, GroupID: groupID, Name: f.Name, Prompt: f.Prompt, Cron: expression, IntervalMinutes: f.IntervalMinutes, Enabled: f.Enabled, NextRunAt: next}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var group models.GroupChat
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ?", user, groupID).First(&group).Error; err != nil {
			return err
		}
		if routineID == "" {
			routine.ID = uuid.NewString()
			return tx.Create(&routine).Error
		}
		result := tx.Model(&models.GroupRoutine{}).Where("user_id = ? AND group_id = ? AND id = ?", user, groupID, routineID).Updates(map[string]any{"name": f.Name, "prompt": f.Prompt, "cron": expression, "interval_minutes": f.IntervalMinutes, "enabled": f.Enabled, "next_run_at": routine.NextRunAt})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Where("user_id = ? AND group_id = ? AND id = ?", user, groupID, routineID).First(&routine).Error
	})
	return routine, err
}

func (s Store) DeleteGroupRoutine(user uint64, groupID, routineID string) error {
	if _, err := s.Group(user, groupID); err != nil {
		return err
	}
	result := s.DB.Where("user_id = ? AND group_id = ? AND id = ?", user, groupID, routineID).Delete(&models.GroupRoutine{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func scheduleGroupRoutines(tx *gorm.DB, now time.Time) error {
	var routines []models.GroupRoutine
	if err := tx.Where("enabled = ? AND next_run_at <= ?", true, now).Order("next_run_at").Limit(50).Find(&routines).Error; err != nil {
		return err
	}
	for _, routine := range routines {
		var group models.GroupChat
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ?", routine.UserID, routine.GroupID).First(&group).Error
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
		result := tx.Model(&models.GroupRoutine{}).Where("id = ? AND enabled = ? AND next_run_at = ?", routine.ID, true, routine.NextRunAt).Update("next_run_at", next)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		var count int64
		if err := tx.Model(&models.GroupRun{}).Where("user_id = ? AND group_id = ? AND routine_id = ? AND status IN ?", routine.UserID, routine.GroupID, routine.ID, []string{Queued, Running}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		message := models.GroupMessage{Type: models.MessageTypeRoutine, UserID: routine.UserID, GroupID: routine.GroupID, SenderType: models.GroupSenderSystem, Content: "[Routine: " + routine.Name + "]\n" + routine.Prompt}
		if err := tx.Create(&message).Error; err != nil {
			return err
		}
		run := models.GroupRun{ID: uuid.NewString(), UserID: routine.UserID, GroupID: routine.GroupID, RoutineID: routine.ID, TriggerMessageID: message.ID, Status: Queued}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		if err := tx.Model(&message).Update("run_id", run.ID).Error; err != nil {
			return err
		}
		if err := tx.Model(&group).Update("updated_at", time.Now()).Error; err != nil {
			return err
		}
	}
	return nil
}
