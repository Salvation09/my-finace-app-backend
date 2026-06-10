package application

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/audit"
	correctiondomain "my-finace-app-backend/internal/domain/correction"
	dashboarddomain "my-finace-app-backend/internal/domain/dashboard"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	snapshotdomain "my-finace-app-backend/internal/domain/snapshot"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type DashboardService struct {
	dashboard repository.DashboardRepository
}

type DashboardSummary struct {
	View                     string   `json:"view"`
	TotalAssets              string   `json:"total_assets"`
	YTDProfit                string   `json:"ytd_profit"`
	YTDReturnRate            *string  `json:"ytd_return_rate"`
	YTDDataComplete          bool     `json:"ytd_data_complete"`
	MyEquityBookAmount       string   `json:"my_equity_book_amount"`
	MyEquityEstimatedAmount  string   `json:"my_equity_estimated_amount"`
	FamilyTrustAmount        string   `json:"family_trust_amount"`
	EstimatedManagementShare string   `json:"estimated_management_share"`
	DistanceToShareThreshold string   `json:"distance_to_share_threshold"`
	LatestDataTime           string   `json:"latest_data_time"`
	LatestSnapshotStatus     string   `json:"latest_snapshot_status"`
	MyInitialEquity          string   `json:"my_initial_equity,omitempty"`
	MyYTDContribution        string   `json:"my_ytd_contribution,omitempty"`
	MyYTDWithdrawal          string   `json:"my_ytd_withdrawal,omitempty"`
	MyEstimatedProfit        string   `json:"my_estimated_investment_profit,omitempty"`
	MyEquityRatio            string   `json:"my_equity_ratio,omitempty"`
	Warnings                 []string `json:"warnings,omitempty"`
}

type DashboardSeriesItem struct {
	SnapshotID              uint64 `json:"snapshot_id"`
	SnapshotDate            string `json:"snapshot_date"`
	Status                  string `json:"status"`
	Value                   string `json:"value"`
	DataComplete            bool   `json:"data_complete"`
	PeriodStartAssets       string `json:"period_start_assets,omitempty"`
	ReturnRate              string `json:"return_rate,omitempty"`
	BookAmount              string `json:"book_amount,omitempty"`
	EstimatedAmount         string `json:"estimated_amount,omitempty"`
	MyEquityBookAmount      string `json:"my_equity_book_amount,omitempty"`
	MyEquityEstimatedAmount string `json:"my_equity_estimated_amount,omitempty"`
}

type DashboardAllocationItem struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	MarketValue   string `json:"market_value"`
	CurrentWeight string `json:"current_weight"`
}

