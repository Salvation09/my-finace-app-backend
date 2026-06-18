package repository

import (
	"context"
	"errors"

	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/valuation"

	"gorm.io/gorm"
)

type PriceQuoteFilters struct {
	AssetID  string
	Source   string
	DateFrom string
	DateTo   string
}

type PriceQuoteRepository struct {
	db *gorm.DB
}

type QuoteSyncCandidate struct {
	Asset asset.Asset
}

func NewPriceQuoteRepository(db *gorm.DB) PriceQuoteRepository {
	return PriceQuoteRepository{db: db}
}

func (r PriceQuoteRepository) Transaction(ctx context.Context, fn func(tx PriceQuoteRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(PriceQuoteRepository{db: tx})
	})
}

func (r PriceQuoteRepository) List(ctx context.Context, filters PriceQuoteFilters) ([]valuation.PriceQuote, error) {
	var items []valuation.PriceQuote
	query := r.db.WithContext(ctx).Model(&valuation.PriceQuote{})
	if filters.AssetID != "" {
		query = query.Where("asset_id = ?", filters.AssetID)
	}
	if filters.Source != "" {
		query = query.Where("source = ?", filters.Source)
	}
	if filters.DateFrom != "" {
		query = query.Where("quote_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("quote_date <= ?", filters.DateTo)
	}
	err := query.Order("quote_date desc, id desc").Find(&items).Error
	return items, err
}

func (r PriceQuoteRepository) Create(ctx context.Context, item *valuation.PriceQuote) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r PriceQuoteRepository) ExistingQuote(ctx context.Context, assetID uint64, quoteDate string, source string) (valuation.PriceQuote, bool, error) {
	var item valuation.PriceQuote
	err := r.db.WithContext(ctx).
		Where("asset_id = ? AND quote_date = ? AND source = ?", assetID, quoteDate, source).
		Order("id desc").
		First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return valuation.PriceQuote{}, false, nil
	}
	if err != nil {
		return valuation.PriceQuote{}, false, err
	}
	return item, true, nil
}

func (r PriceQuoteRepository) ListQuoteSyncCandidates(ctx context.Context) ([]QuoteSyncCandidate, error) {
	var assets []asset.Asset
	err := r.db.WithContext(ctx).
		Model(&asset.Asset{}).
		Joins("JOIN holdings ON holdings.asset_id = assets.id").
		Where("assets.status = ?", "normal").
		Where("assets.code IS NOT NULL AND assets.code <> ''").
		Where("assets.asset_class IN ?", []string{"fund", "stock", "bond", "gold"}).
		Where("holdings.status = ?", "holding").
		Where("holdings.quantity IS NOT NULL AND holdings.quantity > 0").
		Group("assets.id").
		Order("assets.id asc").
		Find(&assets).Error
	if err != nil {
		return nil, err
	}
	result := make([]QuoteSyncCandidate, 0, len(assets))
	for _, item := range assets {
		result = append(result, QuoteSyncCandidate{Asset: item})
	}
	return result, nil
}

func (r PriceQuoteRepository) CreateQuoteSyncRun(ctx context.Context, item *valuation.QuoteSyncRun) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r PriceQuoteRepository) SaveQuoteSyncRun(ctx context.Context, item *valuation.QuoteSyncRun) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r PriceQuoteRepository) CreateQuoteSyncItem(ctx context.Context, item *valuation.QuoteSyncItem) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r PriceQuoteRepository) ListQuoteSyncRuns(ctx context.Context, limit int) ([]valuation.QuoteSyncRun, error) {
	var items []valuation.QuoteSyncRun
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	err := r.db.WithContext(ctx).Order("started_at desc, id desc").Limit(limit).Find(&items).Error
	return items, err
}

func (r PriceQuoteRepository) ListQuoteSyncItems(ctx context.Context, runID uint64) ([]valuation.QuoteSyncItem, error) {
	var items []valuation.QuoteSyncItem
	err := r.db.WithContext(ctx).
		Where("run_id = ?", runID).
		Order("id asc").
		Find(&items).Error
	return items, err
}

func (r PriceQuoteRepository) ListActiveHoldingsByAsset(ctx context.Context, assetID uint64) ([]holding.Holding, error) {
	var items []holding.Holding
	err := r.db.WithContext(ctx).
		Where("asset_id = ? AND status = ?", assetID, "holding").
		Order("account_id asc, id asc").
		Find(&items).Error
	return items, err
}

func (r PriceQuoteRepository) SaveHolding(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r PriceQuoteRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
