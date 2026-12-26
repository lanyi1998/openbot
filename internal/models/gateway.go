package models

type GatewayAPI struct {
	ID       string `gorm:"primaryKey;size:36" json:"id"`
	Name     string `gorm:"size:100" json:"name"`
	Endpoint string `gorm:"column:host" json:"endpoint"`
	Secret   string `json:"-"`
	Enabled  *bool  `gorm:"default:true" json:"enabled"`
}
