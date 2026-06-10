package repository

import (
	"context"
	"time"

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
	"my-finace-app-backend/internal/domain/shared"
	"my-finace-app-backend/internal/domain/snapshot"
	txdomain "my-finace-app-backend/internal/domain/transaction"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var shareChangingDividendTypes = []string{"reinvest", "share_increase"}

type SnapshotFilters struct {
	SnapshotType  string
	Status        string
	DateFrom      string
	DateTo        string
	OnlyConfirmed bool
}

func snapshotBusinessLatestOrder() string {
	return "snapshot_date desc, " +
		"CASE status WHEN 'confirmed' THEN 1 WHEN 'estimated' THEN 2 ELSE 3 END asc, " +
		"CASE snapshot_type WHEN 'year_end' THEN 1 WHEN 'month_end' THEN 2 WHEN 'weekly' THEN 3 WHEN 'manual' THEN 4 ELSE 5 END asc, " +
		"id desc"
}

type SnapshotHoldingSource struct {
	Holding holding.Holding
	Account account.Account
	Owner   owner.Owner
	Channel channel.Channel
	Asset   asset.Asset
}

type SnapshotHoldingIdentity struct {
	HoldingID uint64
	AccountID uint64
	AssetID   uint64
}

type AllocationItem struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	MarketValue string `json:"market_value"`
	Ratio       string `json:"ratio"`
}

type AssetSeriesItem struct {
	SnapshotID              uint64 `json:"snapshot_id"`
	SnapshotDate            string `json:"snapshot_date"`
	SnapshotType            string `json:"snapshot_type"`
	Status                  string `json:"status"`
	TotalAssets             string `json:"total_assets"`
	MyEquityBookAmount      string `json:"my_equity_book_amount"`
	MyEquityEstimatedAmount string `json:"my_equity_estimated_amount"`
	FamilyTrustAmount       string `json:"family_trust_amount"`
}

type TopHoldingItem struct {
	HoldingID     uint64  `json:"holding_id"`
	AccountID     uint64  `json:"account_id"`
	AccountName   string  `json:"account_name"`
	AssetID       uint64  `json:"asset_id"`
	AssetName     string  `json:"asset_name"`
	AssetCode     *string `json:"asset_code"`
	AssetClass    string  `json:"asset_class"`
	SubType       string  `json:"sub_type"`
	MarketValue   string  `json:"market_value"`
	CurrentWeight string  `json:"current_weight"`
}

type SnapshotRepository struct {
	db *gorm.DB
}

func NewSnapshotRepository(db *gorm.DB) SnapshotRepository {
	return SnapshotRepository{db: db}
}

func (r SnapshotRepository) SettlementRepository() SettlementRepository {
	return SettlementRepository{db: r.db}
}

func (r SnapshotRepository) Transaction(ctx context.Context, fn func(tx SnapshotRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(SnapshotRepository{db: tx})
	})
}

func (r SnapshotRepository) ActiveSnapshotExists(ctx context.Context, date string, snapshotType string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&snapshot.Snapshot{}).
		Where("snapshot_date = ? AND snapshot_type = ? AND status <> ?", date, snapshotType, "invalidated").
		Count(&count).Error
	return count > 0, err
}

func (r SnapshotRepository) CreateSnapshot(ctx context.Context, item *snapshot.Snapshot) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SnapshotRepository) SaveSnapshot(ctx context.Context, item *snapshot.Snapshot) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r SnapshotRepository) GetSnapshot(ctx context.Context, id uint64) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r SnapshotRepository) GetSnapshotForUpdate(ctx context.Context, id uint64) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, id).Error
	return item, err
}

