package models

import (
	"time"
)

// User 用户模型
type User struct {
	TimeZone  string    `gorm:"size:64" json:"-"`
	ID        uint64    `gorm:"primarykey" json:"id"`
	Username  string    `gorm:"size:50" json:"username"`
	Email     string    `gorm:"uniqueIndex;size:100;not null" json:"email"`
	Password  string    `gorm:"size:255;not null" json:"-"`
	Nickname  string    `gorm:"size:50" json:"nickname"`
	IsDelete  bool      `gorm:"default:false" json:"is_delete"`
	CreatedAt time.Time `gorm:"autoCreateTime;index" json:"-"`
}

// TableName 指定表名
func (u *User) TableName() string {
	return "users"
}
