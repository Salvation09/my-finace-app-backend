package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	assetdomain "my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	snapshotdomain "my-finace-app-backend/internal/domain/snapshot"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type SnapshotInput struct {
	SnapshotDate string `json:"snapshot_date"`
	SnapshotType string `json:"snapshot_type"`
	Remark       string `json:"remark"`
}

type SnapshotConfirmInput struct {
	Remark string `json:"remark"`
}

type SnapshotRebuildInput struct {
	Reason string `json:"reason"`
}

type SnapshotResult struct {
	SnapshotID uint64   `json:"snapshot_id"`
	Warnings   []string `json:"warnings"`
}

type SnapshotDetail struct {
	Snapshot snapshotdomain.Snapshot          `json:"snapshot"`
	Accounts []snapshotdomain.SnapshotAccount `json:"accounts"`
	Holdings []snapshotdomain.SnapshotHolding `json:"holdings"`
	Warnings []string                         `json:"warnings"`
}

type StatisticsResult struct {
	Items []repository.AssetSeriesItem `json:"items"`
	Total int64                        `json:"total"`
}

type AllocationResult struct {
	Items []repository.AllocationItem `json:"items"`
	Total int64                       `json:"total"`
}

type TopHoldingsResult struct {
	Items []repository.TopHoldingItem `json:"items"`
	Total int64                       `json:"total"`
}

type TopHoldingsQuery struct {
	Limit         int
	SnapshotID    uint64
	OnlyConfirmed bool
	DateFrom      string
	DateTo        string
}

type SnapshotService struct {
	snapshots repository.SnapshotRepository
}

func NewSnapshotService(snapshots repository.SnapshotRepository) SnapshotService {
	return SnapshotService{snapshots: snapshots}
}

func (s SnapshotService) Generate(ctx context.Context, input SnapshotInput) (SnapshotResult, error) {
	var result SnapshotResult
	err := s.snapshots.Transaction(ctx, func(tx repository.SnapshotRepository) error {
		item, warnings, err := s.buildSnapshot(ctx, tx, input, nil, true)
		if err != nil {
			return err
		}
		result = SnapshotResult{SnapshotID: item.ID, Warnings: warnings}
		return nil
	})
	return result, err
}

func (s SnapshotService) List(ctx context.Context, filters repository.SnapshotFilters) (ListResult[snapshotdomain.Snapshot], error) {
	items, err := s.snapshots.ListSnapshots(ctx, filters)
	if err != nil {
		return ListResult[snapshotdomain.Snapshot]{}, err
	}
	return listResult(items), nil
}

func (s SnapshotService) Get(ctx context.Context, id uint64) (SnapshotDetail, error) {
	item, err := s.snapshots.GetSnapshot(ctx, id)
	if err != nil {
		return SnapshotDetail{}, mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
	}
	accounts, err := s.snapshots.ListSnapshotAccounts(ctx, id)
	if err != nil {
		return SnapshotDetail{}, err
	}
	holdings, err := s.snapshots.ListSnapshotHoldings(ctx, id)
	if err != nil {
		return SnapshotDetail{}, err
	}
	return SnapshotDetail{Snapshot: item, Accounts: accounts, Holdings: holdings, Warnings: snapshotWarnings(item)}, nil
}

func (s SnapshotService) Confirm(ctx context.Context, id uint64, input SnapshotConfirmInput) (SnapshotResult, error) {
	var result SnapshotResult
	err := s.snapshots.Transaction(ctx, func(tx repository.SnapshotRepository) error {
		item, err := tx.GetSnapshotForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
		}
		if item.Status != "estimated" {
			return apierrors.New("SNAPSHOT_STATUS_INVALID", "只有估算快照可以确认")
		}
		if err := ensureSnapshotDateMatchesType(item.SnapshotDate, item.SnapshotType); err != nil {
			return err
		}
		stale, err := tx.HasCoveredSourceMutationSince(ctx, item.ID, item.SnapshotDate, item.CreatedAt, item.SourceAuditLogID)
		if err != nil {
			return err
		}
		if stale {
			return apierrors.New("SNAPSHOT_STALE", "快照生成后已有覆盖日期内的数据变化，请先重建快照后再确认")
		}
		before := item
		now := time.Now()
		item.Status = "confirmed"
		item.ConfirmedAt = &now
		if strings.TrimSpace(input.Remark) != "" {
			item.Remark = appendRemark(item.Remark, input.Remark)
		}
		if err := tx.SaveSnapshot(ctx, &item); err != nil {
			return err
		}
		if err := writeSnapshotAudit(ctx, tx, "snapshot", item.ID, "snapshot_confirmed", before, item, input.Remark); err != nil {
			return err
		}
		result = SnapshotResult{SnapshotID: item.ID, Warnings: snapshotWarnings(item)}
		return nil
	})
	return result, err
}

