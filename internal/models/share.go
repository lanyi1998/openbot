package models

import "time"

const (
	ShareTargetBot   = "bot"
	ShareTargetGroup = "group"
)

type ChatShare struct {
	ID         string    `gorm:"primaryKey;size:36" json:"id"`
	UserID     uint64    `gorm:"not null;index" json:"-"`
	Token      string    `gorm:"size:64;uniqueIndex;not null" json:"token"`
	TargetType string    `gorm:"size:16;not null;index:idx_chat_share_target,priority:1" json:"targetType"`
	TargetID   string    `gorm:"size:36;not null;index:idx_chat_share_target,priority:2" json:"targetId"`
	TargetName string    `gorm:"size:100" json:"targetName"`
	CreatedAt  time.Time `json:"createdAt"`
}
