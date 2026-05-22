package channel

import "my-finace-app-backend/internal/domain/shared"

type Channel struct {
	shared.BaseModel
	Name        string `gorm:"size:128;not null;uniqueIndex" json:"name"`
	ChannelType string `gorm:"size:32;not null" json:"channel_type"`
	Remark      string `gorm:"type:text" json:"remark"`
	Enabled     bool   `gorm:"not null;default:true" json:"enabled"`
}
