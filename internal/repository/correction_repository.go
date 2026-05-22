package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/holding"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	snapshotdomain "my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/domain/transaction"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CorrectionFilters struct {
	AccountID      string
	HoldingID      string
	AssetID        string
	CorrectionType string
	Status         string
	DateFrom       string
	DateTo         string
}

type AuditLogFilters struct {
	EntityType string
	EntityID   string
	Action     string
	DateFrom   string
	DateTo     string
}

type CorrectionRepository struct {
	db *gorm.DB
}

func NewCorrectionRepository(db *gorm.DB) CorrectionRepository {
	return CorrectionRepository{db: db}
}

func (r CorrectionRepository) Transaction(ctx context.Context, fn func(tx CorrectionRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(CorrectionRepository{db: tx})
	})
}

func (r CorrectionRepository) TransactionRepository() TransactionRepository {
	return TransactionRepository{db: r.db}
}

func (r CorrectionRepository) HasConfirmedSettlementForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlementdomain.AnnualSettlement{}).
		Where("year = ? AND status IN ?", year, []string{"confirmed", "adjusted"}).
		Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasConfirmedYearEndSnapshotForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshotdomain.Snapshot{}).
		Where("snapshot_type = ? AND status = ? AND snapshot_date = ?", "year_end", "confirmed", yearEnd(year)).
		Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasConfirmedSnapshotOnOrAfterDate(ctx context.Context, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshotdomain.Snapshot{}).
		Where("status = ? AND snapshot_date >= ?", "confirmed", date).
		Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) GetNormalAccountRead(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) GetNormalAccount(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) GetHolding(ctx context.Context, id uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) GetHoldingForUpdate(ctx context.Context, id uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) GetAsset(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) SaveHolding(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r CorrectionRepository) GetSystemCashAsset(ctx context.Context) (uint64, error) {
	var item struct {
		ID uint64
	}
	err := r.db.WithContext(ctx).Table("assets").Select("id").
		Where("market = ? AND code = ?", "system", "CASH").First(&item).Error
	return item.ID, err
}

func (r CorrectionRepository) FindCashHoldingForUpdate(ctx context.Context, accountID uint64, cashAssetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, cashAssetID, "holding").
		Order("id asc").First(&item).Error
	return item, err
}

