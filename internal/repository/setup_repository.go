package repository

import (
	"context"
	"errors"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/channel"
	"my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/equity"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/owner"
	"my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/setup"
	"my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/domain/tag"
	txdomain "my-finace-app-backend/internal/domain/transaction"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type SetupRepository struct {
	db *gorm.DB
}

func NewSetupRepository(db *gorm.DB) SetupRepository {
	return SetupRepository{db: db}
}

func (r SetupRepository) Transaction(ctx context.Context, fn func(tx SetupRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(SetupRepository{db: tx})
	})
}

func (r SetupRepository) GetBatchByYear(ctx context.Context, year int) (setup.Batch, error) {
	var item setup.Batch
	err := r.db.WithContext(ctx).Where("start_year = ?", year).First(&item).Error
	return item, err
}

func (r SetupRepository) GetBatch(ctx context.Context, id uint64) (setup.Batch, error) {
	var item setup.Batch
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) CreateBatch(ctx context.Context, item *setup.Batch) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SetupRepository) SaveBatch(ctx context.Context, item *setup.Batch) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r SetupRepository) HasFinalSettlementForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlement.AnnualSettlement{}).
		Where("year = ? AND status IN ?", year, []string{"confirmed", "adjusted"}).
		Count(&count).Error
	return count > 0, err
}

func (r SetupRepository) HasConfirmedYearEndSnapshotForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).
		Where("snapshot_type = ? AND status = ? AND snapshot_date = ?", "year_end", "confirmed", yearEnd(year)).
		Count(&count).Error
	return count > 0, err
}

func (r SetupRepository) HasConfirmedSnapshotOnOrAfterDate(ctx context.Context, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).
		Where("status = ? AND snapshot_date >= ?", "confirmed", date).
		Count(&count).Error
	return count > 0, err
}

func (r SetupRepository) HasAccountActivityAfterDate(ctx context.Context, accountID uint64, date string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Where("account_id = ? AND status = ? AND tx_date >= ?", accountID, "normal", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&txdomain.CapitalFlow{}).
		Where("status = ? AND (from_account_id = ? OR to_account_id = ?) AND flow_date >= ?", "normal", accountID, accountID, date).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND status = ? AND correction_date >= ?", accountID, "effective", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r SetupRepository) HasHoldingActivityAfterDate(ctx context.Context, accountID uint64, assetID uint64, holdingID uint64, date string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Where("account_id = ? AND asset_id = ? AND status = ? AND tx_date >= ?", accountID, assetID, "normal", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("holding_id = ? AND status = ? AND correction_date >= ?", holdingID, "effective", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r SetupRepository) CountAccountItems(ctx context.Context, batchID uint64) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&setup.AccountItem{}).
		Where("setup_batch_id = ? AND status = ?", batchID, "active").
		Count(&count).Error
	return count, err
}

func (r SetupRepository) ListAccountItems(ctx context.Context, batchID uint64) ([]setup.AccountItem, error) {
	var items []setup.AccountItem
	err := r.db.WithContext(ctx).Where("setup_batch_id = ? AND status = ?", batchID, "active").
		Order("id asc").Find(&items).Error
	return items, err
}

func (r SetupRepository) GetAccountItem(ctx context.Context, id uint64) (setup.AccountItem, error) {
	var item setup.AccountItem
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) CreateAccountItem(ctx context.Context, item *setup.AccountItem) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SetupRepository) SaveAccountItem(ctx context.Context, item *setup.AccountItem) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r SetupRepository) GetOwner(ctx context.Context, id uint64) (owner.Owner, error) {
	var item owner.Owner
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) GetChannel(ctx context.Context, id uint64) (channel.Channel, error) {
	var item channel.Channel
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) FindAccount(ctx context.Context, ownerID uint64, channelID uint64, name string) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).Where("owner_id = ? AND channel_id = ? AND name = ?", ownerID, channelID, name).First(&item).Error
	return item, err
}

func (r SetupRepository) CreateAccount(ctx context.Context, item *account.Account) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SetupRepository) GetAccount(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) GetAsset(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) GetSystemCashAsset(ctx context.Context) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("market = ? AND code = ?", "system", "CASH").First(&item).Error
	return item, err
}

func (r SetupRepository) ListSetupHoldings(ctx context.Context, accountItemID uint64) ([]holding.Holding, error) {
	var items []holding.Holding
	err := r.db.WithContext(ctx).Where("source = ? AND source_ref_id = ? AND status = ?", "setup_initial", accountItemID, "holding").
		Order("id asc").Find(&items).Error
	return items, err
}

func (r SetupRepository) GetHolding(ctx context.Context, id uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SetupRepository) CountActiveHolding(ctx context.Context, accountID uint64, assetID uint64, excludeID uint64) (int64, error) {
	var count int64
	query := r.db.WithContext(ctx).Model(&holding.Holding{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "holding")
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count, err
}

func (r SetupRepository) CountUnboundActiveHoldingsForSetupAccount(ctx context.Context, accountID uint64, accountItemID uint64) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&holding.Holding{}).
		Where("account_id = ? AND status = ?", accountID, "holding").
		Where("NOT ((source = ? AND source_ref_id = ?) OR (source = ? AND source_ref_id = ?))",
			"setup_initial", accountItemID, "setup_cash", accountItemID).
		Count(&count).Error
	return count, err
}

