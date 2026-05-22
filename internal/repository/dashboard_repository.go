package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
	correctiondomain "my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/dashboard"
	"my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/snapshot"
	txdomain "my-finace-app-backend/internal/domain/transaction"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DashboardHoldingSource struct {
	HoldingID     uint64
	AccountID     uint64
	AccountName   string
	ChannelID     uint64
	ChannelName   string
	AssetID       uint64
	AssetName     string
	AssetCode     *string
	AssetClass    string
	SubType       string
	MarketValue   string
	FloatingPNL   *string
	CostAmount    *string
	ReviewStatus  string
	LatestPrice   *string
	TransactionID *uint64
}

type DashboardAllocationRow struct {
	Key         string
	Name        string
	MarketValue string
}

type DashboardRepository struct {
	db *gorm.DB
}

func NewDashboardRepository(db *gorm.DB) DashboardRepository {
	return DashboardRepository{db: db}
}

func (r DashboardRepository) SettlementRepository() SettlementRepository {
	return SettlementRepository{db: r.db}
}

func (r DashboardRepository) Transaction(ctx context.Context, fn func(tx DashboardRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(DashboardRepository{db: tx})
	})
}

func (r DashboardRepository) SumCurrentHoldings(ctx context.Context) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("holdings AS h").
		Select("COALESCE(SUM(h.market_value), 0) AS amount").
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding").
		Scan(&row).Error
	return row.Amount, err
}

func (r DashboardRepository) ListCurrentHoldings(ctx context.Context, limit int) ([]DashboardHoldingSource, error) {
	var items []DashboardHoldingSource
	query := r.db.WithContext(ctx).Table("holdings AS h").
		Select(`h.id AS holding_id, h.account_id, a.name AS account_name, a.channel_id, c.name AS channel_name,
			h.asset_id, ast.name AS asset_name, ast.code AS asset_code, ast.asset_class, ast.sub_type,
			h.market_value, h.floating_pnl, h.cost_amount, h.latest_price`).
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN channels c ON c.id = a.channel_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding").
		Order("h.market_value desc, h.id asc")
	if limit > 0 {
		query = query.Limit(limit)
	}
	err := query.Scan(&items).Error
	return items, err
}

func (r DashboardRepository) CurrentAllocation(ctx context.Context, dimension string) ([]DashboardAllocationRow, error) {
	var items []DashboardAllocationRow
	query := r.db.WithContext(ctx).Table("holdings AS h").
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN channels c ON c.id = a.channel_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding")
	switch dimension {
	case "asset_class":
		query = query.Select("ast.asset_class AS `key`, ast.asset_class AS name, COALESCE(SUM(h.market_value), 0) AS market_value").Group("ast.asset_class")
	case "sub_type":
		query = query.Select("ast.sub_type AS `key`, ast.sub_type AS name, COALESCE(SUM(h.market_value), 0) AS market_value").Group("ast.sub_type")
	case "account":
		query = query.Select("CAST(a.id AS CHAR) AS `key`, a.name AS name, COALESCE(SUM(h.market_value), 0) AS market_value").Group("a.id, a.name")
	case "channel":
		query = query.Select("CAST(c.id AS CHAR) AS `key`, c.name AS name, COALESCE(SUM(h.market_value), 0) AS market_value").Group("c.id, c.name")
	case "tag":
		query = query.Joins("LEFT JOIN tag_links tl ON tl.entity_type = ? AND tl.entity_id = h.id", "holding").
			Joins("LEFT JOIN tags t ON t.id = tl.tag_id").
			Select("COALESCE(CAST(t.id AS CHAR), 'untagged') AS `key`, COALESCE(t.name, '未打标签') AS name, COALESCE(SUM(h.market_value), 0) AS market_value").
			Group("t.id, t.name")
	default:
		query = query.Select("ast.asset_class AS `key`, ast.asset_class AS name, COALESCE(SUM(h.market_value), 0) AS market_value").Group("ast.asset_class")
	}
	err := query.Order("COALESCE(SUM(h.market_value), 0) desc").Scan(&items).Error
	return items, err
}

