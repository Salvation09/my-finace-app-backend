package repository

import (
	"context"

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
