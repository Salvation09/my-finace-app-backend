package dashboard

import "my-finace-app-backend/internal/domain/shared"

type TargetAllocation struct {
	shared.BaseModel
	TargetType   string  `gorm:"size:32;not null;index" json:"target_type"`
	AssetClass   string  `gorm:"size:32;index" json:"asset_class"`
	AssetID      *uint64 `gorm:"index" json:"asset_id"`
	TargetWeight string  `gorm:"type:decimal(10,6);not null" json:"target_weight"`
	Enabled      bool    `gorm:"not null;default:true;index" json:"enabled"`
	Remark       string  `gorm:"type:text" json:"remark"`
}

func (TargetAllocation) TableName() string {
	return "target_allocations"
}

type ReviewNote struct {
	shared.BaseModel
	ReviewType           string  `gorm:"size:32;not null;index:idx_review_notes_type_period" json:"review_type"`
	Period               string  `gorm:"size:16;index:idx_review_notes_type_period" json:"period"`
	RelatedTransactionID *uint64 `gorm:"index" json:"related_transaction_id"`
	Content              string  `gorm:"type:text" json:"content"`
	Status               string  `gorm:"size:32;not null;default:saved;index" json:"status"`
}

func (ReviewNote) TableName() string {
	return "review_notes"
}

type UserPreference struct {
	shared.BaseModel
	PrefKey   string `gorm:"size:128;not null;uniqueIndex" json:"pref_key"`
	PrefValue string `gorm:"type:text" json:"pref_value"`
}

func (UserPreference) TableName() string {
	return "user_preferences"
}

type ReviewTransaction struct {
	ID           uint64  `json:"id"`
	AccountID    uint64  `json:"account_id"`
	AssetID      uint64  `json:"asset_id"`
	HoldingID    *uint64 `json:"holding_id"`
	TxType       string  `json:"tx_type"`
	TxDate       string  `json:"tx_date"`
	Amount       string  `json:"amount"`
	Fee          string  `json:"fee"`
	Reason       string  `json:"reason"`
	Expectation  string  `json:"expectation"`
	RiskNote     string  `json:"risk_note"`
	Emotion      string  `json:"emotion"`
	ReviewStatus string  `json:"review_status"`
	Status       string  `json:"status"`
}
