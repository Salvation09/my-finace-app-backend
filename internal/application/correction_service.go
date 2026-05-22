package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/audit"
	correctiondomain "my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/holding"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type CorrectionInput struct {
	CorrectionType             string  `json:"correction_type"`
	AccountID                  uint64  `json:"account_id"`
	HoldingID                  *uint64 `json:"holding_id"`
	AssetID                    *uint64 `json:"asset_id"`
	CorrectionDate             string  `json:"correction_date"`
	Source                     string  `json:"source"`
	SourceRemark               string  `json:"source_remark"`
	Currency                   string  `json:"currency"`
	ExchangeRate               string  `json:"exchange_rate"`
	CorrectedMarketValueNative *string `json:"corrected_market_value_native"`
	CorrectedCostAmountNative  *string `json:"corrected_cost_amount_native"`
	CorrectedFloatingPNLNative *string `json:"corrected_floating_pnl_native"`
	CorrectedMarketValue       *string `json:"corrected_market_value"`
	CorrectedCostAmount        *string `json:"corrected_cost_amount"`
	CorrectedFloatingPNL       *string `json:"corrected_floating_pnl"`
	CorrectedQuantity          *string `json:"corrected_quantity"`
	CorrectedPrice             *string `json:"corrected_price"`
	CorrectedTotalAssets       *string `json:"corrected_total_assets"`
	AdjustmentType             string  `json:"adjustment_type"`
	OwnershipType              string  `json:"ownership_type"`
}

type CorrectionResult struct {
	CorrectionID uint64                      `json:"correction_id"`
	Diff         map[string]FieldDiff        `json:"diff"`
	Warnings     []string                    `json:"warnings"`
	Correction   correctiondomain.Correction `json:"correction"`
}

type FieldDiff struct {
	Before *string `json:"before"`
	After  *string `json:"after"`
	Diff   *string `json:"diff,omitempty"`
}

type CorrectionService struct {
	corrections repository.CorrectionRepository
}

type accountCorrectionState struct {
	AccountID              uint64  `json:"account_id"`
	NonCashHoldingSum      string  `json:"non_cash_holding_sum"`
	CashHoldingID          *uint64 `json:"cash_holding_id"`
	CashBalance            string  `json:"cash_balance"`
	CalculatedTotalAssets  string  `json:"calculated_total_assets"`
	CorrectedTotalAssets   *string `json:"corrected_total_assets,omitempty"`
	UnappliedDifference    *string `json:"unapplied_difference,omitempty"`
	GeneratedCapitalFlowID *uint64 `json:"generated_capital_flow_id,omitempty"`
}

func NewCorrectionService(corrections repository.CorrectionRepository) CorrectionService {
	return CorrectionService{corrections: corrections}
}

func (s CorrectionService) Preview(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	switch input.CorrectionType {
	case "holding", "cost", "quantity", "market_value":
		return s.previewHolding(ctx, input)
	case "account":
		return s.previewAccount(ctx, input)
	default:
		return CorrectionResult{}, apierrors.New("CORRECTION_TYPE_INVALID", "校正类型不支持")
	}
}

func (s CorrectionService) Create(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	switch input.CorrectionType {
	case "holding", "cost", "quantity", "market_value":
		return s.createHoldingCorrection(ctx, input)
	case "account":
		return s.createAccountCorrection(ctx, input)
	default:
		return CorrectionResult{}, apierrors.New("CORRECTION_TYPE_INVALID", "校正类型不支持")
	}
}

func (s CorrectionService) List(ctx context.Context, filters repository.CorrectionFilters) (ListResult[correctiondomain.Correction], error) {
	items, err := s.corrections.ListCorrections(ctx, filters)
	if err != nil {
		return ListResult[correctiondomain.Correction]{}, err
	}
	return listResult(items), nil
}

func (s CorrectionService) Get(ctx context.Context, id uint64) (correctiondomain.Correction, error) {
	item, err := s.corrections.GetCorrection(ctx, id)
	return item, mapRepositoryError(err, "CORRECTION_NOT_FOUND", "校正记录不存在")
}

func (s CorrectionService) Void(ctx context.Context, id uint64, input VoidInput) (CorrectionResult, error) {
	var result CorrectionResult
	err := s.corrections.Transaction(ctx, func(tx repository.CorrectionRepository) error {
		if strings.TrimSpace(input.VoidReason) == "" {
			return apierrors.New("CORRECTION_VOID_REASON_REQUIRED", "作废原因必填")
		}
		item, err := tx.GetCorrection(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "CORRECTION_NOT_FOUND", "校正记录不存在")
		}
		if item.Status != "effective" {
			return apierrors.New("CORRECTION_ALREADY_VOIDED", "校正已作废")
		}
		if err := s.validateSettlementYearOpen(ctx, tx, item.CorrectionDate); err != nil {
			return err
		}
		before := item
		item.Status = "voided"
		item.VoidReason = input.VoidReason
		now := time.Now()
		item.VoidedAt = &now
		if err := tx.SaveCorrection(ctx, &item); err != nil {
			return err
		}
		if item.HoldingID != nil {
			if err := s.restoreHoldingAfterVoid(ctx, tx, item); err != nil {
				return err
			}
		} else if item.CorrectionType == "account" {
			if err := s.voidGeneratedCapitalFlow(ctx, tx, item, input.VoidReason); err != nil {
				return err
			}
			if err := s.restoreAccountAfterVoid(ctx, tx, item); err != nil {
				return err
			}
		}
		if err := writeCorrectionAudit(ctx, tx, "correction", item.ID, "correction_voided", before, item, item.DiffJSON, input.VoidReason); err != nil {
			return err
		}
		result = CorrectionResult{CorrectionID: item.ID, Diff: decodeDiff(item.DiffJSON), Correction: item}
		return nil
	})
	return result, err
}

