package models

type GatewayAPI struct {
	ID          string `gorm:"primaryKey;size:36" json:"id"`
	Host        string `json:"host"`
	Placeholder string `gorm:"uniqueIndex;size:36" json:"placeholder"`
	Secret      string `json:"-"`
}
