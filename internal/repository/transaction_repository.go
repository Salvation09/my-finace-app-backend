package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/equity"
	"my-finace-app-backend/internal/domain/holding"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/setup"
	"my-finace-app-backend/internal/domain/shared"
	snapshotdomain "my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/domain/transaction"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TransactionFilters struct {
	AccountID    string
	AssetID      string
	HoldingID    string
	TxType       string
	Status       string
	ReviewStatus string
	DateFrom     string
	DateTo       string
}

type CapitalFlowFilters struct {
	FlowType      string
	OwnershipType string
	Status        string
	DateFrom      string
	DateTo        string
}

type TransactionRepository struct {
	db *gorm.DB
}

func NewTransactionRepository(db *gorm.DB) TransactionRepository {
	return TransactionRepository{db: db}
}

func (r TransactionRepository) IsZero() bool {
	return r.db == nil
}

func (r TransactionRepository) Transaction(ctx context.Context, fn func(tx TransactionRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(TransactionRepository{db: tx})
	})
}

func (r TransactionRepository) GetNormalAccount(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r TransactionRepository) LockNormalAccounts(ctx context.Context, ids ...uint64) error {
	unique := make(map[uint64]struct{}, len(ids))
	orderedIDs := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := unique[id]; ok {
			continue
		}
		unique[id] = struct{}{}
		orderedIDs = append(orderedIDs, id)
	}
	sort.Slice(orderedIDs, func(i, j int) bool { return orderedIDs[i] < orderedIDs[j] })
	if len(orderedIDs) == 0 {
		return nil
	}
	var items []account.Account
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ? AND status = ?", orderedIDs, "normal").
		Order("id asc").Find(&items).Error; err != nil {
		return err
	}
	if len(items) != len(orderedIDs) {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r TransactionRepository) GetNormalAsset(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r TransactionRepository) GetAsset(ctx context.Context, id uint64) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r TransactionRepository) GetSystemCashAsset(ctx context.Context) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("market = ? AND code = ?", "system", "CASH").First(&item).Error
	return item, err
}

func (r TransactionRepository) GetLatestConfirmedSetup(ctx context.Context) (setup.Batch, error) {
	var item setup.Batch
	err := r.db.WithContext(ctx).Where("status = ?", "confirmed").Order("start_year desc, id desc").First(&item).Error
	return item, err
}

func (r TransactionRepository) GetConfirmedSetupAnchor(ctx context.Context, date string) (setup.Batch, error) {
	var item setup.Batch
	err := r.db.WithContext(ctx).
		Where("status = ? AND setup_date <= ?", "confirmed", date).
		Order("setup_date desc, start_year desc, id desc").First(&item).Error
	return item, err
}

func (r TransactionRepository) HasConfirmedSettlementForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlementdomain.AnnualSettlement{}).
		Where("year = ? AND status IN ?", year, []string{"confirmed", "adjusted"}).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasConfirmedYearEndSnapshotForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshotdomain.Snapshot{}).
		Where("snapshot_type = ? AND status = ? AND snapshot_date = ?", "year_end", "confirmed", yearEnd(year)).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasConfirmedSnapshotOnOrAfterDate(ctx context.Context, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshotdomain.Snapshot{}).
		Where("status = ? AND snapshot_date >= ?", "confirmed", date).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) FindActiveHolding(ctx context.Context, accountID uint64, assetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "holding").
		Order("id asc").First(&item).Error
	return item, err
}

func (r TransactionRepository) FindLatestInactiveHolding(ctx context.Context, accountID uint64, assetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "cleared").
		Order("updated_at desc, id desc").First(&item).Error
	return item, err
}

func (r TransactionRepository) GetHoldingForUpdate(ctx context.Context, id uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&item, id).Error
	return item, err
}

func (r TransactionRepository) FindCashHolding(ctx context.Context, accountID uint64, cashAssetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, cashAssetID, "holding").
		Order("id asc").First(&item).Error
	return item, err
}

func (r TransactionRepository) CreateHolding(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TransactionRepository) SaveHolding(ctx context.Context, item *holding.Holding) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r TransactionRepository) CreateTransaction(ctx context.Context, item *transaction.Transaction) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TransactionRepository) SaveTransaction(ctx context.Context, item *transaction.Transaction) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r TransactionRepository) GetTransaction(ctx context.Context, id uint64) (transaction.Transaction, error) {
	var item transaction.Transaction
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r TransactionRepository) GetTransactionForUpdate(ctx context.Context, id uint64) (transaction.Transaction, error) {
	var item transaction.Transaction
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, id).Error
	return item, err
}

