package bots

import (
	"encoding/json"
	"errors"
	"strings"

	"project/internal/models"

	"gorm.io/gorm"
)

func (s *Scheduler) callCreateBot(run models.BotRun, raw string) (string, error) {
	if len(raw) > 16<<10 {
		return "", ErrInvalid
	}
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Color       string `json:"color"`
		Icon        string `json:"icon"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return "", ErrInvalid
	}
	if strings.TrimSpace(input.Color) == "" {
		input.Color = "blue"
	}
	if strings.TrimSpace(input.Icon) == "" {
		input.Icon = "qq-animal-01"
	}
	bot, err := s.Store.Create(run.UserID, BotForm{Name: input.Name, Description: input.Description, Color: input.Color, Icon: input.Icon})
	if err != nil {
		if errors.Is(err, ErrDuplicate) {
			return "A Bot with that name already exists.", nil
		}
		return "", err
	}
	result, _ := json.Marshal(map[string]any{"botId": bot.ID, "name": bot.Name})
	return string(result), nil
}

func (s *Scheduler) callListBots(run models.BotRun) (string, error) {
	var bots []models.Bot
	if err := s.Store.DB.Where("user_id = ? AND deleting = ?", run.UserID, false).Order("updated_at DESC").Limit(50).Find(&bots).Error; err != nil {
		return "", err
	}
	items := make([]map[string]any, 0, len(bots))
	for _, bot := range bots {
		items = append(items, map[string]any{"botId": bot.ID, "name": bot.Name, "description": clip(bot.Description, 200)})
	}
	result, _ := json.Marshal(map[string]any{"bots": items})
	return string(result), nil
}

func (s *Scheduler) callCreateGroup(run models.BotRun, raw string) (string, error) {
	if len(raw) > 64<<10 {
		return "", ErrInvalid
	}
	var input struct {
		Name             string   `json:"name"`
		Description      string   `json:"description"`
		Rules            string   `json:"rules"`
		BotIDs           []string `json:"bot_ids"`
		CoordinatorBotID string   `json:"coordinator_bot_id"`
		InitialTask      string   `json:"initial_task"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return "", ErrInvalid
	}
	coordinator := strings.TrimSpace(input.CoordinatorBotID)
	if coordinator == "" {
		coordinator = run.BotID
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(input.BotIDs)+2)
	if coordinator == run.BotID && !seen[run.BotID] {
		seen[run.BotID] = true
		ids = append(ids, run.BotID)
	}
	for _, rawID := range input.BotIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	// The Bot creating a group is always a member so members can report back to it.
	if !seen[run.BotID] {
		seen[run.BotID] = true
		ids = append(ids, run.BotID)
	}
	group, err := s.Store.CreateGroup(run.UserID, GroupForm{Name: input.Name, Description: input.Description, Rules: input.Rules, CoordinatorBotID: coordinator, BotIDs: ids})
	if err != nil {
		if errors.Is(err, ErrDuplicate) {
			return "A group with that name already exists. Use update_group to modify the existing group.", nil
		}
		return "", err
	}
	response := map[string]any{"groupId": group.ID, "name": group.Name, "coordinatorBotId": group.CoordinatorBotID, "members": group.Members}
	if task := strings.TrimSpace(input.InitialTask); task != "" {
		bot, botErr := s.Store.Bot(run.UserID, run.BotID)
		botName := ""
		if botErr == nil {
			botName = bot.Name
		}
		result, taskErr := s.Store.EnqueueGroupTask(run.UserID, group.ID, run.BotID, botName, task)
		if taskErr != nil {
			return "", taskErr
		}
		s.Wake()
		response["runId"] = result.Run.ID
		response["taskQueued"] = true
		response["async"] = true
		response["note"] = "Group task queued. It runs asynchronously in the background; do not wait, poll, or send progress updates about it in this conversation."
	}
	encoded, _ := json.Marshal(response)
	return string(encoded), nil
}

