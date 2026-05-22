package snapshot

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Snapshot struct {
	shared.BaseModel
	SnapshotDate            string     `gorm:"type:date;not null;index" json:"snapshot_date"`
	SnapshotType            string     `gorm:"size:32;not null;index" json:"snapshot_type"`
	Status                  string     `gorm:"size:32;not null;default:estimated;index" json:"status"`
	ActiveKey               *string    `gorm:"size:64;uniqueIndex:uk_snapshots_active_key" json:"active_key"`
	BaseCurrency            string     `gorm:"size:16;not null;default:CNY" json:"base_currency"`
	TotalAssets             string     `gorm:"type:decimal(20,4);not null;default:0" json:"total_assets"`
	MyEquityBookAmount      string     `gorm:"type:decimal(20,4);not null;default:0" json:"my_equity_book_amount"`
	MyEquityEstimatedAmount string     `gorm:"type:decimal(20,4);not null;default:0" json:"my_equity_estimated_amount"`
	FamilyTrustAmount       string     `gorm:"type:decimal(20,4);not null;default:0" json:"family_trust_amount"`
	AccountCount            int        `gorm:"not null;default:0" json:"account_count"`
	HoldingCount            int        `gorm:"not null;default:0" json:"holding_count"`
	SourceAuditLogID        uint64     `gorm:"not null;default:0" json:"source_audit_log_id"`
	ReplacedSnapshotID      *uint64    `gorm:"index" json:"replaced_snapshot_id"`
	Remark                  string     `gorm:"type:text" json:"remark"`
	ConfirmedAt             *time.Time `json:"confirmed_at"`
	InvalidatedAt           *time.Time `json:"invalidated_at"`
}

func (Snapshot) TableName() string {
	return "snapshots"
}

func (item *Snapshot) AfterFind(_ *gorm.DB) error {
	item.SnapshotDate = shared.NormalizeDateString(item.SnapshotDate)
	return nil
}

type SnapshotAccount struct {
	ID           uint64    `gorm:"primaryKey" json:"id"`
	SnapshotID   uint64    `gorm:"not null;index" json:"snapshot_id"`
	AccountID    uint64    `gorm:"not null;index" json:"account_id"`
	OwnerID      uint64    `gorm:"not null;index" json:"owner_id"`
	ChannelID    uint64    `gorm:"not null;index" json:"channel_id"`
	AccountName  string    `gorm:"size:128;not null" json:"account_name"`
	OwnerName    string    `gorm:"size:64;not null" json:"owner_name"`
	ChannelName  string    `gorm:"size:128;not null" json:"channel_name"`
	TotalAssets  string    `gorm:"type:decimal(20,4);not null;default:0" json:"total_assets"`
	CashAmount   string    `gorm:"type:decimal(20,4);not null;default:0" json:"cash_amount"`
	HoldingCount int       `gorm:"not null;default:0" json:"holding_count"`
	CreatedAt    time.Time `json:"created_at"`
}

func (SnapshotAccount) TableName() string {
	return "snapshot_accounts"
}

type SnapshotHolding struct {
	ID                uint64    `gorm:"primaryKey" json:"id"`
	SnapshotID        uint64    `gorm:"not null;index" json:"snapshot_id"`
	AccountID         uint64    `gorm:"not null;index" json:"account_id"`
	HoldingID         uint64    `gorm:"not null;index" json:"holding_id"`
	AssetID           uint64    `gorm:"not null;index" json:"asset_id"`
	AccountName       string    `gorm:"size:128;not null" json:"account_name"`
	AssetName         string    `gorm:"size:128;not null" json:"asset_name"`
	AssetCode         *string   `gorm:"size:64" json:"asset_code"`
	AssetClass        string    `gorm:"size:32;not null;index" json:"asset_class"`
	SubType           string    `gorm:"size:64" json:"sub_type"`
	Market            string    `gorm:"size:32" json:"market"`
	Currency          string    `gorm:"size:16;not null;default:CNY" json:"currency"`
	ExchangeRate      string    `gorm:"type:decimal(20,8);not null;default:1" json:"exchange_rate"`
	Quantity          *string   `gorm:"type:decimal(24,8)" json:"quantity"`
	MarketValueNative *string   `gorm:"type:decimal(20,4)" json:"market_value_native"`
	CostAmountNative  *string   `gorm:"type:decimal(20,4)" json:"cost_amount_native"`
	FloatingPNLNative *string   `gorm:"type:decimal(20,4)" json:"floating_pnl_native"`
	MarketValue       string    `gorm:"type:decimal(20,4);not null;default:0" json:"market_value"`
	CostAmount        *string   `gorm:"type:decimal(20,4)" json:"cost_amount"`
	FloatingPNL       *string   `gorm:"type:decimal(20,4)" json:"floating_pnl"`
	ReturnRate        *string   `gorm:"type:decimal(18,8)" json:"return_rate"`
	LatestPrice       *string   `gorm:"type:decimal(20,8)" json:"latest_price"`
	ValuationSource   string    `gorm:"size:32;not null;index" json:"valuation_source"`
	ValuationDate     *string   `gorm:"type:date" json:"valuation_date"`
	CreatedAt         time.Time `json:"created_at"`
}

func (SnapshotHolding) TableName() string {
	return "snapshot_holdings"
}

type SnapshotTag struct {
	shared.BaseModel
	SnapshotID uint64 `gorm:"not null;index" json:"snapshot_id"`
	HoldingID  uint64 `gorm:"not null;index" json:"holding_id"`
	TagID      uint64 `gorm:"not null;index" json:"tag_id"`
	TagName    string `gorm:"size:64;not null" json:"tag_name"`
}

func (SnapshotTag) TableName() string {
	return "snapshot_tags"
}

func (item *SnapshotHolding) AfterFind(_ *gorm.DB) error {
	if item.ValuationDate != nil {
		value := shared.NormalizeDateString(*item.ValuationDate)
		item.ValuationDate = &value
	}
	return nil
}