func (r SnapshotRepository) LatestSnapshotForStatistics(ctx context.Context, filters SnapshotFilters) (snapshot.Snapshot, error) {
	var item snapshot.Snapshot
	query := r.db.WithContext(ctx).Model(&snapshot.Snapshot{})
	if filters.OnlyConfirmed {
		query = query.Where("status = ?", "confirmed")
	} else {
		query = query.Where("status <> ?", "invalidated")
	}
	if filters.DateFrom != "" {
		query = query.Where("snapshot_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("snapshot_date <= ?", filters.DateTo)
	}
	err := query.Order(snapshotBusinessLatestOrder()).First(&item).Error
	return item, err
}

func (r SnapshotRepository) ListSnapshots(ctx context.Context, filters SnapshotFilters) ([]snapshot.Snapshot, error) {
	var items []snapshot.Snapshot
	query := r.db.WithContext(ctx).Model(&snapshot.Snapshot{})
	if filters.SnapshotType != "" {
		query = query.Where("snapshot_type = ?", filters.SnapshotType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	} else {
		query = query.Where("status <> ?", "invalidated")
	}
	if filters.OnlyConfirmed {
		query = query.Where("status = ?", "confirmed")
	}
	if filters.DateFrom != "" {
		query = query.Where("snapshot_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("snapshot_date <= ?", filters.DateTo)
	}
	err := query.Order("snapshot_date desc, id desc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) ListSnapshotAccounts(ctx context.Context, snapshotID uint64) ([]snapshot.SnapshotAccount, error) {
	var items []snapshot.SnapshotAccount
	err := r.db.WithContext(ctx).Where("snapshot_id = ?", snapshotID).
		Order("total_assets desc, id asc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) ListSnapshotHoldings(ctx context.Context, snapshotID uint64) ([]snapshot.SnapshotHolding, error) {
	var items []snapshot.SnapshotHolding
	err := r.db.WithContext(ctx).Where("snapshot_id = ?", snapshotID).
		Order("market_value desc, id asc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) CreateSnapshotAccounts(ctx context.Context, items []snapshot.SnapshotAccount) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(&items).Error
}

func (r SnapshotRepository) CreateSnapshotHoldings(ctx context.Context, items []snapshot.SnapshotHolding) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(&items).Error
}

func (r SnapshotRepository) CreateSnapshotTags(ctx context.Context, items []snapshot.SnapshotTag) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(&items).Error
}

func (r SnapshotRepository) ListHoldingTagsForSnapshot(ctx context.Context, holdingIDs []uint64) (map[uint64][]snapshot.SnapshotTag, error) {
	result := make(map[uint64][]snapshot.SnapshotTag)
	if len(holdingIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		HoldingID uint64
		TagID     uint64
		TagName   string
	}
	err := r.db.WithContext(ctx).Table("tag_links AS tl").
		Select("tl.entity_id AS holding_id, t.id AS tag_id, t.name AS tag_name").
		Joins("JOIN tags t ON t.id = tl.tag_id").
		Where("tl.entity_type = ? AND tl.entity_id IN ?", "holding", holdingIDs).
		Order("tl.entity_id asc, t.id asc").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.HoldingID] = append(result[row.HoldingID], snapshot.SnapshotTag{
			HoldingID: row.HoldingID,
			TagID:     row.TagID,
			TagName:   row.TagName,
		})
	}
	return result, nil
}

func (r SnapshotRepository) ListActiveHoldingsWithRefs(ctx context.Context) ([]SnapshotHoldingSource, error) {
	var holdings []holding.Holding
	if err := r.db.WithContext(ctx).Where("status = ?", "holding").Order("account_id asc, id asc").Find(&holdings).Error; err != nil {
		return nil, err
	}
	items := make([]SnapshotHoldingSource, 0, len(holdings))
	for _, holdingItem := range holdings {
		var accountItem account.Account
		if err := r.db.WithContext(ctx).First(&accountItem, holdingItem.AccountID).Error; err != nil {
			if IsNotFound(err) {
				continue
			}
			return nil, err
		}
		var ownerItem owner.Owner
		if err := r.db.WithContext(ctx).First(&ownerItem, accountItem.OwnerID).Error; err != nil {
			return nil, err
		}
		var channelItem channel.Channel
		if err := r.db.WithContext(ctx).First(&channelItem, accountItem.ChannelID).Error; err != nil {
			return nil, err
		}
		var assetItem asset.Asset
		if err := r.db.WithContext(ctx).First(&assetItem, holdingItem.AssetID).Error; err != nil {
			if IsNotFound(err) {
				continue
			}
			return nil, err
		}
		items = append(items, SnapshotHoldingSource{
			Holding: holdingItem, Account: accountItem, Owner: ownerItem, Channel: channelItem, Asset: assetItem,
		})
	}
	return items, nil
}

func (r SnapshotRepository) ListHistoricalHoldingIdentities(ctx context.Context, date string) ([]SnapshotHoldingIdentity, error) {
	seen := map[uint64]bool{}
	result := make([]SnapshotHoldingIdentity, 0)
	appendRows := func(rows []SnapshotHoldingIdentity) {
		for _, row := range rows {
			if row.HoldingID == 0 || row.AccountID == 0 || row.AssetID == 0 || seen[row.HoldingID] {
				continue
			}
			seen[row.HoldingID] = true
			result = append(result, row)
		}
	}

	var setupRows []SnapshotHoldingIdentity
	if err := r.db.WithContext(ctx).Table("holdings AS h").
		Select("h.id AS holding_id, h.account_id, h.asset_id").
		Joins("JOIN setup_account_items sai ON sai.id = h.source_ref_id").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("h.source = ? AND h.source_ref_id IS NOT NULL AND h.status <> ? AND sb.status = ? AND sb.setup_date <= ?",
			"setup_initial", "archived", "confirmed", date).
		Find(&setupRows).Error; err != nil {
		return nil, err
	}
	appendRows(setupRows)

	var transactionRows []SnapshotHoldingIdentity
	if err := r.db.WithContext(ctx).Table("transactions AS t").
		Select("t.holding_id AS holding_id, t.account_id, t.asset_id").
		Where("t.status = ? AND t.tx_date <= ? AND t.holding_id IS NOT NULL", "normal", date).
		Where("(t.tx_type IN ? OR (t.tx_type = ? AND t.dividend_type IN ?))", []string{"buy", "sell"}, "dividend", shareChangingDividendTypes).
		Find(&transactionRows).Error; err != nil {
		return nil, err
	}
	appendRows(transactionRows)

	var correctionRows []SnapshotHoldingIdentity
	if err := r.db.WithContext(ctx).Table("corrections AS c").
		Select("c.holding_id AS holding_id, c.account_id, c.asset_id").
		Where("c.status = ? AND c.correction_date <= ? AND c.holding_id IS NOT NULL AND c.asset_id IS NOT NULL", "effective", date).
		Where("c.correction_type IN ?", []string{"holding", "cost", "quantity", "market_value"}).
		Find(&correctionRows).Error; err != nil {
		return nil, err
	}
	appendRows(correctionRows)

	return result, nil
}

func (r SnapshotRepository) SnapshotSourceRefs(ctx context.Context, item holding.Holding) (SnapshotHoldingSource, error) {
	var accountItem account.Account
	if err := r.db.WithContext(ctx).First(&accountItem, item.AccountID).Error; err != nil {
		return SnapshotHoldingSource{}, err
	}
	var ownerItem owner.Owner
	if err := r.db.WithContext(ctx).First(&ownerItem, accountItem.OwnerID).Error; err != nil {
		return SnapshotHoldingSource{}, err
	}
	var channelItem channel.Channel
	if err := r.db.WithContext(ctx).First(&channelItem, accountItem.ChannelID).Error; err != nil {
		return SnapshotHoldingSource{}, err
	}
	var assetItem asset.Asset
	if err := r.db.WithContext(ctx).First(&assetItem, item.AssetID).Error; err != nil {
		return SnapshotHoldingSource{}, err
	}
	return SnapshotHoldingSource{Holding: item, Account: accountItem, Owner: ownerItem, Channel: channelItem, Asset: assetItem}, nil
}

func (r SnapshotRepository) LatestEffectiveHoldingCorrectionOnOrBefore(ctx context.Context, holdingID uint64, date string) (correction.Correction, error) {
	var item correction.Correction
	err := r.db.WithContext(ctx).
		Where("holding_id = ? AND status = ? AND correction_date <= ?", holdingID, "effective", date).
		Where("correction_type IN ?", []string{"holding", "cost", "quantity", "market_value"}).
		Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r SnapshotRepository) GetSetupInitialHoldingAnchorOnOrBefore(ctx context.Context, holdingID uint64, date string) (string, string, error) {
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
		Where("sb.status = ? AND sb.setup_date <= ?", "confirmed", date).
		Where("al.action IN ?", []string{"setup_initial_holding_created", "setup_initial_holding_updated"}).
		Order("al.id desc").Take(&row).Error
	return row.AfterJSON, shared.NormalizeDateString(row.SetupDate), err
}

func (r SnapshotRepository) ListNormalTransactionsForHoldingSnapshot(ctx context.Context, accountID uint64, assetID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool, dateTo string) ([]txdomain.Transaction, error) {
	var items []txdomain.Transaction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ? AND status = ? AND tx_date <= ?", accountID, assetID, "normal", dateTo)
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

func (r SnapshotRepository) HasCoveredSourceMutationSince(ctx context.Context, snapshotID uint64, snapshotDate string, since time.Time, sourceAuditLogID uint64) (bool, error) {
	if sourceAuditLogID > 0 {
		stale, err := r.hasCoveredSourceAuditMutationAfter(ctx, snapshotID, snapshotDate, sourceAuditLogID)
		if err != nil {
			return false, err
		}
		if stale {
			return true, nil
		}
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Where("tx_date <= ? AND (created_at > ? OR voided_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&txdomain.CapitalFlow{}).
		Where("flow_date <= ? AND (created_at > ? OR voided_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("correction_date <= ? AND (created_at > ? OR voided_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sb.setup_date <= ? AND (sai.created_at > ? OR sai.updated_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&equity.LedgerEntry{}).
		Where("entry_date <= ? AND (created_at > ? OR updated_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&settlement.Rule{}).
		Where("year = YEAR(?) AND (created_at > ? OR updated_at > ?)", snapshotDate, since, since).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Where("al.created_at > ?", since).
		Where(`((al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.owner_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.channel_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.account_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_holdings sh
				WHERE sh.snapshot_id = ? AND sh.asset_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_holdings sh
				WHERE sh.snapshot_id = ? AND sh.holding_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_tags st
				WHERE st.snapshot_id = ? AND st.tag_id = al.entity_id
			)))`,
			"owner", snapshotID,
			"channel", snapshotID,
			"account", snapshotID,
			"asset", snapshotID,
			"holding", snapshotID,
			"tag", snapshotID,
		).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	return false, nil
}

func (r SnapshotRepository) hasCoveredSourceAuditMutationAfter(ctx context.Context, snapshotID uint64, snapshotDate string, auditLogID uint64) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN transactions t ON t.id = al.entity_id").
		Where("al.id > ? AND al.entity_type = ? AND al.action IN ? AND t.tx_date <= ?",
			auditLogID, "transaction", []string{"transaction_created", "transaction_voided"}, snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN capital_flows cf ON cf.id = al.entity_id").
		Where("al.id > ? AND al.entity_type = ? AND al.action IN ? AND cf.flow_date <= ?",
			auditLogID, "capital_flow", []string{"capital_flow_created", "capital_flow_voided"}, snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN corrections c ON c.id = al.entity_id").
		Where("al.id > ? AND al.entity_type = ? AND al.action IN ? AND c.correction_date <= ?",
			auditLogID, "correction", []string{"correction_created", "correction_voided"}, snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN setup_account_items sai ON sai.id = al.entity_id").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("al.id > ? AND al.entity_type = ? AND sb.setup_date <= ?", auditLogID, "setup_account_item", snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN equity_ledger_entries ele ON ele.id = al.entity_id").
		Where("al.id > ? AND al.entity_type = ? AND ele.entry_date <= ?", auditLogID, "equity_ledger", snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Joins("JOIN settlement_rules sr ON sr.id = al.entity_id").
		Where("al.id > ? AND al.entity_type = ? AND sr.year = YEAR(?)", auditLogID, "settlement_rule", snapshotDate).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	return r.hasCoveredMasterDataAuditAfter(ctx, snapshotID, auditLogID)
}

func (r SnapshotRepository) hasCoveredMasterDataAuditAfter(ctx context.Context, snapshotID uint64, auditLogID uint64) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Table("audit_logs AS al").
		Where("al.id > ?", auditLogID).
		Where(`((al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.owner_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.channel_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_accounts sa
				WHERE sa.snapshot_id = ? AND sa.account_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_holdings sh
				WHERE sh.snapshot_id = ? AND sh.asset_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_holdings sh
				WHERE sh.snapshot_id = ? AND sh.holding_id = al.entity_id
			)) OR (al.entity_type = ? AND EXISTS (
				SELECT 1 FROM snapshot_tags st
				WHERE st.snapshot_id = ? AND st.tag_id = al.entity_id
			)))`,
			"owner", snapshotID,
			"channel", snapshotID,
			"account", snapshotID,
			"asset", snapshotID,
			"holding", snapshotID,
			"tag", snapshotID,
		).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r SnapshotRepository) HasFinancialActivityAfterDate(ctx context.Context, date string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Where("status = ? AND tx_date > ?", "normal", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&txdomain.CapitalFlow{}).
		Where("status = ? AND flow_date > ?", "normal", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Where("status = ? AND correction_date > ?", "effective", date).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r SnapshotRepository) HasConfirmedSetupAfterDate(ctx context.Context, date string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&setup.Batch{}).
		Where("status = ? AND setup_date > ?", "confirmed", date).
		Count(&count).Error
	return count > 0, err
}

func (r SnapshotRepository) GetSystemCashAssetID(ctx context.Context) (uint64, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("market = ? AND code = ?", "system", "CASH").First(&item).Error
	return item.ID, err
}

func (r SnapshotRepository) GetSystemCashAsset(ctx context.Context) (asset.Asset, error) {
	var item asset.Asset
	err := r.db.WithContext(ctx).Where("market = ? AND code = ?", "system", "CASH").First(&item).Error
	return item, err
}

func (r SnapshotRepository) ListHistoricalAccountIDs(ctx context.Context, date string) ([]uint64, error) {
	seen := map[uint64]bool{}
	result := make([]uint64, 0)
	appendID := func(id uint64) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		result = append(result, id)
	}
	var setupRows []struct{ AccountID uint64 }
	if err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Select("sai.account_id").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sai.status = ? AND sb.status = ? AND sb.setup_date <= ?", "active", "confirmed", date).
		Find(&setupRows).Error; err != nil {
		return nil, err
	}
	for _, row := range setupRows {
		appendID(row.AccountID)
	}
	var transactionRows []struct{ AccountID uint64 }
	if err := r.db.WithContext(ctx).Model(&txdomain.Transaction{}).
		Select("account_id").
		Where("status = ? AND tx_date <= ?", "normal", date).
		Find(&transactionRows).Error; err != nil {
		return nil, err
	}
	for _, row := range transactionRows {
		appendID(row.AccountID)
	}
	var flowRows []txdomain.CapitalFlow
	if err := r.db.WithContext(ctx).Where("status = ? AND flow_date <= ?", "normal", date).Find(&flowRows).Error; err != nil {
		return nil, err
	}
	for _, row := range flowRows {
		if row.FromAccountID != nil {
			appendID(*row.FromAccountID)
		}
		if row.ToAccountID != nil {
			appendID(*row.ToAccountID)
		}
	}
	var correctionRows []struct{ AccountID uint64 }
	if err := r.db.WithContext(ctx).Model(&correction.Correction{}).
		Select("account_id").
		Where("status = ? AND correction_date <= ?", "effective", date).
		Find(&correctionRows).Error; err != nil {
		return nil, err
	}
	for _, row := range correctionRows {
		appendID(row.AccountID)
	}
	return result, nil
}

func (r SnapshotRepository) GetLatestHoldingByAccountAsset(ctx context.Context, accountID uint64, assetID uint64) (holding.Holding, error) {
	var item holding.Holding
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND asset_id = ?", accountID, assetID).
		Order("id desc").First(&item).Error
	return item, err
}

func (r SnapshotRepository) GetSetupCashAnchorOnOrBefore(ctx context.Context, accountID uint64, date string) (string, string, error) {
	var row struct {
		CashBalance string
		SetupDate   string
	}
	err := r.db.WithContext(ctx).Table("setup_account_items AS sai").
		Select("sai.cash_balance, sb.setup_date").
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sai.account_id = ? AND sai.status = ? AND sb.status = ? AND sb.setup_date <= ?", accountID, "active", "confirmed", date).
		Order("sb.setup_date desc, sb.id desc, sai.id desc").Take(&row).Error
	return row.CashBalance, shared.NormalizeDateString(row.SetupDate), err
}

func (r SnapshotRepository) LatestEffectiveAccountCorrectionOnOrBefore(ctx context.Context, accountID uint64, date string) (correction.Correction, error) {
	var item correction.Correction
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ? AND correction_type = ? AND correction_date <= ?", accountID, "effective", "account", date).
		Where("adjustment_type IN ?", []string{"cash_balance", "consume"}).
		Order("correction_date desc, id desc").First(&item).Error
	return item, err
}

func (r SnapshotRepository) ListNormalAccountTransactionsForCashSnapshot(ctx context.Context, accountID uint64, dateFrom string, afterTransactionID *uint64, includeDate bool, dateTo string) ([]txdomain.Transaction, error) {
	var items []txdomain.Transaction
	query := r.db.WithContext(ctx).
		Where("account_id = ? AND status = ? AND tx_date <= ?", accountID, "normal", dateTo)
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

func (r SnapshotRepository) ListNormalCapitalFlowsForCashSnapshot(ctx context.Context, accountID uint64, dateFrom string, afterCapitalFlowID *uint64, includeDate bool, dateTo string) ([]txdomain.CapitalFlow, error) {
	var items []txdomain.CapitalFlow
	query := r.db.WithContext(ctx).
		Where("status = ? AND flow_date <= ? AND (from_account_id = ? OR to_account_id = ?)", "normal", dateTo, accountID, accountID)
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

func (r SnapshotRepository) SumEquityBookAmount(ctx context.Context, date string) (string, error) {
	var result struct {
		Amount string
	}
	err := r.db.WithContext(ctx).Model(&equity.LedgerEntry{}).
		Select("COALESCE(SUM(amount), 0) AS amount").
		Where("status = ? AND entry_date <= ?", "effective", date).Scan(&result).Error
	return result.Amount, err
}

func (r SnapshotRepository) SumEquityEstimatedAmount(ctx context.Context, date string) (string, error) {
	bookAmount, err := r.SumEquityBookAmount(ctx, date)
	if err != nil {
		return "", err
	}
	parsedDate, err := time.Parse("2006-01-02", date)
	if err != nil {
		return bookAmount, nil
	}
	year := parsedDate.Year()
	hasFinal, err := r.HasConfirmedSettlementForYear(ctx, year)
	if err != nil {
		return "", err
	}
	if hasFinal {
		return calculateSnapshotEquityEstimatedAmount(bookAmount, settlement.AnnualSettlement{}, true)
	}
	var trial settlement.AnnualSettlement
	err = r.db.WithContext(ctx).Where("year = ? AND status = ?", year, "trial").
		Order("id desc").First(&trial).Error
	if IsNotFound(err) {
		return bookAmount, nil
	}
	if err != nil {
		return "", err
	}
	return calculateSnapshotEquityEstimatedAmount(bookAmount, trial, false)
}

func (r SnapshotRepository) HasConfirmedSettlementForYear(ctx context.Context, year int) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&settlement.AnnualSettlement{}).
		Where("year = ? AND status IN ?", year, []string{"confirmed", "adjusted"}).Count(&count).Error
	return count > 0, err
}

func (r SnapshotRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r SnapshotRepository) MaxAuditLogID(ctx context.Context) (uint64, error) {
	var row struct {
		ID uint64
	}
	err := r.db.WithContext(ctx).Table("audit_logs").Select("COALESCE(MAX(id), 0) AS id").Scan(&row).Error
	return row.ID, err
}

func (r SnapshotRepository) AssetSeries(ctx context.Context, filters SnapshotFilters) ([]AssetSeriesItem, error) {
	var items []AssetSeriesItem
	query := r.db.WithContext(ctx).Table("snapshots").
		Select("id AS snapshot_id, snapshot_date, snapshot_type, status, total_assets, my_equity_book_amount, my_equity_estimated_amount, family_trust_amount").
		Where("status <> ?", "invalidated")
	if filters.OnlyConfirmed {
		query = query.Where("status = ?", "confirmed")
	}
	if filters.SnapshotType != "" {
		query = query.Where("snapshot_type = ?", filters.SnapshotType)
	}
	if filters.DateFrom != "" {
		query = query.Where("snapshot_date >= ?", filters.DateFrom)
	}
	if filters.DateTo != "" {
		query = query.Where("snapshot_date <= ?", filters.DateTo)
	}
	err := query.Order("snapshot_date asc, id asc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) AssetAllocation(ctx context.Context, snapshotID uint64) ([]AllocationItem, error) {
	var items []AllocationItem
	err := r.db.WithContext(ctx).Table("snapshot_holdings").
		Select("asset_class AS `key`, asset_class AS name, SUM(market_value) AS market_value").
		Where("snapshot_id = ?", snapshotID).
		Group("asset_class").Order("SUM(market_value) desc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) AccountAllocation(ctx context.Context, snapshotID uint64) ([]AllocationItem, error) {
	var items []AllocationItem
	err := r.db.WithContext(ctx).Table("snapshot_accounts").
		Select("CAST(account_id AS CHAR) AS `key`, account_name AS name, total_assets AS market_value").
		Where("snapshot_id = ?", snapshotID).
		Order("total_assets desc").Find(&items).Error
	return items, err
}

func (r SnapshotRepository) TopHoldings(ctx context.Context, limit int) ([]TopHoldingItem, error) {
	var items []TopHoldingItem
	query := r.db.WithContext(ctx).Table("holdings AS h").
		Select(`h.id AS holding_id, h.account_id, a.name AS account_name, h.asset_id,
			ast.name AS asset_name, ast.code AS asset_code, ast.asset_class, ast.sub_type,
			h.market_value, '0.000000' AS current_weight`).
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding").
		Order("h.market_value desc, h.id asc")
	if limit > 0 {
		query = query.Limit(limit)
	}
	err := query.Find(&items).Error
	return items, err
}

func (r SnapshotRepository) TopHoldingsBySnapshot(ctx context.Context, snapshotID uint64, limit int) ([]TopHoldingItem, error) {
	var items []TopHoldingItem
	query := r.db.WithContext(ctx).Table("snapshot_holdings AS sh").
		Select(`sh.holding_id, sh.account_id, sh.account_name, sh.asset_id,
			sh.asset_name, sh.asset_code, sh.asset_class, sh.sub_type,
			sh.market_value, '0.000000' AS current_weight`).
		Where("sh.snapshot_id = ?", snapshotID).
		Order("sh.market_value desc, sh.id asc")
	if limit > 0 {
		query = query.Limit(limit)
	}
	err := query.Find(&items).Error
	return items, err
}

func (r SnapshotRepository) SumCurrentHoldings(ctx context.Context) (string, error) {
	var row struct{ Amount string }
	err := r.db.WithContext(ctx).Table("holdings AS h").
		Select("COALESCE(SUM(h.market_value), 0) AS amount").
		Joins("JOIN accounts a ON a.id = h.account_id").
		Joins("JOIN assets ast ON ast.id = h.asset_id").
		Where("h.status = ?", "holding").
		Scan(&row).Error
	return row.Amount, err
}

func calculateSnapshotEquityEstimatedAmount(bookAmount string, item settlement.AnnualSettlement, hasFinalSettlement bool) (string, error) {
	book, err := decimal.NewFromString(bookAmount)
	if err != nil {
		return "", err
	}
	if hasFinalSettlement {
		return book.StringFixed(4), nil
	}
	investmentProfit, err := decimal.NewFromString(defaultDecimalString(item.MyInvestmentProfit))
	if err != nil {
		return "", err
	}
	managementShare, err := decimal.NewFromString(defaultDecimalString(item.MyManagementShare))
	if err != nil {
		return "", err
	}
	return book.Add(investmentProfit).Add(managementShare).StringFixed(4), nil
}

func defaultDecimalString(value string) string {
	if value == "" {
		return "0"
	}
	return value
}