func (s CorrectionService) ListAuditLogs(ctx context.Context, filters repository.AuditLogFilters) (ListResult[audit.Log], error) {
	items, err := s.corrections.ListAuditLogs(ctx, filters)
	if err != nil {
		return ListResult[audit.Log]{}, err
	}
	return listResult(items), nil
}

func (s CorrectionService) GetAuditLog(ctx context.Context, id uint64) (audit.Log, error) {
	item, err := s.corrections.GetAuditLog(ctx, id)
	return item, mapRepositoryError(err, "AUDIT_LOG_NOT_FOUND", "审计日志不存在")
}

func (s CorrectionService) previewHolding(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	if err := validateCorrectionBase(input); err != nil {
		return CorrectionResult{}, err
	}
	before, after, diff, err := s.buildHoldingCorrection(ctx, s.corrections, input, false)
	if err != nil {
		return CorrectionResult{}, err
	}
	return CorrectionResult{Diff: diff, Correction: buildCorrection(input, before, after, diff)}, nil
}

func (s CorrectionService) createHoldingCorrection(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	var result CorrectionResult
	err := s.corrections.Transaction(ctx, func(tx repository.CorrectionRepository) error {
		if err := validateCorrectionBase(input); err != nil {
			return err
		}
		if err := s.validateSettlementYearOpen(ctx, tx, input.CorrectionDate); err != nil {
			return err
		}
		before, after, diff, err := s.buildHoldingCorrection(ctx, tx, input, true)
		if err != nil {
			return err
		}
		if err := s.ensureNoLaterHoldingMutation(ctx, tx, after.ID, after.AccountID, after.AssetID, input.CorrectionDate); err != nil {
			return err
		}
		markHoldingCorrected(&after, input.Source)
		correctionItem := buildCorrection(input, before, after, diff)
		anchorTransactionID, err := tx.LatestNormalTransactionIDOnOrBefore(ctx, after.AccountID, after.AssetID, input.CorrectionDate)
		if err == nil {
			correctionItem.AnchorTransactionID = anchorTransactionID
		} else if err != nil && !repository.IsNotFound(err) {
			return err
		}
		if err := tx.CreateCorrection(ctx, &correctionItem); err != nil {
			return err
		}
		if err := tx.SaveHolding(ctx, &after); err != nil {
			return err
		}
		if err := writeCorrectionAudit(ctx, tx, "correction", correctionItem.ID, "correction_created", before, after, correctionItem.DiffJSON, input.SourceRemark); err != nil {
			return err
		}
		result = CorrectionResult{CorrectionID: correctionItem.ID, Diff: diff, Correction: correctionItem}
		return nil
	})
	return result, err
}

func (s CorrectionService) previewAccount(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	if err := validateCorrectionBase(input); err != nil {
		return CorrectionResult{}, err
	}
	input.AdjustmentType = accountCorrectionAdjustmentType(input)
	before, after, diff, adjustment, err := s.buildAccountCorrection(ctx, s.corrections, input, false)
	if err != nil {
		return CorrectionResult{}, err
	}
	item := buildAccountCorrectionRecord(input, before, after, diff, adjustment, nil)
	return CorrectionResult{Diff: diff, Correction: item}, nil
}

