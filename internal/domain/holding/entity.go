package holding

import (
	"fmt"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Holding struct {
	shared.BaseModel
	AccountID         uint64  `gorm:"not null;index" json:"account_id"`
	AssetID           uint64  `gorm:"not null;index" json:"asset_id"`
	Currency          string  `gorm:"size:16;not null;default:CNY" json:"currency"`
	ExchangeRate      string  `gorm:"type:decimal(20,8);not null;default:1" json:"exchange_rate"`
	Quantity          *string `gorm:"type:decimal(24,8)" json:"quantity"`
	MarketValueNative *string `gorm:"type:decimal(20,4)" json:"market_value_native"`
	CostAmountNative  *string `gorm:"type:decimal(20,4)" json:"cost_amount_native"`
	FloatingPNLNative *string `gorm:"type:decimal(20,4)" json:"floating_pnl_native"`
	MarketValue       string  `gorm:"type:decimal(20,4);not null;default:0" json:"market_value"`
	CostAmount        *string `gorm:"type:decimal(20,4)" json:"cost_amount"`
	FloatingPNL       *string `gorm:"type:decimal(20,4)" json:"floating_pnl"`
	ReturnRate        *string `gorm:"type:decimal(18,8)" json:"return_rate"`
	LatestPrice       *string `gorm:"type:decimal(20,8)" json:"latest_price"`
	LatestPriceDate   *string `gorm:"size:10" json:"latest_price_date"`
	LatestPriceSource *string `gorm:"size:32" json:"latest_price_source"`
	StrategyType      string  `gorm:"size:32" json:"strategy_type"`
	Status            string  `gorm:"size:32;not null;default:holding;index" json:"status"`
	ActiveKey         *string `gorm:"size:64;uniqueIndex:uk_holdings_active_key" json:"active_key"`
	Source            string  `gorm:"size:32" json:"source"`
	SourceRefID       *uint64 `json:"source_ref_id"`
	LastConfirmedAt   *string `gorm:"type:datetime" json:"last_confirmed_at"`
}

func (item *Holding) BeforeSave(_ *gorm.DB) error {
	if item.Status == "holding" {
		activeKey := fmt.Sprintf("%d:%d", item.AccountID, item.AssetID)
		item.ActiveKey = &activeKey
	} else {
		item.ActiveKey = nil
	}
	return nil
}