type DashboardTopHoldingItem struct {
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

type TargetInput struct {
	TargetType   string  `json:"target_type"`
	AssetClass   string  `json:"asset_class"`
	AssetID      *uint64 `json:"asset_id"`
	TargetWeight string  `json:"target_weight"`
	Remark       string  `json:"remark"`
}

type TargetView struct {
	dashboarddomain.TargetAllocation
	CurrentWeight string `json:"current_weight"`
	Deviation     string `json:"deviation"`
}

type TenYearGoalView struct {
	StartYear          int    `json:"start_year"`
	Years              int    `json:"years"`
	TargetMultiple     string `json:"target_multiple"`
	TargetAnnualReturn string `json:"target_annual_return"`
	StartAssets        string `json:"start_assets"`
	TargetAssets       string `json:"target_assets"`
	CurrentAssets      string `json:"current_assets"`
	InvestmentGrowth   string `json:"investment_growth_assets"`
	ActualProgress     string `json:"actual_progress"`
	InvestmentProgress string `json:"investment_progress"`
}

type MonthlyReviewView struct {
	Period              string                              `json:"period"`
	MonthStartAssets    string                              `json:"month_start_assets"`
	MonthEndAssets      string                              `json:"month_end_assets"`
	MonthlyProfit       string                              `json:"monthly_profit"`
	MonthlyExternalIn   string                              `json:"monthly_external_in"`
	MonthlyExternalOut  string                              `json:"monthly_external_out"`
	MonthlyDividend     string                              `json:"monthly_dividend"`
	MonthlyInterest     string                              `json:"monthly_interest"`
	Transactions        []dashboarddomain.ReviewTransaction `json:"transactions"`
	PendingTransactions int                                 `json:"pending_transactions"`
	AllocationChanges   []MonthlyAllocationChange           `json:"allocation_changes"`
	Corrections         []correctiondomain.Correction       `json:"corrections"`
	CorrectionCount     int                                 `json:"correction_count"`
	Note                *dashboarddomain.ReviewNote         `json:"note"`
	DataComplete        bool                                `json:"data_complete"`
}

type MonthlyAllocationChange struct {
	Key              string `json:"key"`
	Name             string `json:"name"`
	StartMarketValue string `json:"start_market_value"`
	EndMarketValue   string `json:"end_market_value"`
	MarketValueDelta string `json:"market_value_delta"`
	StartWeight      string `json:"start_weight"`
	EndWeight        string `json:"end_weight"`
	WeightDelta      string `json:"weight_delta"`
}

type MonthlyReviewInput struct {
	Content string `json:"content"`
}

type TransactionReviewInput struct {
	ReviewStatus string `json:"review_status"`
	ReviewNote   string `json:"review_note"`
}

type DashboardPreferencesView struct {
	View string `json:"view"`
}

type DashboardPreferencesInput struct {
	View string `json:"view"`
}

type normalizedTargetInput struct {
	TargetType   string
	AssetClass   string
	AssetID      *uint64
	TargetWeight string
	Remark       string
}

type dashboardEquityEstimate struct {
	BookAmount               string
	EstimatedAmount          string
	EstimatedManagementShare string
	DistanceToThreshold      string
	MyEstimatedProfit        string
}

type dashboardDataSignals struct {
	ConfirmedSnapshotDate string
	EstimatedSnapshotDate string
	CorrectionDate        string
	CapitalFlowDate       string
	TransactionDate       string
}

type dashboardDataSignal struct {
	Date   string
	Status string
}

func NewDashboardService(dashboard repository.DashboardRepository) DashboardService {
	return DashboardService{dashboard: dashboard}
}

func (s DashboardService) Summary(ctx context.Context, viewValue string) (DashboardSummary, error) {
	view, err := validateDashboardView(viewValue)
	if err != nil {
		return DashboardSummary{}, err
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	year := now.Year()
	yearStart := fmt.Sprintf("%04d-01-01", year)
	totalAssets, err := s.dashboard.SumCurrentHoldings(ctx)
	if err != nil {
		return DashboardSummary{}, err
	}
	beginningAssets, err := s.beginningAssets(ctx, year)
	if err != nil {
		return DashboardSummary{}, err
	}
	externalIn, err := s.dashboard.SumCapitalFlows(ctx, yearStart, today, "external_in")
	if err != nil {
		return DashboardSummary{}, err
	}
	externalOut, err := s.dashboard.SumCapitalFlows(ctx, yearStart, today, "external_out")
	if err != nil {
		return DashboardSummary{}, err
	}
	capitalFlows, err := s.dashboard.ListExternalCapitalFlows(ctx, yearStart, today)
	if err != nil {
		return DashboardSummary{}, err
	}
	settlementService := NewSettlementService(s.dashboard.SettlementRepository())
	balance, balanceErr := settlementService.EquityBalanceWithEndingAssets(ctx, today, totalAssets)
	book := "0.0000"
	if balanceErr == nil {
		book = balance.MyEquityBookAmount
	} else {
		book, err = s.dashboard.SumEquityBalance(ctx, today)
		if err != nil {
			return DashboardSummary{}, err
		}
	}
	storedSettlement, storedSettlementErr := s.dashboard.LatestSettlementTrial(ctx, year)
	var storedSettlementPtr *settlementdomain.AnnualSettlement
	if storedSettlementErr == nil {
		storedSettlementPtr = &storedSettlement
	}
	var computedTrialPtr *SettlementTrialView
	if storedSettlementPtr == nil || storedSettlementPtr.Status == "trial" {
		if computed, computedErr := settlementService.TrialWithEndingAssets(ctx, year, today, totalAssets); computedErr == nil {
			computedTrialPtr = &computed
		}
	}
	latestSettlement := dashboardSettlementCandidate(storedSettlementPtr, computedTrialPtr)
	flows := make([]settlementFlow, 0, len(capitalFlows))
	for _, item := range capitalFlows {
		flows = append(flows, settlementFlow{FlowType: item.FlowType, FlowDate: item.FlowDate, Amount: item.Amount})
	}
	weightedPrincipal, weightedErr := calculateWeightedPrincipalToDate(year, today, beginningAssets, flows)
	if weightedErr != nil {
		return DashboardSummary{}, weightedErr
	}
	ytdProfit, ytdReturnRate, ytdDataComplete := calculateYTDPerformance(totalAssets, beginningAssets, externalIn, externalOut, weightedPrincipal)
	equity := estimateDashboardEquity(book, latestSettlement)
	if balanceErr == nil && latestSettlement == nil {
		equity.EstimatedAmount = balance.MyEquityEstimatedAmount
	}
	if balanceErr == nil && latestSettlement != nil && latestSettlement.Status == "trial" {
		equity.EstimatedAmount = balance.MyEquityEstimatedAmount
	}
	familyTrustAmount := mustDecimal(defaultString(totalAssets, "0")).Sub(mustDecimal(equity.EstimatedAmount))
	warnings := make([]string, 0)
	if familyTrustAmount.IsNegative() {
		warnings = append(warnings, "我的权益资金大于总资产，请检查权益账本或快照数据")
	}
	latest := s.latestDataSignal(ctx)
	summary := DashboardSummary{
		View: view, TotalAssets: mustDecimal(defaultString(totalAssets, "0")).StringFixed(4),
		YTDProfit: ytdProfit, YTDReturnRate: ytdReturnRate, YTDDataComplete: ytdDataComplete,
		MyEquityBookAmount:       equity.BookAmount,
		MyEquityEstimatedAmount:  equity.EstimatedAmount,
		FamilyTrustAmount:        familyTrustAmount.StringFixed(4),
		EstimatedManagementShare: equity.EstimatedManagementShare,
		DistanceToShareThreshold: equity.DistanceToThreshold,
		LatestDataTime:           latest.Date,
		LatestSnapshotStatus:     latest.Status,
		Warnings:                 warnings,
	}
	if view == "my" {
		initial, err := s.dashboard.InitialEquity(ctx, 2026)
		if err != nil {
			return DashboardSummary{}, err
		}
		myIn, err := s.dashboard.SumMyCapitalFlows(ctx, yearStart, today, "external_in")
		if err != nil {
			return DashboardSummary{}, err
		}
		myOut, err := s.dashboard.SumMyCapitalFlows(ctx, yearStart, today, "external_out")
		if err != nil {
			return DashboardSummary{}, err
		}
		ratio, _ := calculateTargetDeviation(equity.EstimatedAmount, totalAssets, "0")
		summary.MyInitialEquity = mustDecimal(defaultString(initial, "0")).StringFixed(4)
		summary.MyYTDContribution = mustDecimal(defaultString(myIn, "0")).StringFixed(4)
		summary.MyYTDWithdrawal = mustDecimal(defaultString(myOut, "0")).StringFixed(4)
		summary.MyEstimatedProfit = equity.MyEstimatedProfit
		summary.MyEquityRatio = ratio
	}
	return summary, nil
}

func (s DashboardService) Timeseries(ctx context.Context, metric string, periodValue string, onlyConfirmed bool) (ListResult[DashboardSeriesItem], error) {
	period, err := validateDashboardPeriod(periodValue)
	if err != nil {
		return ListResult[DashboardSeriesItem]{}, err
	}
	startDate, hasStartDate := dashboardPeriodStartDate(period, time.Now())
	periodStartAssets := ""
	periodStartComplete := false
	if metric == "investment_profit" && hasStartDate {
		periodStartAssets, periodStartComplete, err = s.dashboardPeriodStartingAssets(ctx, period, startDate)
		if err != nil {
			return ListResult[DashboardSeriesItem]{}, err
		}
	}
	items, err := s.dashboard.ListSnapshots(ctx, onlyConfirmed)
	if err != nil {
		return ListResult[DashboardSeriesItem]{}, err
	}
	items = dedupeDashboardSeriesSnapshots(items)
	result := make([]DashboardSeriesItem, 0, len(items))
	for _, item := range items {
		if hasStartDate && item.SnapshotDate < startDate {
			continue
		}
		value := item.TotalAssets
		dataComplete := true
		startAssets := ""
		returnRate := ""
		switch metric {
		case "", "total_assets":
			value = item.TotalAssets
		case "my_equity":
			value = item.MyEquityEstimatedAmount
		case "family_trust":
			value = item.FamilyTrustAmount
		case "investment_profit":
			if hasStartDate {
				externalIn, err := s.dashboard.SumCapitalFlows(ctx, startDate, item.SnapshotDate, "external_in")
				if err != nil {
					return ListResult[DashboardSeriesItem]{}, err
				}
				externalOut, err := s.dashboard.SumCapitalFlows(ctx, startDate, item.SnapshotDate, "external_out")
				if err != nil {
					return ListResult[DashboardSeriesItem]{}, err
				}
				value, dataComplete = calculateInvestmentProfitAtSnapshot(item.TotalAssets, periodStartAssets, externalIn, externalOut)
				dataComplete = dataComplete && periodStartComplete
				startAssets = periodStartAssets
				returnRate = calculateDashboardReturnRate(value, periodStartAssets)
			} else {
				snapshotYear, parseErr := snapshotYear(item.SnapshotDate)
				if parseErr != nil {
					return ListResult[DashboardSeriesItem]{}, apierrors.New("SNAPSHOT_DATE_INVALID", "快照日期非法")
				}
				yearStart := fmt.Sprintf("%04d-01-01", snapshotYear)
				beginning, err := s.beginningAssets(ctx, snapshotYear)
				if err != nil {
					return ListResult[DashboardSeriesItem]{}, err
				}
				externalIn, err := s.dashboard.SumCapitalFlows(ctx, yearStart, item.SnapshotDate, "external_in")
				if err != nil {
					return ListResult[DashboardSeriesItem]{}, err
				}
				externalOut, err := s.dashboard.SumCapitalFlows(ctx, yearStart, item.SnapshotDate, "external_out")
				if err != nil {
					return ListResult[DashboardSeriesItem]{}, err
				}
				value, dataComplete = calculateInvestmentProfitAtSnapshot(item.TotalAssets, beginning, externalIn, externalOut)
				startAssets = beginning
				returnRate = calculateDashboardReturnRate(value, beginning)
			}
		default:
			return ListResult[DashboardSeriesItem]{}, apierrors.New("DASHBOARD_METRIC_INVALID", "看板曲线指标非法")
		}
		result = append(result, DashboardSeriesItem{
			SnapshotID: item.ID, SnapshotDate: item.SnapshotDate, Status: item.Status, Value: mustDecimal(defaultString(value, "0")).StringFixed(4), DataComplete: dataComplete,
			PeriodStartAssets: startAssets, ReturnRate: returnRate,
			BookAmount: item.MyEquityBookAmount, EstimatedAmount: item.MyEquityEstimatedAmount,
			MyEquityBookAmount: item.MyEquityBookAmount, MyEquityEstimatedAmount: item.MyEquityEstimatedAmount,
		})
	}
	return listResult(result), nil
}

func dedupeDashboardSeriesSnapshots(items []snapshotdomain.Snapshot) []snapshotdomain.Snapshot {
	if len(items) <= 1 {
		return items
	}
	byDate := make(map[string]snapshotdomain.Snapshot, len(items))
	dates := make([]string, 0, len(items))
	for _, item := range items {
		current, ok := byDate[item.SnapshotDate]
		if !ok {
			byDate[item.SnapshotDate] = item
			dates = append(dates, item.SnapshotDate)
			continue
		}
		if betterDashboardSeriesSnapshot(item, current) {
			byDate[item.SnapshotDate] = item
		}
	}
	result := make([]snapshotdomain.Snapshot, 0, len(dates))
	for _, date := range dates {
		result = append(result, byDate[date])
	}
	return result
}

func betterDashboardSeriesSnapshot(candidate snapshotdomain.Snapshot, current snapshotdomain.Snapshot) bool {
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
	return candidate.ID > current.ID
}

func dashboardSeriesSnapshotTypePriority(snapshotType string) int {
	switch snapshotType {
	case "year_end":
		return 1
	case "month_end":
		return 2
	case "weekly":
		return 3
	case "manual":
		return 4
	default:
		return 5
	}
}

func (s DashboardService) Allocation(ctx context.Context, dimension string, snapshotID uint64) (ListResult[DashboardAllocationItem], error) {
	if dimension == "" {
		dimension = "asset_class"
	}
	if !validAllocationDimension(dimension) {
		return ListResult[DashboardAllocationItem]{}, apierrors.New("DASHBOARD_DIMENSION_INVALID", "资产占比维度非法")
	}
	var rows []repository.DashboardAllocationRow
	var totalAssets string
	var err error
	if snapshotID > 0 {
		snapshot, err := s.dashboard.GetSnapshot(ctx, snapshotID)
		if err != nil {
			return ListResult[DashboardAllocationItem]{}, mapRepositoryError(err, "SNAPSHOT_NOT_FOUND", "快照不存在")
		}
		totalAssets = snapshot.TotalAssets
		rows, err = s.dashboard.SnapshotAllocation(ctx, snapshotID, dimension)
	} else {
		totalAssets, err = s.dashboard.SumCurrentHoldings(ctx)
		if err != nil {
			return ListResult[DashboardAllocationItem]{}, err
		}
		rows, err = s.dashboard.CurrentAllocation(ctx, dimension)
	}
	if err != nil {
		return ListResult[DashboardAllocationItem]{}, err
	}
	result := make([]DashboardAllocationItem, 0, len(rows))
	for _, row := range rows {
		weight, _ := calculateTargetDeviation(row.MarketValue, totalAssets, "0")
		name := row.Name
		if strings.TrimSpace(name) == "" {
			name = "未分类"
		}
		result = append(result, DashboardAllocationItem{Key: row.Key, Name: name, MarketValue: mustDecimal(defaultString(row.MarketValue, "0")).StringFixed(4), CurrentWeight: weight})
	}
	return listResult(result), nil
}

func (s DashboardService) TopHoldings(ctx context.Context, limit int) (ListResult[DashboardTopHoldingItem], error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	totalAssets, err := s.dashboard.SumCurrentHoldings(ctx)
	if err != nil {
		return ListResult[DashboardTopHoldingItem]{}, err
	}
	items, err := s.dashboard.ListCurrentHoldings(ctx, limit)
	if err != nil {
		return ListResult[DashboardTopHoldingItem]{}, err
	}
	result := make([]DashboardTopHoldingItem, 0, len(items))
	for _, item := range items {
		weight, _ := calculateTargetDeviation(item.MarketValue, totalAssets, "0")
		result = append(result, DashboardTopHoldingItem{
			HoldingID: item.HoldingID, AccountID: item.AccountID, AccountName: item.AccountName,
			AssetID: item.AssetID, AssetName: item.AssetName, AssetCode: item.AssetCode,
			AssetClass: item.AssetClass, SubType: item.SubType, MarketValue: mustDecimal(defaultString(item.MarketValue, "0")).StringFixed(4),
			CurrentWeight: weight,
		})
	}
	return listResult(result), nil
}

func (s DashboardService) ListTargets(ctx context.Context) (ListResult[TargetView], error) {
	targets, err := s.dashboard.ListTargets(ctx)
	if err != nil {
		return ListResult[TargetView]{}, err
	}
	holdings, err := s.dashboard.ListCurrentHoldings(ctx, 0)
	if err != nil {
		return ListResult[TargetView]{}, err
	}
	totalAssets, err := s.dashboard.SumCurrentHoldings(ctx)
	if err != nil {
		return ListResult[TargetView]{}, err
	}
	result := make([]TargetView, 0, len(targets))
	for _, item := range targets {
		amount := decimal.Zero
		for _, holdingItem := range holdings {
			if item.TargetType == "asset_class" && holdingItem.AssetClass == item.AssetClass {
				amount = amount.Add(mustDecimal(defaultString(holdingItem.MarketValue, "0")))
			}
			if item.TargetType == "asset" && item.AssetID != nil && holdingItem.AssetID == *item.AssetID {
				amount = amount.Add(mustDecimal(defaultString(holdingItem.MarketValue, "0")))
			}
		}
		current, deviation := calculateTargetDeviation(amount.StringFixed(4), totalAssets, item.TargetWeight)
		result = append(result, TargetView{TargetAllocation: item, CurrentWeight: current, Deviation: deviation})
	}
	list := listResult(result)
	list.Warnings = buildTargetWarnings(result)
	return list, nil
}

func (s DashboardService) CreateTarget(ctx context.Context, input TargetInput) (dashboarddomain.TargetAllocation, error) {
	normalized, err := validateTargetInput(input)
	if err != nil {
		return dashboarddomain.TargetAllocation{}, err
	}
	var result dashboarddomain.TargetAllocation
	err = s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		item := dashboarddomain.TargetAllocation{
			TargetType: normalized.TargetType, AssetClass: normalized.AssetClass, AssetID: normalized.AssetID,
			TargetWeight: normalized.TargetWeight, Enabled: true, Remark: normalized.Remark,
		}
		count, err := tx.CountDuplicateEnabledTarget(ctx, item)
		if err != nil {
			return err
		}
		if count > 0 {
			return apierrors.New("TARGET_DUPLICATED", "同一目标已存在")
		}
		if err := tx.CreateTarget(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if err := writeDashboardAudit(ctx, tx, "target_allocation", item.ID, "target_created", nil, item, item.Remark); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s DashboardService) UpdateTarget(ctx context.Context, id uint64, input TargetInput) (dashboarddomain.TargetAllocation, error) {
	normalized, err := validateTargetInput(input)
	if err != nil {
		return dashboarddomain.TargetAllocation{}, err
	}
	var result dashboarddomain.TargetAllocation
	err = s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		item, err := tx.GetTargetForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "TARGET_NOT_FOUND", "目标配置不存在")
		}
		before := item
		item.TargetType = normalized.TargetType
		item.AssetClass = normalized.AssetClass
		item.AssetID = normalized.AssetID
		item.TargetWeight = normalized.TargetWeight
		item.Remark = normalized.Remark
		if item.Enabled {
			count, err := tx.CountDuplicateEnabledTarget(ctx, item)
			if err != nil {
				return err
			}
			if count > 0 {
				return apierrors.New("TARGET_DUPLICATED", "同一目标已存在")
			}
		}
		if err := tx.SaveTarget(ctx, &item); err != nil {
			return err
		}
		if err := writeDashboardAudit(ctx, tx, "target_allocation", item.ID, "target_updated", before, item, item.Remark); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s DashboardService) SetTargetEnabled(ctx context.Context, id uint64, enabled bool) (dashboarddomain.TargetAllocation, error) {
	var result dashboarddomain.TargetAllocation
	err := s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		item, err := tx.GetTargetForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "TARGET_NOT_FOUND", "目标配置不存在")
		}
		before := item
		item.Enabled = enabled
		if enabled {
			count, err := tx.CountDuplicateEnabledTarget(ctx, item)
			if err != nil {
				return err
			}
			if count > 0 {
				return apierrors.New("TARGET_DUPLICATED", "同一目标已存在")
			}
		}
		if err := tx.SaveTarget(ctx, &item); err != nil {
			return err
		}
		action := "target_disabled"
		if enabled {
			action = "target_enabled"
		}
		if err := writeDashboardAudit(ctx, tx, "target_allocation", item.ID, action, before, item, item.Remark); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s DashboardService) TenYearGoal(ctx context.Context) (TenYearGoalView, error) {
	startAssets, err := s.beginningAssets(ctx, 2026)
	if err != nil {
		return TenYearGoalView{}, err
	}
	currentAssets, err := s.dashboard.SumCurrentHoldings(ctx)
	if err != nil {
		return TenYearGoalView{}, err
	}
	today := time.Now().Format("2006-01-02")
	externalIn, err := s.dashboard.SumCapitalFlows(ctx, "2026-01-01", today, "external_in")
	if err != nil {
		return TenYearGoalView{}, err
	}
	externalOut, err := s.dashboard.SumCapitalFlows(ctx, "2026-01-01", today, "external_out")
	if err != nil {
		return TenYearGoalView{}, err
	}
	cumulativeProfit := calculatePeriodProfit(currentAssets, startAssets, externalIn, externalOut)
	if !mustDecimal(defaultString(startAssets, "0")).IsPositive() {
		return TenYearGoalView{}, apierrors.New("GOAL_START_ASSET_MISSING", "缺少 10 年目标起始资产")
	}
	return calculateTenYearDoubleGoal(startAssets, currentAssets, cumulativeProfit), nil
}

