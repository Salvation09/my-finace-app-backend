package valuation

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"
)

type QuoteSyncRun struct {
	shared.BaseModel
	Trigger      string     `gorm:"size:32;not null;index" json:"trigger"`
	Status       string     `gorm:"size:32;not null;index" json:"status"`
	StartedAt    time.Time  `gorm:"not null" json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	TotalCount   int        `gorm:"not null;default:0" json:"total_count"`
	SuccessCount int        `gorm:"not null;default:0" json:"success_count"`
	SkippedCount int        `gorm:"not null;default:0" json:"skipped_count"`
	FailedCount  int        `gorm:"not null;default:0" json:"failed_count"`
	Message      string     `gorm:"type:text" json:"message"`
}

func (QuoteSyncRun) TableName() string {
	return "quote_sync_runs"
}

type QuoteSyncItem struct {
	shared.BaseModel
	RunID        uint64  `gorm:"not null;index" json:"run_id"`
	AssetID      uint64  `gorm:"not null;index" json:"asset_id"`
	AssetCode    string  `gorm:"size:64;not null;index" json:"asset_code"`
	AssetName    string  `gorm:"size:128;not null" json:"asset_name"`
	Source       string  `gorm:"size:32;not null;index" json:"source"`
	Status       string  `gorm:"size:32;not null;index" json:"status"`
	QuoteDate    *string `gorm:"size:10" json:"quote_date"`
	Price        *string `gorm:"type:decimal(20,8)" json:"price"`
	PriceQuoteID *uint64 `gorm:"index" json:"price_quote_id"`
	Message      string  `gorm:"type:text" json:"message"`
}

func (QuoteSyncItem) TableName() string {
	return "quote_sync_items"
}