func (r SetupRepository) CreateHolding(ctx context.Context, item *holding.Holding, tagIDs []uint64) error {
	if err := r.db.WithContext(ctx).Create(item).Error; err != nil {
		return err
	}
	return replaceTagLinks(r.db.WithContext(ctx), "holding", item.ID, tagIDs)
}

func (r SetupRepository) SaveHolding(ctx context.Context, item *holding.Holding, tagIDs []uint64) error {
	if err := r.db.WithContext(ctx).Save(item).Error; err != nil {
		return err
	}
	return replaceTagLinks(r.db.WithContext(ctx), "holding", item.ID, tagIDs)
}

func (r SetupRepository) FindSystemCashHolding(ctx context.Context, accountID uint64, cashAssetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ? AND source = ?", accountID, cashAssetID, "setup_cash").
		First(&item).Error
	return item, err
}

func (r SetupRepository) UpsertSystemCashHolding(ctx context.Context, accountID uint64, cashAssetID uint64, sourceRefID uint64, amount string) error {
	item, err := r.FindSystemCashHolding(ctx, accountID, cashAssetID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item = holding.Holding{
			AccountID: accountID, AssetID: cashAssetID, Currency: "CNY", ExchangeRate: "1",
			MarketValue: amount, Status: "holding", Source: "setup_cash", SourceRefID: &sourceRefID,
		}
		return r.db.WithContext(ctx).Create(&item).Error
	}
	item.MarketValue = amount
	item.Status = "holding"
	item.SourceRefID = &sourceRefID
	return r.db.WithContext(ctx).Save(&item).Error
}

func (r SetupRepository) ArchiveSystemCashHolding(ctx context.Context, accountID uint64, cashAssetID uint64) error {
	item, err := r.FindSystemCashHolding(ctx, accountID, cashAssetID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	item.Status = "archived"
	item.MarketValue = "0.0000"
	return r.db.WithContext(ctx).Save(&item).Error
}

func (r SetupRepository) LoadTags(ctx context.Context, entityType string, entityID uint64) ([]TagView, error) {
	var links []tag.TagLink
	if err := r.db.WithContext(ctx).Where("entity_type = ? AND entity_id = ?", entityType, entityID).Find(&links).Error; err != nil {
		return nil, err
	}
	views := make([]TagView, 0, len(links))
	for _, link := range links {
		var item tag.Tag
		if err := r.db.WithContext(ctx).First(&item, link.TagID).Error; err != nil {
			return nil, err
		}
		views = append(views, TagView{ID: item.ID, Name: item.Name, Color: item.Color, Enabled: item.Enabled})
	}
	return views, nil
}

func (r SetupRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SetupRepository) ReplaceInitialEquityEntry(ctx context.Context, batchID uint64, entryDate string, amount string, remark string) (equity.LedgerEntry, *equity.LedgerEntry, error) {
	sourceRefID := batchID
	var entry equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("source = ? AND source_ref_id = ? AND entry_type = ?", "setup_confirm", batchID, "initial").
		First(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		entry = equity.LedgerEntry{
			EntryDate: entryDate, EntryType: "initial", Amount: amount,
			Source: "setup_confirm", SourceRefID: &sourceRefID, Remark: remark, Status: "effective",
		}
		return entry, nil, r.db.WithContext(ctx).Create(&entry).Error
	}
	if err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	before := entry
	entry.EntryDate = entryDate
	entry.Amount = amount
	entry.Remark = remark
	entry.Status = "effective"
	if err := r.db.WithContext(ctx).Save(&entry).Error; err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	return entry, &before, nil
}

func (r SetupRepository) GetInitialEquityAmount(ctx context.Context, batchID uint64) (string, error) {
	var item equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("source = ? AND source_ref_id = ? AND entry_type = ?", "setup_confirm", batchID, "initial").
		First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "0.0000", nil
	}
	if err != nil {
		return "", err
	}
	return item.Amount, nil
}

func (r SetupRepository) ReplaceSetupYTDEquityEntry(ctx context.Context, accountItemID uint64, accountID uint64, source string, entryDate string, entryType string, amount string, remark string) (equity.LedgerEntry, *equity.LedgerEntry, bool, error) {
	sourceRefID := accountItemID
	amountValue, err := decimal.NewFromString(amount)
	if err != nil {
		return equity.LedgerEntry{}, nil, false, err
	}
	var entry equity.LedgerEntry
	err = r.db.WithContext(ctx).
		Where("source = ? AND source_ref_id = ?", source, accountItemID).
		First(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if amountValue.IsZero() {
			return equity.LedgerEntry{}, nil, false, nil
		}
		entry = equity.LedgerEntry{
			EntryDate: entryDate, EntryType: entryType, Amount: amount,
			RelatedAccountID: &accountID, Source: source, SourceRefID: &sourceRefID,
			Remark: remark, Status: "effective",
		}
		return entry, nil, true, r.db.WithContext(ctx).Create(&entry).Error
	}
	if err != nil {
		return equity.LedgerEntry{}, nil, false, err
	}
	before := entry
	entry.EntryDate = entryDate
	entry.EntryType = entryType
	entry.Amount = amount
	entry.RelatedAccountID = &accountID
	entry.Remark = remark
	if amountValue.IsZero() {
		entry.Status = "voided"
	} else {
		entry.Status = "effective"
	}
	if err := r.db.WithContext(ctx).Save(&entry).Error; err != nil {
		return equity.LedgerEntry{}, nil, false, err
	}
	return entry, &before, true, nil
}