func (s DashboardService) MonthlyReview(ctx context.Context, period string) (MonthlyReviewView, error) {
	if err := validateReviewPeriod(period); err != nil {
		return MonthlyReviewView{}, err
	}
	startDate, endDate := monthRange(period)
	startPick, endPick, err := s.monthSnapshotPicks(ctx, startDate, endDate)
	if err != nil {
		return MonthlyReviewView{}, err
	}
	monthStartAssets := startPick.assets
	monthEndAssets := endPick.assets
	dataComplete := startPick.complete && endPick.complete
	externalIn, err := s.dashboard.SumCapitalFlows(ctx, startDate, endDate, "external_in")
	if err != nil {
		return MonthlyReviewView{}, err
	}
	externalOut, err := s.dashboard.SumCapitalFlows(ctx, startDate, endDate, "external_out")
	if err != nil {
		return MonthlyReviewView{}, err
	}
	transactions, err := s.dashboard.ListReviewTransactions(ctx, startDate, endDate)
	if err != nil {
		return MonthlyReviewView{}, err
	}
	transactions = normalizeReviewTransactions(transactions)
	monthlyDividend, monthlyInterest := summarizeReviewIncome(transactions)
	pending := 0
	for _, item := range transactions {
		if item.ReviewStatus == "pending" {
			pending++
		}
	}
	corrections, err := s.dashboard.ListReviewCorrections(ctx, startDate, endDate)
	if err != nil {
		return MonthlyReviewView{}, err
	}
	allocationChanges, err := s.monthAllocationChanges(ctx, startPick, endPick)
	if err != nil {
		return MonthlyReviewView{}, err
	}
	var notePtr *dashboarddomain.ReviewNote
	note, err := s.dashboard.GetMonthlyReviewNote(ctx, period)
	if err == nil {
		notePtr = &note
	} else if !repository.IsNotFound(err) {
		return MonthlyReviewView{}, err
	}
	return MonthlyReviewView{
		Period: period, MonthStartAssets: monthStartAssets, MonthEndAssets: monthEndAssets,
		MonthlyProfit:     calculateMonthlyProfit(monthStartAssets, monthEndAssets, externalIn, externalOut, dataComplete),
		MonthlyExternalIn: externalIn, MonthlyExternalOut: externalOut,
		MonthlyDividend: monthlyDividend, MonthlyInterest: monthlyInterest,
		Transactions: transactions, PendingTransactions: pending,
		AllocationChanges: allocationChanges,
		Corrections:       corrections, CorrectionCount: len(corrections),
		Note: notePtr, DataComplete: dataComplete,
	}, nil
}

