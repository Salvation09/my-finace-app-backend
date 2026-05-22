package correction

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Correction struct {
	shared.BaseModel
	CorrectionType             string     `gorm:"size:32;not null;index" json:"correction_type"`
	AccountID                  uint64     `gorm:"not null;index:idx_corrections_account_date" json:"account_id"`
	HoldingID                  *uint64    `gorm:"index:idx_corrections_holding_date" json:"holding_id"`
	AssetID                    *uint64    `gorm:"index" json:"asset_id"`
	CorrectionDate             string     `gorm:"type:date;not null;index:idx_corrections_account_date;index:idx_corrections_holding_date" json:"correction_date"`
	Source                     string     `gorm:"size:64;not null" json:"source"`
	SourceRemark               string     `gorm:"type:text" json:"source_remark"`
	BeforeJSON                 string     `gorm:"type:text" json:"before_json"`
	AfterJSON                  string     `gorm:"type:text" json:"after_json"`
	DiffJSON                   string     `gorm:"type:text" json:"diff_json"`
	Currency                   string     `gorm:"size:16;not null;default:CNY" json:"currency"`
	ExchangeRate               string     `gorm:"type:decimal(20,8);not null;default:1" json:"exchange_rate"`
	CorrectedMarketValueNative *string    `gorm:"type:decimal(20,4)" json:"corrected_market_value_native"`
	CorrectedCostAmountNative  *string    `gorm:"type:decimal(20,4)" json:"corrected_cost_amount_native"`
	CorrectedFloatingPNLNative *string    `gorm:"type:decimal(20,4)" json:"corrected_floating_pnl_native"`
	CorrectedMarketValue       *string    `gorm:"type:decimal(20,4)" json:"corrected_market_value"`
	CorrectedCostAmount        *string    `gorm:"type:decimal(20,4)" json:"corrected_cost_amount"`
	CorrectedFloatingPNL       *string    `gorm:"type:decimal(20,4)" json:"corrected_floating_pnl"`
	CorrectedQuantity          *string    `gorm:"type:decimal(24,8)" json:"corrected_quantity"`
	CorrectedPrice             *string    `gorm:"type:decimal(20,8)" json:"corrected_price"`
	CorrectedTotalAssets       *string    `gorm:"type:decimal(20,4)" json:"corrected_total_assets"`
	AdjustmentType             string     `gorm:"size:32" json:"adjustment_type"`
	AdjustmentAmount           *string    `gorm:"type:decimal(20,4)" json:"adjustment_amount"`
	GeneratedCapitalFlowID     *uint64    `gorm:"index" json:"generated_capital_flow_id"`
	AnchorTransactionID        *uint64    `gorm:"index" json:"anchor_transaction_id"`
	AnchorCapitalFlowID        *uint64    `gorm:"index" json:"anchor_capital_flow_id"`
	Status                     string     `gorm:"size:32;not null;default:effective;index" json:"status"`
	VoidReason                 string     `gorm:"type:text" json:"void_reason"`
	VoidedAt                   *time.Time `json:"voided_at"`
}

func (Correction) TableName() string {
	return "corrections"
}

func (item *Correction) AfterFind(_ *gorm.DB) error {
	item.CorrectionDate = shared.NormalizeDateString(item.CorrectionDate)
	return nil
}