func (r DashboardRepository) SnapshotAllocation(ctx context.Context, snapshotID uint64, dimension string) ([]DashboardAllocationRow, error) {
	var items []DashboardAllocationRow
	query := r.db.WithContext(ctx).Table("snapshot_holdings AS sh").Where("sh.snapshot_id = ?", snapshotID)
	switch dimension {
	case "asset_class":
		query = query.Select("sh.asset_class AS `key`, sh.asset_class AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").Group("sh.asset_class")
	case "sub_type":
		query = query.Select("sh.sub_type AS `key`, sh.sub_type AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").Group("sh.sub_type")
	case "account":
		query = query.Select("CAST(sh.account_id AS CHAR) AS `key`, sh.account_name AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").Group("sh.account_id, sh.account_name")
	case "channel":
		query = query.Joins("LEFT JOIN snapshot_accounts sa ON sa.snapshot_id = sh.snapshot_id AND sa.account_id = sh.account_id").
			Select("COALESCE(CAST(sa.channel_id AS CHAR), 'unknown') AS `key`, COALESCE(sa.channel_name, '未知渠道') AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").
			Group("sa.channel_id, sa.channel_name")
	case "tag":
		query = query.Joins("LEFT JOIN snapshot_tags st ON st.snapshot_id = sh.snapshot_id AND st.holding_id = sh.holding_id").
			Select("COALESCE(CAST(st.tag_id AS CHAR), 'untagged') AS `key`, COALESCE(st.tag_name, '未打标签') AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").
			Group("st.tag_id, st.tag_name")
	default:
		query = query.Select("sh.asset_class AS `key`, sh.asset_class AS name, COALESCE(SUM(sh.market_value), 0) AS market_value").Group("sh.asset_class")
	}
	err := query.Order("COALESCE(SUM(sh.market_value), 0) desc").Scan(&items).Error
	return items, err
}

func (r DashboardRepository) GetSnapshot(ctx context.Context, id uint64) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r DashboardRepository) ListSnapshots(ctx context.Context, onlyConfirmed bool) ([]snapshot.Snapshot, error) {
	var items []snapshot.Snapshot
	query := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).Where("status <> ?", "invalidated")
	if onlyConfirmed {
		query = query.Where("status = ?", "confirmed")
	}
	err := query.Order("snapshot_date asc, id asc").Find(&items).Error
	return items, err
}

func (r DashboardRepository) LatestSnapshot(ctx context.Context) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).Where("status <> ?", "invalidated").
		Order(snapshotBusinessLatestOrder()).First(&item).Error
	return item, err
}

func (r DashboardRepository) LatestSnapshotByStatus(ctx context.Context, status string) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).Where("status = ?", status).
		Order(snapshotBusinessLatestOrder()).First(&item).Error
	return item, err
}

func (r DashboardRepository) GetBeginningSnapshot(ctx context.Context, year int) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).Where("status = ? AND snapshot_date = ?", "confirmed", yearStart(year)).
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

func (r DashboardRepository) SumSetupBeginningPrincipal(ctx context.Context, year int) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Select("COALESCE(SUM(sai.estimated_beginning_principal), 0) AS amount").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sb.start_year = ? AND sb.status = ? AND sai.status = ?", year, "confirmed", "active").Scan(&row).Error
	return row.Amount, err
}

