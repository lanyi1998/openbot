package models

import "time"

// AdminAccount stores the single administrator login used by the admin console.
type AdminAccount struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	Username           string    `gorm:"size:50;uniqueIndex;not null" json:"username"`
	Password           string    `gorm:"size:255;not null" json:"-"`
	MustChangePassword bool      `gorm:"not null;default:false" json:"mustChangePassword"`
	UpdatedAt          time.Time `json:"updatedAt"`
}