func (s SnapshotService) Rebuild(ctx context.Context, id uint64, input SnapshotRebuildInput) (SnapshotResult, error) {
	var result SnapshotResult
	err := s.snapshots.Transaction(ctx, func(tx repository.SnapshotRepository) error {
		if strings.TrimSpace(input.Reason) == "" {
			return apierrors.New("SNAPSHOT_REBUILD_REASON_REQUIRED", "重建原因必填")
		}
		old, err := tx.GetSnapshotForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
		}
		if old.Status == "invalidated" {
			return apierrors.New("SNAPSHOT_STATUS_INVALID", "已失效快照不能重建")
		}
		if old.SnapshotType == "year_end" && old.Status == "confirmed" {
			snapshotDate, err := time.Parse("2006-01-02", old.SnapshotDate)
			if err != nil {
				return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
			}
			hasSettlement, err := tx.HasConfirmedSettlementForYear(ctx, snapshotDate.Year())
			if err != nil {
				return err
			}
			if hasSettlement {
				return apierrors.New("SNAPSHOT_REBUILD_BLOCKED_BY_SETTLEMENT", "年度分账已确认，请先处理分账后再重建年末快照")
			}
		}
		before := old
		now := time.Now()
		old.Status = "invalidated"
		old.ActiveKey = nil
		old.InvalidatedAt = &now
		if err := tx.SaveSnapshot(ctx, &old); err != nil {
			return err
		}
		if err := writeSnapshotAudit(ctx, tx, "snapshot", old.ID, "snapshot_invalidated", before, old, input.Reason); err != nil {
			return err
		}
		replacedID := old.ID
		next, warnings, err := s.buildSnapshot(ctx, tx, SnapshotInput{
			SnapshotDate: old.SnapshotDate,
			SnapshotType: old.SnapshotType,
			Remark:       input.Reason,
		}, &replacedID, false)
		if err != nil {
			return err
		}
		result = SnapshotResult{SnapshotID: next.ID, Warnings: warnings}
		return nil
	})
	return result, err
}

func (s SnapshotService) Invalidate(ctx context.Context, id uint64, input SnapshotRebuildInput) (SnapshotResult, error) {
	var result SnapshotResult
	err := s.snapshots.Transaction(ctx, func(tx repository.SnapshotRepository) error {
		if strings.TrimSpace(input.Reason) == "" {
			return apierrors.New("SNAPSHOT_REBUILD_REASON_REQUIRED", "作废原因必填")
		}
		old, err := tx.GetSnapshotForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
		}
		if old.Status == "invalidated" {
			return apierrors.New("SNAPSHOT_STATUS_INVALID", "已失效快照不能重复作废")
		}
		if err := ensureSnapshotInvalidationAllowed(ctx, tx, old); err != nil {
			return err
		}
		before := old
		if err := invalidateSnapshot(ctx, tx, &old); err != nil {
			return err
		}
		if err := writeSnapshotAudit(ctx, tx, "snapshot", old.ID, "snapshot_invalidated", before, old, input.Reason); err != nil {
			return err
		}
		result = SnapshotResult{SnapshotID: old.ID, Warnings: snapshotWarnings(old)}
		return nil
	})
	return result, err
}

func (s SnapshotService) AssetSeries(ctx context.Context, filters repository.SnapshotFilters) (StatisticsResult, error) {
	items, err := s.snapshots.AssetSeries(ctx, filters)
	if err != nil {
		return StatisticsResult{}, err
	}
	items = dedupeAssetSeriesItems(items)
	return StatisticsResult{Items: items, Total: int64(len(items))}, nil
}

func dedupeAssetSeriesItems(items []repository.AssetSeriesItem) []repository.AssetSeriesItem {
	if len(items) <= 1 {
		return items
	}
	byDate := make(map[string]repository.AssetSeriesItem, len(items))
	dates := make([]string, 0, len(items))
	for _, item := range items {
		current, ok := byDate[item.SnapshotDate]
		if !ok {
			byDate[item.SnapshotDate] = item
			dates = append(dates, item.SnapshotDate)
			continue
		}
		if betterAssetSeriesItem(item, current) {
			byDate[item.SnapshotDate] = item
		}
	}
	result := make([]repository.AssetSeriesItem, 0, len(dates))
	for _, date := range dates {
		result = append(result, byDate[date])
	}
	return result
}

func betterAssetSeriesItem(candidate repository.AssetSeriesItem, current repository.AssetSeriesItem) bool {
	candidateStatus := monthlySnapshotStatusPriority(candidate.Status)
	currentStatus := monthlySnapshotStatusPriority(current.Status)
	if candidateStatus != currentStatus {
		return candidateStatus < currentStatus
	}
	candidateType := dashboardSeriesSnapshotTypePriority(candidate.SnapshotType)
	currentType := dashboardSeriesSnapshotTypePriority(current.SnapshotType)
	if candidateType != currentType {
		return candidateType < currentType
	}
	return candidate.SnapshotID > current.SnapshotID
}