func (r DashboardRepository) SumCapitalFlows(ctx context.Context, dateFrom string, dateTo string, flowType string) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Model(&txdomain.CapitalFlow{}).
		Select("COALESCE(SUM(amount), 0) AS amount").
		Where("status = ? AND flow_type = ? AND flow_date >= ? AND flow_date <= ?", "normal", flowType, dateFrom, dateTo).
		Scan(&row).Error
	if err != nil {
		return "", err
	}
	setupAmount, err := sumSetupYTDCapitalFlows(ctx, r.db, dateFrom, dateTo, flowType)
	if err != nil {
		return "", err
	}
	total, err := decimal.NewFromString(row.Amount)
	if err != nil {
		return "", err
	}
	setupTotal, err := decimal.NewFromString(setupAmount)
	if err != nil {
		return "", err
	}
	return total.Add(setupTotal).StringFixed(4), nil
}

func (r DashboardRepository) ListExternalCapitalFlows(ctx context.Context, dateFrom string, dateTo string) ([]txdomain.CapitalFlow, error) {
	var items []txdomain.CapitalFlow
	err := r.db.WithContext(ctx).
		Where("status = ? AND flow_type IN ? AND flow_date >= ? AND flow_date <= ?", "normal", []string{"external_in", "external_out"}, dateFrom, dateTo).
		Order("flow_date asc, id asc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	return appendSetupYTDCapitalFlows(ctx, r.db, items, dateFrom, dateTo)
}

func (r DashboardRepository) SumMyCapitalFlows(ctx context.Context, dateFrom string, dateTo string, flowType string) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Model(&txdomain.CapitalFlow{}).
		Select("COALESCE(SUM(amount), 0) AS amount").
		Where("status = ? AND ownership_type = ? AND flow_type = ? AND flow_date >= ? AND flow_date <= ?", "normal", "my_equity", flowType, dateFrom, dateTo).
		Scan(&row).Error
	if err != nil {
		return "", err
	}
	total, err := decimal.NewFromString(row.Amount)
	if err != nil {
		return "", err
	}
	setupFlows, err := listSetupYTDCapitalFlows(ctx, r.db, dateFrom, dateTo)
	if err != nil {
		return "", err
	}
	for _, item := range setupFlows {
		if item.FlowType != flowType || item.OwnershipType != "my_equity" {
			continue
		}
		amount, err := decimal.NewFromString(item.Amount)
		if err != nil {
			return "", err
		}
		total = total.Add(amount)
	}
	return total.StringFixed(4), nil
}

func (r DashboardRepository) SumEquityBalance(ctx context.Context, date string) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("equity_ledger_entries").
		Select("COALESCE(SUM(amount), 0) AS amount").
		Where("status = ? AND entry_date <= ?", "effective", date).Scan(&row).Error
	return row.Amount, err
}

func (r DashboardRepository) InitialEquity(ctx context.Context, year int) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("equity_ledger_entries AS ele").
		Select("COALESCE(SUM(ele.amount), 0) AS amount").
		Joins("JOIN setup_batches sb ON sb.id = ele.source_ref_id").
		Where("ele.status = ? AND ele.entry_type = ? AND ele.source = ? AND sb.start_year = ?", "effective", "initial", "setup_confirm", year).
		Scan(&row).Error
	return row.Amount, err
}

func (r DashboardRepository) LatestSettlementTrial(ctx context.Context, year int) (settlement.AnnualSettlement, error) {
	var item settlement.AnnualSettlement
	err := r.db.WithContext(ctx).Where("year = ? AND status IN ?", year, []string{"adjusted", "confirmed", "trial"}).
		Order("CASE status WHEN 'adjusted' THEN 1 WHEN 'confirmed' THEN 2 WHEN 'trial' THEN 3 ELSE 4 END, id desc").
		First(&item).Error
	return item, err
}

func (r DashboardRepository) LatestCorrection(ctx context.Context) (correctiondomain.Correction, error) {
	var item correctiondomain.Correction
	err := r.db.WithContext(ctx).Where("status = ?", "effective").
		Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r DashboardRepository) LatestCapitalFlow(ctx context.Context) (txdomain.CapitalFlow, error) {
	var item txdomain.CapitalFlow
	err := r.db.WithContext(ctx).Where("status = ?", "normal").
		Order("flow_date desc, id desc").First(&item).Error
	return item, err
}

