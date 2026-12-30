package models

// ChannelBinding is a single generation of a bot's connection. Rebinding
// creates a new ID so queued replies never follow a new login.
type ChannelBinding struct {
	ID      string  `gorm:"size:36;primaryKey"`
	UserID  uint64  `gorm:"index;not null"`
	BotID   string  `gorm:"size:36;uniqueIndex:bot_channel;not null"`
	Kind    string  `gorm:"size:32;uniqueIndex:bot_channel;not null"`
	Account *string `gorm:"size:64;uniqueIndex"`
	Secret  string  `json:"-"`
	Cursor  string  `json:"-"`
	Status  string  `gorm:"size:24;index"`
}