func (s CorrectionService) createAccountCorrection(ctx context.Context, input CorrectionInput) (CorrectionResult, error) {
	var result CorrectionResult
	err := s.corrections.Transaction(ctx, func(tx repository.CorrectionRepository) error {
		if err := validateCorrectionBase(input); err != nil {
			return err
		}
		if err := s.validateSettlementYearOpen(ctx, tx, input.CorrectionDate); err != nil {
			return err
		}
		if err := s.ensureNoLaterAccountMutation(ctx, tx, input.AccountID, input.CorrectionDate); err != nil {
			return err
		}
		input.AdjustmentType = accountCorrectionAdjustmentType(input)
		before, after, diff, adjustment, err := s.buildAccountCorrection(ctx, tx, input, true)
		if err != nil {
			return err
		}
		var flowID *uint64
		warnings := make([]string, 0)
		if input.AdjustmentType == "cash_balance" {
			if err := s.setCashBalance(ctx, tx, input.AccountID, mustDecimal(after.CashBalance)); err != nil {
				return err
			}
		}
		if input.AdjustmentType == "consume" {
			ownershipType, err := correctionConsumeOwnership(input)
			if err != nil {
				return err
			}
			flowResult, err := NewTransactionService(tx.TransactionRepository()).createCapitalFlowInTx(ctx, tx.TransactionRepository(), CapitalFlowInput{
				FlowType: "external_out", OwnershipType: ownershipType,
				FromAccountID: &input.AccountID, Currency: defaultString(input.Currency, "CNY"),
				ExchangeRate: defaultString(input.ExchangeRate, "1"), Amount: adjustment,
				FlowDate: input.CorrectionDate, ReasonType: "consume", Remark: input.SourceRemark,
			})
			if err != nil {
				return err
			}
			flowID = &flowResult.CapitalFlowID
			after.GeneratedCapitalFlowID = flowID
			warnings = append(warnings, flowResult.Warnings...)
		}
		item := buildAccountCorrectionRecord(input, before, after, diff, adjustment, flowID)
		anchorTransactionID, err := tx.LatestNormalAccountTransactionIDOnOrBefore(ctx, input.AccountID, input.CorrectionDate)
		if err == nil {
			item.AnchorTransactionID = anchorTransactionID
		} else if err != nil && !repository.IsNotFound(err) {
			return err
		}
		anchorCapitalFlowID, err := tx.LatestNormalAccountCapitalFlowIDOnOrBefore(ctx, input.AccountID, input.CorrectionDate)
		if err == nil {
			item.AnchorCapitalFlowID = anchorCapitalFlowID
		} else if err != nil && !repository.IsNotFound(err) {
			return err
		}
		if err := tx.CreateCorrection(ctx, &item); err != nil {
			return err
		}
		if err := writeCorrectionAudit(ctx, tx, "correction", item.ID, "correction_created", before, after, item.DiffJSON, input.SourceRemark); err != nil {
			return err
		}
		result = CorrectionResult{CorrectionID: item.ID, Diff: diff, Warnings: warnings, Correction: item}
		return nil
	})
	return result, err
}

