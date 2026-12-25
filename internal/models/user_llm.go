package models

import "time"

type UserLLM struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	UserID    uint64    `gorm:"not null;index" json:"-"`
	Name      string    `gorm:"size:100;not null" json:"name"`
	APIFormat string    `gorm:"column:api_format;size:16" json:"apiFormat"`
	BaseURL   string    `gorm:"column:base_url;size:500" json:"baseUrl"`
	Model     string    `gorm:"size:200;not null" json:"model"`
	Secret    string    `gorm:"column:secret" json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}
