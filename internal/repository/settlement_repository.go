package repository

import (
	"context"
	"errors"
	"fmt"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/equity"
	"my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/domain/transaction"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EquityLedgerFilters struct {
	Year      string
	EntryType string
	DateFrom  string
	DateTo    string
}

type SettlementRepository struct {
	db *gorm.DB
}

func NewSettlementRepository(db *gorm.DB) SettlementRepository {
	return SettlementRepository{db: db}
}

func (r SettlementRepository) Transaction(ctx context.Context, fn func(tx SettlementRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(SettlementRepository{db: tx})
	})
}

func (r SettlementRepository) ListEquityLedger(ctx context.Context, filters EquityLedgerFilters) ([]equity.LedgerEntry, error) {
	var items []equity.LedgerEntry
	query := r.db.WithContext(ctx).Model(&equity.LedgerEntry{}).Where("status = ?", "effective")
	if filters.Year != "" {
		query = query.Where("entry_date >= ? AND entry_date <= ?", filters.Year+"-01-01", filters.Year+"-12-31")
	}
	if filters.EntryType != "" {
		query = query.Where("entry_type = ?", filters.EntryType)
	}
	if filters.DateFrom != "" {
		query = query.Where("entry_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("entry_date <= ?", filters.DateTo)
	}
	err := query.Order("entry_date desc, id desc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) SumEquityBalance(ctx context.Context, date string) (string, error) {
	var row struct {
		Amount string
	}
	err := r.db.WithContext(ctx).Model(&equity.LedgerEntry{}).
		Select("COALESCE(SUM(amount), 0) AS amount").
		Where("status = ? AND entry_date <= ?", "effective", date).Scan(&row).Error
	return row.Amount, err
}

func (r SettlementRepository) ListRules(ctx context.Context) ([]settlement.Rule, error) {
	var items []settlement.Rule
	err := r.db.WithContext(ctx).Order("year desc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) GetRule(ctx context.Context, year int) (settlement.Rule, error) {
	var item settlement.Rule
	err := r.db.WithContext(ctx).Where("year = ?", year).First(&item).Error
	return item, err
}

func (r SettlementRepository) SaveRule(ctx context.Context, item *settlement.Rule) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r SettlementRepository) CreateRule(ctx context.Context, item *settlement.Rule) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SettlementRepository) GetYearEndConfirmedSnapshot(ctx context.Context, year int) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).
		Where("snapshot_type = ? AND status = ? AND snapshot_date >= ? AND snapshot_date <= ?", "year_end", "confirmed", yearStart(year), yearEnd(year)).
		Order("snapshot_date desc, id desc").First(&item).Error
	return item, err
}

func (r SettlementRepository) GetTrialEndingSnapshot(ctx context.Context, year int) (snapshot.Snapshot, error) {
	yearEndSnapshot, err := r.GetYearEndConfirmedSnapshot(ctx, year)
	if err == nil {
		return yearEndSnapshot, nil
	}
	if err != nil && !IsNotFound(err) {
		return snapshot.Snapshot{}, err
	}
	var item snapshot.Snapshot
	err = r.db.WithContext(ctx).
		Where("status <> ? AND snapshot_date >= ? AND snapshot_date <= ?", "invalidated", yearStart(year), yearEnd(year)).
		Order(snapshotBusinessLatestOrder()).First(&item).Error
	return item, err
}

func (r SettlementRepository) GetTrialEndingSnapshotOnOrBefore(ctx context.Context, year int, date string) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).
		Where("status <> ? AND snapshot_date >= ? AND snapshot_date <= ?", "invalidated", yearStart(year), date).
		Order(snapshotBusinessLatestOrder()).First(&item).Error
	return item, err
}

func (r SettlementRepository) SumCurrentHoldings(ctx context.Context) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("holdings AS h").
		Select("COALESCE(SUM(h.market_value), 0) AS amount").
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding").
		Scan(&row).Error
	return row.Amount, err
}

func (r SettlementRepository) GetBeginningConfirmedSnapshot(ctx context.Context, year int) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).
		Where("status = ? AND snapshot_date = ?", "confirmed", yearStart(year)).
		Order("id desc").First(&item).Error
	if err == nil {
		return item, nil
	}
	if err != nil && !IsNotFound(err) {
		return snapshot.Snapshot{}, err
	}
	err = r.db.WithContext(ctx).
		Where("snapshot_type = ? AND status = ? AND snapshot_date = ?", "year_end", "confirmed", yearEnd(year-1)).
		Order("snapshot_date desc, id desc").First(&item).Error
	return item, err
}

func (r SettlementRepository) SumSetupBeginningPrincipal(ctx context.Context, year int) (string, error) {
	var row struct {
		Amount string
	}
	err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Select("COALESCE(SUM(sai.estimated_beginning_principal), 0) AS amount").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sb.start_year = ? AND sb.status = ? AND sai.status = ?", year, "confirmed", "active").Scan(&row).Error
	return row.Amount, err
}

