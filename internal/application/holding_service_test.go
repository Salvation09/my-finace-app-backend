package application

import (
	"testing"

	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/shared"
	txdomain "my-finace-app-backend/internal/domain/transaction"
)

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

func TestBuildHoldingPerformanceViewUsesBackendLotsAndTransactions(t *testing.T) {
	item := holding.Holding{
		BaseModel:   shared.BaseModel{ID: 42},
		AccountID:   1,
		AssetID:     2,
		Quantity:    stringPtr("420.00000000"),
		MarketValue: "12600.0000",
		CostAmount:  stringPtr("9600.0000"),
		FloatingPNL: stringPtr("3000.0000"),
		LatestPrice: stringPtr("30.00000000"),
		Source:      "setup_initial",
	}
	transactions := []txdomain.Transaction{
		{
			BaseModel: shared.BaseModel{ID: 10}, TxType: "buy", TxDate: "2026-05-01",
			Amount: "5000.0000", Quantity: stringPtr("200.00000000"), Fee: "0.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 11}, TxType: "sell", TxDate: "2026-05-10",
			Amount: "12000.0000", Quantity: stringPtr("300.00000000"), Fee: "0.0000",
			CostAmount: stringPtr("7000.0000"), RealizedPNL: stringPtr("5000.0000"),
		},
		{
			BaseModel: shared.BaseModel{ID: 12}, TxType: "dividend", DividendType: "share_increase", TxDate: "2026-05-20",
			Amount: "600.0000", Quantity: stringPtr("20.00000000"), Fee: "0.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 13}, TxType: "dividend", DividendType: "cash", TxDate: "2026-05-25",
			Amount: "300.0000", Fee: "0.0000",
		},
	}
	lots := []holdingCostLot{
		{Quantity: mustDecimal("400.00000000"), Cost: mustDecimal("9000.0000"), OriginalQuantity: mustDecimal("600.00000000"), Source: "setup_initial", Sequence: 0},
		{Quantity: mustDecimal("20.00000000"), Cost: mustDecimal("600.0000"), OriginalQuantity: mustDecimal("20.00000000"), Source: "dividend_share_increase", TransactionID: 12, Date: "2026-05-20", Sequence: 2},
	}

	view := buildHoldingPerformanceView(item, transactions, lots)

	if view.RealizedPNL != "5000.0000" {
		t.Fatalf("realized pnl = %s, want 5000.0000", view.RealizedPNL)
	}
	if view.DividendIncome != "300.0000" {
		t.Fatalf("dividend income = %s, want 300.0000", view.DividendIncome)
	}
	if view.CumulativeReturn != "8300.0000" {
		t.Fatalf("cumulative return = %s, want 8300.0000", view.CumulativeReturn)
	}
	if view.InvestedBasis != "16600.0000" {
		t.Fatalf("invested basis = %s, want 16600.0000", view.InvestedBasis)
	}
	if len(view.CostLots) != 2 {
		t.Fatalf("cost lots len = %d, want 2", len(view.CostLots))
	}
	if view.CostLots[0].SourceLabel != "初始化" || view.CostLots[0].RemainingQuantity != "400.00000000" {
		t.Fatalf("first lot = %+v, want setup initial 400", view.CostLots[0])
	}
	if view.CostLots[1].SourceLabel != "直接增加份额" || view.CostLots[1].UnrealizedPNL != "0.0000" {
		t.Fatalf("share increase lot = %+v, want explicit share increase lot", view.CostLots[1])
	}
}