func (s SnapshotService) AssetAllocation(ctx context.Context, snapshotID uint64) (AllocationResult, error) {
	snapshotItem, err := s.snapshots.GetSnapshot(ctx, snapshotID)
	if err != nil {
		return AllocationResult{}, mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
	}
	items, err := s.snapshots.AssetAllocation(ctx, snapshotID)
	if err != nil {
		return AllocationResult{}, err
	}
	applyAllocationRatio(items, snapshotItem.TotalAssets)
	return AllocationResult{Items: items, Total: int64(len(items))}, nil
}

func (s SnapshotService) AccountAllocation(ctx context.Context, snapshotID uint64) (AllocationResult, error) {
	snapshotItem, err := s.snapshots.GetSnapshot(ctx, snapshotID)
	if err != nil {
		return AllocationResult{}, mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
	}
	items, err := s.snapshots.AccountAllocation(ctx, snapshotID)
	if err != nil {
		return AllocationResult{}, err
	}
	applyAllocationRatio(items, snapshotItem.TotalAssets)
	return AllocationResult{Items: items, Total: int64(len(items))}, nil
}

func (s SnapshotService) TopHoldings(ctx context.Context, limit int, snapshotID ...uint64) (TopHoldingsResult, error) {
	query := TopHoldingsQuery{Limit: limit}
	if len(snapshotID) > 0 {
		query.SnapshotID = snapshotID[0]
	}
	return s.TopHoldingsWithQuery(ctx, query)
}

func (s SnapshotService) TopHoldingsWithQuery(ctx context.Context, query TopHoldingsQuery) (TopHoldingsResult, error) {
	if query.Limit <= 0 || query.Limit > 50 {
		query.Limit = 10
	}
	snapshotItem, err := s.resolveStatisticsSnapshot(ctx, query)
	if err != nil {
		if query.SnapshotID == 0 && repository.IsNotFound(err) {
			return TopHoldingsResult{Items: []repository.TopHoldingItem{}, Total: 0}, nil
		}
		return TopHoldingsResult{}, mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
	}
	items, err := s.snapshots.TopHoldingsBySnapshot(ctx, snapshotItem.ID, query.Limit)
	if err != nil {
		return TopHoldingsResult{}, err
	}
	total := mustDecimal(defaultString(snapshotItem.TotalAssets, "0"))
	for index := range items {
		if total.IsPositive() {
			items[index].CurrentWeight = mustDecimal(defaultString(items[index].MarketValue, "0")).Div(total).StringFixed(6)
		}
	}
	return TopHoldingsResult{Items: items, Total: int64(len(items))}, nil
}

func (s SnapshotService) resolveStatisticsSnapshot(ctx context.Context, query TopHoldingsQuery) (snapshotdomain.Snapshot, error) {
	if query.SnapshotID > 0 {
		return s.snapshots.GetSnapshot(ctx, query.SnapshotID)
	}
	return s.snapshots.LatestSnapshotForStatistics(ctx, repository.SnapshotFilters{
		OnlyConfirmed: query.OnlyConfirmed,
		DateFrom:      query.DateFrom,
		DateTo:        query.DateTo,
	})
}