func (r CorrectionRepository) CreateHolding(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r CorrectionRepository) ListActiveHoldingsByAccount(ctx context.Context, accountID uint64) ([]holding.Holding, error) {
	var items []holding.Holding
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("account_id = ? AND status = ?", accountID, "holding").
		Order("id asc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) ListActiveHoldingsByAccountRead(ctx context.Context, accountID uint64) ([]holding.Holding, error) {
	var items []holding.Holding
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ?", accountID, "holding").
		Order("id asc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) CreateCorrection(ctx context.Context, item *correction.Correction) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r CorrectionRepository) SaveCorrection(ctx context.Context, item *correction.Correction) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r CorrectionRepository) GetCorrection(ctx context.Context, id uint64) (correction.Correction, error) {
	var item correction.Correction
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r CorrectionRepository) ListCorrections(ctx context.Context, filters CorrectionFilters) ([]correction.Correction, error) {
	var items []correction.Correction
	query := r.db.WithContext(ctx).Model(&correction.Correction{})
	if filters.AccountID != "" {
		query = query.Where("account_id = ?", filters.AccountID)
	}
	if filters.HoldingID != "" {
		query = query.Where("holding_id = ?", filters.HoldingID)
	}
	if filters.AssetID != "" {
		query = query.Where("asset_id = ?", filters.AssetID)
	}
	if filters.CorrectionType != "" {
		query = query.Where("correction_type = ?", filters.CorrectionType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	if filters.DateFrom != "" {
		query = query.Where("correction_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("correction_date <= ?", filters.DateTo)
	}
	err := query.Order("correction_date desc, id desc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) LatestEffectiveHoldingCorrectionBefore(ctx context.Context, holdingID uint64, date string, beforeID uint64) (correction.Correction, error) {
	var item correction.Correction
	query := r.db.WithContext(ctx).
		Where("holding_id = ? AND status = ? AND correction_type IN ?", holdingID, "effective", []string{"holding", "cost", "quantity", "market_value"}).
		Where("correction_date <= ?", date)
	if beforeID > 0 {
		query = query.Where("id <> ?", beforeID)
	}
	err := query.Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r CorrectionRepository) HasLaterEffectiveHoldingCorrection(ctx context.Context, holdingID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("holding_id = ? AND status = ? AND correction_type IN ?", holdingID, "effective", []string{"holding", "cost", "quantity", "market_value"}).
		Where("correction_date > ?", date).Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasLaterNormalHoldingTransactionAfterDate(ctx context.Context, accountID uint64, assetID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&transaction.Transaction{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "normal").
		Where("tx_date > ?", date).Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) LatestEffectiveHoldingCorrection(ctx context.Context, holdingID uint64, excludeID uint64) (correction.Correction, error) {
	var item correction.Correction
	query := r.db.WithContext(ctx).
		Where("holding_id = ? AND status = ? AND correction_type IN ?", holdingID, "effective", []string{"holding", "cost", "quantity", "market_value"})
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r CorrectionRepository) LatestEffectiveAccountCorrectionBefore(ctx context.Context, accountID uint64, date string, beforeID uint64) (correction.Correction, error) {
	var item correction.Correction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ? AND correction_type = ?", accountID, "effective", "account").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Where("correction_date <= ?", date)
	if beforeID > 0 {
		query = query.Where("id <> ?", beforeID)
	}
	err := query.Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r CorrectionRepository) LatestEffectiveAccountCorrection(ctx context.Context, accountID uint64, excludeID uint64) (correction.Correction, error) {
	var item correction.Correction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ? AND correction_type = ?", accountID, "effective", "account").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"})
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r CorrectionRepository) HasLaterEffectiveAccountCorrection(ctx context.Context, accountID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND status = ? AND correction_type = ?", accountID, "effective", "account").
		Where("correction_date > ?", date).Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasLaterNormalAccountTransactionAfterDate(ctx context.Context, accountID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&transaction.Transaction{}).
		Where("account_id = ? AND status = ?", accountID, "normal").
		Where("tx_date > ?", date).
		Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasLaterNormalAccountCapitalFlowAfterDate(ctx context.Context, accountID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&transaction.CapitalFlow{}).
		Where("status = ? AND (from_account_id = ? OR to_account_id = ?)", "normal", accountID, accountID).
		Where("flow_date > ?", date).Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) HasVoidedTransactionOnOrBefore(ctx context.Context, accountID uint64, assetID uint64, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&transaction.Transaction{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "voided").
		Where("tx_date <= ?", date).
		Count(&count).Error
	return count > 0, err
}

func (r CorrectionRepository) LatestNormalTransactionIDOnOrBefore(ctx context.Context, accountID uint64, assetID uint64, date string) (*uint64, error) {
	var item transaction.Transaction
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "normal").
		Where("tx_date <= ?", date).
		Order("tx_date desc, id desc").First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item.ID, nil
}

func (r CorrectionRepository) LatestNormalAccountTransactionIDOnOrBefore(ctx context.Context, accountID uint64, date string) (*uint64, error) {
	var item transaction.Transaction
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ?", accountID, "normal").
		Where("tx_date <= ?", date).
		Order("tx_date desc, id desc").First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item.ID, nil
}

func (r CorrectionRepository) LatestNormalAccountCapitalFlowIDOnOrBefore(ctx context.Context, accountID uint64, date string) (*uint64, error) {
	var item transaction.CapitalFlow
	err := r.db.WithContext(ctx).
		Where("status = ? AND (from_account_id = ? OR to_account_id = ?)", "normal", accountID, accountID).
		Where("flow_date <= ?", date).
		Order("flow_date desc, id desc").First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item.ID, nil
}

func (r CorrectionRepository) GetSetupInitialHoldingAnchor(ctx context.Context, holdingID uint64) (string, string, error) {
	var row struct {
		AfterJSON string
		SetupDate string
	}
	err := r.db.WithContext(ctx).Table("holdings AS h").
		Select("al.after_json, sb.setup_date").
		Joins("JOIN setup_account_items sai ON sai.id = h.source_ref_id").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Joins("JOIN audit_logs al ON al.entity_type = ? AND al.entity_id = h.id", "holding").
		Where("h.id = ? AND h.source = ? AND h.source_ref_id IS NOT NULL", holdingID, "setup_initial").
		Where("al.action IN ?", []string{"setup_initial_holding_created", "setup_initial_holding_updated"}).
		Order("al.id desc").First(&row).Error
	return row.AfterJSON, row.SetupDate, err
}

func (r CorrectionRepository) ListNormalTransactionsForRebuild(ctx context.Context, accountID uint64, assetID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool) ([]transaction.Transaction, error) {
	var items []transaction.Transaction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "normal")
	if dateFrom != "" {
		if afterTransactionID != nil {
			query = query.Where("(tx_date > ? OR (tx_date = ? AND id > ?))", dateFrom, dateFrom, *afterTransactionID)
		} else if includeDate {
			query = query.Where("tx_date >= ?", dateFrom)
		} else {
			query = query.Where("tx_date > ?", dateFrom)
		}
	}
	err := query.Order("tx_date asc, id asc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) ListNormalAccountTransactionsForCashRebuild(ctx context.Context, accountID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool) ([]transaction.Transaction, error) {
	var items []transaction.Transaction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ?", accountID, "normal")
	if dateFrom != "" {
		if afterTransactionID != nil {
			query = query.Where("(tx_date > ? OR (tx_date = ? AND id > ?))", dateFrom, dateFrom, *afterTransactionID)
		} else if includeDate {
			query = query.Where("tx_date >= ?", dateFrom)
		} else {
			query = query.Where("tx_date > ?", dateFrom)
		}
	}
	err := query.Order("tx_date asc, id asc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) ListNormalCapitalFlowsForCashRebuild(ctx context.Context, accountID uint64, dateFrom string, afterCapitalFlowID *uint64, includeDate bool) ([]transaction.CapitalFlow, error) {
	var items []transaction.CapitalFlow
	query := r.db.WithContext(ctx).
		Where("status = ? AND (from_account_id = ? OR to_account_id = ?)", "normal", accountID, accountID)
	if dateFrom != "" {
		if afterCapitalFlowID != nil {
			query = query.Where("(flow_date > ? OR (flow_date = ? AND id > ?))", dateFrom, dateFrom, *afterCapitalFlowID)
		} else if includeDate {
			query = query.Where("flow_date >= ?", dateFrom)
		} else {
			query = query.Where("flow_date > ?", dateFrom)
		}
	}
	err := query.Order("flow_date asc, id asc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r CorrectionRepository) ListAuditLogs(ctx context.Context, filters AuditLogFilters) ([]audit.Log, error) {
	var items []audit.Log
	query := r.db.WithContext(ctx).Model(&audit.Log{})
	if filters.EntityType != "" {
		query = query.Where("entity_type = ?", filters.EntityType)
	}
	if filters.EntityID != "" {
		query = query.Where("entity_id = ?", filters.EntityID)
	}
	if filters.Action != "" {
		query = query.Where("action = ?", filters.Action)
	}
	if filters.DateFrom != "" {
		query = query.Where("created_at >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("created_at <= ?", filters.DateTo+" 23:59:59")
	}
	err := query.Order("created_at desc, id desc").Find(&items).Error
	return items, err
}

func (r CorrectionRepository) GetAuditLog(ctx context.Context, id uint64) (audit.Log, error) {
	var item audit.Log
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}
