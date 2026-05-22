package settlement

import (
	"fmt"
	"time"

	"my-finace-app-backend/internal/domain/shared"

	"gorm.io/gorm"
)

type Rule struct {
	shared.BaseModel
	Year           int    `gorm:"not null;uniqueIndex" json:"year"`
	BaseReturnRate string `gorm:"type:decimal(18,8);not null" json:"base_return_rate"`
	ShareRatio     string `gorm:"type:decimal(18,8);not null" json:"share_ratio"`
	Enabled        bool   `gorm:"not null;default:true" json:"enabled"`
	Remark         string `gorm:"type:text" json:"remark"`
}

func (Rule) TableName() string {
	return "settlement_rules"
}

type AnnualSettlement struct {
	shared.BaseModel
	Year                    int        `gorm:"not null;index" json:"year"`
	RuleID                  *uint64    `gorm:"index" json:"rule_id"`
	BaseReturnRate          string     `gorm:"type:decimal(18,8);not null" json:"base_return_rate"`
	ShareRatio              string     `gorm:"type:decimal(18,8);not null" json:"share_ratio"`
	BeginningSnapshotID     *uint64    `gorm:"index" json:"beginning_snapshot_id"`
	EndingSnapshotID        uint64     `gorm:"not null;index" json:"ending_snapshot_id"`
	BeginningTotalAssets    string     `gorm:"type:decimal(20,4);not null" json:"beginning_total_assets"`
	EndingTotalAssets       string     `gorm:"type:decimal(20,4);not null" json:"ending_total_assets"`
	ExternalInSum           string     `gorm:"type:decimal(20,4);not null;default:0" json:"external_in_sum"`
	ExternalOutSum          string     `gorm:"type:decimal(20,4);not null;default:0" json:"external_out_sum"`
	WeightedPrincipal       string     `gorm:"type:decimal(20,4);not null" json:"weighted_principal"`
	AnnualProfit            string     `gorm:"type:decimal(20,4);not null" json:"annual_profit"`
	AnnualReturnRate        *string    `gorm:"type:decimal(18,8)" json:"annual_return_rate"`
	MyWeightedPrincipal     string     `gorm:"type:decimal(20,4);not null" json:"my_weighted_principal"`
	MyInvestmentProfit      string     `gorm:"type:decimal(20,4);not null" json:"my_investment_profit"`
	FamilyWeightedPrincipal string     `gorm:"type:decimal(20,4);not null" json:"family_weighted_principal"`
	FamilyProfit            string     `gorm:"type:decimal(20,4);not null" json:"family_profit"`
	FamilyBaseProfit        string     `gorm:"type:decimal(20,4);not null" json:"family_base_profit"`
	ExcessProfit            string     `gorm:"type:decimal(20,4);not null" json:"excess_profit"`
	MyManagementShare       string     `gorm:"type:decimal(20,4);not null" json:"my_management_share"`
	DistanceToThreshold     string     `gorm:"type:decimal(20,4);not null;default:0" json:"distance_to_threshold"`
	Status                  string     `gorm:"size:32;not null;index" json:"status"`
	ActiveKey               *string    `gorm:"size:64;uniqueIndex:uk_annual_settlements_active_key" json:"active_key"`
	ConfirmedAt             *time.Time `json:"confirmed_at"`
	VoidedAt                *time.Time `json:"voided_at"`
	Remark                  string     `gorm:"type:text" json:"remark"`
}

func (AnnualSettlement) TableName() string {
	return "annual_settlements"
}

func (item *AnnualSettlement) BeforeSave(_ *gorm.DB) error {
	if item.Status == "trial" || item.Status == "confirmed" || item.Status == "adjusted" {
		activeKey := fmt.Sprintf("%d:%s", item.Year, item.Status)
		item.ActiveKey = &activeKey
	} else {
		item.ActiveKey = nil
	}
	return nil
}

type Adjustment struct {
	shared.BaseModel
	SettlementID uint64 `gorm:"not null;index" json:"settlement_id"`
	Amount       string `gorm:"type:decimal(20,4);not null" json:"amount"`
	Reason       string `gorm:"type:text;not null" json:"reason"`
	Remark       string `gorm:"type:text" json:"remark"`
}

func (Adjustment) TableName() string {
	return "settlement_adjustments"
}