func (s DashboardService) SaveMonthlyReview(ctx context.Context, period string, input MonthlyReviewInput) (dashboarddomain.ReviewNote, error) {
	if err := validateReviewPeriod(period); err != nil {
		return dashboarddomain.ReviewNote{}, err
	}
	var result dashboarddomain.ReviewNote
	err := s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		item, err := tx.GetMonthlyReviewNote(ctx, period)
		if repository.IsNotFound(err) {
			item = dashboarddomain.ReviewNote{ReviewType: "monthly", Period: period, Status: "saved"}
		} else if err != nil {
			return err
		}
		before := item
		item.Content = input.Content
		item.Status = "saved"
		if err := tx.SaveReviewNote(ctx, &item); err != nil {
			return err
		}
		if err := writeDashboardAudit(ctx, tx, "review_note", item.ID, "monthly_review_saved", before, item, period); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s DashboardService) ReviewTransaction(ctx context.Context, transactionID uint64, input TransactionReviewInput) (dashboarddomain.ReviewNote, error) {
	status := strings.TrimSpace(input.ReviewStatus)
	if status != "pending" && status != "reviewed" {
		return dashboarddomain.ReviewNote{}, apierrors.New("REVIEW_STATUS_INVALID", "交易复盘状态非法")
	}
	var result dashboarddomain.ReviewNote
	err := s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		txItem, err := tx.GetTransactionForUpdate(ctx, transactionID)
		if err != nil {
			return mapRepositoryError(err, "REVIEW_TRANSACTION_NOT_FOUND", "交易不存在")
		}
		if txItem.Status != "normal" {
			return apierrors.New("REVIEW_TRANSACTION_NOT_REVIEWABLE", "已作废交易不能复盘")
		}
		before := txItem
		txItem.ReviewStatus = status
		if err := tx.SaveTransaction(ctx, &txItem); err != nil {
			return err
		}
		note, err := tx.GetTransactionReviewNote(ctx, transactionID)
		if repository.IsNotFound(err) {
			note = dashboarddomain.ReviewNote{ReviewType: "transaction", RelatedTransactionID: &transactionID, Status: "saved"}
		} else if err != nil {
			return err
		}
		note.Content = input.ReviewNote
		note.Status = "saved"
		if err := tx.SaveReviewNote(ctx, &note); err != nil {
			return err
		}
		if err := writeDashboardAudit(ctx, tx, "transaction", transactionID, "transaction_reviewed", before, txItem, input.ReviewNote); err != nil {
			return err
		}
		result = note
		return nil
	})
	return result, err
}