func (s *Scheduler) callSendGroupTask(run models.BotRun, raw string) (string, error) {
	if len(raw) > 64<<10 {
		return "", ErrInvalid
	}
	var input struct {
		GroupID string `json:"group_id"`
		Content string `json:"content"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil || strings.TrimSpace(input.GroupID) == "" {
		return "", ErrInvalid
	}
	group, err := s.Store.Group(run.UserID, strings.TrimSpace(input.GroupID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "Group not found.", nil
		}
		return "", err
	}
	bot, _ := s.Store.Bot(run.UserID, run.BotID)
	result, err := s.Store.EnqueueGroupTask(run.UserID, group.ID, run.BotID, bot.Name, input.Content)
	if err != nil {
		return "", err
	}
	s.Wake()
	encoded, _ := json.Marshal(map[string]any{"groupId": group.ID, "runId": result.Run.ID, "queued": true, "async": true, "note": "Group task queued. It runs asynchronously in the background; do not wait, poll, or send progress updates about it in this conversation."})
	return string(encoded), nil
}

func (s *Scheduler) callUpdateGroup(run models.BotRun, raw string) (string, error) {
	if len(raw) > 64<<10 {
		return "", ErrInvalid
	}
	var input struct {
		GroupID          string   `json:"group_id"`
		Name             *string  `json:"name"`
		Description      *string  `json:"description"`
		Rules            *string  `json:"rules"`
		CoordinatorBotID *string  `json:"coordinator_bot_id"`
		BotIDs           []string `json:"bot_ids"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil || strings.TrimSpace(input.GroupID) == "" {
		return "", ErrInvalid
	}
	group, err := s.Store.Group(run.UserID, strings.TrimSpace(input.GroupID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "Group not found.", nil
		}
		return "", err
	}
	form := GroupForm{Name: group.Name, Description: group.Description, Rules: group.Rules, CoordinatorBotID: group.CoordinatorBotID}
	if input.Name != nil {
		form.Name = *input.Name
	}
	if input.Description != nil {
		form.Description = *input.Description
	}
	if input.Rules != nil {
		form.Rules = *input.Rules
	}
	if input.CoordinatorBotID != nil {
		form.CoordinatorBotID = strings.TrimSpace(*input.CoordinatorBotID)
	}
	var members []models.GroupMember
	if err := s.Store.DB.Where("group_id = ?", group.ID).Order("position, id").Find(&members).Error; err != nil {
		return "", err
	}
	for _, member := range members {
		form.BotIDs = append(form.BotIDs, member.BotID)
	}
	if input.BotIDs != nil {
		form.BotIDs = input.BotIDs
	}
	updated, err := s.Store.UpdateGroup(run.UserID, group.ID, form)
	if err != nil {
		if errors.Is(err, ErrDuplicate) {
			return "A group with that name already exists.", nil
		}
		return "", err
	}
	encoded, _ := json.Marshal(map[string]any{"groupId": updated.ID, "name": updated.Name, "coordinatorBotId": updated.CoordinatorBotID, "updated": true})
	return string(encoded), nil
}

func (s *Scheduler) callDeleteGroup(run models.BotRun, raw string) (string, error) {
	if len(raw) > 16<<10 {
		return "", ErrInvalid
	}
	var input struct {
		GroupID string `json:"group_id"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil || strings.TrimSpace(input.GroupID) == "" {
		return "", ErrInvalid
	}
	groupID := strings.TrimSpace(input.GroupID)
	if _, err := s.Store.Group(run.UserID, groupID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "Group not found.", nil
		}
		return "", err
	}
	if err := s.DeleteGroup(run.UserID, groupID); err != nil {
		if errors.Is(err, ErrConflict) {
			return "Group has an active or queued run and cannot be deleted right now.", nil
		}
		return "", err
	}
	encoded, _ := json.Marshal(map[string]any{"groupId": groupID, "deleted": true})
	return string(encoded), nil
}

func (s *Scheduler) callHandoffToBot(run models.BotRun, raw string) (string, error) {
	if len(raw) > 64<<10 {
		return "", ErrInvalid
	}
	var input struct {
		BotID   string `json:"bot_id"`
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return "", ErrInvalid
	}
	ref := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input.BotID), "@"))
	message := strings.TrimSpace(input.Message)
	if ref == "" || message == "" || len([]rune(message)) > 15000 {
		return "", ErrInvalid
	}
	var target models.Bot
	err := s.Store.DB.Where("user_id = ? AND deleting = ? AND (id = ? OR LOWER(name) = LOWER(?))", run.UserID, false, ref, ref).First(&target).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "Target Bot not found.", nil
		}
		return "", err
	}
	if target.ID == run.BotID {
		return "You cannot hand off the conversation to yourself.", nil
	}
	source, _ := s.Store.Bot(run.UserID, run.BotID)
	content := "[Handoff from " + source.Name + "]\n" + message
	result, err := s.Store.Enqueue(run.UserID, target.ID, content)
	if err != nil {
		return "", err
	}
	if err := s.Store.DB.Model(&models.BotRun{}).Where("id = ? AND user_id = ?", run.ID, run.UserID).Update("handoff_bot_id", target.ID).Error; err != nil {
		return "", err
	}
	s.Wake()
	encoded, _ := json.Marshal(map[string]any{"handedOff": true, "botId": target.ID, "botName": target.Name, "runId": result.ID})
	return string(encoded), nil
}
