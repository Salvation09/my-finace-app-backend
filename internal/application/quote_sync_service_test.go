package application

import (
	"context"
	"errors"
	"testing"

	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/valuation"
	"my-finace-app-backend/internal/repository"

	"gorm.io/gorm"
)

type stubQuoteProvider struct {
	quotes map[string]ExternalQuote
	errors map[string]error
}

func (p stubQuoteProvider) Fetch(ctx context.Context, candidate QuoteSyncCandidate) (ExternalQuote, error) {
	if err := p.errors[assetCodeValue(candidate.Asset.Code)]; err != nil {
		return ExternalQuote{}, err
	}
	if quote, ok := p.quotes[assetCodeValue(candidate.Asset.Code)]; ok {
		return quote, nil
	}
	return ExternalQuote{}, errors.New("missing stub quote")
}

func TestQuoteSyncRunSyncsOnlyActivePricedAssetsAndIsIdempotent(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	fundAsset := seedQuoteSyncAsset(t, db, "Fund", "014674", "fund", "fund", "CN")
	bondFundAsset := seedQuoteSyncAsset(t, db, "Bond Fund", "050027", "bond", "信用债", "CN")
	stockClassFundAsset := seedQuoteSyncAsset(t, db, "红利 ETF 联接", "020603", "stock", "行业ETF", "CN")
	stockAsset := seedQuoteSyncAsset(t, db, "Stock", "002378", "stock", "stock", "CN")
	cashAsset := scope.CashAsset
	disabledAsset := seedQuoteSyncAsset(t, db, "Disabled", "006961", "fund", "fund", "CN")
	disabledAsset.Status = "disabled"
	if err := db.Save(&disabledAsset).Error; err != nil {
		t.Fatalf("disable asset: %v", err)
	}
	noQuantityAsset := seedQuoteSyncAsset(t, db, "No Quantity", "007194", "fund", "fund", "CN")

	seedQuoteSyncHolding(t, db, scope.Account.ID, fundAsset.ID, "100.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, bondFundAsset.ID, "100.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, stockClassFundAsset.ID, "100.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, stockAsset.ID, "10.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, cashAsset.ID, "100.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, disabledAsset.ID, "100.00000000", "100.0000")
	seedQuoteSyncHolding(t, db, scope.Account.ID, noQuantityAsset.ID, "", "100.0000")

	service := NewQuoteSyncService(repository.NewPriceQuoteRepository(db), stubQuoteProvider{
		quotes: map[string]ExternalQuote{
			"014674": {QuoteDate: "2026-06-10", Price: "0.6822", Source: "eastmoney_fund_nav"},
			"050027": {QuoteDate: "2026-06-10", Price: "1.1246", Source: "eastmoney_fund_nav"},
			"020603": {QuoteDate: "2026-06-10", Price: "1.0766", Source: "eastmoney_fund_nav"},
			"002378": {QuoteDate: "2026-06-10", Price: "18.8800", Source: "eastmoney_stock_quote"},
		},
		errors: map[string]error{},
	})

	first, err := service.Run(ctx, QuoteSyncInput{Trigger: "manual"})
	if err != nil {
		t.Fatalf("run first sync: %v", err)
	}
	if first.TotalCount != 4 || first.SuccessCount != 4 || first.SkippedCount != 0 || first.FailedCount != 0 {
		t.Fatalf("first run totals = %+v, want 4 success only", first)
	}

	var fundQuote valuation.PriceQuote
	if err := db.Where("asset_id = ? AND quote_date = ? AND source = ?", fundAsset.ID, "2026-06-10", "eastmoney_fund_nav").
		First(&fundQuote).Error; err != nil {
		t.Fatalf("find fund quote: %v", err)
	}
	var fundHolding holding.Holding
	if err := db.Where("asset_id = ?", fundAsset.ID).First(&fundHolding).Error; err != nil {
		t.Fatalf("reload fund holding: %v", err)
	}
	if fundHolding.MarketValue != "68.2200" {
		t.Fatalf("fund market value = %s, want 68.2200", fundHolding.MarketValue)
	}
	if fundHolding.LatestPrice == nil || *fundHolding.LatestPrice != "0.68220000" {
		t.Fatalf("fund latest price = %v, want 0.68220000", fundHolding.LatestPrice)
	}
	if fundHolding.LatestPriceDate == nil || *fundHolding.LatestPriceDate != "2026-06-10" {
		t.Fatalf("fund latest price date = %v, want 2026-06-10", fundHolding.LatestPriceDate)
	}
	if fundHolding.LatestPriceSource == nil || *fundHolding.LatestPriceSource != "eastmoney_fund_nav" {
		t.Fatalf("fund latest price source = %v, want eastmoney_fund_nav", fundHolding.LatestPriceSource)
	}

	second, err := service.Run(ctx, QuoteSyncInput{Trigger: "manual"})
	if err != nil {
		t.Fatalf("run second sync: %v", err)
	}
	if second.TotalCount != 4 || second.SuccessCount != 0 || second.SkippedCount != 4 || second.FailedCount != 0 {
		t.Fatalf("second run totals = %+v, want 4 skipped existing quotes", second)
	}
	var quoteCount int64
	if err := db.Model(&valuation.PriceQuote{}).Count(&quoteCount).Error; err != nil {
		t.Fatalf("count price quotes: %v", err)
	}
	if quoteCount != 4 {
		t.Fatalf("quote count = %d, want 4 after idempotent second run", quoteCount)
	}
}

func TestQuoteSyncRunRecordsProviderFailureWithoutChangingHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	fundAsset := seedQuoteSyncAsset(t, db, "Fund", "014674", "fund", "fund", "CN")
	seedQuoteSyncHolding(t, db, scope.Account.ID, fundAsset.ID, "100.00000000", "100.0000")

	service := NewQuoteSyncService(repository.NewPriceQuoteRepository(db), stubQuoteProvider{
		quotes: map[string]ExternalQuote{},
		errors: map[string]error{"014674": errors.New("upstream timeout")},
	})

	result, err := service.Run(ctx, QuoteSyncInput{Trigger: "manual"})
	if err != nil {
		t.Fatalf("run sync: %v", err)
	}
	if result.TotalCount != 1 || result.SuccessCount != 0 || result.SkippedCount != 0 || result.FailedCount != 1 {
		t.Fatalf("totals = %+v, want one failed item", result)
	}

	var item valuation.QuoteSyncItem
	if err := db.Where("run_id = ? AND asset_id = ?", result.RunID, fundAsset.ID).First(&item).Error; err != nil {
		t.Fatalf("load sync item: %v", err)
	}
	if item.Status != "failed" || item.Message != "upstream timeout" {
		t.Fatalf("item status/message = %s/%s, want failed/upstream timeout", item.Status, item.Message)
	}

	var reloaded holding.Holding
	if err := db.Where("asset_id = ?", fundAsset.ID).First(&reloaded).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "100.0000" || reloaded.LatestPrice != nil {
		t.Fatalf("holding changed after failed sync: value=%s price=%v", reloaded.MarketValue, reloaded.LatestPrice)
	}
}

