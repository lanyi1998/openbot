package bots

import (
	"context"

	"project/internal/llm"
	"project/internal/mcpregistry"
	"project/internal/models"

	"gorm.io/gorm"
)

// invokeTool is the single recording and execution boundary used by MCP and local test runtimes.
func (s *Scheduler) invokeTool(ctx context.Context, run models.BotRun, bot models.Bot, remote mcpregistry.Tools, call llm.ToolCall, label string) (string, error) {
	event := models.BotToolEvent{UserID: run.UserID, BotID: run.BotID, RunID: run.ID, CallID: clip(call.ID, 200), ToolName: clip(call.Function.Name, 64), Arguments: clip(call.Function.Arguments, 8000), Status: Running}
	err := s.Store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		return tx.Create(&models.BotToolUsage{EventID: event.ID, UserID: run.UserID, BotID: run.BotID, BotName: bot.Name, RunID: run.ID, CallID: event.CallID, ToolName: event.ToolName, ToolLabel: clip(label, 200), Status: Running}).Error
	})
	if err != nil {
		return "", err
	}
	result, callErr := s.callTool(ctx, run, remote, call)
	status := Completed
	if callErr != nil {
		status = Failed
		result = "Tool unavailable or call failed."
	}
	result = clip(result, 6000)
	// Persist the outcome even if the client's request was cancelled during execution.
	err = s.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&event).Updates(map[string]any{"status": status, "result": result}).Error; err != nil {
			return err
		}
		return tx.Model(&models.BotToolUsage{}).Where("event_id = ?", event.ID).Update("status", status).Error
	})
	if err != nil {
		return "", err
	}
	return result, callErr
}