func (r DashboardRepository) LatestTransaction(ctx context.Context) (txdomain.Transaction, error) {
	var item txdomain.Transaction
	err := r.db.WithContext(ctx).Where("status = ?", "normal").
		Order("tx_date desc, id desc").First(&item).Error
	return item, err
}

func (r DashboardRepository) ListTargets(ctx context.Context) ([]dashboard.TargetAllocation, error) {
	var items []dashboard.TargetAllocation
	err := r.db.WithContext(ctx).Order("enabled desc, target_type asc, id asc").Find(&items).Error
	return items, err
}

func (r DashboardRepository) GetTargetForUpdate(ctx context.Context, id uint64) (dashboard.TargetAllocation, error) {
	var item dashboard.TargetAllocation
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, id).Error
	return item, err
}

func (r DashboardRepository) CountDuplicateEnabledTarget(ctx context.Context, item dashboard.TargetAllocation) (int64, error) {
	var count int64
	query := r.db.WithContext(ctx).Model(&dashboard.TargetAllocation{}).
		Where("enabled = ? AND target_type = ?", true, item.TargetType)
	if item.ID > 0 {
		query = query.Where("id <> ?", item.ID)
	}
	if item.TargetType == "asset_class" {
		query = query.Where("asset_class = ?", item.AssetClass)
	} else {
		query = query.Where("asset_id = ?", item.AssetID)
	}
	err := query.Count(&count).Error
	return count, err
}

func (r DashboardRepository) CreateTarget(ctx context.Context, item *dashboard.TargetAllocation) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r DashboardRepository) SaveTarget(ctx context.Context, item *dashboard.TargetAllocation) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DashboardRepository) GetMonthlyReviewNote(ctx context.Context, period string) (dashboard.ReviewNote, error) {
	var item dashboard.ReviewNote
	err := r.db.WithContext(ctx).Where("review_type = ? AND period = ?", "monthly", period).Order("id desc").First(&item).Error
	return item, err
}

func (r DashboardRepository) GetTransactionReviewNote(ctx context.Context, transactionID uint64) (dashboard.ReviewNote, error) {
	var item dashboard.ReviewNote
	err := r.db.WithContext(ctx).Where("review_type = ? AND related_transaction_id = ?", "transaction", transactionID).Order("id desc").First(&item).Error
	return item, err
}

func (r DashboardRepository) SaveReviewNote(ctx context.Context, item *dashboard.ReviewNote) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DashboardRepository) ListReviewTransactions(ctx context.Context, dateFrom string, dateTo string) ([]dashboard.ReviewTransaction, error) {
	var items []dashboard.ReviewTransaction
	err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Where("status = ? AND tx_date >= ? AND tx_date <= ?", "normal", dateFrom, dateTo).
		Order("tx_date desc, id desc").Find(&items).Error
	return items, err
}

func (r DashboardRepository) ListReviewCorrections(ctx context.Context, dateFrom string, dateTo string) ([]correctiondomain.Correction, error) {
	var items []correctiondomain.Correction
	err := r.db.WithContext(ctx).Where("status = ? AND correction_date >= ? AND correction_date <= ?", "effective", dateFrom, dateTo).
		Order("correction_date desc, id desc").Find(&items).Error
	return items, err
}

func (r DashboardRepository) GetTransactionForUpdate(ctx context.Context, id uint64) (txdomain.Transaction, error) {
	var item txdomain.Transaction
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, id).Error
	return item, err
}

func (r DashboardRepository) SaveTransaction(ctx context.Context, item *txdomain.Transaction) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DashboardRepository) GetPreference(ctx context.Context, key string) (dashboard.UserPreference, error) {
	var item dashboard.UserPreference
	err := r.db.WithContext(ctx).Where("pref_key = ?", key).First(&item).Error
	return item, err
}

func (r DashboardRepository) SavePreference(ctx context.Context, item *dashboard.UserPreference) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DashboardRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