func (s CorrectionService) buildHoldingCorrection(ctx context.Context, tx repository.CorrectionRepository, input CorrectionInput, lock bool) (holding.Holding, holding.Holding, map[string]FieldDiff, error) {
	if input.HoldingID == nil {
		return holding.Holding{}, holding.Holding{}, nil, apierrors.New("CORRECTION_TARGET_REQUIRED", "持仓校正必须选择持仓")
	}
	var before holding.Holding
	var err error
	if lock {
		before, err = tx.GetHoldingForUpdate(ctx, *input.HoldingID)
	} else {
		before, err = tx.GetHolding(ctx, *input.HoldingID)
	}
	if err != nil {
		return holding.Holding{}, holding.Holding{}, nil, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	if before.AccountID != input.AccountID {
		return holding.Holding{}, holding.Holding{}, nil, apierrors.New("CORRECTION_TARGET_MISMATCH", "校正账户与持仓不匹配")
	}
	assetItem, err := tx.GetAsset(ctx, before.AssetID)
	if err != nil {
		return holding.Holding{}, holding.Holding{}, nil, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
	}
	if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "请使用账户现金校正维护系统现金持仓"); err != nil {
		return holding.Holding{}, holding.Holding{}, nil, err
	}
	after := before
	changed := false
	if input.CorrectedMarketValueNative != nil {
		value, err := normalizeMoneyPtr(input.CorrectedMarketValueNative, false, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.MarketValueNative = value
		changed = true
	}
	if input.CorrectedCostAmountNative != nil {
		value, err := normalizeMoneyPtr(input.CorrectedCostAmountNative, false, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.CostAmountNative = value
		changed = true
	}
	if input.CorrectedFloatingPNLNative != nil {
		value, err := normalizeMoneyPtr(input.CorrectedFloatingPNLNative, true, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.FloatingPNLNative = value
		changed = true
	}
	if input.CorrectedMarketValue != nil {
		value, err := normalizeMoneyPtr(input.CorrectedMarketValue, false, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.MarketValue = *value
		changed = true
	}
	if input.CorrectedCostAmount != nil {
		value, err := normalizeMoneyPtr(input.CorrectedCostAmount, false, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.CostAmount = value
		changed = true
	}
	if input.CorrectedQuantity != nil {
		value, err := normalizeMoneyPtr(input.CorrectedQuantity, false, 8, "CORRECTION_QUANTITY_INVALID", "校正数量格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.Quantity = value
		changed = true
	}
	if input.CorrectedPrice != nil {
		value, err := normalizeMoneyPtr(input.CorrectedPrice, false, 8, "CORRECTION_AMOUNT_INVALID", "校正价格格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.LatestPrice = value
		changed = true
	} else if input.CorrectedMarketValue != nil || input.CorrectedMarketValueNative != nil || input.CorrectedQuantity != nil {
		after.LatestPrice = nil
	}
	if input.CorrectedFloatingPNL != nil {
		value, err := normalizeMoneyPtr(input.CorrectedFloatingPNL, true, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, err
		}
		after.FloatingPNL = value
		changed = true
		updateReturnRateFromFloating(&after)
	} else {
		updateFloatingAndReturn(&after)
	}
	if !changed {
		return holding.Holding{}, holding.Holding{}, nil, apierrors.New("CORRECTION_VALUE_EMPTY", "没有提交任何校正字段")
	}
	if after.Quantity != nil && optionalDecimal(after.Quantity).IsZero() {
		after.Status = "cleared"
		clearHoldingFinancialState(&after)
	} else {
		after.Status = "holding"
	}
	if input.AssetID == nil {
		assetID := after.AssetID
		input.AssetID = &assetID
	}
	diff := holdingDiff(before, after)
	return before, after, diff, nil
}

func (s CorrectionService) buildAccountCorrection(ctx context.Context, tx repository.CorrectionRepository, input CorrectionInput, lock bool) (accountCorrectionState, accountCorrectionState, map[string]FieldDiff, string, error) {
	var accountErr error
	if lock {
		_, accountErr = tx.GetNormalAccount(ctx, input.AccountID)
	} else {
		_, accountErr = tx.GetNormalAccountRead(ctx, input.AccountID)
	}
	if accountErr != nil {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", mapRepositoryError(accountErr, "ACCOUNT_NOT_FOUND", "账户不存在或已停用")
	}
	if input.CorrectedTotalAssets == nil {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", apierrors.New("CORRECTION_VALUE_EMPTY", "账户校正必须填写校正后总资产")
	}
	if err := validateAccountCorrectionAction(input); err != nil {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", err
	}
	adjustmentType := accountCorrectionAdjustmentType(input)
	correctedTotal, err := normalizeMoneyPtr(input.CorrectedTotalAssets, false, 4, "CORRECTION_AMOUNT_INVALID", "校正金额格式错误")
	if err != nil {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", err
	}
	nonCash, cash, cashHoldingID, err := s.accountSums(ctx, tx, input.AccountID, lock)
	if err != nil {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", err
	}
	currentTotal := nonCash.Add(cash)
	targetCash := mustDecimal(*correctedTotal).Sub(nonCash)
	adjustmentAmount := currentTotal.Sub(mustDecimal(*correctedTotal))
	before := accountCorrectionState{
		AccountID: input.AccountID, NonCashHoldingSum: nonCash.StringFixed(4),
		CashHoldingID: cashHoldingID, CashBalance: cash.StringFixed(4), CalculatedTotalAssets: currentTotal.StringFixed(4),
	}
	after := accountCorrectionState{
		AccountID: input.AccountID, NonCashHoldingSum: nonCash.StringFixed(4), CashHoldingID: cashHoldingID,
		CashBalance: targetCash.StringFixed(4), CalculatedTotalAssets: mustDecimal(*correctedTotal).StringFixed(4),
		CorrectedTotalAssets: correctedTotal,
	}
	if adjustmentType != "cash_balance" && adjustmentType != "consume" {
		unapplied := mustDecimal(*correctedTotal).Sub(currentTotal).StringFixed(4)
		after.CashBalance = before.CashBalance
		after.CalculatedTotalAssets = before.CalculatedTotalAssets
		after.UnappliedDifference = &unapplied
	}
	if adjustmentType == "cash_balance" && targetCash.IsNegative() {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", apierrors.New("ACCOUNT_CASH_NEGATIVE", "现金校正不能把现金设置为负数，请选择消费/取用、数据错误或其他调整")
	}
	if adjustmentType != "cash_balance" && targetCash.IsNegative() && strings.TrimSpace(input.SourceRemark) == "" {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", apierrors.New("ACCOUNT_ADJUSTMENT_REASON_REQUIRED", "账户总资产小于非现金持仓合计时，必须填写差异处理原因")
	}
	if adjustmentType == "consume" && !adjustmentAmount.IsPositive() {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", apierrors.New("ACCOUNT_ADJUSTMENT_AMOUNT_INVALID", "消费/取用只适用于券商/App 总资产低于系统计算值的场景")
	}
	if adjustmentType == "consume" && strings.TrimSpace(input.SourceRemark) == "" {
		return accountCorrectionState{}, accountCorrectionState{}, nil, "", apierrors.New("ACCOUNT_ADJUSTMENT_REASON_REQUIRED", "消费/取用校正必须填写原因")
	}
	diff := accountDiff(before, after)
	return before, after, diff, adjustmentAmount.Abs().StringFixed(4), nil
}

func (s CorrectionService) accountSums(ctx context.Context, tx repository.CorrectionRepository, accountID uint64, lock bool) (decimal.Decimal, decimal.Decimal, *uint64, error) {
	cashAssetID, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return decimal.Zero, decimal.Zero, nil, mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	var holdings []holding.Holding
	if lock {
		holdings, err = tx.ListActiveHoldingsByAccount(ctx, accountID)
	} else {
		holdings, err = tx.ListActiveHoldingsByAccountRead(ctx, accountID)
	}
	if err != nil {
		return decimal.Zero, decimal.Zero, nil, err
	}
	nonCash := decimal.Zero
	cash := decimal.Zero
	var cashHoldingID *uint64
	for _, item := range holdings {
		value := mustDecimal(item.MarketValue)
		if item.AssetID == cashAssetID {
			cash = cash.Add(value)
			id := item.ID
			cashHoldingID = &id
		} else {
			nonCash = nonCash.Add(value)
		}
	}
	return nonCash, cash, cashHoldingID, nil
}

func (s CorrectionService) setCashBalance(ctx context.Context, tx repository.CorrectionRepository, accountID uint64, target decimal.Decimal) error {
	cashAssetID, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	item, err := tx.FindCashHoldingForUpdate(ctx, accountID, cashAssetID)
	if repository.IsNotFound(err) {
		item = holding.Holding{
			AccountID: accountID, AssetID: cashAssetID, Currency: "CNY", ExchangeRate: "1",
			MarketValue: target.StringFixed(4), Status: "holding", Source: "correction_cash",
		}
		return tx.CreateHolding(ctx, &item)
	}
	if err != nil {
		return err
	}
	item.MarketValue = target.StringFixed(4)
	item.Status = "holding"
	return tx.SaveHolding(ctx, &item)
}

func (s CorrectionService) ensureNoLaterHoldingMutation(ctx context.Context, tx repository.CorrectionRepository, holdingID uint64, accountID uint64, assetID uint64, date string) error {
	hasLater, err := tx.HasLaterEffectiveHoldingCorrection(ctx, holdingID, date)
	if err != nil {
		return err
	}
	if hasLater {
		return apierrors.New("CORRECTION_BEFORE_LATER_CORRECTION", "该日期之后已有有效持仓校正，请先作废后续校正或新增更新日期的校正")
	}
	hasLaterTransaction, err := tx.HasLaterNormalHoldingTransactionAfterDate(ctx, accountID, assetID, date)
	if err != nil {
		return err
	}
	if hasLaterTransaction {
		return apierrors.New("CORRECTION_BEFORE_LATER_TRANSACTION", "该日期之后已有正常交易，请先处理后续交易或新增更新日期的校正")
	}
	return nil
}

func (s CorrectionService) ensureNoLaterAccountMutation(ctx context.Context, tx repository.CorrectionRepository, accountID uint64, date string) error {
	hasLater, err := tx.HasLaterEffectiveAccountCorrection(ctx, accountID, date)
	if err != nil {
		return err
	}
	if hasLater {
		return apierrors.New("CORRECTION_BEFORE_LATER_CORRECTION", "该日期之后已有有效账户校正，请先作废后续校正或新增更新日期的校正")
	}
	hasLaterTransaction, err := tx.HasLaterNormalAccountTransactionAfterDate(ctx, accountID, date)
	if err != nil {
		return err
	}
	if hasLaterTransaction {
		return apierrors.New("CORRECTION_BEFORE_LATER_TRANSACTION", "该日期之后已有正常交易，请先处理后续交易或新增更新日期的校正")
	}
	hasLaterFlow, err := tx.HasLaterNormalAccountCapitalFlowAfterDate(ctx, accountID, date)
	if err != nil {
		return err
	}
	if hasLaterFlow {
		return apierrors.New("CORRECTION_BEFORE_LATER_TRANSACTION", "该日期之后已有正常资金流水，请先处理后续流水或新增更新日期的校正")
	}
	return nil
}

func (s CorrectionService) restoreHoldingAfterVoid(ctx context.Context, tx repository.CorrectionRepository, item correctiondomain.Correction) error {
	if item.HoldingID == nil {
		return nil
	}
	current, err := tx.GetHoldingForUpdate(ctx, *item.HoldingID)
	if err != nil {
		return mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	anchor, anchorErr := tx.LatestEffectiveHoldingCorrection(ctx, *item.HoldingID, item.ID)
	var restored holding.Holding
	replayFrom := ""
	var replayAfterTransactionID *uint64
	includeReplayDate := false
	if anchorErr == nil {
		restored, err = holdingFromJSON(anchor.AfterJSON)
		replayFrom = anchor.CorrectionDate
		replayAfterTransactionID = anchor.AnchorTransactionID
		includeReplayDate = anchor.AnchorTransactionID == nil
	} else if repository.IsNotFound(anchorErr) {
		hasVoidedBeforeAnchor, err := tx.HasVoidedTransactionOnOrBefore(ctx, item.AccountID, current.AssetID, item.CorrectionDate)
		if err != nil {
			return err
		}
		if hasVoidedBeforeAnchor {
			setupJSON, setupDate, setupErr := tx.GetSetupInitialHoldingAnchor(ctx, current.ID)
			if setupErr == nil {
				restored, err = holdingFromJSON(setupJSON)
				replayFrom = setupDate
				includeReplayDate = true
			} else if repository.IsNotFound(setupErr) {
				restored = zeroHoldingFrom(current)
			} else {
				return setupErr
			}
		} else {
			restored, err = holdingFromJSON(item.BeforeJSON)
			replayFrom, replayAfterTransactionID, includeReplayDate = replayPlanFromVoidedCorrectionBeforeState(item)
		}
	} else {
		return anchorErr
	}
	if err != nil {
		return err
	}
	restored, err = s.replayHoldingTransactions(ctx, tx, restored, replayFrom, replayAfterTransactionID, includeReplayDate)
	if err != nil {
		return err
	}
	restored.ID = current.ID
	restored.CreatedAt = current.CreatedAt
	return tx.SaveHolding(ctx, &restored)
}

func replayPlanFromVoidedCorrectionBeforeState(item correctiondomain.Correction) (string, *uint64, bool) {
	return item.CorrectionDate, item.AnchorTransactionID, item.AnchorTransactionID == nil
}

func (s CorrectionService) replayHoldingTransactions(ctx context.Context, tx repository.CorrectionRepository, base holding.Holding, dateFrom string, afterTransactionID *uint64, includeDate bool) (holding.Holding, error) {
	items, err := tx.ListNormalTransactionsForRebuild(ctx, base.AccountID, base.AssetID, dateFrom, afterTransactionID, includeDate)
	if err != nil {
		return holding.Holding{}, err
	}
	result := base
	for _, item := range items {
		amount := mustDecimal(item.Amount)
		fee := mustDecimal(item.Fee)
		switch item.TxType {
		case "buy":
			result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
			cost := optionalDecimal(result.CostAmount).Add(amount).Add(fee)
			result.CostAmount = decimalPtr(cost, 4)
			result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
			setTransactionLatestPrice(&result, item.Price)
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
			soldCost := decimal.Zero
			if result.CostAmount != nil && oldCost.IsPositive() {
				soldCost = oldCost.Mul(sellQty).Div(oldQty)
				nextCost := oldCost.Sub(soldCost)
				result.CostAmount = decimalPtr(nextCost, 4)
			}
			remainingQty := oldQty.Sub(sellQty)
			result.Quantity = decimalPtr(remainingQty, 8)
			result.MarketValue = oldMarket.Mul(remainingQty).Div(oldQty).StringFixed(4)
			setTransactionLatestPrice(&result, item.Price)
			if remainingQty.IsZero() {
				result.Status = "cleared"
			}
		case "dividend":
			if item.DividendType == "reinvest" {
				result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
				cost := optionalDecimal(result.CostAmount).Add(amount)
				result.CostAmount = decimalPtr(cost, 4)
				result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
				setTransactionLatestPrice(&result, item.Price)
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

func zeroHoldingFrom(item holding.Holding) holding.Holding {
	zero := "0.00000000"
	return holding.Holding{
		AccountID: item.AccountID, AssetID: item.AssetID, Currency: item.Currency, ExchangeRate: item.ExchangeRate,
		Quantity: &zero, MarketValue: "0.0000", CostAmount: decimalPtr(decimal.Zero, 4),
		FloatingPNL: decimalPtr(decimal.Zero, 4), Status: "cleared", Source: "correction_rebuild",
	}
}

func (s CorrectionService) restoreAccountAfterVoid(ctx context.Context, tx repository.CorrectionRepository, item correctiondomain.Correction) error {
	anchor, err := tx.LatestEffectiveAccountCorrection(ctx, item.AccountID, item.ID)
	var state accountCorrectionState
	replayFrom := item.CorrectionDate
	var replayAfterTransactionID *uint64
	var replayAfterCapitalFlowID *uint64
	includeReplayTransactionDate := false
	includeReplayCapitalFlowDate := false
	if err == nil {
		state, err = accountStateFromJSON(anchor.AfterJSON)
		replayFrom = anchor.CorrectionDate
		replayAfterTransactionID = anchor.AnchorTransactionID
		includeReplayTransactionDate = anchor.AnchorTransactionID == nil
		replayAfterCapitalFlowID = anchor.AnchorCapitalFlowID
		includeReplayCapitalFlowDate = anchor.AnchorCapitalFlowID == nil
	} else if repository.IsNotFound(err) {
		state, err = accountStateFromJSON(item.BeforeJSON)
		replayAfterTransactionID = item.AnchorTransactionID
		includeReplayTransactionDate = item.AnchorTransactionID == nil
		replayAfterCapitalFlowID = item.AnchorCapitalFlowID
		includeReplayCapitalFlowDate = item.AnchorCapitalFlowID == nil
	} else {
		return err
	}
	if err != nil {
		return err
	}
	cash, err := s.replayAccountCashEvents(ctx, tx, item.AccountID, mustDecimal(state.CashBalance), replayFrom, replayAfterTransactionID, includeReplayTransactionDate, replayAfterCapitalFlowID, includeReplayCapitalFlowDate)
	if err != nil {
		return err
	}
	return s.setCashBalance(ctx, tx, item.AccountID, cash)
}

func (s CorrectionService) replayAccountCashEvents(ctx context.Context, tx repository.CorrectionRepository, accountID uint64, baseCash decimal.Decimal, dateFrom string, afterTransactionID *uint64, includeTransactionDate bool, afterCapitalFlowID *uint64, includeCapitalFlowDate bool) (decimal.Decimal, error) {
	result := baseCash
	transactions, err := tx.ListNormalAccountTransactionsForCashRebuild(ctx, accountID, dateFrom, afterTransactionID, includeTransactionDate)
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
	flows, err := tx.ListNormalCapitalFlowsForCashRebuild(ctx, accountID, dateFrom, afterCapitalFlowID, includeCapitalFlowDate)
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

func (s CorrectionService) voidGeneratedCapitalFlow(ctx context.Context, tx repository.CorrectionRepository, item correctiondomain.Correction, reason string) error {
	if item.GeneratedCapitalFlowID == nil {
		return nil
	}
	_, err := NewTransactionService(tx.TransactionRepository()).voidCapitalFlowInTx(ctx, tx.TransactionRepository(), *item.GeneratedCapitalFlowID, VoidInput{VoidReason: reason})
	if err != nil {
		if apiErr, ok := err.(apierrors.APIError); ok && apiErr.Code == "CAPITAL_FLOW_ALREADY_VOIDED" {
			return nil
		}
		return err
	}
	return nil
}

func validateCorrectionBase(input CorrectionInput) error {
	if strings.TrimSpace(input.CorrectionDate) == "" {
		return apierrors.New("CORRECTION_DATE_REQUIRED", "校正日期必填")
	}
	if _, err := time.Parse("2006-01-02", input.CorrectionDate); err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	if strings.TrimSpace(input.Source) == "" {
		return apierrors.New("CORRECTION_SOURCE_REQUIRED", "校正来源必填")
	}
	if input.AccountID == 0 {
		return apierrors.New("CORRECTION_TARGET_REQUIRED", "校正对象必填")
	}
	exchangeRate := defaultString(input.ExchangeRate, "1")
	if !validDecimal(exchangeRate) {
		return apierrors.New("DECIMAL_INVALID", "金额或汇率格式错误")
	}
	return nil
}

func (s CorrectionService) validateSettlementYearOpen(ctx context.Context, tx repository.CorrectionRepository, date string) error {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	hasSettlement, err := tx.HasConfirmedSettlementForYear(ctx, parsed.Year())
	if err != nil {
		return err
	}
	if hasSettlement {
		return apierrors.New("SETTLEMENT_YEAR_LOCKED", "该年份年度分账已确认，请先作废年度分账后再修改校正记录")
	}
	hasYearEndSnapshot, err := tx.HasConfirmedYearEndSnapshotForYear(ctx, parsed.Year())
	if err != nil {
		return err
	}
	if hasYearEndSnapshot {
		return apierrors.New("YEAR_END_SNAPSHOT_LOCKED", "该年份年末快照已确认，请先重建或作废年末快照后再修改校正记录")
	}
	hasConfirmedSnapshot, err := tx.HasConfirmedSnapshotOnOrAfterDate(ctx, date)
	if err != nil {
		return err
	}
	if hasConfirmedSnapshot {
		return apierrors.New("SNAPSHOT_LOCKED", "该日期之后已有已确认快照，请先重建或作废相关快照后再修改校正记录")
	}
	return nil
}

func correctionConsumeOwnership(input CorrectionInput) (string, error) {
	return validateCapitalFlowOwnership("external_out", input.OwnershipType)
}

func validateAccountCorrectionAction(input CorrectionInput) error {
	adjustmentType := accountCorrectionAdjustmentType(input)
	if adjustmentType == "" {
		return apierrors.New("ACCOUNT_ADJUSTMENT_TYPE_REQUIRED", "账户差异处理方式必填")
	}
	if !validAccountAdjustmentType(adjustmentType) {
		return apierrors.New("ACCOUNT_ADJUSTMENT_TYPE_INVALID", "账户差异处理方式不支持")
	}
	if adjustmentType == "consume" {
		_, err := correctionConsumeOwnership(input)
		return err
	}
	return nil
}

func accountCorrectionAdjustmentType(input CorrectionInput) string {
	return strings.TrimSpace(input.AdjustmentType)
}

func markHoldingCorrected(item *holding.Holding, source string) {
	source = strings.TrimSpace(source)
	if source == "" {
		source = "manual"
	}
	next := "correction_" + source
	if len(next) > 32 {
		next = next[:32]
	}
	item.Source = next
	now := time.Now().Format("2006-01-02 15:04:05")
	item.LastConfirmedAt = &now
}

func buildCorrection(input CorrectionInput, before holding.Holding, after holding.Holding, diff map[string]FieldDiff) correctiondomain.Correction {
	diffJSON := mustMarshal(diff)
	beforeJSON := mustMarshal(before)
	afterJSON := mustMarshal(after)
	assetID := after.AssetID
	return correctiondomain.Correction{
		CorrectionType: input.CorrectionType, AccountID: input.AccountID, HoldingID: input.HoldingID, AssetID: &assetID,
		CorrectionDate: input.CorrectionDate, Source: input.Source, SourceRemark: input.SourceRemark,
		BeforeJSON: beforeJSON, AfterJSON: afterJSON, DiffJSON: diffJSON,
		Currency: defaultString(input.Currency, after.Currency), ExchangeRate: defaultString(input.ExchangeRate, after.ExchangeRate),
		CorrectedMarketValueNative: input.CorrectedMarketValueNative, CorrectedCostAmountNative: input.CorrectedCostAmountNative,
		CorrectedFloatingPNLNative: input.CorrectedFloatingPNLNative, CorrectedMarketValue: input.CorrectedMarketValue,
		CorrectedCostAmount: input.CorrectedCostAmount, CorrectedFloatingPNL: input.CorrectedFloatingPNL,
		CorrectedQuantity: input.CorrectedQuantity, CorrectedPrice: input.CorrectedPrice, Status: "effective",
	}
}

func buildAccountCorrectionRecord(input CorrectionInput, before accountCorrectionState, after accountCorrectionState, diff map[string]FieldDiff, adjustment string, flowID *uint64) correctiondomain.Correction {
	return correctiondomain.Correction{
		CorrectionType: "account", AccountID: input.AccountID, CorrectionDate: input.CorrectionDate,
		Source: input.Source, SourceRemark: input.SourceRemark, BeforeJSON: mustMarshal(before), AfterJSON: mustMarshal(after),
		DiffJSON: mustMarshal(diff), Currency: defaultString(input.Currency, "CNY"), ExchangeRate: defaultString(input.ExchangeRate, "1"),
		CorrectedTotalAssets: input.CorrectedTotalAssets, AdjustmentType: input.AdjustmentType,
		AdjustmentAmount: &adjustment, GeneratedCapitalFlowID: flowID, Status: "effective",
	}
}

func holdingDiff(before holding.Holding, after holding.Holding) map[string]FieldDiff {
	result := map[string]FieldDiff{}
	addDiff(result, "market_value", &before.MarketValue, &after.MarketValue, 4)
	addDiff(result, "cost_amount", before.CostAmount, after.CostAmount, 4)
	addDiff(result, "floating_pnl", before.FloatingPNL, after.FloatingPNL, 4)
	addDiff(result, "quantity", before.Quantity, after.Quantity, 8)
	addDiff(result, "latest_price", before.LatestPrice, after.LatestPrice, 8)
	addDiff(result, "market_value_native", before.MarketValueNative, after.MarketValueNative, 4)
	addDiff(result, "cost_amount_native", before.CostAmountNative, after.CostAmountNative, 4)
	addDiff(result, "floating_pnl_native", before.FloatingPNLNative, after.FloatingPNLNative, 4)
	return result
}

func accountDiff(before accountCorrectionState, after accountCorrectionState) map[string]FieldDiff {
	result := map[string]FieldDiff{}
	addDiff(result, "corrected_total_assets", &before.CalculatedTotalAssets, after.CorrectedTotalAssets, 4)
	addDiff(result, "cash_balance", &before.CashBalance, &after.CashBalance, 4)
	addDiff(result, "calculated_total_assets", &before.CalculatedTotalAssets, &after.CalculatedTotalAssets, 4)
	if after.UnappliedDifference != nil {
		zero := "0.0000"
		addDiff(result, "unapplied_difference", &zero, after.UnappliedDifference, 4)
	}
	return result
}

func addDiff(target map[string]FieldDiff, field string, before *string, after *string, places int32) {
	if stringPtrEqual(before, after) {
		return
	}
	item := FieldDiff{Before: before, After: after}
	if before != nil && after != nil {
		beforeDecimal, beforeErr := decimal.NewFromString(*before)
		afterDecimal, afterErr := decimal.NewFromString(*after)
		if beforeErr == nil && afterErr == nil {
			diff := afterDecimal.Sub(beforeDecimal).StringFixed(places)
			item.Diff = &diff
		}
	}
	target[field] = item
}

func assignOptional(target **string, value *string, changed *bool) {
	if value == nil {
		return
	}
	next := strings.TrimSpace(*value)
	*target = &next
	*changed = true
}

func normalizeMoneyPtr(value *string, allowNegative bool, places int32, code string, message string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := decimal.NewFromString(strings.TrimSpace(*value))
	if err != nil || (!allowNegative && parsed.IsNegative()) {
		return nil, apierrors.New(code, message)
	}
	result := parsed.StringFixed(places)
	return &result, nil
}

func updateReturnRateFromFloating(item *holding.Holding) {
	if item.CostAmount == nil || item.FloatingPNL == nil {
		item.ReturnRate = nil
		return
	}
	item.ReturnRate = holding.CalculateReturnRate(item.CostAmount, item.FloatingPNL)
}

func clearHoldingFinancialState(item *holding.Holding) {
	zero4 := decimalPtr(decimal.Zero, 4)
	item.MarketValue = "0.0000"
	item.MarketValueNative = zero4
	item.CostAmountNative = zero4
	item.FloatingPNLNative = zero4
	item.CostAmount = zero4
	item.FloatingPNL = zero4
	item.ReturnRate = nil
	item.LatestPrice = nil
}

func stringPtrEqual(left *string, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func validAccountAdjustmentType(value string) bool {
	switch value {
	case "cash_balance", "consume", "error_fix", "missing_fee", "other":
		return true
	default:
		return false
	}
}

func holdingFromJSON(value string) (holding.Holding, error) {
	var item holding.Holding
	if err := json.Unmarshal([]byte(value), &item); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func accountStateFromJSON(value string) (accountCorrectionState, error) {
	var item accountCorrectionState
	if err := json.Unmarshal([]byte(value), &item); err != nil {
		return accountCorrectionState{}, err
	}
	return item, nil
}

func decodeDiff(value string) map[string]FieldDiff {
	var diff map[string]FieldDiff
	if err := json.Unmarshal([]byte(value), &diff); err != nil {
		return map[string]FieldDiff{}
	}
	return diff
}

func mustMarshal(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}

func writeCorrectionAudit(ctx context.Context, tx repository.CorrectionRepository, entityType string, entityID uint64, action string, before any, after any, diffJSON string, remark string) error {
	return tx.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: mustMarshal(before), AfterJSON: mustMarshal(after), DiffJSON: diffJSON, Remark: remark,
	})
}