func (s DashboardService) Preferences(ctx context.Context) (DashboardPreferencesView, error) {
	item, err := s.dashboard.GetPreference(ctx, "dashboard.view")
	if repository.IsNotFound(err) {
		return buildDashboardPreferences(""), nil
	}
	if err != nil {
		return DashboardPreferencesView{}, err
	}
	return buildDashboardPreferences(item.PrefValue), nil
}

func (s DashboardService) SavePreferences(ctx context.Context, input DashboardPreferencesInput) (DashboardPreferencesView, error) {
	view, err := validateDashboardView(input.View)
	if err != nil {
		return DashboardPreferencesView{}, err
	}
	result := buildDashboardPreferences(view)
	err = s.dashboard.Transaction(ctx, func(tx repository.DashboardRepository) error {
		item, err := tx.GetPreference(ctx, "dashboard.view")
		if repository.IsNotFound(err) {
			item = dashboarddomain.UserPreference{PrefKey: "dashboard.view"}
		} else if err != nil {
			return err
		}
		item.PrefValue = result.View
		if err := tx.SavePreference(ctx, &item); err != nil {
			return err
		}
		return writeDashboardAudit(ctx, tx, "user_preference", item.ID, "dashboard_preference_saved", nil, item, result.View)
	})
	return result, err
}

func calculatePeriodProfit(endAssets string, startAssets string, externalIn string, externalOut string) string {
	return mustDecimal(defaultString(endAssets, "0")).
		Sub(mustDecimal(defaultString(startAssets, "0"))).
		Sub(mustDecimal(defaultString(externalIn, "0"))).
		Add(mustDecimal(defaultString(externalOut, "0"))).StringFixed(4)
}

func calculateYTDPerformance(totalAssets string, beginningAssets string, externalIn string, externalOut string, weightedPrincipal string) (string, *string, bool) {
	if !mustDecimal(defaultString(beginningAssets, "0")).IsPositive() {
		return "0.0000", nil, false
	}
	profit := calculatePeriodProfit(totalAssets, beginningAssets, externalIn, externalOut)
	return profit, calculateReturnRate(profit, weightedPrincipal), true
}

