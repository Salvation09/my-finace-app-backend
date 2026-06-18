package application

import (
	"context"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/valuation"
	"my-finace-app-backend/internal/repository"
)

const (
	QuoteSyncSourceFundNav    = "eastmoney_fund_nav"
	QuoteSyncSourceStockQuote = "eastmoney_stock_quote"
)

type QuoteSyncInput struct {
	Trigger string `json:"trigger"`
}

type QuoteSyncResult struct {
	RunID        uint64                `json:"run_id"`
	Trigger      string                `json:"trigger"`
	Status       string                `json:"status"`
	TotalCount   int                   `json:"total_count"`
	SuccessCount int                   `json:"success_count"`
	SkippedCount int                   `json:"skipped_count"`
	FailedCount  int                   `json:"failed_count"`
	Message      string                `json:"message"`
	Items        []QuoteSyncItemResult `json:"items"`
}

type QuoteSyncItemResult struct {
	AssetID      uint64  `json:"asset_id"`
	AssetCode    string  `json:"asset_code"`
	AssetName    string  `json:"asset_name"`
	Source       string  `json:"source"`
	Status       string  `json:"status"`
	QuoteDate    *string `json:"quote_date"`
	Price        *string `json:"price"`
	PriceQuoteID *uint64 `json:"price_quote_id"`
	Message      string  `json:"message"`
}

type QuoteSyncCandidate struct {
	Asset  asset.Asset
	Source string
}

type ExternalQuote struct {
	QuoteDate string
	Price     string
	Source    string
}

type QuoteProvider interface {
	Fetch(ctx context.Context, candidate QuoteSyncCandidate) (ExternalQuote, error)
}

type QuoteSyncService struct {
	priceQuotes repository.PriceQuoteRepository
	provider    QuoteProvider
	now         func() time.Time
}

func NewQuoteSyncService(priceQuotes repository.PriceQuoteRepository, provider QuoteProvider) QuoteSyncService {
	return QuoteSyncService{priceQuotes: priceQuotes, provider: provider, now: time.Now}
}

func (s QuoteSyncService) Run(ctx context.Context, input QuoteSyncInput) (QuoteSyncResult, error) {
	trigger := defaultString(input.Trigger, "manual")
	startedAt := s.now()
	run := valuation.QuoteSyncRun{Trigger: trigger, Status: "running", StartedAt: startedAt}
	if err := s.priceQuotes.CreateQuoteSyncRun(ctx, &run); err != nil {
		return QuoteSyncResult{}, err
	}

	candidates, err := s.syncCandidates(ctx)
	if err != nil {
		finishedAt := s.now()
		run.Status = "failed"
		run.Message = err.Error()
		run.FinishedAt = &finishedAt
		_ = s.priceQuotes.SaveQuoteSyncRun(ctx, &run)
		return QuoteSyncResult{}, err
	}

	result := QuoteSyncResult{RunID: run.ID, Trigger: trigger, Status: "success", TotalCount: len(candidates)}
	for _, candidate := range candidates {
		itemResult := s.syncOne(ctx, run.ID, candidate)
		result.Items = append(result.Items, itemResult)
		switch itemResult.Status {
		case "success":
			result.SuccessCount++
		case "skipped":
			result.SkippedCount++
		default:
			result.FailedCount++
		}
	}
	if result.FailedCount > 0 && result.SuccessCount == 0 && result.SkippedCount == 0 {
		result.Status = "failed"
	} else if result.FailedCount > 0 {
		result.Status = "partial"
	}
	finishedAt := s.now()
	run.Status = result.Status
	run.TotalCount = result.TotalCount
	run.SuccessCount = result.SuccessCount
	run.SkippedCount = result.SkippedCount
	run.FailedCount = result.FailedCount
	run.Message = result.Message
	run.FinishedAt = &finishedAt
	if err := s.priceQuotes.SaveQuoteSyncRun(ctx, &run); err != nil {
		return QuoteSyncResult{}, err
	}
	return result, nil
}

func (s QuoteSyncService) ListRuns(ctx context.Context, limit int) (ListResult[valuation.QuoteSyncRun], error) {
	items, err := s.priceQuotes.ListQuoteSyncRuns(ctx, limit)
	if err != nil {
		return ListResult[valuation.QuoteSyncRun]{}, err
	}
	return listResult(items), nil
}

func (s QuoteSyncService) ListRunItems(ctx context.Context, runID uint64) (ListResult[valuation.QuoteSyncItem], error) {
	items, err := s.priceQuotes.ListQuoteSyncItems(ctx, runID)
	if err != nil {
		return ListResult[valuation.QuoteSyncItem]{}, err
	}
	return listResult(items), nil
}

