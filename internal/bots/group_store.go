package bots

import (
	"errors"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GroupForm struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Rules            string   `json:"rules"`
	CoordinatorBotID string   `json:"coordinatorBotId"`
	BotIDs           []string `json:"botIds"`
}

type GroupMemberView struct {
	BotID       string `json:"botId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	Position    int    `json:"position"`
}

type GroupView struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Description      string               `json:"description"`
	Rules            string               `json:"rules"`
	CoordinatorBotID string               `json:"coordinatorBotId"`
	Members          []GroupMemberView    `json:"members"`
	LastMessage      *models.GroupMessage `json:"lastMessage,omitempty"`
	PendingRun       *models.GroupRun     `json:"pendingRun,omitempty"`
	CreatedAt        time.Time            `json:"createdAt"`
	UpdatedAt        time.Time            `json:"updatedAt"`
}

type GroupSendResult struct {
	Message models.GroupMessage `json:"message"`
	Run     models.GroupRun     `json:"run"`
}

func (s Store) normalizeGroupForm(user uint64, form GroupForm) (GroupForm, error) {
	form.Name = strings.TrimSpace(form.Name)
	form.Description = strings.TrimSpace(form.Description)
	form.Rules = strings.TrimSpace(form.Rules)
	form.CoordinatorBotID = strings.TrimSpace(form.CoordinatorBotID)
	if form.Name == "" || len([]rune(form.Name)) > 100 || len([]rune(form.Description)) > 4000 || len([]rune(form.Rules)) > 8000 {
		return form, ErrInvalid
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(form.BotIDs))
	for _, raw := range form.BotIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > 20 {
		return form, ErrInvalid
	}
	var bots []models.Bot
	if err := s.DB.Select("id").Where("user_id = ? AND id IN ? AND deleting = ?", user, ids, false).Find(&bots).Error; err != nil {
		return form, err
	}
	if len(bots) != len(ids) {
		return form, ErrInvalid
	}
	if form.CoordinatorBotID == "" {
		form.CoordinatorBotID = ids[0]
	}
	if !seen[form.CoordinatorBotID] {
		return form, ErrInvalid
	}
	form.BotIDs = ids
	return form, nil
}

func (s Store) Group(user uint64, id string) (models.GroupChat, error) {
	var group models.GroupChat
	err := s.DB.Where("user_id = ? AND id = ?", user, id).First(&group).Error
	return group, err
}

func (s Store) groupView(user uint64, group models.GroupChat) (GroupView, error) {
	view := GroupView{ID: group.ID, Name: group.Name, Description: group.Description, Rules: group.Rules, CoordinatorBotID: group.CoordinatorBotID, CreatedAt: group.CreatedAt, UpdatedAt: group.UpdatedAt, Members: []GroupMemberView{}}
	var members []models.GroupMember
	if err := s.DB.Where("group_id = ?", group.ID).Order("position, id").Find(&members).Error; err != nil {
		return view, err
	}
	if len(members) > 0 {
		ids := make([]string, 0, len(members))
		for _, member := range members {
			ids = append(ids, member.BotID)
		}
		var bots []models.Bot
		if err := s.DB.Where("user_id = ? AND id IN ? AND deleting = ?", user, ids, false).Find(&bots).Error; err != nil {
			return view, err
		}
		byID := make(map[string]models.Bot, len(bots))
		for _, bot := range bots {
			byID[bot.ID] = bot
		}
		for _, member := range members {
			bot, ok := byID[member.BotID]
			if !ok {
				continue
			}
			view.Members = append(view.Members, GroupMemberView{BotID: bot.ID, Name: bot.Name, Description: bot.Description, Color: bot.Color, Icon: bot.Icon, Position: member.Position})
		}
	}
	var last models.GroupMessage
	if err := s.DB.Where("user_id = ? AND group_id = ? AND (visibility IS NULL OR visibility = '' OR visibility <> ?)", user, group.ID, models.GroupVisibilityInternal).Order("id DESC").First(&last).Error; err == nil {
		messages := []models.GroupMessage{last}
		if err := s.attachGroupMessages(user, messages); err != nil {
			return view, err
		}
		view.LastMessage = &messages[0]
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return view, err
	}
	var pending models.GroupRun
	if err := s.DB.Where("user_id = ? AND group_id = ? AND status IN ?", user, group.ID, []string{Queued, Running}).Order("created_at, id").First(&pending).Error; err == nil {
		view.PendingRun = &pending
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return view, err
	}
	return view, nil
}

func (s Store) GroupList(user uint64) ([]GroupView, error) {
	var groups []models.GroupChat
	if err := s.DB.Where("user_id = ?", user).Order("updated_at DESC").Find(&groups).Error; err != nil {
		return nil, err
	}
	result := make([]GroupView, 0, len(groups))
	for _, group := range groups {
		view, err := s.groupView(user, group)
		if err != nil {
			return nil, err
		}
		result = append(result, view)
	}
	return result, nil
}

func (s Store) CreateGroup(user uint64, form GroupForm) (GroupView, error) {
	normalized, err := s.normalizeGroupForm(user, form)
	if err != nil {
		return GroupView{}, err
	}
	var existing int64
	if err := s.DB.Model(&models.GroupChat{}).Where("user_id = ? AND LOWER(name) = LOWER(?)", user, normalized.Name).Count(&existing).Error; err != nil {
		return GroupView{}, err
	}
	if existing > 0 {
		return GroupView{}, ErrDuplicate
	}
	group := models.GroupChat{ID: uuid.NewString(), UserID: user, Name: normalized.Name, Description: normalized.Description, Rules: normalized.Rules, CoordinatorBotID: normalized.CoordinatorBotID}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&group).Error; err != nil {
			return err
		}
		members := make([]models.GroupMember, 0, len(normalized.BotIDs))
		for i, botID := range normalized.BotIDs {
			members = append(members, models.GroupMember{GroupID: group.ID, BotID: botID, Position: i})
		}
		return tx.Create(&members).Error
	})
	if err != nil {
		return GroupView{}, err
	}
	return s.groupView(user, group)
}

func (s Store) UpdateGroup(user uint64, id string, form GroupForm) (GroupView, error) {
	if _, err := s.Group(user, id); err != nil {
		return GroupView{}, err
	}
	normalized, err := s.normalizeGroupForm(user, form)
	if err != nil {
		return GroupView{}, err
	}
	var existing int64
	if err := s.DB.Model(&models.GroupChat{}).Where("user_id = ? AND id <> ? AND LOWER(name) = LOWER(?)", user, id, normalized.Name).Count(&existing).Error; err != nil {
		return GroupView{}, err
	}
	if existing > 0 {
		return GroupView{}, ErrDuplicate
	}
	var group models.GroupChat
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ?", user, id).First(&group).Error; err != nil {
			return err
		}
		if err := tx.Model(&group).Updates(map[string]any{"name": normalized.Name, "description": normalized.Description, "rules": normalized.Rules, "coordinator_bot_id": normalized.CoordinatorBotID}).Error; err != nil {
			return err
		}
		// Keep the membership ID for continuing Bots. Leaving and joining
		// again must not reactivate an earlier turn's file credential.
		if err := tx.Where("group_id = ? AND bot_id NOT IN ?", id, normalized.BotIDs).Delete(&models.GroupMember{}).Error; err != nil {
			return err
		}
		members := make([]models.GroupMember, 0, len(normalized.BotIDs))
		for i, botID := range normalized.BotIDs {
			members = append(members, models.GroupMember{GroupID: id, BotID: botID, Position: i})
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "group_id"}, {Name: "bot_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"position"}),
		}).Create(&members).Error; err != nil {
			return err
		}
		return tx.Model(&group).Update("updated_at", time.Now()).Error
	})
	if err != nil {
		return GroupView{}, err
	}
	return s.groupView(user, group)
}

func (s Store) DeleteGroup(user uint64, id string) error {
	if _, err := s.Group(user, id); err != nil {
		return err
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		for _, model := range []any{&models.GroupRoutine{}, &models.GroupTurn{}, &models.GroupRun{}, &models.GroupAttachment{}, &models.GroupMessage{}, &models.GroupMember{}} {
			if err := tx.Where("group_id = ?", id).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("user_id = ? AND target_type = ? AND target_id = ?", user, models.ShareTargetGroup, id).Delete(&models.ChatShare{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND id = ?", user, id).Delete(&models.GroupChat{}).Error
	})
}

func (s Store) GroupMessages(user uint64, groupID string, before uint64) ([]models.GroupMessage, error) {
	return s.groupMessages(user, groupID, before, true)
}

func (s Store) SharedGroupMessages(user uint64, groupID string, before uint64) ([]models.GroupMessage, error) {
	return s.groupMessages(user, groupID, before, false)
}

func (s Store) groupMessages(user uint64, groupID string, before uint64, includeInternal bool) ([]models.GroupMessage, error) {
	if _, err := s.Group(user, groupID); err != nil {
		return nil, err
	}
	result := []models.GroupMessage{}
	query := s.DB.Where("user_id = ? AND group_id = ?", user, groupID)
	if !includeInternal {
		query = query.Where("(visibility IS NULL OR visibility = '' OR visibility <> ?)", models.GroupVisibilityInternal)
	}
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	err := query.Order("id DESC").Limit(100).Find(&result).Error
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	if err == nil {
		err = s.attachGroupMessages(user, result)
	}
	return result, err
}

func (s Store) groupFilesByMessage(user uint64, ids []uint64) (map[uint64][]models.GroupAttachment, error) {
	grouped := map[uint64][]models.GroupAttachment{}
	if len(ids) == 0 {
		return grouped, nil
	}
	var files []models.GroupAttachment
	if err := s.DB.Where("user_id = ? AND message_id IN ?", user, ids).Order("message_id, position, created_at, id").Find(&files).Error; err != nil {
		return nil, err
	}
	for _, file := range files {
		grouped[file.MessageID] = append(grouped[file.MessageID], file)
	}
	return grouped, nil
}

func auditGroupMessageRecipients(messages []models.GroupMessage) {
	for i := range messages {
		value := strings.Trim(messages[i].AudienceBotIDs, ",")
		if value == "" {
			continue
		}
		ids := []string{}
		for _, id := range strings.Split(value, ",") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		messages[i].RecipientBotIDs = ids
	}
}

func (s Store) attachGroupMessages(user uint64, messages []models.GroupMessage) error {
	auditGroupMessageRecipients(messages)
	if len(messages) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(messages))
	for _, message := range messages {
		ids = append(ids, message.ID)
	}
	grouped, err := s.groupFilesByMessage(user, ids)
	if err != nil {
		return err
	}
	for i := range messages {
		messages[i].Attachments = grouped[messages[i].ID]
	}
	return nil
}

func (s Store) GroupAttachments(user uint64, groupID string, messageID uint64) ([]models.GroupAttachment, error) {
	var files []models.GroupAttachment
	err := s.DB.Where("user_id = ? AND group_id = ? AND message_id = ?", user, groupID, messageID).Order("position, created_at, id").Find(&files).Error
	return files, err
}

func (s Store) EnqueueGroupMessage(user uint64, groupID, content string) (GroupSendResult, error) {
	return s.EnqueueGroupMessageWithAttachments(user, groupID, content, nil)
}

func (s Store) EnqueueGroupMessageWithAttachments(user uint64, groupID, content string, files []models.GroupAttachment) (GroupSendResult, error) {
	content = strings.TrimSpace(content)
	if (content == "" && len(files) == 0) || len([]rune(content)) > 16000 || len(files) > attachments.MaxFiles {
		return GroupSendResult{}, ErrInvalid
	}
	var total int64
	for _, file := range files {
		if file.UserID != user || file.GroupID != groupID || file.ID == "" || file.Size < 0 || file.Size > attachments.MaxFileSize {
			return GroupSendResult{}, ErrInvalid
		}
		total += file.Size
	}
	if total > attachments.MaxMessageSize {
		return GroupSendResult{}, ErrInvalid
	}
	var result GroupSendResult
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var group models.GroupChat
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ?", user, groupID).First(&group).Error; err != nil {
			return err
		}
		message := models.GroupMessage{Type: models.MessageTypeNormal, UserID: user, GroupID: groupID, SenderType: models.GroupSenderUser, Content: content}
		if err := tx.Create(&message).Error; err != nil {
			return err
		}
		for i := range files {
			files[i].MessageID = message.ID
			files[i].Position = i
		}
		if len(files) > 0 {
			if err := tx.Create(&files).Error; err != nil {
				return err
			}
		}
		run := models.GroupRun{ID: uuid.NewString(), UserID: user, GroupID: groupID, TriggerMessageID: message.ID, Status: Queued}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		message.RunID = run.ID
		if err := tx.Model(&message).Update("run_id", run.ID).Error; err != nil {
			return err
		}
		if err := tx.Model(&group).Update("updated_at", time.Now()).Error; err != nil {
			return err
		}
		message.Attachments = files
		result = GroupSendResult{Message: message, Run: run}
		return nil
	})
	return result, err
}

func (s Store) EnqueueGroupTask(user uint64, groupID, botID, botName, content string) (GroupSendResult, error) {
	content = strings.TrimSpace(content)
	if content == "" || len([]rune(content)) > 16000 {
		return GroupSendResult{}, ErrInvalid
	}
	var result GroupSendResult
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var group models.GroupChat
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ?", user, groupID).First(&group).Error; err != nil {
			return err
		}
		label := content
		if strings.TrimSpace(botName) != "" {
			label = "来自 " + strings.TrimSpace(botName) + " 的任务：" + content
		}
		// Group tasks are coordinator-only context. Visibility is always private so
		// task instructions cannot leak to other group members.
		message := models.GroupMessage{Type: models.MessageTypeNormal, UserID: user, GroupID: groupID, SenderType: models.GroupSenderSystem, SenderBotID: botID, SenderName: strings.TrimSpace(botName), RecipientBotID: group.CoordinatorBotID, AudienceBotIDs: audienceValue([]string{group.CoordinatorBotID}), Visibility: models.GroupVisibilityInternal, Content: label}
		if err := tx.Create(&message).Error; err != nil {
			return err
		}
		run := models.GroupRun{ID: uuid.NewString(), UserID: user, GroupID: groupID, TriggerMessageID: message.ID, Status: Queued}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		message.RunID = run.ID
		if err := tx.Model(&message).Update("run_id", run.ID).Error; err != nil {
			return err
		}
		if err := tx.Model(&group).Update("updated_at", time.Now()).Error; err != nil {
			return err
		}
		result = GroupSendResult{Message: message, Run: run}
		return nil
	})
	return result, err
}

// canonicalAudience normalizes an audience list into the stored comma-wrapped form.
func canonicalAudience(ids []string) string {
	seen := map[string]bool{}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		parts = append(parts, id)
	}
	if len(parts) == 0 {
		return ""
	}
	return "," + strings.Join(parts, ",") + ","
}

// AppendGroupMessage persists a group message with audience-derived visibility and
// idempotency. Audience decides visibility: empty audience is public, non-empty is a
// directed message visible only to the listed Bot participants (and the human user).
// Repeating the exact same message from the same sender within one run returns the
// existing row instead of inserting a duplicate.
func (s Store) AppendGroupMessage(msg models.GroupMessage) (models.GroupMessage, bool, error) {
	msg.Content = strings.TrimSpace(msg.Content)
	if msg.Content == "" {
		return models.GroupMessage{}, false, ErrInvalid
	}
	msg.AudienceBotIDs = canonicalAudience(strings.Split(msg.AudienceBotIDs, ","))
	if msg.AudienceBotIDs == "" {
		msg.RecipientBotID = ""
		if msg.Visibility == "" || msg.Visibility == models.GroupVisibilityPrivate {
			msg.Visibility = models.GroupVisibilityGroup
		}
	} else {
		if msg.Visibility == "" {
			msg.Visibility = models.GroupVisibilityPrivate
		}
		if msg.RecipientBotID == "" {
			for _, id := range strings.Split(strings.Trim(msg.AudienceBotIDs, ","), ",") {
				if id != "" && id != msg.SenderBotID {
					msg.RecipientBotID = id
					break
				}
			}
		}
	}
	if msg.RunID != "" && msg.SenderBotID != "" {
		var existing models.GroupMessage
		err := s.DB.Where("user_id = ? AND group_id = ? AND run_id = ? AND sender_type = ? AND sender_bot_id = ? AND visibility = ? AND audience_bot_ids = ? AND content = ?",
			msg.UserID, msg.GroupID, msg.RunID, msg.SenderType, msg.SenderBotID, msg.Visibility, msg.AudienceBotIDs, msg.Content).Order("id").First(&existing).Error
		if err == nil {
			return existing, false, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return models.GroupMessage{}, false, err
		}
	}
	if msg.Type == "" {
		msg.Type = models.MessageTypeNormal
	}
	if err := s.DB.Create(&msg).Error; err != nil {
		return models.GroupMessage{}, false, err
	}
	return msg, true, nil
}

func (s Store) GroupAttachment(user uint64, groupID, attachmentID string) (models.GroupAttachment, error) {
	var item models.GroupAttachment
	if _, err := s.Group(user, groupID); err != nil {
		return item, err
	}
	err := s.DB.Where("user_id = ? AND group_id = ? AND id = ?", user, groupID, attachmentID).First(&item).Error
	return item, err
}

func (s Store) GroupRun(user uint64, groupID, runID string) (models.GroupRun, error) {
	var run models.GroupRun
	if _, err := s.Group(user, groupID); err != nil {
		return run, err
	}
	err := s.DB.Where("user_id = ? AND group_id = ? AND id = ?", user, groupID, runID).First(&run).Error
	return run, err
}

func (s Store) GroupRuns(user uint64, groupID string) ([]models.GroupRun, error) {
	if _, err := s.Group(user, groupID); err != nil {
		return nil, err
	}
	result := []models.GroupRun{}
	err := s.DB.Where("user_id = ? AND group_id = ?", user, groupID).Order("created_at DESC").Limit(20).Find(&result).Error
	return result, err
}

func (s Store) cancelQueuedGroupRun(user uint64, groupID, runID string) error {
	if _, err := s.Group(user, groupID); err != nil {
		return err
	}
	result := s.DB.Model(&models.GroupRun{}).Where("user_id = ? AND group_id = ? AND id = ? AND status = ?", user, groupID, runID, Queued).Updates(map[string]any{"status": Cancelled, "finished_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
