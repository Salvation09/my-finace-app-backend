package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/equity"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	snapshotdomain "my-finace-app-backend/internal/domain/snapshot"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type SettlementService struct {
	settlements repository.SettlementRepository
}

type EquityBalanceView struct {
	Date                    string  `json:"date"`
	MyEquityBookAmount      string  `json:"my_equity_book_amount"`
	MyEquityEstimatedAmount string  `json:"my_equity_estimated_amount"`
	DataSource              string  `json:"data_source"`
	SnapshotID              *uint64 `json:"snapshot_id,omitempty"`
	SnapshotDate            *string `json:"snapshot_date,omitempty"`
}

type SettlementRuleInput struct {
	BaseReturnRate string `json:"base_return_rate"`
	ShareRatio     string `json:"share_ratio"`
	Enabled        bool   `json:"enabled"`
	Remark         string `json:"remark"`
}

type SettlementTrialView struct {
	Year                    int      `json:"year"`
	Status                  string   `json:"status"`
	BaseReturnRate          string   `json:"base_return_rate"`
	ShareRatio              string   `json:"share_ratio"`
	BeginningSnapshotID     *uint64  `json:"beginning_snapshot_id"`
	EndingSnapshotID        uint64   `json:"ending_snapshot_id"`
	BeginningTotalAssets    string   `json:"beginning_total_assets"`
	EndingTotalAssets       string   `json:"ending_total_assets"`
	ExternalInSum           string   `json:"external_in_sum"`
	ExternalOutSum          string   `json:"external_out_sum"`
	WeightedPrincipal       string   `json:"weighted_principal"`
	AnnualProfit            string   `json:"annual_profit"`
	AnnualReturnRate        *string  `json:"annual_return_rate"`
	MyWeightedPrincipal     string   `json:"my_weighted_principal"`
	MyInvestmentProfit      string   `json:"my_investment_profit"`
	FamilyWeightedPrincipal string   `json:"family_weighted_principal"`
	FamilyProfit            string   `json:"family_profit"`
	FamilyBaseProfit        string   `json:"family_base_profit"`
	ExcessProfit            string   `json:"excess_profit"`
	MyManagementShare       string   `json:"my_management_share"`
	AdjustmentSum           string   `json:"adjustment_sum"`
	FinalEquityChange       string   `json:"final_equity_change"`
	DistanceToThreshold     string   `json:"distance_to_threshold"`
	Warnings                []string `json:"warnings"`
}

type SettlementConfirmInput struct {
	Remark string `json:"remark"`
}

type SettlementAdjustInput struct {
	Amount string `json:"amount"`
	Reason string `json:"reason"`
	Remark string `json:"remark"`
}

type SettlementDetail struct {
	Settlement    *settlementdomain.AnnualSettlement `json:"settlement"`
	Trial         SettlementTrialView                `json:"trial"`
	Rule          settlementdomain.Rule              `json:"rule"`
	EquityEntries []equity.LedgerEntry               `json:"equity_entries"`
	Adjustments   []settlementdomain.Adjustment      `json:"adjustments"`
}

type settlementComputation struct {
	trial               SettlementTrialView
	rule                settlementdomain.Rule
	beginningSnapshotID *uint64
	endingSnapshotID    uint64
	endingSnapshotDate  string
}

type equityEstimateResult struct {
	amount       string
	dataSource   string
	snapshotID   *uint64
	snapshotDate *string
}

func NewSettlementService(settlements repository.SettlementRepository) SettlementService {
	return SettlementService{settlements: settlements}
}

func (s SettlementService) ListEquityLedger(ctx context.Context, filters repository.EquityLedgerFilters) (ListResult[equity.LedgerEntry], error) {
	items, err := s.settlements.ListEquityLedger(ctx, filters)
	if err != nil {
		return ListResult[equity.LedgerEntry]{}, err
	}
	return listResult(items), nil
}