func (s QuoteSyncService) syncCandidates(ctx context.Context) ([]QuoteSyncCandidate, error) {
	rows, err := s.priceQuotes.ListQuoteSyncCandidates(ctx)
	if err != nil {
		return nil, err
	}
	candidates := make([]QuoteSyncCandidate, 0, len(rows))
	for _, row := range rows {
		source, ok := quoteSourceForAsset(row.Asset)
		if !ok {
			continue
		}
		candidates = append(candidates, QuoteSyncCandidate{Asset: row.Asset, Source: source})
	}
	return candidates, nil
}

func (s QuoteSyncService) syncOne(ctx context.Context, runID uint64, candidate QuoteSyncCandidate) QuoteSyncItemResult {
	code := assetCodeValue(candidate.Asset.Code)
	base := valuation.QuoteSyncItem{
		RunID: runID, AssetID: candidate.Asset.ID, AssetCode: code, AssetName: candidate.Asset.Name,
		Source: candidate.Source, Status: "running",
	}
	quote, err := s.provider.Fetch(ctx, candidate)
	if err != nil {
		message := err.Error()
		base.Status = "failed"
		base.Message = message
		_ = s.priceQuotes.CreateQuoteSyncItem(ctx, &base)
		return quoteSyncItemResult(base)
	}
	if strings.TrimSpace(quote.Source) == "" {
		quote.Source = candidate.Source
	}
	existing, exists, err := s.priceQuotes.ExistingQuote(ctx, candidate.Asset.ID, quote.QuoteDate, quote.Source)
	if err != nil {
		base.Status = "failed"
		base.Message = err.Error()
		_ = s.priceQuotes.CreateQuoteSyncItem(ctx, &base)
		return quoteSyncItemResult(base)
	}
	base.QuoteDate = stringPointer(quote.QuoteDate)
	base.Price = stringPointer(quote.Price)
	if exists {
		base.Status = "skipped"
		base.PriceQuoteID = &existing.ID
		base.Message = "price quote already exists"
		_ = s.priceQuotes.CreateQuoteSyncItem(ctx, &base)
		return quoteSyncItemResult(base)
	}

	createdQuote := valuation.PriceQuote{
		AssetID: candidate.Asset.ID, QuoteDate: quote.QuoteDate, Price: quote.Price,
		Source: quote.Source, Remark: "quote_sync",
	}
	err = s.priceQuotes.Transaction(ctx, func(tx repository.PriceQuoteRepository) error {
		var createErr error
		createdQuote, createErr = createPriceQuoteWithRepository(ctx, tx, createdQuote)
		return createErr
	})
	if err != nil {
		base.Status = "failed"
		base.Message = err.Error()
		_ = s.priceQuotes.CreateQuoteSyncItem(ctx, &base)
		return quoteSyncItemResult(base)
	}
	base.Status = "success"
	base.PriceQuoteID = &createdQuote.ID
	base.Message = "synced"
	_ = s.priceQuotes.CreateQuoteSyncItem(ctx, &base)
	return quoteSyncItemResult(base)
}

func quoteSyncItemResult(item valuation.QuoteSyncItem) QuoteSyncItemResult {
	return QuoteSyncItemResult{
		AssetID: item.AssetID, AssetCode: item.AssetCode, AssetName: item.AssetName,
		Source: item.Source, Status: item.Status, QuoteDate: item.QuoteDate,
		Price: item.Price, PriceQuoteID: item.PriceQuoteID, Message: item.Message,
	}
}

func quoteSourceForAsset(item asset.Asset) (string, bool) {
	code := assetCodeValue(item.Code)
	if !isSixDigitCode(code) {
		return "", false
	}
	assetClass := strings.ToLower(strings.TrimSpace(item.AssetClass))
	if assetClass == "stock" && !looksLikePublicFund(item) {
		return QuoteSyncSourceStockQuote, true
	}
	if assetClass == "fund" || assetClass == "bond" || assetClass == "gold" || looksLikePublicFund(item) {
		return QuoteSyncSourceFundNav, true
	}
	return "", false
}

func isSixDigitCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, char := range code {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func looksLikePublicFund(item asset.Asset) bool {
	text := strings.ToLower(strings.Join([]string{item.Name, item.SubType, item.Remark}, " "))
	for _, keyword := range []string{"fund", "etf", "lof", "基金", "债", "黄金"} {
		if strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}
