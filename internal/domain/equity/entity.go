package equity

import (
	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type LedgerEntry struct {
	shared.BaseModel
	EntryDate            string  `gorm:"type:date;not null;index" json:"entry_date"`
	EntryType            string  `gorm:"size:32;not null;index" json:"entry_type"`
	Amount               string  `gorm:"type:decimal(20,4);not null;default:0" json:"amount"`
	RelatedAccountID     *uint64 `gorm:"index" json:"related_account_id"`
	RelatedCapitalFlowID *uint64 `gorm:"index" json:"related_capital_flow_id"`
	SettlementID         *uint64 `gorm:"index" json:"settlement_id"`
	AdjustmentID         *uint64 `gorm:"index" json:"adjustment_id"`
	Remark               string  `gorm:"type:text" json:"remark"`
	Status               string  `gorm:"size:32;not null;default:effective;index" json:"status"`
	Source               string  `gorm:"size:64;not null;index;uniqueIndex:uk_equity_source_type" json:"source"`
	SourceRefID          *uint64 `gorm:"uniqueIndex:uk_equity_source_type" json:"source_ref_id"`
}

func (LedgerEntry) TableName() string {
	return "equity_ledger_entries"
}

func (item *LedgerEntry) AfterFind(_ *gorm.DB) error {
	item.EntryDate = shared.NormalizeDateString(item.EntryDate)
	return nil
}
