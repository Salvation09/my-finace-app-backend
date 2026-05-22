package asset

import "my-finace-app-backend/internal/domain/shared"

type Asset struct {
	shared.BaseModel
	Name       string  `gorm:"size:128;not null" json:"name"`
	Code       *string `gorm:"size:64;uniqueIndex:uk_assets_market_code" json:"code"`
	AssetClass string  `gorm:"size:32;not null;index" json:"asset_class"`
	SubType    string  `gorm:"size:64" json:"sub_type"`
	Market     string  `gorm:"size:32;uniqueIndex:uk_assets_market_code" json:"market"`
	Currency   string  `gorm:"size:16;not null;default:CNY" json:"currency"`
	Status     string  `gorm:"size:32;not null;default:normal;index" json:"status"`
	Remark     string  `gorm:"type:text" json:"remark"`
}
