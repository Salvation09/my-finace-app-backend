package owner

import "my-finace-app-backend/internal/domain/shared"

type Owner struct {
	shared.BaseModel
	Name    string `gorm:"size:64;not null;uniqueIndex" json:"name"`
	Remark  string `gorm:"type:text" json:"remark"`
	Enabled bool   `gorm:"not null;default:true" json:"enabled"`
}
