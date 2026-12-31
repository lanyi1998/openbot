package models

import "time"

// ChannelBinding is a single generation of a bot's connection. Rebinding
// creates a new ID so queued replies never follow a new login.
type ChannelBinding struct {
	ExpiresAt *time.Time `json:"-"`
	ID        string     `gorm:"size:36;primaryKey"`
	UserID    uint64     `gorm:"index;not null"`
	BotID     string     `gorm:"size:36;uniqueIndex:bot_channel;not null"`
	Kind      string     `gorm:"size:32;uniqueIndex:bot_channel;not null"`
	Account   *string    `gorm:"size:64;uniqueIndex"`
	Secret    string     `json:"-"`
	Cursor    string     `json:"-"`
	Status    string     `gorm:"size:24;index"`
	// Latest owner conversation, encrypted under the original inbound event scope.
	LastEvent string `gorm:"size:64" json:"-"`
	LastRoute string `json:"-"`
}

// ChannelDelivery tracks one destination independently of the inference run.
// Each run can have at most one pending delivery per binding generation.
type ChannelDelivery struct {
	ChannelID        string    `gorm:"size:36;primaryKey;autoIncrement:false"`
	RunID            string    `gorm:"size:36;primaryKey;autoIncrement:false;index"`
	UserID           uint64    `gorm:"not null;index"`
	BotID            string    `gorm:"size:36;not null;index"`
	ChannelEvent     string    `gorm:"size:64" json:"-"`
	ChannelRoute     string    `json:"-"`
	ChannelReply     string    `json:"-"`
	DeliveryAt       time.Time `gorm:"not null;index"`
	DeliveryAttempts int
	DeliveryPart     int
	CreatedAt        time.Time
}