func calculateWeightedPrincipalToDate(year int, periodEnd string, beginningAssets string, flows []settlementFlow) (string, error) {
	end, err := time.Parse("2006-01-02", periodEnd)
	if err != nil {
		return "", apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	daysElapsed := int(end.Sub(yearStart).Hours()/24) + 1
	if daysElapsed <= 0 {
		return "0.0000", nil
	}
	principal := mustDecimal(defaultString(beginningAssets, "0"))
	periodDays := decimal.NewFromInt(int64(daysElapsed))
	for _, flow := range flows {
		flowDate, err := time.Parse("2006-01-02", flow.FlowDate)
		if err != nil {
			return "", apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
		}
		if flowDate.Before(yearStart) || flowDate.After(end) {
			continue
		}
		amount, err := decimal.NewFromString(flow.Amount)
		if err != nil {
			return "", apierrors.New("SETTLEMENT_AMOUNT_INVALID", "资金流水金额格式错误")
		}
		daysHeld := int(end.Sub(flowDate).Hours()/24) + 1
		weightedAmount := amount.Mul(decimal.NewFromInt(int64(daysHeld))).Div(periodDays)
		switch flow.FlowType {
		case "external_in":
			principal = principal.Add(weightedAmount)
		case "external_out":
			principal = principal.Sub(weightedAmount)
		}
	}
	return principal.StringFixed(4), nil
}

func calculateMonthlyProfit(startAssets string, endAssets string, externalIn string, externalOut string, dataComplete bool) string {
	if !dataComplete {
		return "0.0000"
	}
	return calculatePeriodProfit(endAssets, startAssets, externalIn, externalOut)
}

func calculateInvestmentProfitAtSnapshot(totalAssets string, beginningAssets string, externalIn string, externalOut string) (string, bool) {
	if !mustDecimal(defaultString(beginningAssets, "0")).IsPositive() {
		return "0.0000", false
	}
	return calculatePeriodProfit(totalAssets, beginningAssets, externalIn, externalOut), true
}

func calculateReturnRate(profit string, principal string) *string {
	base := mustDecimal(defaultString(principal, "0"))
	if !base.IsPositive() {
		return nil
	}
	result := mustDecimal(defaultString(profit, "0")).Div(base).StringFixed(8)
	return &result
}

func calculateDashboardReturnRate(profit string, principal string) string {
	result := calculateReturnRate(profit, principal)
	if result == nil {
		return ""
	}
	return *result
}

func estimateDashboardEquity(bookAmount string, settlement *settlementdomain.AnnualSettlement) dashboardEquityEstimate {
	book := mustDecimal(defaultString(bookAmount, "0"))
	result := dashboardEquityEstimate{
		BookAmount:               book.StringFixed(4),
		EstimatedAmount:          book.StringFixed(4),
		EstimatedManagementShare: "0.0000",
		DistanceToThreshold:      "0.0000",
		MyEstimatedProfit:        "0.0000",
	}
	if settlement == nil {
		return result
	}
	result.EstimatedManagementShare = mustDecimal(defaultString(settlement.MyManagementShare, "0")).StringFixed(4)
	result.DistanceToThreshold = mustDecimal(defaultString(settlement.DistanceToThreshold, "0")).StringFixed(4)
	result.MyEstimatedProfit = mustDecimal(defaultString(settlement.MyInvestmentProfit, "0")).StringFixed(4)
	if settlement.Status == "trial" {
		result.EstimatedAmount = book.
			Add(mustDecimal(result.MyEstimatedProfit)).
			Add(mustDecimal(result.EstimatedManagementShare)).StringFixed(4)
	}
	return result
}

func dashboardSettlementCandidate(stored *settlementdomain.AnnualSettlement, computed *SettlementTrialView) *settlementdomain.AnnualSettlement {
	if stored != nil && stored.Status != "trial" {
		return stored
	}
	if computed != nil {
		item := settlementdomain.AnnualSettlement{
			Year:                    computed.Year,
			Status:                  "trial",
			BaseReturnRate:          computed.BaseReturnRate,
			ShareRatio:              computed.ShareRatio,
			BeginningSnapshotID:     computed.BeginningSnapshotID,
			EndingSnapshotID:        computed.EndingSnapshotID,
			BeginningTotalAssets:    computed.BeginningTotalAssets,
			EndingTotalAssets:       computed.EndingTotalAssets,
			ExternalInSum:           computed.ExternalInSum,
			ExternalOutSum:          computed.ExternalOutSum,
			WeightedPrincipal:       computed.WeightedPrincipal,
			AnnualProfit:            computed.AnnualProfit,
			AnnualReturnRate:        computed.AnnualReturnRate,
			MyWeightedPrincipal:     computed.MyWeightedPrincipal,
			MyInvestmentProfit:      computed.MyInvestmentProfit,
			FamilyWeightedPrincipal: computed.FamilyWeightedPrincipal,
			FamilyProfit:            computed.FamilyProfit,
			FamilyBaseProfit:        computed.FamilyBaseProfit,
			ExcessProfit:            computed.ExcessProfit,
			MyManagementShare:       computed.MyManagementShare,
			DistanceToThreshold:     computed.DistanceToThreshold,
		}
		return &item
	}
	return nil
}

func pickLatestDataSignal(signals dashboardDataSignals) dashboardDataSignal {
	if signals.ConfirmedSnapshotDate != "" {
		return dashboardDataSignal{Date: signals.ConfirmedSnapshotDate, Status: "confirmed"}
	}
	if signals.EstimatedSnapshotDate != "" {
		return dashboardDataSignal{Date: signals.EstimatedSnapshotDate, Status: "estimated"}
	}
	if signals.CorrectionDate != "" {
		return dashboardDataSignal{Date: signals.CorrectionDate, Status: "correction"}
	}
	if signals.CapitalFlowDate != "" {
		return dashboardDataSignal{Date: signals.CapitalFlowDate, Status: "capital_flow"}
	}
	if signals.TransactionDate != "" {
		return dashboardDataSignal{Date: signals.TransactionDate, Status: "transaction"}
	}
	return dashboardDataSignal{}
}

func (s DashboardService) latestDataSignal(ctx context.Context) dashboardDataSignal {
	signals := dashboardDataSignals{}
	if item, err := s.dashboard.LatestSnapshotByStatus(ctx, "confirmed"); err == nil {
		signals.ConfirmedSnapshotDate = item.SnapshotDate
	}
	if item, err := s.dashboard.LatestSnapshotByStatus(ctx, "estimated"); err == nil {
		signals.EstimatedSnapshotDate = item.SnapshotDate
	}
	if item, err := s.dashboard.LatestCorrection(ctx); err == nil {
		signals.CorrectionDate = item.CorrectionDate
	}
	if item, err := s.dashboard.LatestCapitalFlow(ctx); err == nil {
		signals.CapitalFlowDate = item.FlowDate
	}
	if item, err := s.dashboard.LatestTransaction(ctx); err == nil {
		signals.TransactionDate = item.TxDate
	}
	return pickLatestDataSignal(signals)
}

func buildDashboardPreferences(viewValue string) DashboardPreferencesView {
	view, err := validateDashboardView(viewValue)
	if err != nil {
		view = "family"
	}
	return DashboardPreferencesView{View: view}
}

func calculateTargetDeviation(amount string, totalAssets string, targetWeight string) (string, string) {
	total := mustDecimal(defaultString(totalAssets, "0"))
	if !total.IsPositive() {
		return "0.000000", mustDecimal(defaultString(targetWeight, "0")).Neg().StringFixed(6)
	}
	current := mustDecimal(defaultString(amount, "0")).Div(total)
	deviation := current.Sub(mustDecimal(defaultString(targetWeight, "0")))
	return current.StringFixed(6), deviation.StringFixed(6)
}

func calculateTenYearDoubleGoal(startAssets string, currentAssets string, cumulativeInvestmentProfit string) TenYearGoalView {
	start := mustDecimal(defaultString(startAssets, "0"))
	current := mustDecimal(defaultString(currentAssets, "0"))
	profit := mustDecimal(defaultString(cumulativeInvestmentProfit, "0"))
	targetMultiple := decimal.NewFromInt(2)
	targetAssets := start.Mul(targetMultiple)
	investmentGrowth := start.Add(profit)
	actualProgress := decimal.Zero
	investmentProgress := decimal.Zero
	if targetAssets.IsPositive() {
		actualProgress = current.Div(targetAssets)
		investmentProgress = investmentGrowth.Div(targetAssets)
	}
	return TenYearGoalView{
		StartYear: 2026, Years: 10, TargetMultiple: "2.000000",
		TargetAnnualReturn: decimal.NewFromFloat(math.Pow(2, 0.1) - 1).StringFixed(8),
		StartAssets:        start.StringFixed(4), TargetAssets: targetAssets.StringFixed(4),
		CurrentAssets: current.StringFixed(4), InvestmentGrowth: investmentGrowth.StringFixed(4),
		ActualProgress: actualProgress.StringFixed(6), InvestmentProgress: investmentProgress.StringFixed(6),
	}
}

func validateDashboardView(value string) (string, error) {
	view := strings.TrimSpace(value)
	if view == "" {
		return "family", nil
	}
	if view != "family" && view != "my" {
		return "", apierrors.New("DASHBOARD_VIEW_INVALID", "首页视角非法")
	}
	return view, nil
}

func validateReviewPeriod(period string) error {
	if _, err := time.Parse("2006-01", strings.TrimSpace(period)); err != nil {
		return apierrors.New("REVIEW_PERIOD_INVALID", "复盘月份格式必须为 YYYY-MM")
	}
	return nil
}

func validateDashboardPeriod(value string) (string, error) {
	period := strings.TrimSpace(value)
	if period == "" {
		return "ytd", nil
	}
	switch period {
	case "week", "month", "quarter", "year", "ytd", "1y", "all":
		return period, nil
	default:
		return "", apierrors.New("DASHBOARD_PERIOD_INVALID", "看板周期非法")
	}
}

func validateTargetInput(input TargetInput) (normalizedTargetInput, error) {
	targetType := strings.TrimSpace(input.TargetType)
	weight, err := decimal.NewFromString(strings.TrimSpace(input.TargetWeight))
	if err != nil || weight.IsNegative() || weight.GreaterThan(decimal.NewFromInt(1)) {
		return normalizedTargetInput{}, apierrors.New("TARGET_WEIGHT_INVALID", "目标仓位必须在 0 到 1 之间")
	}
	normalized := normalizedTargetInput{
		TargetType: targetType, AssetClass: strings.TrimSpace(input.AssetClass), AssetID: input.AssetID,
		TargetWeight: weight.StringFixed(6), Remark: input.Remark,
	}
	switch targetType {
	case "asset_class":
		if normalized.AssetClass == "" {
			return normalizedTargetInput{}, apierrors.New("TARGET_TYPE_INVALID", "资产大类目标必须填写资产大类")
		}
		normalized.AssetID = nil
	case "asset":
		if normalized.AssetID == nil || *normalized.AssetID == 0 {
			return normalizedTargetInput{}, apierrors.New("TARGET_TYPE_INVALID", "标的目标必须选择标的")
		}
	default:
		return normalizedTargetInput{}, apierrors.New("TARGET_TYPE_INVALID", "目标类型非法")
	}
	return normalized, nil
}

func buildTargetWarnings(items []TargetView) []string {
	total := decimal.Zero
	for _, item := range items {
		if !item.Enabled || item.TargetType != "asset_class" {
			continue
		}
		total = total.Add(mustDecimal(defaultString(item.TargetWeight, "0")))
	}
	if total.IsZero() || total.Equal(decimal.NewFromInt(1)) {
		return nil
	}
	return []string{"启用目标仓位合计不等于 100%，请确认这是有意保留的配置"}
}

func (s DashboardService) beginningAssets(ctx context.Context, year int) (string, error) {
	snapshot, err := s.dashboard.GetBeginningSnapshot(ctx, year)
	if err == nil {
		return mustDecimal(defaultString(snapshot.TotalAssets, "0")).StringFixed(4), nil
	}
	if err != nil && !repository.IsNotFound(err) {
		return "", err
	}
	if year == 2026 {
		amount, err := s.dashboard.SumSetupBeginningPrincipal(ctx, year)
		if err != nil {
			return "", err
		}
		return mustDecimal(defaultString(amount, "0")).StringFixed(4), nil
	}
	return "0.0000", nil
}

func (s DashboardService) dashboardPeriodStartingAssets(ctx context.Context, period string, startDate string) (string, bool, error) {
	if period == "year" || period == "ytd" {
		year, err := snapshotYear(startDate)
		if err != nil {
			return "", false, apierrors.New("DATE_INVALID", "周期开始日期非法")
		}
		assets, err := s.beginningAssets(ctx, year)
		if err != nil {
			return "", false, err
		}
		return assets, mustDecimal(defaultString(assets, "0")).IsPositive(), nil
	}

	items, err := s.dashboard.ListSnapshots(ctx, false)
	if err != nil {
		return "", false, err
	}
	boundaryDate, err := previousDate(startDate)
	if err != nil {
		return "", false, err
	}
	pick := pickMonthlyBoundarySnapshot(items, boundaryDate, boundaryDate)
	complete := pick.complete && mustDecimal(defaultString(pick.assets, "0")).IsPositive()
	return pick.assets, complete, nil
}

func (s DashboardService) monthAssets(ctx context.Context, startDate string, endDate string) (string, string, bool, error) {
	startPick, endPick, err := s.monthSnapshotPicks(ctx, startDate, endDate)
	if err != nil {
		return "", "", false, err
	}
	return startPick.assets, endPick.assets, startPick.complete && endPick.complete, nil
}

func (s DashboardService) monthSnapshotPicks(ctx context.Context, startDate string, endDate string) (monthlySnapshotPick, monthlySnapshotPick, error) {
	items, err := s.dashboard.ListSnapshots(ctx, false)
	if err != nil {
		return monthlySnapshotPick{}, monthlySnapshotPick{}, err
	}
	startBoundary, err := previousDate(startDate)
	if err != nil {
		return monthlySnapshotPick{}, monthlySnapshotPick{}, err
	}
	startPick := pickMonthlyBoundarySnapshot(items, startBoundary, startDate)
	endPick := pickMonthlyBoundarySnapshot(items, endDate, endDate)
	return startPick, endPick, nil
}

type monthlySnapshotPick struct {
	snapshotID uint64
	assets     string
	complete   bool
}

func pickMonthlyBoundarySnapshot(items []snapshotdomain.Snapshot, boundaryDate string, fallbackDate string) monthlySnapshotPick {
	var exact *snapshotdomain.Snapshot
	var fallback *snapshotdomain.Snapshot
	for index := range items {
		item := items[index]
		if item.SnapshotDate > fallbackDate {
			continue
		}
		if item.SnapshotDate == boundaryDate && isMonthlyBoundarySnapshot(item) {
			if exact == nil || betterMonthlySnapshot(item, *exact) {
				candidate := item
				exact = &candidate
			}
		}
		if fallback == nil || item.SnapshotDate > fallback.SnapshotDate ||
			(item.SnapshotDate == fallback.SnapshotDate && betterMonthlySnapshot(item, *fallback)) {
			candidate := item
			fallback = &candidate
		}
	}
	if exact != nil {
		return monthlySnapshotPick{snapshotID: exact.ID, assets: mustDecimal(defaultString(exact.TotalAssets, "0")).StringFixed(4), complete: true}
	}
	if fallback != nil {
		return monthlySnapshotPick{snapshotID: fallback.ID, assets: mustDecimal(defaultString(fallback.TotalAssets, "0")).StringFixed(4), complete: false}
	}
	return monthlySnapshotPick{assets: "0.0000", complete: false}
}

func (s DashboardService) monthAllocationChanges(ctx context.Context, startPick monthlySnapshotPick, endPick monthlySnapshotPick) ([]MonthlyAllocationChange, error) {
	if !startPick.complete || !endPick.complete || startPick.snapshotID == 0 || endPick.snapshotID == 0 {
		return []MonthlyAllocationChange{}, nil
	}
	startRows, err := s.dashboard.SnapshotAllocation(ctx, startPick.snapshotID, "asset_class")
	if err != nil {
		return nil, err
	}
	endRows, err := s.dashboard.SnapshotAllocation(ctx, endPick.snapshotID, "asset_class")
	if err != nil {
		return nil, err
	}
	return buildMonthlyAllocationChanges(startRows, endRows, startPick.assets, endPick.assets), nil
}

type monthlyAllocationAccumulator struct {
	key   string
	name  string
	start decimal.Decimal
	end   decimal.Decimal
}

func buildMonthlyAllocationChanges(startRows []repository.DashboardAllocationRow, endRows []repository.DashboardAllocationRow, startAssets string, endAssets string) []MonthlyAllocationChange {
	byKey := make(map[string]monthlyAllocationAccumulator)
	for _, row := range startRows {
		key := defaultString(row.Key, "unknown")
		item := byKey[key]
		item.key = key
		item.name = defaultString(row.Name, key)
		item.start = item.start.Add(mustDecimal(defaultString(row.MarketValue, "0")))
		byKey[key] = item
	}
	for _, row := range endRows {
		key := defaultString(row.Key, "unknown")
		item := byKey[key]
		item.key = key
		if strings.TrimSpace(item.name) == "" {
			item.name = defaultString(row.Name, key)
		}
		item.end = item.end.Add(mustDecimal(defaultString(row.MarketValue, "0")))
		byKey[key] = item
	}
	startTotal := mustDecimal(defaultString(startAssets, "0"))
	endTotal := mustDecimal(defaultString(endAssets, "0"))
	result := make([]MonthlyAllocationChange, 0, len(byKey))
	for _, item := range byKey {
		startWeight := decimal.Zero
		if startTotal.IsPositive() {
			startWeight = item.start.Div(startTotal)
		}
		endWeight := decimal.Zero
		if endTotal.IsPositive() {
			endWeight = item.end.Div(endTotal)
		}
		result = append(result, MonthlyAllocationChange{
			Key:              item.key,
			Name:             defaultString(item.name, item.key),
			StartMarketValue: item.start.StringFixed(4),
			EndMarketValue:   item.end.StringFixed(4),
			MarketValueDelta: item.end.Sub(item.start).StringFixed(4),
			StartWeight:      startWeight.StringFixed(6),
			EndWeight:        endWeight.StringFixed(6),
			WeightDelta:      endWeight.Sub(startWeight).StringFixed(6),
		})
	}
	sort.SliceStable(result, func(i int, j int) bool {
		left := mustDecimal(result[i].MarketValueDelta).Abs()
		right := mustDecimal(result[j].MarketValueDelta).Abs()
		if !left.Equal(right) {
			return left.GreaterThan(right)
		}
		return result[i].Key < result[j].Key
	})
	return result
}

func isMonthlyBoundarySnapshot(item snapshotdomain.Snapshot) bool {
	return (item.SnapshotType == "month_end" || item.SnapshotType == "year_end") &&
		(item.Status == "confirmed" || item.Status == "estimated")
}

func betterMonthlySnapshot(candidate snapshotdomain.Snapshot, current snapshotdomain.Snapshot) bool {
	candidateStatus := monthlySnapshotStatusPriority(candidate.Status)
	currentStatus := monthlySnapshotStatusPriority(current.Status)
	if candidateStatus != currentStatus {
		return candidateStatus < currentStatus
	}
	candidateType := monthlySnapshotTypePriority(candidate.SnapshotType)
	currentType := monthlySnapshotTypePriority(current.SnapshotType)
	if candidateType != currentType {
		return candidateType < currentType
	}
	return candidate.ID > current.ID
}

func monthlySnapshotStatusPriority(status string) int {
	switch status {
	case "confirmed":
		return 1
	case "estimated":
		return 2
	default:
		return 3
	}
}

func monthlySnapshotTypePriority(snapshotType string) int {
	switch snapshotType {
	case "year_end":
		return 1
	case "month_end":
		return 2
	case "manual":
		return 3
	default:
		return 4
	}
}

func previousDate(value string) (string, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return "", apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	return parsed.AddDate(0, 0, -1).Format("2006-01-02"), nil
}

func validAllocationDimension(value string) bool {
	switch value {
	case "asset_class", "sub_type", "account", "channel", "tag":
		return true
	default:
		return false
	}
}

func monthRange(period string) (string, string) {
	start, _ := time.Parse("2006-01", period)
	end := start.AddDate(0, 1, -1)
	return start.Format("2006-01-02"), end.Format("2006-01-02")
}

func dashboardPeriodStartDate(period string, today time.Time) (string, bool) {
	switch period {
	case "week":
		offset := int(today.Weekday() - time.Monday)
		if offset < 0 {
			offset += 7
		}
		return today.AddDate(0, 0, -offset).Format("2006-01-02"), true
	case "month":
		return time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location()).Format("2006-01-02"), true
	case "quarter":
		quarterStartMonth := time.Month(((int(today.Month())-1)/3)*3 + 1)
		return time.Date(today.Year(), quarterStartMonth, 1, 0, 0, 0, 0, today.Location()).Format("2006-01-02"), true
	case "year":
		return fmt.Sprintf("%04d-01-01", today.Year()), true
	case "ytd":
		return fmt.Sprintf("%04d-01-01", today.Year()), true
	case "1y":
		return today.AddDate(-1, 0, 0).Format("2006-01-02"), true
	default:
		return "", false
	}
}

func snapshotYear(value string) (int, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return 0, err
	}
	return parsed.Year(), nil
}

func writeDashboardAudit(ctx context.Context, tx repository.DashboardRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	item := audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: mustMarshal(before), AfterJSON: mustMarshal(after), Remark: remark,
	}
	return tx.CreateAuditLog(ctx, &item)
}

func normalizeReviewTransactions(items []dashboarddomain.ReviewTransaction) []dashboarddomain.ReviewTransaction {
	for index := range items {
		if len(items[index].TxDate) >= len("2006-01-02") {
			items[index].TxDate = items[index].TxDate[:len("2006-01-02")]
		}
	}
	return items
}

func summarizeReviewIncome(items []dashboarddomain.ReviewTransaction) (string, string) {
	dividend := decimal.Zero
	interest := decimal.Zero
	for _, item := range items {
		amount := mustDecimal(defaultString(item.Amount, "0"))
		switch item.TxType {
		case "dividend":
			dividend = dividend.Add(amount)
		case "interest":
			interest = interest.Add(amount)
		}
	}
	return dividend.StringFixed(4), interest.StringFixed(4)
}
