package repository

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/setup"
	"my-finace-app-backend/internal/domain/snapshot"

	"gorm.io/gorm"
)

type HoldingFilters struct {
	OwnerID      string
	ChannelID    string
	AccountID    string
	AssetID      string
	AssetClass   string
	TagID        string
	StrategyType string
	Status       string
}

type HoldingRepository struct {
	db *gorm.DB
}

func NewHoldingRepository(db *gorm.DB) HoldingRepository {
	return HoldingRepository{db: db}
}

func (r HoldingRepository) Transaction(ctx context.Context, fn func(tx HoldingRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(HoldingRepository{db: tx})
	})
}

func (r HoldingRepository) List(ctx context.Context, filters HoldingFilters) ([]holding.Holding, error) {
	var holdings []holding.Holding
	query := r.db.WithContext(ctx).Model(&holding.Holding{})
	if filters.OwnerID != "" || filters.ChannelID != "" {
		query = query.Joins("JOIN accounts ON accounts.id = holdings.account_id")
	}
	if filters.AssetClass != "" {
		query = query.Joins("JOIN assets ON assets.id = holdings.asset_id")
	}
	if filters.TagID != "" {
		query = query.Joins("JOIN tag_links ON tag_links.entity_type = ? AND tag_links.entity_id = holdings.id", "holding")
	}
	if filters.OwnerID != "" {
		query = query.Where("accounts.owner_id = ?", filters.OwnerID)
	}
	if filters.ChannelID != "" {
		query = query.Where("accounts.channel_id = ?", filters.ChannelID)
	}
	if filters.AccountID != "" {
		query = query.Where("holdings.account_id = ?", filters.AccountID)
	}
	if filters.AssetID != "" {
		query = query.Where("holdings.asset_id = ?", filters.AssetID)
	}
	if filters.AssetClass != "" {
		query = query.Where("assets.asset_class = ?", filters.AssetClass)
	}
	if filters.TagID != "" {
		query = query.Where("tag_links.tag_id = ?", filters.TagID)
	}
	if filters.StrategyType != "" {
		query = query.Where("holdings.strategy_type = ?", filters.StrategyType)
	}
	status := strings.TrimSpace(filters.Status)
	if status == "" {
		status = "holding"
	}
	if status != "all" {
		query = query.Where("holdings.status = ?", status)
	}
	err := query.Order("holdings.account_id asc, holdings.market_value desc").Find(&holdings).Error
	return holdings, err
}

func (r HoldingRepository) Get(ctx context.Context, id uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r HoldingRepository) ListActiveByAccount(ctx context.Context, accountID uint64) ([]holding.Holding, error) {
	var holdings []holding.Holding
	err := r.db.WithContext(ctx).Where("account_id = ? AND status = ?", accountID, "holding").Find(&holdings).Error
	return holdings, err
}

func (r HoldingRepository) CountActive(ctx context.Context, accountID uint64, assetID uint64, excludeID uint64) (int64, error) {
	var count int64
	query := r.db.WithContext(ctx).Model(&holding.Holding{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "holding")
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count, err
}

func (r HoldingRepository) HasConfirmedSetup(ctx context.Context) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&setup.Batch{}).
		Where("status = ?", "confirmed").Count(&count).Error
	return count > 0, err
}

func (r HoldingRepository) HasAnyConfirmedSnapshot(ctx context.Context) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).
		Where("status = ?", "confirmed").Count(&count).Error
	return count > 0, err
}

func (r HoldingRepository) HasAnyFinalSettlement(ctx context.Context) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlement.AnnualSettlement{}).
		Where("status IN ?", []string{"confirmed", "adjusted"}).Count(&count).Error
	return count > 0, err
}

func (r HoldingRepository) CreateWithTags(ctx context.Context, item *holding.Holding, tagIDs []uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		return replaceTagLinks(tx, "holding", item.ID, tagIDs)
	})
}

func (r HoldingRepository) SaveWithTags(ctx context.Context, item *holding.Holding, tagIDs []uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(item).Error; err != nil {
			return err
		}
		return replaceTagLinks(tx, "holding", item.ID, tagIDs)
	})
}

func (r HoldingRepository) Save(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r HoldingRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
