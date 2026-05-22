package application

import "testing"

func TestHoldingAccountingFieldUpdateRequiresCorrection(t *testing.T) {
	input := HoldingInput{MarketValue: "1000.0000"}

	err := validateHoldingMetadataUpdate(input)

	if err == nil {
		t.Fatalf("holding accounting update should be rejected")
	}
}

func TestHoldingMetadataUpdateAllowsStrategyAndTags(t *testing.T) {
	strategyType := "long_term"
	input := HoldingInput{StrategyType: &strategyType, TagIDs: []uint64{1, 2}}

	if err := validateHoldingMetadataUpdate(input); err != nil {
		t.Fatalf("metadata-only holding update should be allowed: %v", err)
	}
}

func TestSystemCashAssetCannotBeUsedAsManualHolding(t *testing.T) {
	code := "CASH"

	err := ensureNotSystemCashAsset("system", &code, "manual")

	if err == nil {
		t.Fatalf("system cash asset should be reserved for cash sync")
	}
}

func TestNormalizeSetupHoldingInputDerivesMissingAccountingFields(t *testing.T) {
	normalized, err := normalizeSetupHoldingInput(SetupHoldingInput{
		ExchangeRate:      "1",
		MarketValue:       "1200.0000",
		MarketValueNative: stringPtr("1200.0000"),
		CostAmount:        stringPtr("1000.0000"),
		Quantity:          stringPtr("10.00000000"),
	})

	if err != nil {
		t.Fatalf("normalize setup holding input: %v", err)
	}
	if normalized.FloatingPNL == nil || *normalized.FloatingPNL != "200.0000" {
		t.Fatalf("floating pnl = %v, want 200.0000", normalized.FloatingPNL)
	}
	if normalized.LatestPrice == nil || *normalized.LatestPrice != "120.00000000" {
		t.Fatalf("latest price = %v, want 120.00000000", normalized.LatestPrice)
	}
}
