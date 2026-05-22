package setup

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Batch struct {
	shared.BaseModel
	Name        string     `gorm:"size:128;not null" json:"name"`
	StartYear   int        `gorm:"not null;uniqueIndex" json:"start_year"`
	SetupDate   string     `gorm:"type:date;not null" json:"setup_date"`
	Status      string     `gorm:"size:32;not null;default:draft;index" json:"status"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

func (Batch) TableName() string {
	return "setup_batches"
}

type AccountItem struct {
	shared.BaseModel
	SetupBatchID                uint64 `gorm:"not null;index;uniqueIndex:uk_setup_account_items_batch_account" json:"setup_batch_id"`
	AccountID                   uint64 `gorm:"not null;index;uniqueIndex:uk_setup_account_items_batch_account" json:"account_id"`
	CurrentTotalAssets          string `gorm:"type:decimal(20,4);not null;default:0" json:"current_total_assets"`
	YTDProfit                   string `gorm:"type:decimal(20,4);not null;default:0" json:"ytd_profit"`
	YTDExternalIn               string `gorm:"type:decimal(20,4);not null;default:0" json:"ytd_external_in"`
	YTDExternalOut              string `gorm:"type:decimal(20,4);not null;default:0" json:"ytd_external_out"`
	ConsumeAmount               string `gorm:"type:decimal(20,4);not null;default:0" json:"consume_amount"`
	MyYTDExternalIn             string `gorm:"type:decimal(20,4);not null;default:0" json:"my_ytd_external_in"`
	MyYTDExternalOut            string `gorm:"type:decimal(20,4);not null;default:0" json:"my_ytd_external_out"`
	MyConsumeAmount             string `gorm:"type:decimal(20,4);not null;default:0" json:"my_consume_amount"`
	EffectiveExternalOut        string `gorm:"type:decimal(20,4);not null;default:0" json:"effective_external_out"`
	HoldingMarketValueSum       string `gorm:"type:decimal(20,4);not null;default:0" json:"holding_market_value_sum"`
	CashBalance                 string `gorm:"type:decimal(20,4);not null;default:0" json:"cash_balance"`
	EstimatedBeginningPrincipal string `gorm:"type:decimal(20,4);not null;default:0" json:"estimated_beginning_principal"`
	DataQualityFlags            string `gorm:"type:text" json:"data_quality_flags"`
	Remark                      string `gorm:"type:text" json:"remark"`
	Status                      string `gorm:"size:32;not null;default:active;index" json:"status"`
}

func (AccountItem) TableName() string {
	return "setup_account_items"
}

func (item *Batch) AfterFind(_ *gorm.DB) error {
	item.SetupDate = shared.NormalizeDateString(item.SetupDate)
	return nil
}
