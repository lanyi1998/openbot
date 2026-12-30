package models

import "time"

type Bot struct {
	ID             string      `gorm:"primaryKey;size:36" json:"id"`
	UserID         uint64      `gorm:"not null;index" json:"-"`
	Name           string      `gorm:"size:100;not null" json:"name"`
	Description    string      `json:"description"`
	Color          string      `gorm:"size:16" json:"color"`
	Icon           string      `gorm:"size:24" json:"icon"`
	Deleting       bool        `gorm:"index;default:false" json:"deleting"`
	Summary        string      `json:"-"`
	SummaryThrough uint64      `json:"-"`
	LLMID          string      `gorm:"column:llm_id;size:36" json:"-"`
	CreatedAt      time.Time   `json:"createdAt"`
	UpdatedAt      time.Time   `json:"updatedAt"`
	LastMessage    *BotMessage `gorm:"-" json:"lastMessage,omitempty"`
	PendingRun     *BotRun     `gorm:"-" json:"pendingRun,omitempty"`
}

const (
	MessageTypeNormal  = "normal"
	MessageTypeRoutine = "routine"
)

type BotMessage struct {
	Type        string          `gorm:"size:32" json:"type"`
	ID          uint64          `gorm:"primaryKey" json:"id"`
	UserID      uint64          `gorm:"not null;index:idx_bot_message_scope,priority:1" json:"-"`
	BotID       string          `gorm:"size:36;not null;index:idx_bot_message_scope,priority:2" json:"botId"`
	RunID       string          `gorm:"size:36;index" json:"runId"`
	Role        string          `gorm:"size:16;not null" json:"role"`
	Content     string          `json:"content"`
	CreatedAt   time.Time       `json:"createdAt"`
	Attachments []BotAttachment `gorm:"-" json:"attachments,omitempty"`
}

type BotRun struct {
	DeliveryPart     int        `gorm:"not null;default:0" json:"-"`
	ChannelID        string     `gorm:"size:36;index" json:"-"`
	ChannelEvent     *string    `gorm:"size:64;uniqueIndex" json:"-"`
	ChannelRoute     string     `json:"-"`
	ChannelReply     string     `json:"-"`
	DeliveryAt       *time.Time `gorm:"index" json:"-"`
	DeliveryAttempts int        `json:"-"`
	RestartCount     int        `gorm:"not null;default:0" json:"-"`
	ID               string     `gorm:"primaryKey;size:36" json:"id"`
	UserID           uint64     `gorm:"not null;index:idx_bot_run_scope,priority:1" json:"-"`
	BotID            string     `gorm:"size:36;not null;index:idx_bot_run_scope,priority:2" json:"botId"`
	MessageID        uint64     `gorm:"not null" json:"messageId"`
	RoutineID        string     `gorm:"size:36" json:"routineId,omitempty"`
	HandoffBotID     string     `gorm:"size:36" json:"handoffBotId,omitempty"`
	Status           string     `gorm:"size:16;not null;index" json:"status"`
	Error            string     `json:"error,omitempty"`
	FailureStage     string     `gorm:"size:80" json:"-"`
	FailureDetail    string     `gorm:"size:1000" json:"-"`
	Claimed          bool       `gorm:"default:false" json:"-"`
	InputTokens      int64      `json:"inputTokens"`
	OutputTokens     int64      `json:"outputTokens"`
	CreatedAt        time.Time  `json:"createdAt"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
}

type BotMemory struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	UserID    uint64    `gorm:"not null;uniqueIndex:idx_bot_memory_topic,priority:1" json:"-"`
	BotID     string    `gorm:"size:36;not null;uniqueIndex:idx_bot_memory_topic,priority:2" json:"botId"`
	Topic     string    `gorm:"size:120;not null;uniqueIndex:idx_bot_memory_topic,priority:3" json:"topic"`
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type BotRoutine struct {
	ID              string    `gorm:"primaryKey;size:36" json:"id"`
	UserID          uint64    `gorm:"not null;index:idx_bot_routine_scope,priority:1" json:"-"`
	BotID           string    `gorm:"size:36;not null;index:idx_bot_routine_scope,priority:2" json:"botId"`
	Name            string    `gorm:"size:100;not null" json:"name"`
	Prompt          string    `json:"prompt"`
	Cron            string    `gorm:"size:120" json:"cron,omitempty"`
	IntervalMinutes int       `json:"intervalMinutes"`
	Enabled         bool      `gorm:"index" json:"enabled"`
	NextRunAt       time.Time `gorm:"index" json:"nextRunAt"`
	CreatedAt       time.Time `json:"createdAt"`
}

// LLMSettings stores one model endpoint exposed by the LLM gateway.
type LLMSettings struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:100" json:"name"`
	APIFormat    string    `gorm:"column:api_format;size:16" json:"apiFormat"`
	BaseURL      string    `json:"baseUrl"`
	Model        string    `json:"model"`
	EnableTools  *bool     `gorm:"default:true" json:"enableTools"`
	EnableVision *bool     `gorm:"default:true" json:"enableVision"`
	ContextChars int       `gorm:"default:131072" json:"contextChars"`
	Secret       string    `json:"-"`
	Enabled      *bool     `gorm:"default:true" json:"enabled"`
	IsDefault    bool      `gorm:"default:false" json:"isDefault"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type MCPServer struct {
	ID           string    `gorm:"primaryKey;size:36" json:"id"`
	Name         string    `gorm:"size:100;not null" json:"name"`
	Endpoint     string    `json:"endpoint"`
	Secret       string    `json:"-"`
	HasToken     bool      `gorm:"-" json:"hasToken"`
	AllowedTools string    `json:"allowedTools"`
	Enabled      bool      `gorm:"index" json:"enabled"`
	SuccessCount int64     `gorm:"not null;default:0" json:"successCount"`
	FailureCount int64     `gorm:"not null;default:0" json:"failureCount"`
	CreatedAt    time.Time `json:"createdAt"`
}

// DeletedBotUsage keeps aggregated usage after a Bot is removed so administrators can still see its totals.
type DeletedBotUsage struct {
	BotID        string    `gorm:"primaryKey;size:36" json:"botId"`
	UserID       uint64    `gorm:"not null;index" json:"-"`
	Name         string    `gorm:"size:100" json:"name"`
	TotalRuns    int64     `json:"totalRuns"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	DeletedAt    time.Time `json:"deletedAt"`
}

