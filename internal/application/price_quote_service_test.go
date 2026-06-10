package application

import (
	"context"
	"testing"

	"my-finace-app-backend/internal/domain/account"
	auditdomain "my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/repository"
)

func TestPriceQuoteCreateRefreshesValuationWithoutChangingCost(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)

	quantity := "100.00000000"
	cost := "900.0000"
	floating := "100.0000"
	price := "10.00000000"
	holdingWithQuantity := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1.00000000",
		Quantity: &quantity, MarketValue: "1000.0000", CostAmount: &cost, FloatingPNL: &floating,
		LatestPrice: &price, Status: "holding", Source: "test",
	}
	if err := db.Create(&holdingWithQuantity).Error; err != nil {
		t.Fatalf("seed holding with quantity: %v", err)
	}

	secondAccount := account.Account{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, Name: "second account",
		AccountType: "broker", Currency: "CNY", Status: "normal",
	}
	if err := db.Create(&secondAccount).Error; err != nil {
		t.Fatalf("seed second account: %v", err)
	}
	noQuantityCost := "500.0000"
	noQuantityFloating := "100.0000"
	holdingWithoutQuantity := holding.Holding{
		AccountID: secondAccount.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1.00000000",
		MarketValue: "600.0000", CostAmount: &noQuantityCost, FloatingPNL: &noQuantityFloating,
		Status: "holding", Source: "test",
	}
	if err := db.Create(&holdingWithoutQuantity).Error; err != nil {
		t.Fatalf("seed holding without quantity: %v", err)
	}

	service := NewPriceQuoteService(
		repository.NewPriceQuoteRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)

	result, err := service.Create(ctx, PriceQuoteInput{
		AssetID: stock.ID, QuoteDate: "2026-06-02", Price: "12.3456", Source: "manual", Remark: "手工净值",
	})
	if err != nil {
		t.Fatalf("create price quote: %v", err)
	}
	if result.Quote.AppliedHoldingCount != 1 || result.Quote.SkippedHoldingCount != 1 {
		t.Fatalf("applied/skipped = %d/%d, want 1/1", result.Quote.AppliedHoldingCount, result.Quote.SkippedHoldingCount)
	}
	if len(result.Warnings) != 1 {
		t.Fatalf("warnings = %v, want one warning for missing quantity", result.Warnings)
	}

	var reloaded holding.Holding
	if err := db.First(&reloaded, holdingWithQuantity.ID).Error; err != nil {
		t.Fatalf("reload holding with quantity: %v", err)
	}
	if reloaded.MarketValue != "1234.5600" {
		t.Fatalf("market value = %s, want 1234.5600", reloaded.MarketValue)
	}
	if reloaded.CostAmount == nil || *reloaded.CostAmount != "900.0000" {
		t.Fatalf("cost amount = %v, want unchanged 900.0000", reloaded.CostAmount)
	}
	if reloaded.FloatingPNL == nil || *reloaded.FloatingPNL != "334.5600" {
		t.Fatalf("floating pnl = %v, want 334.5600", reloaded.FloatingPNL)
	}
	if reloaded.LatestPrice == nil || *reloaded.LatestPrice != "12.34560000" {
		t.Fatalf("latest price = %v, want 12.34560000", reloaded.LatestPrice)
	}

	var skipped holding.Holding
	if err := db.First(&skipped, holdingWithoutQuantity.ID).Error; err != nil {
		t.Fatalf("reload holding without quantity: %v", err)
	}
	if skipped.MarketValue != "600.0000" {
		t.Fatalf("skipped market value = %s, want unchanged 600.0000", skipped.MarketValue)
	}
	if skipped.LatestPrice != nil {
		t.Fatalf("skipped latest price = %v, want nil", skipped.LatestPrice)
	}

	var auditCount int64
	if err := db.Model(&auditdomain.Log{}).
		Where("entity_type = ? AND entity_id = ? AND action = ?", "price_quote", result.Quote.ID, "price_quote_created").
		Count(&auditCount).Error; err != nil {
		t.Fatalf("count audit logs: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d, want 1", auditCount)
	}
}
