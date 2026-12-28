package models

import "time"

const (
	GroupSenderUser   = "user"
	GroupSenderBot    = "bot"
	GroupSenderSystem = "system"

	GroupVisibilityGroup    = "group"
	GroupVisibilityPrivate  = "private"
	GroupVisibilityInternal = "internal"

	GroupTurnCoordinator = "coordinator"
	GroupTurnMember      = "member"
)

type GroupChat struct {
	ID               string    `gorm:"primaryKey;size:36" json:"id"`
	UserID           uint64    `gorm:"not null;index" json:"-"`
	Name             string    `gorm:"size:100;not null" json:"name"`
	Description      string    `json:"description"`
	Rules            string    `json:"rules"`
	CoordinatorBotID string    `gorm:"size:36" json:"coordinatorBotId"`
	Summary          string    `json:"-"`
	SummaryThrough   uint64    `json:"-"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type GroupMember struct {
	ID       uint64 `gorm:"primaryKey" json:"-"`
	GroupID  string `gorm:"size:36;not null;uniqueIndex:idx_group_member,priority:1" json:"groupId"`
	BotID    string `gorm:"size:36;not null;uniqueIndex:idx_group_member,priority:2" json:"botId"`
	Position int    `json:"position"`
}

type GroupMessage struct {
	Type            string            `gorm:"size:32" json:"type"`
	ID              uint64            `gorm:"primaryKey" json:"id"`
	UserID          uint64            `gorm:"not null;index" json:"-"`
	GroupID         string            `gorm:"size:36;not null;index" json:"groupId"`
	RunID           string            `gorm:"size:36;index" json:"runId,omitempty"`
	TurnID          string            `gorm:"size:36;index" json:"turnId,omitempty"`
	SenderType      string            `gorm:"size:16;not null" json:"senderType"`
	SenderBotID     string            `gorm:"size:36" json:"senderBotId,omitempty"`
	SenderName      string            `gorm:"size:100" json:"senderName,omitempty"`
	RecipientBotID  string            `gorm:"size:36" json:"recipientBotId,omitempty"`
	AudienceBotIDs  string            `gorm:"size:1000" json:"-"`
	RecipientBotIDs []string          `gorm:"-" json:"recipientBotIds,omitempty"`
	Visibility      string            `gorm:"size:16;not null;default:group" json:"visibility,omitempty"`
	Content         string            `json:"content"`
	Attachments     []GroupAttachment `gorm:"-" json:"attachments,omitempty"`
	CreatedAt       time.Time         `json:"createdAt"`
}

type GroupAttachment struct {
	Position    int       `gorm:"default:0" json:"-"`
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	UserID      uint64    `gorm:"not null;index" json:"-"`
	GroupID     string    `gorm:"size:36;not null;index" json:"-"`
	MessageID   uint64    `gorm:"not null;index" json:"-"`
	Name        string    `gorm:"size:240;not null" json:"name"`
	ContentType string    `gorm:"size:100;not null" json:"contentType"`
	Size        int64     `gorm:"not null" json:"size"`
	CreatedAt   time.Time `json:"-"`
}

type GroupRoutine struct {
	ID              string    `gorm:"primaryKey;size:36" json:"id"`
	UserID          uint64    `gorm:"not null;index" json:"-"`
	GroupID         string    `gorm:"size:36;not null;index" json:"groupId"`
	Name            string    `gorm:"size:100;not null" json:"name"`
	Prompt          string    `json:"prompt"`
	Cron            string    `gorm:"size:120" json:"cron,omitempty"`
	IntervalMinutes int       `json:"intervalMinutes"`
	Enabled         bool      `gorm:"index" json:"enabled"`
	NextRunAt       time.Time `gorm:"index" json:"nextRunAt"`
	CreatedAt       time.Time `json:"createdAt"`
}

type GroupRun struct {
	RestartCount     int        `gorm:"not null;default:0" json:"-"`
	ID               string     `gorm:"primaryKey;size:36" json:"id"`
	UserID           uint64     `gorm:"not null;index" json:"-"`
	GroupID          string     `gorm:"size:36;not null;index" json:"groupId"`
	RoutineID        string     `gorm:"size:36;index" json:"routineId,omitempty"`
	ParentRunID      string     `gorm:"size:36;index" json:"-"`
	TriggerMessageID uint64     `gorm:"not null" json:"triggerMessageId"`
	Status           string     `gorm:"size:16;not null;index" json:"status"`
	Error            string     `json:"error,omitempty"`
	FailureStage     string     `gorm:"size:80" json:"-"`
	FailureDetail    string     `gorm:"size:1000" json:"-"`
	InputTokens      int64      `json:"inputTokens"`
	OutputTokens     int64      `json:"outputTokens"`
	CreatedAt        time.Time  `json:"createdAt"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
}

type GroupTurn struct {
	ID             string     `gorm:"primaryKey;size:36" json:"id"`
	UserID         uint64     `gorm:"not null;index" json:"-"`
	GroupID        string     `gorm:"size:36;not null;index" json:"groupId"`
	RunID          string     `gorm:"size:36;not null;index" json:"runId"`
	BotID          string     `gorm:"size:36;not null;index" json:"botId"`
	BotName        string     `gorm:"size:100" json:"botName"`
	Kind           string     `gorm:"size:16;not null" json:"kind"`
	Instruction    string     `json:"-"`
	ReplyMessageID uint64     `json:"replyMessageId,omitempty"`
	Status         string     `gorm:"size:16;not null;index" json:"status"`
	Error          string     `json:"error,omitempty"`
	FailureStage   string     `gorm:"size:80" json:"-"`
	FailureDetail  string     `gorm:"size:1000" json:"-"`
	InputTokens    int64      `json:"inputTokens"`
	OutputTokens   int64      `json:"outputTokens"`
	CreatedAt      time.Time  `json:"createdAt"`
	StartedAt      *time.Time `json:"startedAt,omitempty"`
	FinishedAt     *time.Time `json:"finishedAt,omitempty"`
}