func (s SnapshotService) buildSnapshot(ctx context.Context, tx repository.SnapshotRepository, input SnapshotInput, replacedID *uint64, checkDuplicated bool) (snapshotdomain.Snapshot, []string, error) {
	if err := validateSnapshotInput(input); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	if checkDuplicated {
		exists, err := tx.ActiveSnapshotExists(ctx, input.SnapshotDate, input.SnapshotType)
		if err != nil {
			return snapshotdomain.Snapshot{}, nil, err
		}
		if exists {
			return snapshotdomain.Snapshot{}, nil, apierrors.New("SNAPSHOT_DUPLICATED", "同日期同类型已有有效快照")
		}
	}
	sources, err := s.snapshotSources(ctx, tx, input.SnapshotDate)
	if err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	cashAssetID, err := tx.GetSystemCashAssetID(ctx)
	if err != nil && !repository.IsNotFound(err) {
		return snapshotdomain.Snapshot{}, nil, err
	}
	cashAssetFound := err == nil
	accountMap := map[uint64]*snapshotdomain.SnapshotAccount{}
	holdingItems := make([]snapshotdomain.SnapshotHolding, 0, len(sources))
	holdingIDs := make([]uint64, 0, len(sources))
	totalAssets := decimal.Zero
	cashCount := decimal.Zero
	for _, source := range sources {
		holdingIDs = append(holdingIDs, source.Holding.ID)
		marketValue := mustDecimal(source.Holding.MarketValue)
		totalAssets = totalAssets.Add(marketValue)
		if _, ok := accountMap[source.Account.ID]; !ok {
			accountMap[source.Account.ID] = &snapshotdomain.SnapshotAccount{
				AccountID: source.Account.ID, OwnerID: source.Account.OwnerID, ChannelID: source.Account.ChannelID,
				AccountName: source.Account.Name, OwnerName: source.Owner.Name, ChannelName: source.Channel.Name,
				TotalAssets: "0.0000", CashAmount: "0.0000",
			}
		}
		accountSnapshot := accountMap[source.Account.ID]
		accountSnapshot.TotalAssets = mustDecimal(accountSnapshot.TotalAssets).Add(marketValue).StringFixed(4)
		accountSnapshot.HoldingCount++
		if cashAssetFound && source.Asset.ID == cashAssetID {
			accountSnapshot.CashAmount = mustDecimal(accountSnapshot.CashAmount).Add(marketValue).StringFixed(4)
			cashCount = cashCount.Add(marketValue)
		}
		valuationDate := input.SnapshotDate
		holdingItems = append(holdingItems, snapshotdomain.SnapshotHolding{
			AccountID: source.Account.ID, HoldingID: source.Holding.ID, AssetID: source.Asset.ID,
			AccountName: source.Account.Name, AssetName: source.Asset.Name, AssetCode: source.Asset.Code,
			AssetClass: source.Asset.AssetClass, SubType: source.Asset.SubType, Market: source.Asset.Market,
			Currency: source.Holding.Currency, ExchangeRate: source.Holding.ExchangeRate,
			Quantity: source.Holding.Quantity, MarketValueNative: source.Holding.MarketValueNative,
			CostAmountNative: source.Holding.CostAmountNative, FloatingPNLNative: source.Holding.FloatingPNLNative,
			MarketValue: source.Holding.MarketValue, CostAmount: source.Holding.CostAmount,
			FloatingPNL: source.Holding.FloatingPNL, ReturnRate: source.Holding.ReturnRate,
			LatestPrice: source.Holding.LatestPrice, ValuationSource: valuationSource(source.Holding),
			ValuationDate: &valuationDate,
		})
	}
	holdingTagMap, err := tx.ListHoldingTagsForSnapshot(ctx, holdingIDs)
	if err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	_ = cashCount
	equityBalance, balanceErr := NewSettlementService(tx.SettlementRepository()).
		EquityBalanceWithEndingAssets(ctx, input.SnapshotDate, totalAssets.StringFixed(4))
	equityBook := "0.0000"
	equityEstimated := "0.0000"
	if balanceErr == nil {
		equityBook = equityBalance.MyEquityBookAmount
		equityEstimated = equityBalance.MyEquityEstimatedAmount
	} else {
		equityBook, err = tx.SumEquityBookAmount(ctx, input.SnapshotDate)
		if err != nil {
			return snapshotdomain.Snapshot{}, nil, err
		}
		equityEstimated, err = tx.SumEquityEstimatedAmount(ctx, input.SnapshotDate)
		if err != nil {
			return snapshotdomain.Snapshot{}, nil, err
		}
	}
	equityBookAmount := mustDecimal(defaultString(equityBook, "0"))
	equityEstimatedAmount := mustDecimal(defaultString(equityEstimated, "0"))
	familyTrust := totalAssets.Sub(equityEstimatedAmount)
	activeKeyValue := input.SnapshotDate + ":" + input.SnapshotType
	item := snapshotdomain.Snapshot{
		SnapshotDate: input.SnapshotDate, SnapshotType: input.SnapshotType, Status: "estimated",
		ActiveKey: &activeKeyValue, BaseCurrency: "CNY", TotalAssets: totalAssets.StringFixed(4),
		MyEquityBookAmount: equityBookAmount.StringFixed(4), MyEquityEstimatedAmount: equityEstimatedAmount.StringFixed(4),
		FamilyTrustAmount: familyTrust.StringFixed(4), AccountCount: len(accountMap), HoldingCount: len(holdingItems),
		ReplacedSnapshotID: replacedID, Remark: input.Remark,
	}
	if err := tx.CreateSnapshot(ctx, &item); err != nil {
		if repository.IsDuplicated(err) {
			return snapshotdomain.Snapshot{}, nil, apierrors.New("SNAPSHOT_DUPLICATED", "同日期同类型已有有效快照")
		}
		return snapshotdomain.Snapshot{}, nil, err
	}
	accounts := make([]snapshotdomain.SnapshotAccount, 0, len(accountMap))
	for _, accountItem := range accountMap {
		accountItem.SnapshotID = item.ID
		accounts = append(accounts, *accountItem)
	}
	for i := range holdingItems {
		holdingItems[i].SnapshotID = item.ID
	}
	tagItems := make([]snapshotdomain.SnapshotTag, 0)
	for _, source := range sources {
		for _, tagItem := range holdingTagMap[source.Holding.ID] {
			tagItem.SnapshotID = item.ID
			tagItems = append(tagItems, tagItem)
		}
	}
	if err := tx.CreateSnapshotAccounts(ctx, accounts); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	if err := tx.CreateSnapshotHoldings(ctx, holdingItems); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	if err := tx.CreateSnapshotTags(ctx, tagItems); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	if err := writeSnapshotAudit(ctx, tx, "snapshot", item.ID, "snapshot_created", nil, item, input.Remark); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	auditLogID, err := tx.MaxAuditLogID(ctx)
	if err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	item.SourceAuditLogID = auditLogID
	if err := tx.SaveSnapshot(ctx, &item); err != nil {
		return snapshotdomain.Snapshot{}, nil, err
	}
	return item, snapshotWarnings(item), nil
}