func (r TransactionRepository) ListTransactions(ctx context.Context, filters TransactionFilters) ([]transaction.Transaction, error) {
	var items []transaction.Transaction
	query := r.db.WithContext(ctx).Model(&transaction.Transaction{})
	if filters.AccountID != "" {
		query = query.Where("account_id = ?", filters.AccountID)
	}
	if filters.AssetID != "" {
		query = query.Where("asset_id = ?", filters.AssetID)
	}
	if filters.HoldingID != "" {
		query = query.Where("holding_id = ?", filters.HoldingID)
	}
	if filters.TxType != "" {
		query = query.Where("tx_type = ?", filters.TxType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	if filters.ReviewStatus != "" {
		query = query.Where("review_status = ?", filters.ReviewStatus)
	}
	if filters.DateFrom != "" {
		query = query.Where("tx_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("tx_date <= ?", filters.DateTo)
	}
	err := query.Order("tx_date desc, id desc").Find(&items).Error
	return items, err
}

func (r TransactionRepository) HasLaterNormalTransaction(ctx context.Context, accountID uint64, assetID uint64, txDate string, id uint64) (bool, error) {
	anchorDate := shared.NormalizeDateString(txDate)
	var items []transaction.Transaction
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "normal").
		Where("tx_date >= ?", anchorDate).
		Find(&items).Error
	if err != nil {
		return false, err
	}
	for _, item := range items {
		itemDate := shared.NormalizeDateString(item.TxDate)
		if itemDate > anchorDate || (itemDate == anchorDate && item.ID > id) {
			return true, nil
		}
	}
	return false, nil
}

func (r TransactionRepository) HasLaterNormalTransactionAfterDate(ctx context.Context, accountID uint64, assetID uint64, txDate string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&transaction.Transaction{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "normal").
		Where("tx_date > ?", shared.NormalizeDateString(txDate)).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveHoldingCorrectionAfterTransaction(ctx context.Context, holdingID uint64, date string, transactionID uint64) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("holding_id = ? AND status = ?", holdingID, "effective").
		Where(
			"correction_date > ? OR (correction_date = ? AND (anchor_transaction_id IS NULL OR anchor_transaction_id >= ?))",
			anchorDate, anchorDate, transactionID,
		).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveAccountCorrectionAfterTransaction(ctx context.Context, accountID uint64, date string, transactionID uint64) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND correction_type = ? AND status = ?", accountID, "account", "effective").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Where(
			"correction_date > ? OR (correction_date = ? AND (anchor_transaction_id IS NULL OR anchor_transaction_id >= ?))",
			anchorDate, anchorDate, transactionID,
		).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveAccountCorrectionAfterCapitalFlow(ctx context.Context, accountID uint64, date string, capitalFlowID uint64) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND correction_type = ? AND status = ?", accountID, "account", "effective").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Where(
			"correction_date > ? OR (correction_date = ? AND (anchor_capital_flow_id IS NULL OR anchor_capital_flow_id >= ?))",
			anchorDate, anchorDate, capitalFlowID,
		).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveHoldingCorrectionBlockingNewTransaction(ctx context.Context, accountID uint64, assetID uint64, date string) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND asset_id = ? AND status = ?", accountID, assetID, "effective").
		Where("correction_type IN ?", []string{"holding", "cost", "quantity", "market_value"}).
		Where("correction_date > ? OR (correction_date = ? AND anchor_transaction_id IS NULL)", anchorDate, anchorDate).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveAccountCorrectionBlockingNewTransaction(ctx context.Context, accountID uint64, date string) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND correction_type = ? AND status = ?", accountID, "account", "effective").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Where("correction_date > ? OR (correction_date = ? AND anchor_transaction_id IS NULL)", anchorDate, anchorDate).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveAccountCorrectionBlockingNewCapitalFlow(ctx context.Context, accountID uint64, date string) (bool, error) {
	anchorDate := shared.NormalizeDateString(date)
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("account_id = ? AND correction_type = ? AND status = ?", accountID, "account", "effective").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Where("correction_date > ? OR (correction_date = ? AND anchor_capital_flow_id IS NULL)", anchorDate, anchorDate).
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) HasEffectiveCorrectionGeneratedCapitalFlow(ctx context.Context, flowID uint64) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("generated_capital_flow_id = ? AND status = ?", flowID, "effective").
		Count(&count).Error
	return count > 0, err
}

