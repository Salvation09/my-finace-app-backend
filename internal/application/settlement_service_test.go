package application

import (
	"testing"

	"my-finace-app-backend/internal/domain/equity"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
)

func TestCalculateSettlementTrialAllocatesManagementShareOnlyFromFamilyExcessProfit(t *testing.T) {
	result, err := calculateSettlementTrial(settlementCalculationInput{
		Year:                 2026,
		BaseReturnRate:       "0.04000000",
		ShareRatio:           "0.60000000",
		BeginningTotalAssets: "1000000.0000",
		EndingTotalAssets:    "1100000.0000",
		MyBeginningEquity:    "100000.0000",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertSettlementField(t, "weighted_principal", result.WeightedPrincipal, "1000000.0000")
	assertSettlementField(t, "annual_profit", result.AnnualProfit, "100000.0000")
	assertSettlementField(t, "annual_return_rate", result.AnnualReturnRate, "0.10000000")
	assertSettlementField(t, "my_weighted_principal", result.MyWeightedPrincipal, "100000.0000")
	assertSettlementField(t, "my_investment_profit", result.MyInvestmentProfit, "10000.0000")
	assertSettlementField(t, "family_weighted_principal", result.FamilyWeightedPrincipal, "900000.0000")
	assertSettlementField(t, "family_profit", result.FamilyProfit, "90000.0000")
	assertSettlementField(t, "family_base_profit", result.FamilyBaseProfit, "36000.0000")
	assertSettlementField(t, "excess_profit", result.ExcessProfit, "54000.0000")
	assertSettlementField(t, "my_management_share", result.MyManagementShare, "32400.0000")
	assertSettlementField(t, "distance_to_threshold", result.DistanceToThreshold, "0.0000")
}

func TestCalculateSettlementTrialReturnsZeroManagementShareForLossYear(t *testing.T) {
	result, err := calculateSettlementTrial(settlementCalculationInput{
		Year:                 2026,
		BaseReturnRate:       "0.04000000",
		ShareRatio:           "0.60000000",
		BeginningTotalAssets: "1000000.0000",
		EndingTotalAssets:    "950000.0000",
		MyBeginningEquity:    "100000.0000",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertSettlementField(t, "annual_return_rate", result.AnnualReturnRate, "-0.05000000")
	assertSettlementField(t, "my_investment_profit", result.MyInvestmentProfit, "-5000.0000")
	assertSettlementField(t, "family_profit", result.FamilyProfit, "-45000.0000")
	assertSettlementField(t, "excess_profit", result.ExcessProfit, "0.0000")
	assertSettlementField(t, "my_management_share", result.MyManagementShare, "0.0000")
	assertSettlementField(t, "distance_to_threshold", result.DistanceToThreshold, "81000.0000")
}

func TestCalculateSettlementTrialUsesWeightedExternalFlows(t *testing.T) {
	result, err := calculateSettlementTrial(settlementCalculationInput{
		Year:                 2026,
		BaseReturnRate:       "0.04000000",
		ShareRatio:           "0.60000000",
		BeginningTotalAssets: "1000000.0000",
		EndingTotalAssets:    "1040000.0000",
		MyBeginningEquity:    "100000.0000",
		ExternalFlows: []settlementFlow{
			{FlowType: "external_in", OwnershipType: "family_trust", FlowDate: "2026-07-01", Amount: "36500.0000"},
			{FlowType: "external_out", OwnershipType: "my_equity", FlowDate: "2026-10-01", Amount: "10000.0000"},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertSettlementField(t, "external_in_sum", result.ExternalInSum, "36500.0000")
	assertSettlementField(t, "external_out_sum", result.ExternalOutSum, "10000.0000")
	assertSettlementField(t, "weighted_principal", result.WeightedPrincipal, "1015879.4521")
	assertSettlementField(t, "my_weighted_principal", result.MyWeightedPrincipal, "97479.4521")
	assertSettlementField(t, "family_weighted_principal", result.FamilyWeightedPrincipal, "918400.0000")
}

func TestCalculateSettlementTrialUsesPeriodEndForPartialYearWeights(t *testing.T) {
	result, err := calculateSettlementTrial(settlementCalculationInput{
		Year:                 2026,
		PeriodEnd:            "2026-06-30",
		BaseReturnRate:       "0.04000000",
		ShareRatio:           "0.60000000",
		BeginningTotalAssets: "1000000.0000",
		EndingTotalAssets:    "1000000.0000",
		MyBeginningEquity:    "100000.0000",
		ExternalFlows: []settlementFlow{
			{FlowType: "external_in", OwnershipType: "family_trust", FlowDate: "2026-06-01", Amount: "18100.0000"},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertSettlementField(t, "weighted_principal", result.WeightedPrincipal, "1003000.0000")
}

func TestDefaultSettlementRuleIsReadOnlyEnabledBaseline(t *testing.T) {
	rule := defaultSettlementRule(2026)

	if rule.ID != 0 {
		t.Fatalf("default rule should not look persisted, got id %d", rule.ID)
	}
	if rule.Year != 2026 || rule.BaseReturnRate != "0.04000000" || rule.ShareRatio != "0.60000000" || !rule.Enabled {
		t.Fatalf("unexpected default rule: %+v", rule)
	}
}

func TestValidateSettlementRuleRejectsDisabledRule(t *testing.T) {
	err := validateSettlementRuleForComputation(settlementdomain.Rule{Year: 2026, Enabled: false})

	if err == nil {
		t.Fatalf("disabled settlement rule should be rejected")
	}
}

func TestSettlementStatusPriorityPrefersAdjustedOverConfirmedOverTrial(t *testing.T) {
	statuses := settlementDetailStatuses()

	want := []string{"adjusted", "confirmed", "trial"}
	for index, item := range want {
		if statuses[index] != item {
			t.Fatalf("status priority[%d] = %s, want %s", index, statuses[index], item)
		}
	}
}

func TestSettlementToTrialViewPreservesConfirmedResult(t *testing.T) {
	rate := "0.08000000"
	trial := settlementToTrialView(settlementdomain.AnnualSettlement{
		Year:                    2026,
		Status:                  "confirmed",
		BaseReturnRate:          "0.04000000",
		ShareRatio:              "0.60000000",
		BeginningTotalAssets:    "1000000.0000",
		EndingTotalAssets:       "1080000.0000",
		WeightedPrincipal:       "1000000.0000",
		AnnualProfit:            "80000.0000",
		AnnualReturnRate:        &rate,
		MyWeightedPrincipal:     "100000.0000",
		MyInvestmentProfit:      "8000.0000",
		FamilyWeightedPrincipal: "900000.0000",
		FamilyProfit:            "72000.0000",
		FamilyBaseProfit:        "36000.0000",
		ExcessProfit:            "36000.0000",
		MyManagementShare:       "21600.0000",
		DistanceToThreshold:     "0.0000",
	})

	assertSettlementField(t, "status", trial.Status, "confirmed")
	assertSettlementField(t, "my_investment_profit", trial.MyInvestmentProfit, "8000.0000")
	assertSettlementField(t, "my_management_share", trial.MyManagementShare, "21600.0000")
	if trial.AnnualReturnRate == nil || *trial.AnnualReturnRate != rate {
		t.Fatalf("annual_return_rate = %v, want %s", trial.AnnualReturnRate, rate)
	}
}

func TestEstimateEquityAmountAddsUnconfirmedTrialProfitOnly(t *testing.T) {
	trial := SettlementTrialView{MyInvestmentProfit: "8000.0000", MyManagementShare: "21600.0000"}

	estimated := estimateEquityAmount("100000.0000", trial, false)
	if estimated != "129600.0000" {
		t.Fatalf("estimated amount = %s, want 129600.0000", estimated)
	}

	bookAfterFinal := estimateEquityAmount("129600.0000", trial, true)
	if bookAfterFinal != "129600.0000" {
		t.Fatalf("final estimated amount = %s, want book amount", bookAfterFinal)
	}
}

func TestPrincipalEquityAdjustmentExcludesSettlementLinkedAdjustment(t *testing.T) {
	settlementID := uint64(7)
	if isPrincipalEquityAdjustment(equity.LedgerEntry{EntryType: "adjustment", Status: "effective", SettlementID: &settlementID}) {
		t.Fatalf("settlement-linked adjustment must not feed same-year weighted principal")
	}
	if !isPrincipalEquityAdjustment(equity.LedgerEntry{EntryType: "adjustment", Status: "effective"}) {
		t.Fatalf("manual effective adjustment should feed weighted principal")
	}
}

func assertSettlementField(t *testing.T, name string, got string, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %s, want %s", name, got, want)
	}
}
