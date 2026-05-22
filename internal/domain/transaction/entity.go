package transaction

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Transaction struct {
	shared.BaseModel
	AccountID    uint64     `gorm:"not null;index:idx_transactions_account_date" json:"account_id"`
	AssetID      uint64     `gorm:"not null;index:idx_transactions_asset_date" json:"asset_id"`
	HoldingID    *uint64    `gorm:"index:idx_transactions_holding_date" json:"holding_id"`
	TxType       string     `gorm:"size:32;not null;index" json:"tx_type"`
	TxDate       string     `gorm:"type:date;not null;index:idx_transactions_account_date;index:idx_transactions_asset_date;index:idx_transactions_holding_date" json:"tx_date"`
	Currency     string     `gorm:"size:16;not null;default:CNY" json:"currency"`
	ExchangeRate string     `gorm:"type:decimal(20,8);not null;default:1" json:"exchange_rate"`
	AmountNative *string    `gorm:"type:decimal(20,4)" json:"amount_native"`
	FeeNative    *string    `gorm:"type:decimal(20,4)" json:"fee_native"`
	Amount       string     `gorm:"type:decimal(20,4);not null;default:0" json:"amount"`
	Quantity     *string    `gorm:"type:decimal(24,8)" json:"quantity"`
	Price        *string    `gorm:"type:decimal(20,8)" json:"price"`
	Fee          string     `gorm:"type:decimal(20,4);not null;default:0" json:"fee"`
	CostAmount   *string    `gorm:"type:decimal(20,4)" json:"cost_amount"`
	RealizedPNL  *string    `gorm:"type:decimal(20,4)" json:"realized_pnl"`
	DividendType string     `gorm:"size:32" json:"dividend_type"`
	Reason       string     `gorm:"type:text" json:"reason"`
	Expectation  string     `gorm:"type:text" json:"expectation"`
	RiskNote     string     `gorm:"type:text" json:"risk_note"`
	Emotion      string     `gorm:"size:32" json:"emotion"`
	ReviewStatus string     `gorm:"size:32;not null;default:pending;index" json:"review_status"`
	Status       string     `gorm:"size:32;not null;default:normal;index" json:"status"`
	VoidReason   string     `gorm:"type:text" json:"void_reason"`
	VoidedAt     *time.Time `json:"voided_at"`
}

type CapitalFlow struct {
	shared.BaseModel
	FlowType      string     `gorm:"size:32;not null;index:idx_capital_flows_type_date" json:"flow_type"`
	OwnershipType string     `gorm:"size:32;index" json:"ownership_type"`
	FromAccountID *uint64    `gorm:"index" json:"from_account_id"`
	ToAccountID   *uint64    `gorm:"index" json:"to_account_id"`
	Currency      string     `gorm:"size:16;not null;default:CNY" json:"currency"`
	ExchangeRate  string     `gorm:"type:decimal(20,8);not null;default:1" json:"exchange_rate"`
	AmountNative  *string    `gorm:"type:decimal(20,4)" json:"amount_native"`
	Amount        string     `gorm:"type:decimal(20,4);not null" json:"amount"`
	FlowDate      string     `gorm:"type:date;not null;index;index:idx_capital_flows_type_date" json:"flow_date"`
	ReasonType    string     `gorm:"size:32" json:"reason_type"`
	Remark        string     `gorm:"type:text" json:"remark"`
	Status        string     `gorm:"size:32;not null;default:normal;index" json:"status"`
	VoidReason    string     `gorm:"type:text" json:"void_reason"`
	VoidedAt      *time.Time `json:"voided_at"`
}

func (CapitalFlow) TableName() string {
	return "capital_flows"
}

func (item *Transaction) AfterFind(_ *gorm.DB) error {
	item.TxDate = shared.NormalizeDateString(item.TxDate)
	return nil
}

func (item *CapitalFlow) AfterFind(_ *gorm.DB) error {
	item.FlowDate = shared.NormalizeDateString(item.FlowDate)
	return nil
}