func (r SettlementRepository) GetInitialEquityForSetupYear(ctx context.Context, year int) (string, error) {
	var row struct {
		Amount string
	}
	err := r.db.WithContext(ctx).Table("equity_ledger_entries AS ele").
		Select("COALESCE(SUM(ele.amount), 0) AS amount").
		Joins("JOIN setup_batches sb ON sb.id = ele.source_ref_id").
		Where("ele.status = ? AND ele.entry_type = ? AND ele.source = ? AND sb.start_year = ?", "effective", "initial", "setup_confirm", year).
		Scan(&row).Error
	return row.Amount, err
}

func (r SettlementRepository) ListCapitalFlowsForYear(ctx context.Context, year int) ([]transaction.CapitalFlow, error) {
	var items []transaction.CapitalFlow
	err := r.db.WithContext(ctx).
		Where("status = ? AND flow_type IN ? AND flow_date >= ? AND flow_date <= ?", "normal", []string{"external_in", "external_out"}, yearStart(year), yearEnd(year)).
		Order("flow_date asc, id asc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	return appendSetupYTDCapitalFlows(ctx, r.db, items, yearStart(year), yearEnd(year))
}

func (r SettlementRepository) ListCapitalFlowsForYearThroughDate(ctx context.Context, year int, date string) ([]transaction.CapitalFlow, error) {
	var items []transaction.CapitalFlow
	err := r.db.WithContext(ctx).
		Where("status = ? AND flow_type IN ? AND flow_date >= ? AND flow_date <= ?", "normal", []string{"external_in", "external_out"}, yearStart(year), date).
		Order("flow_date asc, id asc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	return appendSetupYTDCapitalFlows(ctx, r.db, items, yearStart(year), date)
}

func (r SettlementRepository) ListEquityAdjustmentsForYear(ctx context.Context, year int) ([]equity.LedgerEntry, error) {
	var items []equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("status = ? AND entry_type = ? AND settlement_id IS NULL AND entry_date >= ? AND entry_date <= ?", "effective", "adjustment", yearStart(year), yearEnd(year)).
		Order("entry_date asc, id asc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) ListEquityAdjustmentsForYearThroughDate(ctx context.Context, year int, date string) ([]equity.LedgerEntry, error) {
	var items []equity.LedgerEntry
	err := r.db.WithContext(ctx).
		Where("status = ? AND entry_type = ? AND settlement_id IS NULL AND entry_date >= ? AND entry_date <= ?", "effective", "adjustment", yearStart(year), date).
		Order("entry_date asc, id asc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) GetSettlementByYearStatus(ctx context.Context, year int, statuses ...string) (settlement.AnnualSettlement, error) {
	var item settlement.AnnualSettlement
	err := r.db.WithContext(ctx).Where("year = ? AND status IN ?", year, statuses).
		Order("CASE status WHEN 'adjusted' THEN 1 WHEN 'confirmed' THEN 2 WHEN 'trial' THEN 3 ELSE 4 END, id desc").
		First(&item).Error
	return item, err
}

func (r SettlementRepository) GetSettlementByYearStatusForUpdate(ctx context.Context, year int, statuses ...string) (settlement.AnnualSettlement, error) {
	var item settlement.AnnualSettlement
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("year = ? AND status IN ?", year, statuses).
		Order("CASE status WHEN 'adjusted' THEN 1 WHEN 'confirmed' THEN 2 WHEN 'trial' THEN 3 ELSE 4 END, id desc").
		First(&item).Error
	return item, err
}

func (r SettlementRepository) SaveSettlement(ctx context.Context, item *settlement.AnnualSettlement) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r SettlementRepository) CreateSettlement(ctx context.Context, item *settlement.AnnualSettlement) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SettlementRepository) CreateEquityLedgerEntry(ctx context.Context, item *equity.LedgerEntry) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SettlementRepository) ListSettlementEquityEntries(ctx context.Context, settlementID uint64) ([]equity.LedgerEntry, error) {
	var items []equity.LedgerEntry
	err := r.db.WithContext(ctx).Where("settlement_id = ? AND status = ?", settlementID, "effective").
		Order("entry_date asc, id asc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) CreateAdjustment(ctx context.Context, item *settlement.Adjustment) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SettlementRepository) ListAdjustments(ctx context.Context, settlementID uint64) ([]settlement.Adjustment, error) {
	var items []settlement.Adjustment
	err := r.db.WithContext(ctx).Where("settlement_id = ?", settlementID).Order("id asc").Find(&items).Error
	return items, err
}

func (r SettlementRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SettlementRepository) HasConfirmedSettlementForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlement.AnnualSettlement{}).
		Where("year = ? AND status IN ?", year, []string{"confirmed", "adjusted"}).Count(&count).Error
	return count > 0, err
}

func (r SettlementRepository) HasConfirmedYearEndSnapshotForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).
		Where("snapshot_type = ? AND status = ? AND snapshot_date = ?", "year_end", "confirmed", yearEnd(year)).
		Count(&count).Error
	return count > 0, err
}

func yearStart(year int) string {
	return fmt.Sprintf("%04d-01-01", year)
}

func yearEnd(year int) string {
	return fmt.Sprintf("%04d-12-31", year)
}

func isRecordMissing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