func (r TransactionRepository) CreateCapitalFlow(ctx context.Context, item *transaction.CapitalFlow) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TransactionRepository) SaveCapitalFlow(ctx context.Context, item *transaction.CapitalFlow) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r TransactionRepository) GetCapitalFlow(ctx context.Context, id uint64) (transaction.CapitalFlow, error) {
	var item transaction.CapitalFlow
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r TransactionRepository) ListCapitalFlows(ctx context.Context, filters CapitalFlowFilters) ([]transaction.CapitalFlow, error) {
	var items []transaction.CapitalFlow
	query := r.db.WithContext(ctx).Model(&transaction.CapitalFlow{})
	if filters.FlowType != "" {
		query = query.Where("flow_type = ?", filters.FlowType)
	}
	if filters.OwnershipType != "" {
		query = query.Where("ownership_type = ?", filters.OwnershipType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	if filters.DateFrom != "" {
		query = query.Where("flow_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("flow_date <= ?", filters.DateTo)
	}
	err := query.Order("flow_date desc, id desc").Find(&items).Error
	return items, err
}

func (r TransactionRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TransactionRepository) GetHoldingBeforeAudit(ctx context.Context, holdingID uint64, action string, remark string) (holding.Holding, error) {
	var item audit.Log
	err := r.db.WithContext(ctx).
		Where("entity_type = ? AND entity_id = ? AND action = ? AND remark = ?", "holding", holdingID, action, remark).
		Order("id desc").First(&item).Error
	if err != nil {
		return holding.Holding{}, err
	}
	var before holding.Holding
	if err := json.Unmarshal([]byte(item.BeforeJSON), &before); err != nil {
		return holding.Holding{}, err
	}
	return before, nil
}

func (r TransactionRepository) LatestEffectiveHoldingCorrection(ctx context.Context, holdingID uint64) (correction.Correction, error) {
	var item correction.Correction
	err := r.db.WithContext(ctx).
		Where("holding_id = ? AND status = ? AND correction_type IN ?", holdingID, "effective", []string{"holding", "cost", "quantity", "market_value"}).
		Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r TransactionRepository) LatestEffectiveAccountCorrection(ctx context.Context, accountID uint64) (correction.Correction, error) {
	var item correction.Correction
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ? AND correction_type = ?", accountID, "effective", "account").
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r TransactionRepository) GetSetupInitialHoldingAnchor(ctx context.Context, holdingID uint64) (string, string, error) {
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
		Order("al.id desc").Take(&row).Error
	return row.AfterJSON, shared.NormalizeDateString(row.SetupDate), err
}

func (r TransactionRepository) GetSetupCashAnchor(ctx context.Context, accountID uint64) (string, string, error) {
	var row struct {
		CashBalance string
		SetupDate   string
	}
	err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Select("sai.cash_balance, sb.setup_date").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sai.account_id = ? AND sai.status = ? AND sb.status = ?", accountID, "active", "confirmed").
		Order("sb.setup_date desc, sb.id desc, sai.id desc").Take(&row).Error
	return row.CashBalance, shared.NormalizeDateString(row.SetupDate), err
}

func (r TransactionRepository) ListNormalTransactionsForHoldingRebuild(ctx context.Context, accountID uint64, assetID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool) ([]transaction.Transaction, error) {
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

func (r TransactionRepository) ListNormalAccountTransactionsForCashRebuild(ctx context.Context, accountID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool) ([]transaction.Transaction, error) {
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

func (r TransactionRepository) ListNormalCapitalFlowsForCashRebuild(ctx context.Context, accountID uint64, dateFrom string, afterCapitalFlowID *uint64, includeDate bool) ([]transaction.CapitalFlow, error) {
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

func (r TransactionRepository) UpsertEquityEntryForCapitalFlow(ctx context.Context, flowID uint64, entryDate string, entryType string, amount string, remark string) (equity.LedgerEntry, *equity.LedgerEntry, error) {
	sourceRefID := flowID
	var entry equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("source = ? AND source_ref_id = ?", "capital_flow", flowID).
		First(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		entry = equity.LedgerEntry{
			EntryDate: entryDate, EntryType: entryType, Amount: amount,
			RelatedCapitalFlowID: &flowID, Source: "capital_flow", SourceRefID: &sourceRefID, Remark: remark, Status: "effective",
		}
		return entry, nil, r.db.WithContext(ctx).Create(&entry).Error
	}
	if err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	before := entry
	entry.EntryDate = entryDate
	entry.EntryType = entryType
	entry.Amount = amount
	entry.Remark = remark
	entry.RelatedCapitalFlowID = &flowID
	entry.Status = "effective"
	if err := r.db.WithContext(ctx).Save(&entry).Error; err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	return entry, &before, nil
}

func (r TransactionRepository) CreateEquityVoidEntryForCapitalFlow(ctx context.Context, flowID uint64, entryDate string, entryType string, amount string, remark string) (equity.LedgerEntry, *equity.LedgerEntry, error) {
	sourceRefID := flowID
	var entry equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("source = ? AND source_ref_id = ?", "capital_flow_void", flowID).
		First(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		entry = equity.LedgerEntry{
			EntryDate: entryDate, EntryType: entryType, Amount: amount,
			RelatedCapitalFlowID: &flowID, Source: "capital_flow_void", SourceRefID: &sourceRefID, Remark: remark, Status: "effective",
		}
		return entry, nil, r.db.WithContext(ctx).Create(&entry).Error
	}
	if err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	before := entry
	entry.EntryDate = entryDate
	entry.EntryType = entryType
	entry.Amount = amount
	entry.Remark = remark
	entry.RelatedCapitalFlowID = &flowID
	entry.Status = "effective"
	if err := r.db.WithContext(ctx).Save(&entry).Error; err != nil {
		return equity.LedgerEntry{}, nil, err
	}
	return entry, &before, nil
}