func TestQuoteSyncScheduleDefaultsToEightAndTwentyTwo(t *testing.T) {
	schedule := DefaultQuoteSyncSchedule()
	if len(schedule.Times) != 2 || schedule.Times[0] != "08:00" || schedule.Times[1] != "22:00" {
		t.Fatalf("schedule times = %+v, want 08:00 and 22:00", schedule.Times)
	}
}

func TestQuoteSourceForAssetDistinguishesPublicFundsAndStocks(t *testing.T) {
	cases := []struct {
		name string
		item asset.Asset
		want string
		ok   bool
	}{
		{name: "fund class", item: assetWithCode("014674", "fund", "行业ETF", "富国 ETF 联接"), want: QuoteSyncSourceFundNav, ok: true},
		{name: "bond fund class", item: assetWithCode("050027", "bond", "信用债", "博时信用债纯债"), want: QuoteSyncSourceFundNav, ok: true},
		{name: "stock class public fund", item: assetWithCode("020603", "stock", "行业ETF", "易方达中证红利低波"), want: QuoteSyncSourceFundNav, ok: true},
		{name: "stock class share", item: assetWithCode("002378", "stock", "股票", "章源钨业"), want: QuoteSyncSourceStockQuote, ok: true},
		{name: "non numeric code", item: assetWithCode("XTU202", "stock", "股票", "私募"), want: "", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := quoteSourceForAsset(tc.item)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("quoteSourceForAsset() = %s/%v, want %s/%v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func assetWithCode(code string, assetClass string, subType string, name string) asset.Asset {
	return asset.Asset{Code: &code, AssetClass: assetClass, SubType: subType, Name: name}
}

func seedQuoteSyncAsset(t *testing.T, db *gorm.DB, name string, code string, assetClass string, subType string, market string) asset.Asset {
	t.Helper()
	item := asset.Asset{Name: name, Code: &code, AssetClass: assetClass, SubType: subType, Market: market, Currency: "CNY", Status: "normal"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed asset %s: %v", code, err)
	}
	return item
}

func seedQuoteSyncHolding(t *testing.T, db *gorm.DB, accountID uint64, assetID uint64, quantity string, marketValue string) holding.Holding {
	t.Helper()
	item := holding.Holding{AccountID: accountID, AssetID: assetID, Currency: "CNY", ExchangeRate: "1", MarketValue: marketValue, Status: "holding", Source: "quote_sync_test"}
	if quantity != "" {
		item.Quantity = &quantity
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	return item
}
