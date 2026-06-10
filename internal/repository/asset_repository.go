package repository

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/snapshot"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	"my-finace-app-backend/internal/domain/valuation"

	"gorm.io/gorm"
)

type AssetFilters struct {
	Keyword    string
	AssetClass string
	Market     string
	Status     string
}

type AssetRepository struct {
	db *gorm.DB
}

func NewAssetRepository(db *gorm.DB) AssetRepository {
	return AssetRepository{db: db}
}

func (r AssetRepository) Transaction(ctx context.Context, fn func(tx AssetRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(AssetRepository{db: tx})
	})
}

func (r AssetRepository) List(ctx context.Context, filters AssetFilters) ([]asset.Asset, error) {
	var assets []asset.Asset
	query := r.db.WithContext(ctx).Model(&asset.Asset{})
	if keyword := strings.TrimSpace(filters.Keyword); keyword != "" {
		query = query.Where("name LIKE ? OR code LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if filters.AssetClass != "" {
		query = query.Where("asset_class = ?", filters.AssetClass)
	}
	if filters.Market != "" {
		query = query.Where("market = ?", filters.Market)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	err := query.Order("id asc").Find(&assets).Error
	return assets, err
}

func (r AssetRepository) Get(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r AssetRepository) GetNormal(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r AssetRepository) Create(ctx context.Context, item *asset.Asset) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r AssetRepository) Save(ctx context.Context, item *asset.Asset) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r AssetRepository) HasBusinessReferences(ctx context.Context, assetID uint64) (bool, error) {
	checks := []any{
		&holding.Holding{},
		&txdomain.Transaction{},
		&snapshot.SnapshotHolding{},
		&correction.Correction{},
		&valuation.PriceQuote{},
	}
	for _, model := range checks {
		var count int64
		if err := r.db.WithContext(ctx).Model(model).Where("asset_id = ?", assetID).Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (r AssetRepository) CreateWithTags(ctx context.Context, item *asset.Asset, tagIDs []uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		return replaceTagLinks(tx, "asset", item.ID, tagIDs)
	})
}

func (r AssetRepository) SaveWithTags(ctx context.Context, item *asset.Asset, tagIDs []uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(item).Error; err != nil {
			return err
		}
		return replaceTagLinks(tx, "asset", item.ID, tagIDs)
	})
}

func (r AssetRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