func (s SnapshotService) snapshotSources(ctx context.Context, tx repository.SnapshotRepository, snapshotDate string) ([]repository.SnapshotHoldingSource, error) {
	if err := ensureSnapshotCanUseCurrentState(ctx, tx, snapshotDate); err != nil {
		if !snapshotRequiresHistoricalState(err) {
			return nil, err
		}
		return s.historicalSnapshotSources(ctx, tx, snapshotDate)
	}
	return tx.ListActiveHoldingsWithRefs(ctx)
}

func snapshotRequiresHistoricalState(err error) bool {
	apiErr, ok := err.(apierrors.APIError)
	return ok && apiErr.Code == "SNAPSHOT_REQUIRES_REBUILD_ENGINE"
}

func (s SnapshotService) historicalSnapshotSources(ctx context.Context, tx repository.SnapshotRepository, snapshotDate string) ([]repository.SnapshotHoldingSource, error) {
	result := make([]repository.SnapshotHoldingSource, 0)
	accountIDs, err := tx.ListHistoricalAccountIDs(ctx, snapshotDate)
	if err != nil {
		return nil, err
	}
	accountSeen := make(map[uint64]bool, len(accountIDs))
	for _, accountID := range accountIDs {
		accountSeen[accountID] = true
	}
	identities, err := tx.ListHistoricalHoldingIdentities(ctx, snapshotDate)
	if err != nil {
		return nil, err
	}
	for _, identity := range identities {
		accountSeen[identity.AccountID] = true
		item, include, err := s.historicalHolding(ctx, tx, identity, snapshotDate)
		if err != nil {
			return nil, err
		}
		if !include {
			continue
		}
		source, err := tx.SnapshotSourceRefs(ctx, item)
		if err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	cashAsset, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return nil, mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	for accountID := range accountSeen {
		item, include, err := s.historicalCashHolding(ctx, tx, accountID, cashAsset, snapshotDate)
		if err != nil {
			return nil, err
		}
		if !include {
			continue
		}
		source, err := tx.SnapshotSourceRefs(ctx, item)
		if err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	if len(result) == 0 {
		return nil, apierrors.New("SNAPSHOT_REQUIRES_REBUILD_ENGINE", "快照日期缺少可用建账或历史流水基准，无法生成历史快照")
	}
	return result, nil
}

func (s SnapshotService) historicalHolding(ctx context.Context, tx repository.SnapshotRepository, identity repository.SnapshotHoldingIdentity, snapshotDate string) (holding.Holding, bool, error) {
	base := holding.Holding{
		AccountID: identity.AccountID, AssetID: identity.AssetID,
		Currency: "CNY", ExchangeRate: "1", MarketValue: "0.0000", CostAmount: decimalPtr(decimal.Zero, 4),
		Status: "cleared", Source: "snapshot_historical",
	}
	base.ID = identity.HoldingID
	if current, err := tx.GetLatestHoldingByAccountAsset(ctx, identity.AccountID, identity.AssetID); err == nil {
		base.Currency = defaultString(current.Currency, base.Currency)
		base.ExchangeRate = defaultString(current.ExchangeRate, base.ExchangeRate)
		base.StrategyType = current.StrategyType
	} else if !repository.IsNotFound(err) {
		return holding.Holding{}, false, err
	}
	replayFrom := ""
	var replayAfterTransactionID *uint64
	includeReplayDate := false
	if anchor, err := tx.LatestEffectiveHoldingCorrectionOnOrBefore(ctx, identity.HoldingID, snapshotDate); err == nil {
		parsed, parseErr := holdingFromJSON(anchor.AfterJSON)
		if parseErr != nil {
			return holding.Holding{}, false, parseErr
		}
		base = parsed
		replayFrom = anchor.CorrectionDate
		replayAfterTransactionID = anchor.AnchorTransactionID
		includeReplayDate = anchor.AnchorTransactionID == nil
	} else if repository.IsNotFound(err) {
		if setupJSON, setupDate, setupErr := tx.GetSetupInitialHoldingAnchorOnOrBefore(ctx, identity.HoldingID, snapshotDate); setupErr == nil {
			parsed, parseErr := holdingFromJSON(setupJSON)
			if parseErr != nil {
				return holding.Holding{}, false, parseErr
			}
			base = parsed
			replayFrom = setupDate
			includeReplayDate = true
		} else if !repository.IsNotFound(setupErr) {
			return holding.Holding{}, false, setupErr
		}
	} else {
		return holding.Holding{}, false, err
	}
	base.ID = identity.HoldingID
	base.AccountID = identity.AccountID
	base.AssetID = identity.AssetID
	rebuilt, err := s.replayHoldingTransactionsUntil(ctx, tx, base, replayFrom, replayAfterTransactionID, includeReplayDate, snapshotDate)
	if err != nil {
		return holding.Holding{}, false, err
	}
	rebuilt.ID = identity.HoldingID
	rebuilt.AccountID = identity.AccountID
	rebuilt.AssetID = identity.AssetID
	if !holdingHasAccountingValue(rebuilt) {
		return rebuilt, false, nil
	}
	if rebuilt.Status == "" || rebuilt.Status == "cleared" {
		rebuilt.Status = "holding"
	}
	return rebuilt, true, nil
}

func (s SnapshotService) replayHoldingTransactionsUntil(ctx context.Context, tx repository.SnapshotRepository, base holding.Holding, dateFrom string, afterTransactionID *uint64, includeDate bool, dateTo string) (holding.Holding, error) {
	items, err := tx.ListNormalTransactionsForHoldingSnapshot(ctx, base.AccountID, base.AssetID, dateFrom, afterTransactionID, includeDate, dateTo)
	if err != nil {
		return holding.Holding{}, err
	}
	result := base
	for _, item := range items {
		amount := mustDecimal(item.Amount)
		switch item.TxType {
		case "buy":
			result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
			cost := optionalDecimal(result.CostAmount).Add(amount).Add(mustDecimal(item.Fee))
			result.CostAmount = decimalPtr(cost, 4)
			result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
			result.Status = "holding"
		case "sell":
			if item.Quantity == nil {
				return holding.Holding{}, transactionReplayInvalidError(item, "卖出交易缺少数量，无法重放持仓")
			}
			oldQty := optionalDecimal(result.Quantity)
			sellQty := optionalDecimal(item.Quantity)
			if !oldQty.IsPositive() || sellQty.GreaterThan(oldQty) {
				return holding.Holding{}, transactionReplayInvalidError(item, "卖出数量 "+sellQty.StringFixed(8)+" 超过可用持仓 "+oldQty.StringFixed(8)+"，无法重放持仓")
			}
			oldCost := optionalDecimal(result.CostAmount)
			oldMarket := mustDecimal(result.MarketValue)
			if result.CostAmount != nil && oldCost.IsPositive() {
				soldCost := oldCost.Mul(sellQty).Div(oldQty)
				result.CostAmount = decimalPtr(oldCost.Sub(soldCost), 4)
			}
			remainingQty := oldQty.Sub(sellQty)
			result.Quantity = decimalPtr(remainingQty, 8)
			result.MarketValue = oldMarket.Mul(remainingQty).Div(oldQty).StringFixed(4)
			if remainingQty.IsZero() {
				result.Status = "cleared"
			}
		case "dividend":
			if item.DividendType == "reinvest" {
				result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
				cost := optionalDecimal(result.CostAmount).Add(amount)
				result.CostAmount = decimalPtr(cost, 4)
				result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
				result.Status = "holding"
			}
		}
		updateFloatingAndReturn(&result)
	}
	if result.Quantity != nil && optionalDecimal(result.Quantity).IsZero() && mustDecimal(result.MarketValue).IsZero() {
		result.Status = "cleared"
	}
	return result, nil
}

func (s SnapshotService) historicalCashHolding(ctx context.Context, tx repository.SnapshotRepository, accountID uint64, cashAsset assetdomain.Asset, snapshotDate string) (holding.Holding, bool, error) {
	baseCash := decimal.Zero
	replayFrom := ""
	var replayAfterTransactionID *uint64
	var replayAfterCapitalFlowID *uint64
	includeReplayTransactionDate := false
	includeReplayCapitalFlowDate := false
	if anchor, err := tx.LatestEffectiveAccountCorrectionOnOrBefore(ctx, accountID, snapshotDate); err == nil {
		state, parseErr := accountStateFromJSON(anchor.AfterJSON)
		if parseErr != nil {
			return holding.Holding{}, false, parseErr
		}
		baseCash = mustDecimal(state.CashBalance)
		replayFrom = anchor.CorrectionDate
		replayAfterTransactionID = anchor.AnchorTransactionID
		includeReplayTransactionDate = anchor.AnchorTransactionID == nil
		replayAfterCapitalFlowID = anchor.AnchorCapitalFlowID
		includeReplayCapitalFlowDate = anchor.AnchorCapitalFlowID == nil
	} else if repository.IsNotFound(err) {
		cash, setupDate, setupErr := tx.GetSetupCashAnchorOnOrBefore(ctx, accountID, snapshotDate)
		if setupErr != nil {
			if repository.IsNotFound(setupErr) {
				return holding.Holding{}, false, nil
			}
			return holding.Holding{}, false, setupErr
		}
		baseCash = mustDecimal(cash)
		replayFrom = setupDate
		includeReplayTransactionDate = true
		includeReplayCapitalFlowDate = true
	} else {
		return holding.Holding{}, false, err
	}
	cash, err := s.replayAccountCashUntil(ctx, tx, accountID, baseCash, replayFrom, replayAfterTransactionID, includeReplayTransactionDate, replayAfterCapitalFlowID, includeReplayCapitalFlowDate, snapshotDate)
	if err != nil {
		return holding.Holding{}, false, err
	}
	if cash.IsZero() {
		return holding.Holding{}, false, nil
	}
	item, err := tx.GetLatestHoldingByAccountAsset(ctx, accountID, cashAsset.ID)
	if repository.IsNotFound(err) {
		item = holding.Holding{AccountID: accountID, AssetID: cashAsset.ID, Currency: cashAsset.Currency, ExchangeRate: "1", Source: "snapshot_historical_cash"}
	} else if err != nil {
		return holding.Holding{}, false, err
	}
	item.AccountID = accountID
	item.AssetID = cashAsset.ID
	item.Currency = defaultString(item.Currency, cashAsset.Currency)
	item.ExchangeRate = defaultString(item.ExchangeRate, "1")
	item.MarketValue = cash.StringFixed(4)
	item.Status = "holding"
	return item, true, nil
}

func (s SnapshotService) replayAccountCashUntil(ctx context.Context, tx repository.SnapshotRepository, accountID uint64, baseCash decimal.Decimal, dateFrom string, afterTransactionID *uint64, includeTransactionDate bool, afterCapitalFlowID *uint64, includeCapitalFlowDate bool, dateTo string) (decimal.Decimal, error) {
	result := baseCash
	transactions, err := tx.ListNormalAccountTransactionsForCashSnapshot(ctx, accountID, dateFrom, afterTransactionID, includeTransactionDate, dateTo)
	if err != nil {
		return decimal.Zero, err
	}
	for _, item := range transactions {
		amount := mustDecimal(item.Amount)
		fee := mustDecimal(item.Fee)
		switch item.TxType {
		case "buy":
			result = result.Sub(amount).Sub(fee)
		case "sell":
			result = result.Add(amount).Sub(fee)
		case "dividend":
			if item.DividendType != "reinvest" {
				result = result.Add(amount)
			}
		case "interest":
			result = result.Add(amount)
		case "fee":
			result = result.Sub(amount)
		}
	}
	flows, err := tx.ListNormalCapitalFlowsForCashSnapshot(ctx, accountID, dateFrom, afterCapitalFlowID, includeCapitalFlowDate, dateTo)
	if err != nil {
		return decimal.Zero, err
	}
	for _, item := range flows {
		amount := mustDecimal(item.Amount)
		switch item.FlowType {
		case "external_in":
			if item.ToAccountID != nil && *item.ToAccountID == accountID {
				result = result.Add(amount)
			}
		case "external_out":
			if item.FromAccountID != nil && *item.FromAccountID == accountID {
				result = result.Sub(amount)
			}
		case "internal_transfer":
			if item.FromAccountID != nil && *item.FromAccountID == accountID {
				result = result.Sub(amount)
			}
			if item.ToAccountID != nil && *item.ToAccountID == accountID {
				result = result.Add(amount)
			}
		}
	}
	return result, nil
}

func validateSnapshotInput(input SnapshotInput) error {
	if strings.TrimSpace(input.SnapshotDate) == "" {
		return apierrors.New("SNAPSHOT_DATE_REQUIRED", "快照日期必填")
	}
	if _, err := time.Parse("2006-01-02", input.SnapshotDate); err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	switch input.SnapshotType {
	case "weekly", "month_end", "year_end", "manual":
		return ensureSnapshotDateMatchesType(input.SnapshotDate, input.SnapshotType)
	default:
		return apierrors.New("SNAPSHOT_TYPE_INVALID", "快照类型不支持")
	}
}

func ensureYearEndSnapshotDate(snapshotDate string, snapshotType string) error {
	if snapshotType != "year_end" {
		return nil
	}
	return ensureSnapshotDateMatchesType(snapshotDate, snapshotType)
}

func ensureSnapshotDateMatchesType(snapshotDate string, snapshotType string) error {
	if snapshotType != "year_end" {
		if snapshotType == "month_end" {
			parsed, err := time.Parse("2006-01-02", snapshotDate)
			if err != nil {
				return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
			}
			expected := time.Date(parsed.Year(), parsed.Month()+1, 0, 0, 0, 0, 0, parsed.Location()).Format("2006-01-02")
			if snapshotDate != expected {
				return apierrors.New("MONTH_END_SNAPSHOT_DATE_INVALID", "月末快照必须使用自然月最后一天")
			}
		}
		return nil
	}
	parsed, err := time.Parse("2006-01-02", snapshotDate)
	if err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	expected := time.Date(parsed.Year(), time.December, 31, 0, 0, 0, 0, parsed.Location()).Format("2006-01-02")
	if snapshotDate != expected {
		return apierrors.New("YEAR_END_SNAPSHOT_DATE_INVALID", "年末快照必须使用自然年最后一天")
	}
	return nil
}

func ensureSnapshotCanUseCurrentState(ctx context.Context, tx repository.SnapshotRepository, snapshotDate string) error {
	hasSetupAfterDate, err := tx.HasConfirmedSetupAfterDate(ctx, snapshotDate)
	if err != nil {
		return err
	}
	if hasSetupAfterDate {
		return apierrors.New("SNAPSHOT_REQUIRES_REBUILD_ENGINE", "快照日期早于已确认建账日，当前版本无法从当前持仓反推历史快照")
	}
	hasFinancialActivity, err := tx.HasFinancialActivityAfterDate(ctx, snapshotDate)
	if err != nil {
		return err
	}
	if hasFinancialActivity {
		return apierrors.New("SNAPSHOT_REQUIRES_REBUILD_ENGINE", "快照日期之后已有交易、资金流水或校正记录，当前版本无法从当前持仓反推历史快照")
	}
	return nil
}

func valuationSource(item holding.Holding) string {
	source := item.Source
	switch {
	case strings.HasPrefix(source, "correction"), source == "manual", source == "setup_initial":
		return "manual_confirmed"
	case item.LastConfirmedAt != nil && strings.TrimSpace(*item.LastConfirmedAt) != "":
		return "last_confirmed"
	case strings.HasPrefix(source, "transaction"):
		return "transaction_calculated"
	default:
		return "carried_forward"
	}
}

func snapshotWarnings(item snapshotdomain.Snapshot) []string {
	warnings := make([]string, 0)
	if mustDecimal(item.FamilyTrustAmount).IsNegative() {
		warnings = append(warnings, "家庭受托资金为负，请检查权益账本或快照数据")
	}
	return warnings
}

func applyAllocationRatio(items []repository.AllocationItem, totalAssets string) {
	total := mustDecimal(totalAssets)
	for i := range items {
		if total.IsZero() {
			items[i].Ratio = "0.00000000"
			continue
		}
		items[i].Ratio = mustDecimal(items[i].MarketValue).Div(total).StringFixed(8)
	}
}

func appendRemark(current string, remark string) string {
	remark = strings.TrimSpace(remark)
	if remark == "" {
		return current
	}
	if strings.TrimSpace(current) == "" {
		return remark
	}
	return current + "\n" + remark
}

func ensureSnapshotInvalidationAllowed(ctx context.Context, tx repository.SnapshotRepository, item snapshotdomain.Snapshot) error {
	if item.SnapshotType != "year_end" || item.Status != "confirmed" {
		return nil
	}
	snapshotDate, err := time.Parse("2006-01-02", item.SnapshotDate)
	if err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	hasSettlement, err := tx.HasConfirmedSettlementForYear(ctx, snapshotDate.Year())
	if err != nil {
		return err
	}
	if hasSettlement {
		return apierrors.New("SNAPSHOT_REBUILD_BLOCKED_BY_SETTLEMENT", "年度分账已确认，请先处理分账后再作废年末快照")
	}
	return nil
}

func invalidateSnapshot(ctx context.Context, tx repository.SnapshotRepository, item *snapshotdomain.Snapshot) error {
	now := time.Now()
	item.Status = "invalidated"
	item.ActiveKey = nil
	item.InvalidatedAt = &now
	return tx.SaveSnapshot(ctx, item)
}

func writeSnapshotAudit(ctx context.Context, tx repository.SnapshotRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	beforeJSON := marshalSnapshotAuditJSON(before)
	afterJSON := marshalSnapshotAuditJSON(after)
	return tx.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: beforeJSON, AfterJSON: afterJSON, Remark: remark,
	})
}

func marshalSnapshotAuditJSON(value any) string {
	if value == nil {
		return ""
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}
