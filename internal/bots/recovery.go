package bots

import (
	"time"

	"project/internal/models"

	"gorm.io/gorm"
)

const maxRestartRetries = 3

// Called once after the old runtimes have stopped, before dispatching new work.
func recoverRuns(tx *gorm.DB) error {
	runningIDs := tx.Model(&models.BotRun{}).Select("id").Where("status = ?", Running)
	for _, model := range []any{&models.BotToolEvent{}, &models.BotToolUsage{}} {
		if err := tx.Model(model).Where("status = ? AND run_id IN (?)", Running, runningIDs).Update("status", "interrupted").Error; err != nil {
			return err
		}
	}
	now := time.Now()
	if err := tx.Model(&models.GroupTurn{}).Where("status = ?", Running).Updates(map[string]any{
		"status": Failed, "error": "Execution interrupted by server restart", "failure_stage": "Server recovery", "finished_at": now,
	}).Error; err != nil {
		return err
	}
	// A Bot's linked group session is owned and finalized by its parent, never dispatched independently.
	for _, model := range []any{&models.BotRun{}, &models.GroupRun{}} {
		updates := map[string]any{"status": Queued, "started_at": nil, "restart_count": gorm.Expr("restart_count + 1")}
		query := tx.Model(model).Where("status = ? AND restart_count < ?", Running, maxRestartRetries)
		if _, bot := model.(*models.BotRun); bot {
			updates["claimed"] = false
		} else {
			query = query.Where("parent_run_id = ''")
		}
		if err := query.Updates(updates).Error; err != nil {
			return err
		}
	}
	failure := map[string]any{"status": Failed, "error": "Execution interrupted by server restart", "failure_stage": "Server recovery", "failure_detail": "Restart retry limit reached", "finished_at": now}
	if err := tx.Model(&models.BotRun{}).Where("status = ?", Running).Updates(failure).Error; err != nil {
		return err
	}
	parents := tx.Model(&models.BotRun{}).Select("id").Where("status = ?", Queued)
	return tx.Model(&models.GroupRun{}).Where("status = ? AND (parent_run_id = '' OR parent_run_id NOT IN (?))", Running, parents).Updates(failure).Error
}
