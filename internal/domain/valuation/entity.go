package valuation

import "my-finace-app-backend/internal/domain/shared"

type PriceQuote struct {
	shared.BaseModel
	AssetID             uint64 `gorm:"not null;index:idx_price_quotes_asset_date" json:"asset_id"`
	QuoteDate           string `gorm:"type:date;not null;index:idx_price_quotes_asset_date" json:"quote_date"`
	Price               string `gorm:"type:decimal(20,8);not null" json:"price"`
	Source              string `gorm:"size:32;not null;index" json:"source"`
	Remark              string `gorm:"type:text" json:"remark"`
	AppliedHoldingCount int    `gorm:"not null;default:0" json:"applied_holding_count"`
	SkippedHoldingCount int    `gorm:"not null;default:0" json:"skipped_holding_count"`
}

func (PriceQuote) TableName() string {
	return "price_quotes"
}
