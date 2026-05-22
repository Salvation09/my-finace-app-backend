package repository

import (
	"testing"

	"my-finace-app-backend/internal/domain/settlement"
)

func TestCalculateSnapshotEquityEstimatedAmountAddsLatestTrialBeforeFinalSettlement(t *testing.T) {
	item := settlement.AnnualSettlement{MyInvestmentProfit: "8000.0000", MyManagementShare: "21600.0000"}

	amount, err := calculateSnapshotEquityEstimatedAmount("100000.0000", item, false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if amount != "129600.0000" {
		t.Fatalf("estimated amount = %s, want 129600.0000", amount)
	}
}

func TestCalculateSnapshotEquityEstimatedAmountKeepsBookAfterFinalSettlement(t *testing.T) {
	item := settlement.AnnualSettlement{MyInvestmentProfit: "8000.0000", MyManagementShare: "21600.0000"}

	amount, err := calculateSnapshotEquityEstimatedAmount("129600.0000", item, true)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if amount != "129600.0000" {
		t.Fatalf("estimated amount = %s, want book amount", amount)
	}
}
