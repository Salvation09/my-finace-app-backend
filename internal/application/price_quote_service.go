package application

import (
	"context"
	"fmt"
	"strings"

	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/valuation"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type PriceQuoteInput struct {
	AssetID   uint64 `json:"asset_id"`
	QuoteDate string `json:"quote_date"`
	Price     string `json:"price"`
	Source    string `json:"source"`
	Remark    string `json:"remark"`
}

type PriceQuoteCreateResult struct {
	Quote    valuation.PriceQuote `json:"quote"`
	Warnings []string             `json:"warnings"`
}

type PriceQuoteService struct {
	priceQuotes repository.PriceQuoteRepository
	assets      repository.AssetRepository
	holdings    repository.HoldingRepository
}

func NewPriceQuoteService(
	priceQuotes repository.PriceQuoteRepository,
	assets repository.AssetRepository,
	holdings repository.HoldingRepository,
) PriceQuoteService {
	return PriceQuoteService{priceQuotes: priceQuotes, assets: assets, holdings: holdings}
}

func (s PriceQuoteService) List(ctx context.Context, filters repository.PriceQuoteFilters) (ListResult[valuation.PriceQuote], error) {
	items, err := s.priceQuotes.List(ctx, filters)
	if err != nil {
		return ListResult[valuation.PriceQuote]{}, err
	}
	return listResult(items), nil
}

func (s PriceQuoteService) Create(ctx context.Context, input PriceQuoteInput) (PriceQuoteCreateResult, error) {
	if input.AssetID == 0 {
		return PriceQuoteCreateResult{}, apierrors.New("PRICE_QUOTE_ASSET_REQUIRED", "请选择标的")
	}
	if strings.TrimSpace(input.QuoteDate) == "" {
		return PriceQuoteCreateResult{}, apierrors.New("PRICE_QUOTE_DATE_REQUIRED", "价格日期必填")
	}
	price, err := normalizePositiveRequiredDecimal(input.Price, 8, "PRICE_QUOTE_PRICE_INVALID", "价格或净值必须大于 0")
	if err != nil {
		return PriceQuoteCreateResult{}, err
	}
	assetItem, err := s.assets.Get(ctx, input.AssetID)
	if err != nil {
		return PriceQuoteCreateResult{}, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
	}
	if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "价格更新不能维护系统现金标的"); err != nil {
		return PriceQuoteCreateResult{}, err
	}

	source := defaultString(input.Source, "manual")
	quote := valuation.PriceQuote{
		AssetID: input.AssetID, QuoteDate: strings.TrimSpace(input.QuoteDate),
		Price: price, Source: source, Remark: strings.TrimSpace(input.Remark),
	}
	warnings := []string{}

	if err := s.priceQuotes.Transaction(ctx, func(tx repository.PriceQuoteRepository) error {
		var err error
		quote, err = createPriceQuoteWithRepository(ctx, tx, quote)
		return err
	}); err != nil {
		return PriceQuoteCreateResult{}, err
	}

	if quote.SkippedHoldingCount > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 个持仓缺少数量，未自动刷新估值", quote.SkippedHoldingCount))
	}
	return PriceQuoteCreateResult{Quote: quote, Warnings: warnings}, nil
}

func createPriceQuoteWithRepository(ctx context.Context, tx repository.PriceQuoteRepository, quote valuation.PriceQuote) (valuation.PriceQuote, error) {
	holdings, err := tx.ListActiveHoldingsByAsset(ctx, quote.AssetID)
	if err != nil {
		return valuation.PriceQuote{}, err
	}
	applied, skipped, err := applyPriceQuoteToHoldings(ctx, tx, holdings, quote.Price, quote.QuoteDate, quote.Source)
	if err != nil {
		return valuation.PriceQuote{}, err
	}
	quote.AppliedHoldingCount = applied
	quote.SkippedHoldingCount = skipped
	if err := tx.Create(ctx, &quote); err != nil {
		return valuation.PriceQuote{}, mapRepositoryError(err, "", "")
	}
	if err := writeMasterDataAudit(ctx, tx, "price_quote", quote.ID, "price_quote_created", nil, quote, quote.Remark); err != nil {
		return valuation.PriceQuote{}, err
	}
	return quote, nil
}

func applyPriceQuoteToHoldings(ctx context.Context, tx repository.PriceQuoteRepository, items []holding.Holding, priceValue string, quoteDate string, source string) (int, int, error) {
	price := mustDecimal(priceValue)
	applied := 0
	skipped := 0
	for _, item := range items {
		if item.Quantity == nil || !optionalDecimal(item.Quantity).IsPositive() {
			skipped++
			continue
		}
		before := item
		quantity := optionalDecimal(item.Quantity)
		exchangeRate := mustDecimal(defaultString(item.ExchangeRate, "1"))
		nativeValue := quantity.Mul(price)
		baseValue := nativeValue.Mul(exchangeRate)
		item.LatestPrice = decimalPtr(price, 8)
		item.LatestPriceDate = stringPointer(strings.TrimSpace(quoteDate))
		item.LatestPriceSource = stringPointer(strings.TrimSpace(source))
		item.MarketValueNative = decimalPtr(nativeValue, 4)
		item.MarketValue = baseValue.StringFixed(4)
		if item.CostAmountNative != nil {
			item.FloatingPNLNative = decimalPtr(nativeValue.Sub(optionalDecimal(item.CostAmountNative)), 4)
		}
		if item.CostAmount != nil {
			item.FloatingPNL = decimalPtr(baseValue.Sub(optionalDecimal(item.CostAmount)), 4)
		}
		item.ReturnRate = holding.CalculateReturnRate(item.CostAmount, item.FloatingPNL)
		if err := tx.SaveHolding(ctx, &item); err != nil {
			return 0, 0, err
		}
		if err := writeMasterDataAudit(ctx, tx, "holding", item.ID, "holding_price_updated", before, item, "price_quote"); err != nil {
			return 0, 0, err
		}
		applied++
	}
	return applied, skipped, nil
}

func stringPointer(value string) *string {
	return &value
}