// BotToolEvent records an individual tool call boundary for a Run.
type BotToolEvent struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	UserID    uint64    `gorm:"not null;index:idx_tool_event_scope,priority:1" json:"-"`
	BotID     string    `gorm:"size:36;not null;index:idx_tool_event_scope,priority:2" json:"botId"`
	RunID     string    `gorm:"size:36;not null;index:idx_tool_event_scope,priority:3" json:"runId"`
	CallID    string    `gorm:"size:200" json:"callId"`
	ToolName  string    `gorm:"size:64" json:"toolName"`
	Arguments string    `json:"arguments"`
	Result    string    `json:"result,omitempty"`
	Status    string    `gorm:"size:16" json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type BotAttachment struct {
	Position    int       `gorm:"default:0" json:"-"`
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	UserID      uint64    `gorm:"not null;index:idx_bot_attachment_scope,priority:1" json:"-"`
	BotID       string    `gorm:"size:36;not null;index:idx_bot_attachment_scope,priority:2" json:"-"`
	RunID       string    `gorm:"size:36;not null;index" json:"-"`
	MessageID   uint64    `gorm:"not null;index" json:"-"`
	Name        string    `gorm:"size:240;not null" json:"name"`
	SourcePath  string    `json:"-"`
	SourceScope string    `gorm:"size:16" json:"-"`
	ContentType string    `gorm:"size:100;not null" json:"contentType"`
	Size        int64     `gorm:"not null" json:"size"`
	CreatedAt   time.Time `json:"-"`
}

// BotToolUsage is a content-free accounting record. It survives deletion of a Bot's
// private messages and execution trace so historical call counts remain available.
type BotToolUsage struct {
	EventID   uint64    `gorm:"primaryKey;autoIncrement:false" json:"eventId"`
	UserID    uint64    `gorm:"not null;index:idx_tool_usage_scope,priority:1" json:"userId"`
	BotID     string    `gorm:"size:36;not null;index:idx_tool_usage_scope,priority:2" json:"botId"`
	BotName   string    `gorm:"size:100" json:"botName"`
	CallID    string    `gorm:"size:200;index" json:"callId"`
	RunID     string    `gorm:"size:36;not null;index" json:"runId"`
	ToolName  string    `gorm:"size:64;not null;index" json:"toolName"`
	ToolLabel string    `gorm:"size:200" json:"toolLabel"`
	Status    string    `gorm:"size:16;not null" json:"status"`
	CreatedAt time.Time `gorm:"index" json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