func (s SettlementService) EquityBalance(ctx context.Context, date string) (EquityBalanceView, error) {
	if strings.TrimSpace(date) == "" {
		date = time.Now().Format("2006-01-02")
	}
	parsedDate, err := time.Parse("2006-01-02", date)
	if err != nil {
		return EquityBalanceView{}, apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	amount, err := s.settlements.SumEquityBalance(ctx, date)
	if err != nil {
		return EquityBalanceView{}, err
	}
	bookAmount := mustDecimal(defaultString(amount, "0")).StringFixed(4)
	estimated, err := s.estimatedEquityBalance(ctx, parsedDate, bookAmount)
	if err != nil {
		return EquityBalanceView{}, err
	}
	return EquityBalanceView{
		Date: date, MyEquityBookAmount: bookAmount, MyEquityEstimatedAmount: estimated.amount,
		DataSource: estimated.dataSource, SnapshotID: estimated.snapshotID, SnapshotDate: estimated.snapshotDate,
	}, nil
}

func (s SettlementService) EquityBalanceWithEndingAssets(ctx context.Context, date string, endingTotalAssets string) (EquityBalanceView, error) {
	if strings.TrimSpace(date) == "" {
		date = time.Now().Format("2006-01-02")
	}
	parsedDate, err := time.Parse("2006-01-02", date)
	if err != nil {
		return EquityBalanceView{}, apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	amount, err := s.settlements.SumEquityBalance(ctx, date)
	if err != nil {
		return EquityBalanceView{}, err
	}
	bookAmount := mustDecimal(defaultString(amount, "0")).StringFixed(4)
	estimated, err := s.estimatedEquityBalanceWithEndingAssets(ctx, parsedDate, bookAmount, endingTotalAssets)
	if err != nil {
		return EquityBalanceView{}, err
	}
	snapshotDate := estimated.snapshotDate
	if estimated.dataSource == "provided_ending_assets" {
		snapshotDate = &date
	}
	return EquityBalanceView{
		Date: date, MyEquityBookAmount: bookAmount, MyEquityEstimatedAmount: estimated.amount,
		DataSource: estimated.dataSource, SnapshotID: estimated.snapshotID, SnapshotDate: snapshotDate,
	}, nil
}

func (s SettlementService) ListRules(ctx context.Context) (ListResult[settlementdomain.Rule], error) {
	items, err := s.settlements.ListRules(ctx)
	if err != nil {
		return ListResult[settlementdomain.Rule]{}, err
	}
	return listResult(items), nil
}

func (s SettlementService) UpsertRule(ctx context.Context, year int, input SettlementRuleInput) (settlementdomain.Rule, error) {
	base, share, err := validateSettlementRuleInput(input)
	if err != nil {
		return settlementdomain.Rule{}, err
	}
	var result settlementdomain.Rule
	err = s.settlements.Transaction(ctx, func(tx repository.SettlementRepository) error {
		hasFinalSettlement, err := tx.HasConfirmedSettlementForYear(ctx, year)
		if err != nil {
			return err
		}
		if hasFinalSettlement {
			return apierrors.New("SETTLEMENT_RULE_LOCKED", "该年度已存在确认或调整后的年度分账，不能修改分账规则")
		}
		hasYearEndSnapshot, err := tx.HasConfirmedYearEndSnapshotForYear(ctx, year)
		if err != nil {
			return err
		}
		if hasYearEndSnapshot {
			return apierrors.New("YEAR_END_SNAPSHOT_LOCKED", "该年度年末快照已确认，请先重建或作废年末快照后再修改分账规则")
		}
		item, err := tx.GetRule(ctx, year)
		if repository.IsNotFound(err) {
			item = settlementdomain.Rule{Year: year}
		} else if err != nil {
			return err
		}
		before := item
		isCreate := item.ID == 0
		item.BaseReturnRate = base
		item.ShareRatio = share
		item.Enabled = input.Enabled
		item.Remark = input.Remark
		if item.ID == 0 {
			if err := tx.CreateRule(ctx, &item); err != nil {
				return mapRepositoryError(err, "", "")
			}
		} else if err := tx.SaveRule(ctx, &item); err != nil {
			return err
		}
		action := "settlement_rule_updated"
		if isCreate {
			action = "settlement_rule_created"
		}
		if err := writeSettlementAudit(ctx, tx, "settlement_rule", item.ID, action, before, item, input.Remark); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s SettlementService) Trial(ctx context.Context, year int) (SettlementTrialView, error) {
	computed, err := s.compute(ctx, s.settlements, year, false, false)
	return computed.trial, err
}

func (s SettlementService) TrialWithEndingAssets(ctx context.Context, year int, date string, endingTotalAssets string) (SettlementTrialView, error) {
	if strings.TrimSpace(date) == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return SettlementTrialView{}, apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	ending, err := decimal.NewFromString(strings.TrimSpace(endingTotalAssets))
	if err != nil {
		return SettlementTrialView{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "期末资产格式错误")
	}
	computed, err := s.computeWithEndingAssets(ctx, s.settlements, year, date, ending.StringFixed(4), false)
	return computed.trial, err
}

func (s SettlementService) RecalculateTrial(ctx context.Context, year int) (SettlementTrialView, error) {
	var result SettlementTrialView
	err := s.settlements.Transaction(ctx, func(tx repository.SettlementRepository) error {
		existing, err := tx.GetSettlementByYearStatusForUpdate(ctx, year, "adjusted", "confirmed")
		if err == nil && existing.ID > 0 {
			return apierrors.New("SETTLEMENT_ALREADY_CONFIRMED", "年度分账已确认，不能重新生成试算")
		}
		if err != nil && !repository.IsNotFound(err) {
			return err
		}
		computed, err := s.compute(ctx, tx, year, false, true)
		if err != nil {
			return err
		}
		item, err := tx.GetSettlementByYearStatus(ctx, year, "trial")
		if repository.IsNotFound(err) {
			item = settlementFromTrial(computed, "trial", "")
			if err := tx.CreateSettlement(ctx, &item); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			next := settlementFromTrial(computed, "trial", item.Remark)
			next.ID = item.ID
			next.CreatedAt = item.CreatedAt
			if err := tx.SaveSettlement(ctx, &next); err != nil {
				return err
			}
		}
		result = computed.trial
		return nil
	})
	return result, err
}

func (s SettlementService) Confirm(ctx context.Context, year int, input SettlementConfirmInput) (settlementdomain.AnnualSettlement, error) {
	var result settlementdomain.AnnualSettlement
	err := s.settlements.Transaction(ctx, func(tx repository.SettlementRepository) error {
		existing, err := tx.GetSettlementByYearStatusForUpdate(ctx, year, "confirmed", "adjusted")
		if err == nil && existing.ID > 0 {
			return apierrors.New("SETTLEMENT_ALREADY_CONFIRMED", "年度分账已确认")
		}
		if err != nil && !repository.IsNotFound(err) {
			return err
		}
		computed, err := s.compute(ctx, tx, year, true, true)
		if err != nil {
			return err
		}
		if !mustDecimal(computed.trial.WeightedPrincipal).IsPositive() {
			return apierrors.New("SETTLEMENT_WEIGHTED_PRINCIPAL_INVALID", "加权本金不合法，不能确认分账")
		}
		if mustDecimal(computed.trial.FamilyWeightedPrincipal).IsNegative() {
			return apierrors.New("SETTLEMENT_FAMILY_PRINCIPAL_INVALID", "家庭受托资金加权本金异常，不能确认分账")
		}
		item, err := tx.GetSettlementByYearStatusForUpdate(ctx, year, "trial")
		if repository.IsNotFound(err) {
			item = settlementFromTrial(computed, "confirmed", input.Remark)
			now := time.Now()
			item.ConfirmedAt = &now
			if err := tx.CreateSettlement(ctx, &item); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			next := settlementFromTrial(computed, "confirmed", input.Remark)
			next.ID = item.ID
			next.CreatedAt = item.CreatedAt
			now := time.Now()
			next.ConfirmedAt = &now
			if err := tx.SaveSettlement(ctx, &next); err != nil {
				return err
			}
			item = next
		}
		if err := s.createSettlementEquityEntries(ctx, tx, item, input.Remark); err != nil {
			return err
		}
		if err := writeSettlementAudit(ctx, tx, "annual_settlement", item.ID, "settlement_confirmed", nil, item, input.Remark); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s SettlementService) Adjust(ctx context.Context, year int, input SettlementAdjustInput) (settlementdomain.Adjustment, error) {
	amount, err := parseAdjustmentAmount(input.Amount)
	if err != nil {
		return settlementdomain.Adjustment{}, err
	}
	if strings.TrimSpace(input.Reason) == "" {
		return settlementdomain.Adjustment{}, apierrors.New("SETTLEMENT_ADJUST_REASON_REQUIRED", "调整原因必填")
	}
	var result settlementdomain.Adjustment
	err = s.settlements.Transaction(ctx, func(tx repository.SettlementRepository) error {
		item, err := tx.GetSettlementByYearStatusForUpdate(ctx, year, "confirmed", "adjusted")
		if err != nil {
			return mapRepositoryError(err, "SETTLEMENT_NOT_FOUND", "年度分账不存在或未确认")
		}
		before := item
		adjustment := settlementdomain.Adjustment{SettlementID: item.ID, Amount: amount, Reason: input.Reason, Remark: input.Remark}
		if err := tx.CreateAdjustment(ctx, &adjustment); err != nil {
			return err
		}
		sourceRefID := adjustment.ID
		entry := equity.LedgerEntry{
			EntryDate: settlementYearEnd(year), EntryType: "adjustment", Amount: amount,
			SettlementID: &item.ID, AdjustmentID: &adjustment.ID, Remark: input.Reason,
			Status: "effective", Source: "settlement_adjustment", SourceRefID: &sourceRefID,
		}
		if err := tx.CreateEquityLedgerEntry(ctx, &entry); err != nil {
			return err
		}
		if err := writeEquityLedgerAudit(ctx, tx, entry, equityLedgerAuditAction(entry.EntryType, true), nil, input.Reason); err != nil {
			return err
		}
		item.Status = "adjusted"
		if err := tx.SaveSettlement(ctx, &item); err != nil {
			return err
		}
		if err := writeSettlementAudit(ctx, tx, "annual_settlement", item.ID, "settlement_adjusted", before, item, input.Reason); err != nil {
			return err
		}
		result = adjustment
		return nil
	})
	return result, err
}

func (s SettlementService) Void(ctx context.Context, year int, input VoidInput) (settlementdomain.AnnualSettlement, error) {
	if strings.TrimSpace(input.VoidReason) == "" {
		return settlementdomain.AnnualSettlement{}, apierrors.New("SETTLEMENT_VOID_REASON_REQUIRED", "作废原因必填")
	}
	var result settlementdomain.AnnualSettlement
	err := s.settlements.Transaction(ctx, func(tx repository.SettlementRepository) error {
		item, err := tx.GetSettlementByYearStatusForUpdate(ctx, year, "confirmed", "adjusted")
		if err != nil {
			return mapRepositoryError(err, "SETTLEMENT_NOT_FOUND", "年度分账不存在或未确认")
		}
		before := item
		entries, err := tx.ListSettlementEquityEntries(ctx, item.ID)
		if err != nil {
			return err
		}
		now := time.Now()
		item.Status = "voided"
		item.VoidedAt = &now
		item.Remark = input.VoidReason
		if err := tx.SaveSettlement(ctx, &item); err != nil {
			return err
		}
		for _, entry := range entries {
			sourceRefID := entry.ID
			reversal := equity.LedgerEntry{
				EntryDate: entry.EntryDate, EntryType: "reversal", Amount: mustDecimal(entry.Amount).Neg().StringFixed(4),
				SettlementID: &item.ID, Remark: input.VoidReason, Status: "effective",
				Source: "annual_settlement_void", SourceRefID: &sourceRefID,
			}
			if err := tx.CreateEquityLedgerEntry(ctx, &reversal); err != nil {
				return err
			}
			if err := writeEquityLedgerAudit(ctx, tx, reversal, equityLedgerAuditAction(reversal.EntryType, true), nil, input.VoidReason); err != nil {
				return err
			}
		}
		if err := writeSettlementAudit(ctx, tx, "annual_settlement", item.ID, "settlement_voided", before, item, input.VoidReason); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s SettlementService) Detail(ctx context.Context, year int) (SettlementDetail, error) {
	rule, err := s.ruleSnapshot(ctx, s.settlements, year)
	if err != nil {
		return SettlementDetail{}, err
	}
	var trial SettlementTrialView
	var settlementPtr *settlementdomain.AnnualSettlement
	var entries []equity.LedgerEntry
	var adjustments []settlementdomain.Adjustment
	item, itemErr := s.getSettlementForDetail(ctx, s.settlements, year)
	if itemErr == nil {
		settlementPtr = &item
		entries, err = s.settlements.ListSettlementEquityEntries(ctx, item.ID)
		if err != nil {
			return SettlementDetail{}, err
		}
		adjustments, err = s.settlements.ListAdjustments(ctx, item.ID)
		if err != nil {
			return SettlementDetail{}, err
		}
	} else if !repository.IsNotFound(itemErr) {
		return SettlementDetail{}, itemErr
	}
	if settlementPtr != nil && isFinalSettlementStatus(settlementPtr.Status) {
		trial = settlementToTrialView(*settlementPtr)
		trial = applySettlementAdjustmentsToTrial(trial, adjustments)
	} else {
		computed, err := s.compute(ctx, s.settlements, year, false, false)
		if err != nil {
			if settlementPtr == nil {
				return SettlementDetail{}, err
			}
			trial = settlementToTrialView(*settlementPtr)
		} else {
			trial = computed.trial
		}
	}
	return SettlementDetail{Settlement: settlementPtr, Trial: trial, Rule: rule, EquityEntries: entries, Adjustments: adjustments}, nil
}

func (s SettlementService) compute(ctx context.Context, tx repository.SettlementRepository, year int, requireYearEnd bool, persistDefaultRule bool) (settlementComputation, error) {
	if year <= 0 {
		return settlementComputation{}, apierrors.New("SETTLEMENT_YEAR_INVALID", "年份参数错误")
	}
	endingSnapshot, err := tx.GetTrialEndingSnapshot(ctx, year)
	if requireYearEnd {
		endingSnapshot, err = tx.GetYearEndConfirmedSnapshot(ctx, year)
	}
	if err != nil {
		if !requireYearEnd && repository.IsNotFound(err) && year == time.Now().Year() {
			total, sumErr := tx.SumCurrentHoldings(ctx)
			if sumErr != nil {
				return settlementComputation{}, sumErr
			}
			today := time.Now().Format("2006-01-02")
			endingSnapshot = snapshotdomain.Snapshot{SnapshotDate: today, TotalAssets: mustDecimal(defaultString(total, "0")).StringFixed(4)}
			return s.computeWithEndingSnapshot(ctx, tx, year, endingSnapshot, persistDefaultRule, today)
		}
		return settlementComputation{}, mapRepositoryError(err, "SETTLEMENT_YEAR_END_SNAPSHOT_REQUIRED", "缺少年末确认快照")
	}
	dateTo := endingSnapshot.SnapshotDate
	if requireYearEnd {
		if endingSnapshot.SnapshotDate != settlementYearEnd(year) {
			return settlementComputation{}, apierrors.New("SETTLEMENT_YEAR_END_DATE_INVALID", "正式年度分账需要使用自然年最后一天的已确认年末快照")
		}
		dateTo = ""
	}
	return s.computeWithEndingSnapshot(ctx, tx, year, endingSnapshot, persistDefaultRule, dateTo)
}

func (s SettlementService) computeAsOfDate(ctx context.Context, tx repository.SettlementRepository, year int, date string, persistDefaultRule bool) (settlementComputation, error) {
	if year <= 0 {
		return settlementComputation{}, apierrors.New("SETTLEMENT_YEAR_INVALID", "年份参数错误")
	}
	endingSnapshot, err := tx.GetTrialEndingSnapshotOnOrBefore(ctx, year, date)
	if err != nil {
		return settlementComputation{}, mapRepositoryError(err, "SETTLEMENT_YEAR_END_SNAPSHOT_REQUIRED", "缺少年末确认快照")
	}
	return s.computeWithEndingSnapshot(ctx, tx, year, endingSnapshot, persistDefaultRule, endingSnapshot.SnapshotDate)
}

func (s SettlementService) computeWithEndingAssets(ctx context.Context, tx repository.SettlementRepository, year int, date string, endingTotalAssets string, persistDefaultRule bool) (settlementComputation, error) {
	if year <= 0 {
		return settlementComputation{}, apierrors.New("SETTLEMENT_YEAR_INVALID", "年份参数错误")
	}
	endingSnapshot := snapshotdomain.Snapshot{SnapshotDate: date, TotalAssets: endingTotalAssets}
	return s.computeWithEndingSnapshot(ctx, tx, year, endingSnapshot, persistDefaultRule, date)
}

func (s SettlementService) computeWithEndingSnapshot(ctx context.Context, tx repository.SettlementRepository, year int, endingSnapshot snapshotdomain.Snapshot, persistDefaultRule bool, dateTo string) (settlementComputation, error) {
	rule, err := s.ruleForComputation(ctx, tx, year, persistDefaultRule)
	if err != nil {
		return settlementComputation{}, err
	}
	beginningTotal, beginningSnapshotID, err := s.beginningTotalAssets(ctx, tx, year)
	if err != nil {
		return settlementComputation{}, err
	}
	myBeginning, err := s.myBeginningEquity(ctx, tx, year)
	if err != nil {
		return settlementComputation{}, err
	}
	var capitalFlows []txdomain.CapitalFlow
	if strings.TrimSpace(dateTo) == "" {
		capitalFlows, err = tx.ListCapitalFlowsForYear(ctx, year)
	} else {
		capitalFlows, err = tx.ListCapitalFlowsForYearThroughDate(ctx, year, dateTo)
	}
	if err != nil {
		return settlementComputation{}, err
	}
	flows := make([]settlementFlow, 0, len(capitalFlows))
	for _, item := range capitalFlows {
		flows = append(flows, settlementFlow{FlowType: item.FlowType, OwnershipType: item.OwnershipType, FlowDate: item.FlowDate, Amount: item.Amount})
	}
	var equityAdjustments []equity.LedgerEntry
	if strings.TrimSpace(dateTo) == "" {
		equityAdjustments, err = tx.ListEquityAdjustmentsForYear(ctx, year)
	} else {
		equityAdjustments, err = tx.ListEquityAdjustmentsForYearThroughDate(ctx, year, dateTo)
	}
	if err != nil {
		return settlementComputation{}, err
	}
	equityFlows := make([]settlementFlow, 0, len(equityAdjustments))
	for _, item := range equityAdjustments {
		if !isPrincipalEquityAdjustment(item) {
			continue
		}
		equityFlows = append(equityFlows, settlementFlow{FlowDate: item.EntryDate, Amount: item.Amount})
	}
	calculated, err := calculateSettlementTrial(settlementCalculationInput{
		Year: year, BaseReturnRate: rule.BaseReturnRate, ShareRatio: rule.ShareRatio,
		BeginningTotalAssets: beginningTotal, EndingTotalAssets: endingSnapshot.TotalAssets,
		MyBeginningEquity: myBeginning, ExternalFlows: flows, EquityFlows: equityFlows,
		PeriodEnd: strings.TrimSpace(dateTo),
	})
	if err != nil {
		return settlementComputation{}, err
	}
	endingSnapshotID := endingSnapshot.ID
	annualReturnRate := calculated.AnnualReturnRate
	warnings := settlementWarnings(calculated)
	trial := SettlementTrialView{
		Year: year, Status: "trial", BaseReturnRate: calculated.BaseReturnRate, ShareRatio: calculated.ShareRatio,
		BeginningSnapshotID: beginningSnapshotID, EndingSnapshotID: endingSnapshotID,
		BeginningTotalAssets: calculated.BeginningTotalAssets, EndingTotalAssets: calculated.EndingTotalAssets,
		ExternalInSum: calculated.ExternalInSum, ExternalOutSum: calculated.ExternalOutSum,
		WeightedPrincipal: calculated.WeightedPrincipal, AnnualProfit: calculated.AnnualProfit, AnnualReturnRate: &annualReturnRate,
		MyWeightedPrincipal: calculated.MyWeightedPrincipal, MyInvestmentProfit: calculated.MyInvestmentProfit,
		FamilyWeightedPrincipal: calculated.FamilyWeightedPrincipal, FamilyProfit: calculated.FamilyProfit,
		FamilyBaseProfit: calculated.FamilyBaseProfit, ExcessProfit: calculated.ExcessProfit,
		MyManagementShare: calculated.MyManagementShare, DistanceToThreshold: calculated.DistanceToThreshold, Warnings: warnings,
	}
	if !mustDecimal(calculated.WeightedPrincipal).IsPositive() {
		trial.AnnualReturnRate = nil
	}
	return settlementComputation{
		trial: trial, rule: rule, beginningSnapshotID: beginningSnapshotID,
		endingSnapshotID: endingSnapshotID, endingSnapshotDate: endingSnapshot.SnapshotDate,
	}, nil
}

func (s SettlementService) estimatedEquityBalance(ctx context.Context, date time.Time, bookAmount string) (equityEstimateResult, error) {
	year := date.Year()
	item, err := s.settlements.GetSettlementByYearStatus(ctx, year, "adjusted", "confirmed")
	if err == nil && item.ID > 0 {
		return equityEstimateResult{amount: estimateEquityAmount(bookAmount, settlementToTrialView(item), true), dataSource: "settlement_final"}, nil
	}
	if err != nil && !repository.IsNotFound(err) {
		return equityEstimateResult{}, err
	}
	computed, err := s.computeAsOfDate(ctx, s.settlements, year, date.Format("2006-01-02"), false)
	if err != nil {
		today := time.Now().Format("2006-01-02")
		if date.Format("2006-01-02") == today {
			total, totalErr := s.settlements.SumCurrentHoldings(ctx)
			if totalErr != nil {
				return equityEstimateResult{}, totalErr
			}
			computed, currentErr := s.computeWithEndingAssets(ctx, s.settlements, year, today, mustDecimal(defaultString(total, "0")).StringFixed(4), false)
			if currentErr == nil {
				return equityEstimateResult{amount: estimateEquityAmount(bookAmount, computed.trial, false), dataSource: "current_holdings"}, nil
			}
		}
		return equityEstimateResult{amount: mustDecimal(defaultString(bookAmount, "0")).StringFixed(4), dataSource: "book"}, nil
	}
	var snapshotID *uint64
	if computed.endingSnapshotID > 0 {
		value := computed.endingSnapshotID
		snapshotID = &value
	}
	var snapshotDate *string
	if strings.TrimSpace(computed.endingSnapshotDate) != "" {
		value := computed.endingSnapshotDate
		snapshotDate = &value
	}
	return equityEstimateResult{
		amount: estimateEquityAmount(bookAmount, computed.trial, false), dataSource: "snapshot",
		snapshotID: snapshotID, snapshotDate: snapshotDate,
	}, nil
}

func (s SettlementService) estimatedEquityBalanceWithEndingAssets(ctx context.Context, date time.Time, bookAmount string, endingTotalAssets string) (equityEstimateResult, error) {
	year := date.Year()
	item, err := s.settlements.GetSettlementByYearStatus(ctx, year, "adjusted", "confirmed")
	if err == nil && item.ID > 0 {
		return equityEstimateResult{amount: estimateEquityAmount(bookAmount, settlementToTrialView(item), true), dataSource: "settlement_final"}, nil
	}
	if err != nil && !repository.IsNotFound(err) {
		return equityEstimateResult{}, err
	}
	computed, err := s.computeWithEndingAssets(ctx, s.settlements, year, date.Format("2006-01-02"), endingTotalAssets, false)
	if err != nil {
		return equityEstimateResult{amount: mustDecimal(defaultString(bookAmount, "0")).StringFixed(4), dataSource: "book"}, nil
	}
	return equityEstimateResult{amount: estimateEquityAmount(bookAmount, computed.trial, false), dataSource: "provided_ending_assets"}, nil
}

func estimateEquityAmount(bookAmount string, trial SettlementTrialView, hasFinalSettlement bool) string {
	book := mustDecimal(defaultString(bookAmount, "0"))
	if hasFinalSettlement {
		return book.StringFixed(4)
	}
	return book.Add(mustDecimal(defaultString(trial.MyInvestmentProfit, "0"))).
		Add(mustDecimal(defaultString(trial.MyManagementShare, "0"))).StringFixed(4)
}

func (s SettlementService) getSettlementForDetail(ctx context.Context, tx repository.SettlementRepository, year int) (settlementdomain.AnnualSettlement, error) {
	var lastErr error
	for _, status := range settlementDetailStatuses() {
		item, err := tx.GetSettlementByYearStatus(ctx, year, status)
		if err == nil {
			return item, nil
		}
		if !repository.IsNotFound(err) {
			return settlementdomain.AnnualSettlement{}, err
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = apierrors.New("SETTLEMENT_NOT_FOUND", "年度分账不存在")
	}
	return settlementdomain.AnnualSettlement{}, lastErr
}

func settlementDetailStatuses() []string {
	return []string{"adjusted", "confirmed", "trial"}
}

func isFinalSettlementStatus(status string) bool {
	return status == "confirmed" || status == "adjusted"
}

func isPrincipalEquityAdjustment(item equity.LedgerEntry) bool {
	return item.Status == "effective" && item.EntryType == "adjustment" && item.SettlementID == nil
}

func (s SettlementService) ruleSnapshot(ctx context.Context, tx repository.SettlementRepository, year int) (settlementdomain.Rule, error) {
	item, err := tx.GetRule(ctx, year)
	if err == nil {
		return item, nil
	}
	if !repository.IsNotFound(err) {
		return settlementdomain.Rule{}, err
	}
	return defaultSettlementRule(year), nil
}

func (s SettlementService) ruleForComputation(ctx context.Context, tx repository.SettlementRepository, year int, persistDefaultRule bool) (settlementdomain.Rule, error) {
	if persistDefaultRule {
		return s.getOrCreateRule(ctx, tx, year)
	}
	item, err := s.ruleSnapshot(ctx, tx, year)
	if err != nil {
		return settlementdomain.Rule{}, err
	}
	if err := validateSettlementRuleForComputation(item); err != nil {
		return settlementdomain.Rule{}, err
	}
	return item, nil
}

func (s SettlementService) getOrCreateRule(ctx context.Context, tx repository.SettlementRepository, year int) (settlementdomain.Rule, error) {
	item, err := tx.GetRule(ctx, year)
	if err == nil {
		if err := validateSettlementRuleForComputation(item); err != nil {
			return settlementdomain.Rule{}, err
		}
		return item, nil
	}
	if !repository.IsNotFound(err) {
		return settlementdomain.Rule{}, err
	}
	item = defaultSettlementRule(year)
	if err := tx.CreateRule(ctx, &item); err != nil {
		return settlementdomain.Rule{}, mapRepositoryError(err, "", "")
	}
	return item, nil
}

func defaultSettlementRule(year int) settlementdomain.Rule {
	return settlementdomain.Rule{Year: year, BaseReturnRate: "0.04000000", ShareRatio: "0.60000000", Enabled: true}
}

func validateSettlementRuleForComputation(rule settlementdomain.Rule) error {
	if !rule.Enabled {
		return apierrors.New("SETTLEMENT_RULE_DISABLED", "年度分账规则已停用")
	}
	return nil
}

func (s SettlementService) beginningTotalAssets(ctx context.Context, tx repository.SettlementRepository, year int) (string, *uint64, error) {
	snapshot, err := tx.GetBeginningConfirmedSnapshot(ctx, year)
	if err == nil {
		id := snapshot.ID
		return snapshot.TotalAssets, &id, nil
	}
	if err != nil && !repository.IsNotFound(err) {
		return "", nil, err
	}
	if year == 2026 {
		amount, err := tx.SumSetupBeginningPrincipal(ctx, year)
		if err != nil {
			return "", nil, err
		}
		if mustDecimal(amount).IsPositive() {
			return mustDecimal(amount).StringFixed(4), nil, nil
		}
	}
	return "", nil, apierrors.New("SETTLEMENT_BEGINNING_ASSETS_REQUIRED", "缺少年初资产来源")
}

func (s SettlementService) myBeginningEquity(ctx context.Context, tx repository.SettlementRepository, year int) (string, error) {
	if year == 2026 {
		amount, err := tx.GetInitialEquityForSetupYear(ctx, year)
		if err != nil {
			return "", err
		}
		if mustDecimal(amount).IsPositive() {
			return mustDecimal(amount).StringFixed(4), nil
		}
	}
	amount, err := tx.SumEquityBalance(ctx, strconv.Itoa(year-1)+"-12-31")
	if err != nil {
		return "", err
	}
	return mustDecimal(amount).StringFixed(4), nil
}

func validateSettlementRuleInput(input SettlementRuleInput) (string, string, error) {
	base, err := decimal.NewFromString(strings.TrimSpace(input.BaseReturnRate))
	if err != nil || base.IsNegative() {
		return "", "", apierrors.New("SETTLEMENT_RULE_INVALID", "基准收益率格式错误")
	}
	share, err := decimal.NewFromString(strings.TrimSpace(input.ShareRatio))
	if err != nil || share.IsNegative() || share.GreaterThan(decimal.NewFromInt(1)) {
		return "", "", apierrors.New("SETTLEMENT_RULE_INVALID", "分账比例必须在 0 到 1 之间")
	}
	return base.StringFixed(8), share.StringFixed(8), nil
}

func parseAdjustmentAmount(value string) (string, error) {
	amount, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || amount.IsZero() {
		return "", apierrors.New("SETTLEMENT_ADJUST_AMOUNT_INVALID", "调整金额格式错误")
	}
	return amount.StringFixed(4), nil
}

func settlementFromTrial(computed settlementComputation, status string, remark string) settlementdomain.AnnualSettlement {
	trial := computed.trial
	item := settlementdomain.AnnualSettlement{
		Year: trial.Year, RuleID: &computed.rule.ID, BaseReturnRate: trial.BaseReturnRate, ShareRatio: trial.ShareRatio,
		BeginningSnapshotID: computed.beginningSnapshotID, EndingSnapshotID: computed.endingSnapshotID,
		BeginningTotalAssets: trial.BeginningTotalAssets, EndingTotalAssets: trial.EndingTotalAssets,
		ExternalInSum: trial.ExternalInSum, ExternalOutSum: trial.ExternalOutSum,
		WeightedPrincipal: trial.WeightedPrincipal, AnnualProfit: trial.AnnualProfit,
		MyWeightedPrincipal: trial.MyWeightedPrincipal, MyInvestmentProfit: trial.MyInvestmentProfit,
		FamilyWeightedPrincipal: trial.FamilyWeightedPrincipal, FamilyProfit: trial.FamilyProfit,
		FamilyBaseProfit: trial.FamilyBaseProfit, ExcessProfit: trial.ExcessProfit,
		MyManagementShare: trial.MyManagementShare, DistanceToThreshold: trial.DistanceToThreshold,
		Status: status, Remark: remark,
	}
	if trial.AnnualReturnRate != nil {
		item.AnnualReturnRate = trial.AnnualReturnRate
	}
	return item
}

func settlementToTrialView(item settlementdomain.AnnualSettlement) SettlementTrialView {
	trial := SettlementTrialView{
		Year: item.Year, Status: item.Status, BaseReturnRate: item.BaseReturnRate, ShareRatio: item.ShareRatio,
		BeginningSnapshotID: item.BeginningSnapshotID, EndingSnapshotID: item.EndingSnapshotID,
		BeginningTotalAssets: item.BeginningTotalAssets, EndingTotalAssets: item.EndingTotalAssets,
		ExternalInSum: item.ExternalInSum, ExternalOutSum: item.ExternalOutSum,
		WeightedPrincipal: item.WeightedPrincipal, AnnualProfit: item.AnnualProfit, AnnualReturnRate: item.AnnualReturnRate,
		MyWeightedPrincipal: item.MyWeightedPrincipal, MyInvestmentProfit: item.MyInvestmentProfit,
		FamilyWeightedPrincipal: item.FamilyWeightedPrincipal, FamilyProfit: item.FamilyProfit,
		FamilyBaseProfit: item.FamilyBaseProfit, ExcessProfit: item.ExcessProfit,
		MyManagementShare: item.MyManagementShare, DistanceToThreshold: item.DistanceToThreshold,
		Warnings: []string{},
	}
	return trial
}

func applySettlementAdjustmentsToTrial(trial SettlementTrialView, adjustments []settlementdomain.Adjustment) SettlementTrialView {
	adjustmentSum := decimal.Zero
	for _, item := range adjustments {
		adjustmentSum = adjustmentSum.Add(mustDecimal(item.Amount))
	}
	trial.AdjustmentSum = adjustmentSum.StringFixed(4)
	trial.FinalEquityChange = mustDecimal(defaultString(trial.MyInvestmentProfit, "0")).
		Add(mustDecimal(defaultString(trial.MyManagementShare, "0"))).
		Add(adjustmentSum).StringFixed(4)
	return trial
}

func (s SettlementService) createSettlementEquityEntries(ctx context.Context, tx repository.SettlementRepository, item settlementdomain.AnnualSettlement, remark string) error {
	investmentSourceRefID := item.ID
	investment := equity.LedgerEntry{
		EntryDate: settlementYearEnd(item.Year), EntryType: "investment_profit", Amount: item.MyInvestmentProfit,
		SettlementID: &item.ID, Remark: remark, Status: "effective",
		Source: "annual_settlement_investment_profit", SourceRefID: &investmentSourceRefID,
	}
	if err := tx.CreateEquityLedgerEntry(ctx, &investment); err != nil {
		return err
	}
	if err := writeEquityLedgerAudit(ctx, tx, investment, equityLedgerAuditAction(investment.EntryType, true), nil, remark); err != nil {
		return err
	}
	if mustDecimal(item.MyManagementShare).IsPositive() {
		managementSourceRefID := item.ID
		management := equity.LedgerEntry{
			EntryDate: settlementYearEnd(item.Year), EntryType: "management_share", Amount: item.MyManagementShare,
			SettlementID: &item.ID, Remark: remark, Status: "effective",
			Source: "annual_settlement_management_share", SourceRefID: &managementSourceRefID,
		}
		if err := tx.CreateEquityLedgerEntry(ctx, &management); err != nil {
			return err
		}
		if err := writeEquityLedgerAudit(ctx, tx, management, equityLedgerAuditAction(management.EntryType, true), nil, remark); err != nil {
			return err
		}
	}
	return nil
}

func settlementYearEnd(year int) string {
	return fmt.Sprintf("%04d-12-31", year)
}

func settlementWarnings(result settlementCalculationResult) []string {
	warnings := make([]string, 0)
	if !mustDecimal(result.WeightedPrincipal).IsPositive() {
		warnings = append(warnings, "加权本金小于或等于 0，不能确认正式分账")
	}
	if mustDecimal(result.FamilyWeightedPrincipal).IsNegative() {
		warnings = append(warnings, "家庭受托资金加权本金为负，请检查我的权益或资金流水")
	}
	return warnings
}

func writeSettlementAudit(ctx context.Context, tx repository.SettlementRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	item := audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: mustMarshal(before), AfterJSON: mustMarshal(after), Remark: remark,
	}
	return tx.CreateAuditLog(ctx, &item)
}
