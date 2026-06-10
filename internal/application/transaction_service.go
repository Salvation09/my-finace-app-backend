package application

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type TransactionInput struct {
	TxType       string  `json:"tx_type"`
	AccountID    uint64  `json:"account_id"`
	AssetID      uint64  `json:"asset_id"`
	TxDate       string  `json:"tx_date"`
	Currency     string  `json:"currency"`
	ExchangeRate string  `json:"exchange_rate"`
	AmountNative *string `json:"amount_native"`
	FeeNative    *string `json:"fee_native"`
	Amount       string  `json:"amount"`
	Quantity     *string `json:"quantity"`
	Price        *string `json:"price"`
	Fee          string  `json:"fee"`
	DividendType string  `json:"dividend_type"`
	Reason       string  `json:"reason"`
	Expectation  string  `json:"expectation"`
	RiskNote     string  `json:"risk_note"`
	Emotion      string  `json:"emotion"`
}

type VoidInput struct {
	VoidReason string `json:"void_reason"`
}

type TransactionUpdateInput struct {
	Reason       string `json:"reason"`
	Expectation  string `json:"expectation"`
	RiskNote     string `json:"risk_note"`
	Emotion      string `json:"emotion"`
	ReviewStatus string `json:"review_status"`
}

type TransactionResult struct {
	TransactionID uint64           `json:"transaction_id"`
	HoldingID     *uint64          `json:"holding_id"`
	Holding       *holding.Holding `json:"holding"`
	Warnings      []string         `json:"warnings"`
}

type CapitalFlowInput struct {
	FlowType      string  `json:"flow_type"`
	OwnershipType string  `json:"ownership_type"`
	FromAccountID *uint64 `json:"from_account_id"`
	ToAccountID   *uint64 `json:"to_account_id"`
	Currency      string  `json:"currency"`
	ExchangeRate  string  `json:"exchange_rate"`
	AmountNative  *string `json:"amount_native"`
	Amount        string  `json:"amount"`
	FlowDate      string  `json:"flow_date"`
	ReasonType    string  `json:"reason_type"`
	Remark        string  `json:"remark"`
}

type CapitalFlowResult struct {
	CapitalFlowID uint64   `json:"capital_flow_id"`
	Warnings      []string `json:"warnings"`
}

type TransactionService struct {
	transactions repository.TransactionRepository
}

func NewTransactionService(transactions repository.TransactionRepository) TransactionService {
	return TransactionService{transactions: transactions}
}

func (s TransactionService) ListTransactions(ctx context.Context, filters repository.TransactionFilters) (ListResult[txdomain.Transaction], error) {
	items, err := s.transactions.ListTransactions(ctx, filters)
	if err != nil {
		return ListResult[txdomain.Transaction]{}, err
	}
	return listResult(items), nil
}

func (s TransactionService) GetTransaction(ctx context.Context, id uint64) (txdomain.Transaction, error) {
	item, err := s.transactions.GetTransaction(ctx, id)
	return item, mapRepositoryError(err, "TRANSACTION_NOT_FOUND", "交易不存在")
}

func (s TransactionService) UpdateTransaction(ctx context.Context, id uint64, input TransactionUpdateInput) (txdomain.Transaction, error) {
	var result txdomain.Transaction
	err := s.transactions.Transaction(ctx, func(tx repository.TransactionRepository) error {
		item, err := tx.GetTransactionForUpdate(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "TRANSACTION_NOT_FOUND", "交易不存在")
		}
		if item.Status != "normal" {
			return apierrors.New("TRANSACTION_STATUS_INVALID", "只能修改正常状态的交易")
		}
		before := item
		updated, err := applyTransactionMetadataUpdate(item, input)
		if err != nil {
			return err
		}
		if err := tx.SaveTransaction(ctx, &updated); err != nil {
			return err
		}
		if err := writeTransactionAudit(ctx, tx, "transaction", updated.ID, "transaction_metadata_updated", before, updated, input.Reason); err != nil {
			return err
		}
		result = updated
		return nil
	})
	return result, err
}

func (s TransactionService) CreateTransaction(ctx context.Context, input TransactionInput) (TransactionResult, error) {
	var result TransactionResult
	err := s.transactions.Transaction(ctx, func(tx repository.TransactionRepository) error {
		if err := s.validateTradeDate(ctx, tx, input.TxDate); err != nil {
			return err
		}
		if err := s.validateSettlementYearOpen(ctx, tx, input.TxDate); err != nil {
			return err
		}
		if _, err := tx.GetNormalAccount(ctx, input.AccountID); err != nil {
			return mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在或已停用")
		}
		assetItem, err := tx.GetAsset(ctx, input.AssetID)
		if err != nil {
			return mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
		}
		if isSystemCashAsset(assetItem.Market, assetItem.Code) {
			return apierrors.New("SYSTEM_CASH_ASSET_FORBIDDEN", "系统现金标的只能由资金流水和现金同步机制维护")
		}
		if err := validateAssetForTransaction(ctx, tx, input, assetItem); err != nil {
			return err
		}
		amount, fee, err := parseAmountFee(input.Amount, input.Fee)
		if err != nil {
			return err
		}
		if err := normalizeTransactionDecimals(&input); err != nil {
			return err
		}
		if (input.TxType == "buy" || input.TxType == "sell") && strings.TrimSpace(input.Reason) == "" {
			return apierrors.New("TX_REASON_REQUIRED", "买入/卖出理由必填")
		}
		if err := s.validateNewTransactionCorrectionAnchors(ctx, tx, input); err != nil {
			return err
		}

		var holdingItem *holding.Holding
		var cashDelta decimal.Decimal
		warnings := make([]string, 0)

		switch input.TxType {
		case "buy":
			updated, err := s.applyBuy(ctx, tx, input, assetItem.Currency, amount, fee)
			if err != nil {
				return err
			}
			holdingItem = &updated
			cashDelta = amount.Add(fee).Neg()
		case "sell":
			beforeHolding, updated, soldCost, realizedPNL, err := s.applySell(ctx, tx, input, amount, fee)
			if err != nil {
				return err
			}
			holdingItem = &updated
			inputCost := soldCost
			inputRealized := realizedPNL
			input.Amount = amount.StringFixed(4)
			input.Fee = fee.StringFixed(4)
			txItem := buildTransaction(input, updated.ID, inputCost, inputRealized)
			if err := tx.CreateTransaction(ctx, &txItem); err != nil {
				return err
			}
			cashWarnings, err := s.updateCash(ctx, tx, input.AccountID, amount.Sub(fee))
			if err != nil {
				return err
			}
			warnings = append(warnings, cashWarnings...)
			if err := writeTransactionAudit(ctx, tx, "transaction", txItem.ID, "transaction_created", nil, txItem, ""); err != nil {
				return err
			}
			if err := writeTransactionAudit(ctx, tx, "holding", updated.ID, "transaction_sell_applied", beforeHolding, updated, transactionAuditRef(txItem.ID)); err != nil {
				return err
			}
			result = TransactionResult{TransactionID: txItem.ID, HoldingID: txItem.HoldingID, Holding: holdingItem, Warnings: warnings}
			return nil
		case "dividend":
			if isShareChangingDividendType(input.DividendType) {
				updated, err := s.applyDividendReinvest(ctx, tx, input, assetItem.Currency, amount)
				if err != nil {
					return err
				}
				holdingItem = &updated
				cashDelta = decimal.Zero
			} else {
				existing, err := tx.FindActiveHolding(ctx, input.AccountID, input.AssetID)
				if err == nil {
					holdingItem = &existing
				} else if !repository.IsNotFound(err) {
					return err
				}
				cashDelta = amount
			}
		case "interest":
			cashDelta = amount
		case "fee":
			cashDelta = amount.Neg()
		default:
			return apierrors.New("TX_TYPE_INVALID", "交易类型不支持")
		}

		var holdingID uint64
		var holdingIDPtr *uint64
		if holdingItem != nil {
			holdingID = holdingItem.ID
			holdingIDPtr = &holdingID
		}
		input.Amount = amount.StringFixed(4)
		input.Fee = fee.StringFixed(4)
		txItem := buildTransaction(input, holdingID, nil, nil)
		txItem.HoldingID = holdingIDPtr
		if err := tx.CreateTransaction(ctx, &txItem); err != nil {
			return err
		}
		cashWarnings, err := s.updateCash(ctx, tx, input.AccountID, cashDelta)
		if err != nil {
			return err
		}
		warnings = append(warnings, cashWarnings...)
		if err := writeTransactionAudit(ctx, tx, "transaction", txItem.ID, "transaction_created", nil, txItem, ""); err != nil {
			return err
		}
		result = TransactionResult{TransactionID: txItem.ID, HoldingID: txItem.HoldingID, Holding: holdingItem, Warnings: warnings}
		return nil
	})
	return result, err
}

func validateAssetForTransaction(ctx context.Context, tx repository.TransactionRepository, input TransactionInput, assetItem asset.Asset) error {
	if assetItem.Status == "normal" {
		return nil
	}
	requiresExistingHolding := false
	switch input.TxType {
	case "sell", "fee":
		requiresExistingHolding = true
	case "dividend":
		requiresExistingHolding = !isShareChangingDividendType(input.DividendType)
	}
	if !requiresExistingHolding {
		return apierrors.New("ASSET_DISABLED_FOR_NEW_TRANSACTION", "标的已停用，不能新增买入、复投或无持仓交易")
	}
	if _, err := tx.FindActiveHolding(ctx, input.AccountID, input.AssetID); err != nil {
		return mapRepositoryError(err, "ASSET_DISABLED_NO_ACTIVE_HOLDING", "标的已停用且当前账户没有可处理的持仓")
	}
	return nil
}

func (s TransactionService) VoidTransaction(ctx context.Context, id uint64, input VoidInput) (TransactionResult, error) {
	var result TransactionResult
	err := s.transactions.Transaction(ctx, func(tx repository.TransactionRepository) error {
		if strings.TrimSpace(input.VoidReason) == "" {
			return apierrors.New("VOID_REASON_REQUIRED", "作废原因必填")
		}
		txItem, err := tx.GetTransaction(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "TRANSACTION_NOT_FOUND", "交易不存在")
		}
		if txItem.Status != "normal" {
			return apierrors.New("TRANSACTION_ALREADY_VOIDED", "交易已作废")
		}
		if err := s.validateSettlementYearOpen(ctx, tx, txItem.TxDate); err != nil {
			return err
		}
		before := txItem
		warnings := make([]string, 0)
		var holdingItem *holding.Holding

		now := time.Now()
		txItem.Status = "voided"
		txItem.VoidReason = input.VoidReason
		txItem.VoidedAt = &now
		if err := tx.SaveTransaction(ctx, &txItem); err != nil {
			return err
		}
		if err := writeTransactionAudit(ctx, tx, "transaction", txItem.ID, "transaction_voided", before, txItem, input.VoidReason); err != nil {
			return err
		}
		if transactionAffectsHolding(txItem) {
			updated, err := s.rebuildHoldingAfterTransactionVoid(ctx, tx, txItem)
			if err != nil {
				return err
			}
			holdingItem = &updated
		}
		if transactionItemAffectsCash(txItem) {
			cashWarnings, err := s.rebuildAccountCashAfterTransactionVoid(ctx, tx, txItem.AccountID)
			if err != nil {
				return err
			}
			warnings = append(warnings, cashWarnings...)
		}
		holdingID := txItem.HoldingID
		if holdingItem != nil {
			id := holdingItem.ID
			holdingID = &id
		}
		result = TransactionResult{TransactionID: txItem.ID, HoldingID: holdingID, Holding: holdingItem, Warnings: warnings}
		return nil
	})
	return result, err
}

func (s TransactionService) ListCapitalFlows(ctx context.Context, filters repository.CapitalFlowFilters) (ListResult[txdomain.CapitalFlow], error) {
	items, err := s.transactions.ListCapitalFlows(ctx, filters)
	if err != nil {
		return ListResult[txdomain.CapitalFlow]{}, err
	}
	return listResult(items), nil
}

func (s TransactionService) GetCapitalFlow(ctx context.Context, id uint64) (txdomain.CapitalFlow, error) {
	item, err := s.transactions.GetCapitalFlow(ctx, id)
	return item, mapRepositoryError(err, "CAPITAL_FLOW_NOT_FOUND", "资金流水不存在")
}

func (s TransactionService) CreateCapitalFlow(ctx context.Context, input CapitalFlowInput) (CapitalFlowResult, error) {
	var result CapitalFlowResult
	err := s.transactions.Transaction(ctx, func(tx repository.TransactionRepository) error {
		created, err := s.createCapitalFlowInTx(ctx, tx, input)
		if err != nil {
			return err
		}
		result = created
		return nil
	})
	return result, err
}

func (s TransactionService) createCapitalFlowInTx(ctx context.Context, tx repository.TransactionRepository, input CapitalFlowInput) (CapitalFlowResult, error) {
	if err := s.validateTradeDate(ctx, tx, input.FlowDate); err != nil {
		return CapitalFlowResult{}, err
	}
	if err := s.validateSettlementYearOpen(ctx, tx, input.FlowDate); err != nil {
		return CapitalFlowResult{}, err
	}
	amount, err := parsePositiveDecimal(input.Amount, "CAPITAL_FLOW_AMOUNT_INVALID", "资金流水金额格式错误")
	if err != nil {
		return CapitalFlowResult{}, err
	}
	if err := normalizeCapitalFlowDecimals(&input); err != nil {
		return CapitalFlowResult{}, err
	}
	ownershipType, err := validateCapitalFlowOwnership(input.FlowType, input.OwnershipType)
	if err != nil {
		return CapitalFlowResult{}, err
	}
	input.OwnershipType = ownershipType
	if err := s.validateNewCapitalFlowCorrectionAnchors(ctx, tx, input); err != nil {
		return CapitalFlowResult{}, err
	}
	warnings := make([]string, 0)
	switch input.FlowType {
	case "external_in":
		if input.ToAccountID == nil {
			return CapitalFlowResult{}, apierrors.New("TO_ACCOUNT_REQUIRED", "外部投入必须选择转入账户")
		}
		if input.OwnershipType == "" {
			return CapitalFlowResult{}, apierrors.New("OWNERSHIP_TYPE_REQUIRED", "外部投入必须选择资金权属")
		}
		if _, err := tx.GetNormalAccount(ctx, *input.ToAccountID); err != nil {
			return CapitalFlowResult{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在或已停用")
		}
		cashWarnings, err := s.updateCash(ctx, tx, *input.ToAccountID, amount)
		if err != nil {
			return CapitalFlowResult{}, err
		}
		warnings = append(warnings, cashWarnings...)
	case "external_out":
		if input.FromAccountID == nil {
			return CapitalFlowResult{}, apierrors.New("FROM_ACCOUNT_REQUIRED", "外部取出必须选择转出账户")
		}
		if input.OwnershipType == "" {
			return CapitalFlowResult{}, apierrors.New("OWNERSHIP_TYPE_REQUIRED", "外部取出必须选择资金权属")
		}
		if _, err := tx.GetNormalAccount(ctx, *input.FromAccountID); err != nil {
			return CapitalFlowResult{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在或已停用")
		}
		cashWarnings, err := s.updateCash(ctx, tx, *input.FromAccountID, amount.Neg())
		if err != nil {
			return CapitalFlowResult{}, err
		}
		warnings = append(warnings, cashWarnings...)
	case "internal_transfer":
		if input.FromAccountID == nil || input.ToAccountID == nil {
			return CapitalFlowResult{}, apierrors.New("TRANSFER_ACCOUNT_REQUIRED", "内部划转必须选择转出和转入账户")
		}
		if *input.FromAccountID == *input.ToAccountID {
			return CapitalFlowResult{}, apierrors.New("TRANSFER_ACCOUNT_SAME", "转出账户和转入账户不能相同")
		}
		if err := tx.LockNormalAccounts(ctx, *input.FromAccountID, *input.ToAccountID); err != nil {
			return CapitalFlowResult{}, mapRepositoryError(err, "TRANSFER_ACCOUNT_NOT_FOUND", "转出或转入账户不存在或已停用")
		}
		outWarnings, err := s.updateCash(ctx, tx, *input.FromAccountID, amount.Neg())
		if err != nil {
			return CapitalFlowResult{}, err
		}
		inWarnings, err := s.updateCash(ctx, tx, *input.ToAccountID, amount)
		if err != nil {
			return CapitalFlowResult{}, err
		}
		warnings = append(warnings, outWarnings...)
		warnings = append(warnings, inWarnings...)
	default:
		return CapitalFlowResult{}, apierrors.New("CAPITAL_FLOW_TYPE_INVALID", "资金流水类型不支持")
	}
	flow := txdomain.CapitalFlow{
		FlowType: input.FlowType, OwnershipType: input.OwnershipType,
		FromAccountID: input.FromAccountID, ToAccountID: input.ToAccountID,
		Currency: defaultString(input.Currency, "CNY"), ExchangeRate: input.ExchangeRate,
		AmountNative: input.AmountNative, Amount: amount.StringFixed(4),
		FlowDate: input.FlowDate, ReasonType: input.ReasonType, Remark: input.Remark, Status: "normal",
	}
	if err := tx.CreateCapitalFlow(ctx, &flow); err != nil {
		return CapitalFlowResult{}, err
	}
	if input.OwnershipType == "my_equity" && (input.FlowType == "external_in" || input.FlowType == "external_out") {
		entryType := "contribution"
		entryAmount := amount.StringFixed(4)
		if input.FlowType == "external_out" {
			entryType = "withdrawal"
			entryAmount = amount.Neg().StringFixed(4)
		}
		equityEntry, beforeEquityEntry, err := tx.UpsertEquityEntryForCapitalFlow(ctx, flow.ID, flow.FlowDate, entryType, entryAmount, flow.Remark)
		if err != nil {
			return CapitalFlowResult{}, err
		}
		if err := writeEquityLedgerAudit(ctx, tx, equityEntry, equityLedgerAuditAction(equityEntry.EntryType, beforeEquityEntry == nil), beforeEquityEntry, flow.Remark); err != nil {
			return CapitalFlowResult{}, err
		}
	}
	if err := writeTransactionAudit(ctx, tx, "capital_flow", flow.ID, "capital_flow_created", nil, flow, input.Remark); err != nil {
		return CapitalFlowResult{}, err
	}
	return CapitalFlowResult{CapitalFlowID: flow.ID, Warnings: warnings}, nil
}

func (s TransactionService) VoidCapitalFlow(ctx context.Context, id uint64, input VoidInput) (CapitalFlowResult, error) {
	var result CapitalFlowResult
	err := s.transactions.Transaction(ctx, func(tx repository.TransactionRepository) error {
		voided, err := s.voidCapitalFlowInTx(ctx, tx, id, input)
		if err != nil {
			return err
		}
		result = voided
		return nil
	})
	return result, err
}

func (s TransactionService) voidCapitalFlowInTx(ctx context.Context, tx repository.TransactionRepository, id uint64, input VoidInput) (CapitalFlowResult, error) {
	if strings.TrimSpace(input.VoidReason) == "" {
		return CapitalFlowResult{}, apierrors.New("VOID_REASON_REQUIRED", "作废原因必填")
	}
	flow, err := tx.GetCapitalFlow(ctx, id)
	if err != nil {
		return CapitalFlowResult{}, mapRepositoryError(err, "CAPITAL_FLOW_NOT_FOUND", "资金流水不存在")
	}
	if flow.Status != "normal" {
		return CapitalFlowResult{}, apierrors.New("CAPITAL_FLOW_ALREADY_VOIDED", "资金流水已作废")
	}
	generatedByCorrection, err := tx.HasEffectiveCorrectionGeneratedCapitalFlow(ctx, flow.ID)
	if err != nil {
		return CapitalFlowResult{}, err
	}
	if generatedByCorrection {
		return CapitalFlowResult{}, apierrors.New("CAPITAL_FLOW_LINKED_TO_CORRECTION", "该资金流水由有效校正生成，请先作废对应校正")
	}
	if err := s.validateSettlementYearOpen(ctx, tx, flow.FlowDate); err != nil {
		return CapitalFlowResult{}, err
	}
	before := flow
	amount := mustDecimal(flow.Amount)
	warnings := make([]string, 0)
	reverseCash := func(accountID uint64, delta decimal.Decimal) error {
		anchored, err := tx.HasEffectiveAccountCorrectionAfterCapitalFlow(ctx, accountID, flow.FlowDate, flow.ID)
		if err != nil {
			return err
		}
		if anchored {
			return nil
		}
		cashWarnings, err := s.updateCash(ctx, tx, accountID, delta)
		if err != nil {
			return err
		}
		warnings = append(warnings, cashWarnings...)
		return nil
	}
	switch flow.FlowType {
	case "external_in":
		if flow.ToAccountID != nil {
			if err := reverseCash(*flow.ToAccountID, amount.Neg()); err != nil {
				return CapitalFlowResult{}, err
			}
		}
	case "external_out":
		if flow.FromAccountID != nil {
			if err := reverseCash(*flow.FromAccountID, amount); err != nil {
				return CapitalFlowResult{}, err
			}
		}
	case "internal_transfer":
		if flow.FromAccountID != nil {
			if err := reverseCash(*flow.FromAccountID, amount); err != nil {
				return CapitalFlowResult{}, err
			}
		}
		if flow.ToAccountID != nil {
			if err := reverseCash(*flow.ToAccountID, amount.Neg()); err != nil {
				return CapitalFlowResult{}, err
			}
		}
	}
	now := time.Now()
	flow.Status = "voided"
	flow.VoidReason = input.VoidReason
	flow.VoidedAt = &now
	if err := tx.SaveCapitalFlow(ctx, &flow); err != nil {
		return CapitalFlowResult{}, err
	}
	if flow.OwnershipType == "my_equity" && (flow.FlowType == "external_in" || flow.FlowType == "external_out") {
		entryType, entryAmount := capitalFlowReversalEntry(flow.FlowType, flow.Amount)
		equityEntry, beforeEquityEntry, err := tx.CreateEquityVoidEntryForCapitalFlow(ctx, flow.ID, flow.FlowDate, entryType, entryAmount, input.VoidReason)
		if err != nil {
			return CapitalFlowResult{}, err
		}
		if err := writeEquityLedgerAudit(ctx, tx, equityEntry, equityLedgerAuditAction(equityEntry.EntryType, beforeEquityEntry == nil), beforeEquityEntry, input.VoidReason); err != nil {
			return CapitalFlowResult{}, err
		}
	}
	if err := writeTransactionAudit(ctx, tx, "capital_flow", flow.ID, "capital_flow_voided", before, flow, input.VoidReason); err != nil {
		return CapitalFlowResult{}, err
	}
	return CapitalFlowResult{CapitalFlowID: flow.ID, Warnings: warnings}, nil
}

func (s TransactionService) applyBuy(ctx context.Context, tx repository.TransactionRepository, input TransactionInput, assetCurrency string, amount decimal.Decimal, fee decimal.Decimal) (holding.Holding, error) {
	item, err := s.holdingForIncrease(ctx, tx, input, assetCurrency)
	if err != nil {
		return holding.Holding{}, err
	}
	item.Quantity = addOptionalDecimal(item.Quantity, input.Quantity, 8)
	cost := optionalDecimal(item.CostAmount).Add(amount).Add(fee)
	marketValue := mustDecimal(item.MarketValue).Add(amount)
	item.CostAmount = decimalPtr(cost, 4)
	item.MarketValue = marketValue.StringFixed(4)
	setTransactionLatestPrice(&item, input.Price)
	updateFloatingAndReturn(&item)
	item.Status = "holding"
	if err := tx.SaveHolding(ctx, &item); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s TransactionService) applyDividendReinvest(ctx context.Context, tx repository.TransactionRepository, input TransactionInput, assetCurrency string, amount decimal.Decimal) (holding.Holding, error) {
	item, err := s.holdingForIncrease(ctx, tx, input, assetCurrency)
	if err != nil {
		return holding.Holding{}, err
	}
	item.Quantity = addOptionalDecimal(item.Quantity, input.Quantity, 8)
	cost := optionalDecimal(item.CostAmount).Add(amount)
	marketValue := mustDecimal(item.MarketValue).Add(amount)
	item.CostAmount = decimalPtr(cost, 4)
	item.MarketValue = marketValue.StringFixed(4)
	setTransactionLatestPrice(&item, input.Price)
	updateFloatingAndReturn(&item)
	item.Status = "holding"
	if err := tx.SaveHolding(ctx, &item); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s TransactionService) holdingForIncrease(ctx context.Context, tx repository.TransactionRepository, input TransactionInput, assetCurrency string) (holding.Holding, error) {
	item, err := tx.FindActiveHolding(ctx, input.AccountID, input.AssetID)
	if err == nil {
		return item, nil
	}
	if !repository.IsNotFound(err) {
		return holding.Holding{}, err
	}
	item, err = tx.FindLatestInactiveHolding(ctx, input.AccountID, input.AssetID)
	if err == nil {
		item.Status = "holding"
		item.Currency = defaultString(input.Currency, defaultString(item.Currency, assetCurrency))
		item.ExchangeRate = defaultString(input.ExchangeRate, defaultString(item.ExchangeRate, "1"))
		if item.Source == "" {
			item.Source = "transaction"
		}
		return item, nil
	}
	if !repository.IsNotFound(err) {
		return holding.Holding{}, err
	}
	item = holding.Holding{
		AccountID: input.AccountID, AssetID: input.AssetID,
		Currency: defaultString(input.Currency, assetCurrency), ExchangeRate: defaultString(input.ExchangeRate, "1"),
		MarketValue: "0.0000", Status: "holding", Source: "transaction",
	}
	if err := tx.CreateHolding(ctx, &item); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s TransactionService) applySell(ctx context.Context, tx repository.TransactionRepository, input TransactionInput, amount decimal.Decimal, fee decimal.Decimal) (holding.Holding, holding.Holding, *string, *string, error) {
	item, err := tx.FindActiveHolding(ctx, input.AccountID, input.AssetID)
	if err != nil {
		return holding.Holding{}, holding.Holding{}, nil, nil, mapRepositoryError(err, "HOLDING_NOT_FOUND", "当前持仓不存在")
	}
	before := item
	if input.Quantity == nil {
		return holding.Holding{}, holding.Holding{}, nil, nil, apierrors.New("TX_QUANTITY_REQUIRED", "卖出数量必填")
	}
	oldQty, ok := parseOptionalPositive(item.Quantity)
	if !ok || oldQty.IsZero() {
		return holding.Holding{}, holding.Holding{}, nil, nil, apierrors.New("HOLDING_QUANTITY_MISSING", "当前持仓数量缺失，无法卖出")
	}
	sellQty, err := decimal.NewFromString(*input.Quantity)
	if err != nil || !sellQty.IsPositive() {
		return holding.Holding{}, holding.Holding{}, nil, nil, apierrors.New("TX_QUANTITY_INVALID", "卖出数量格式错误")
	}
	if sellQty.GreaterThan(oldQty) {
		return holding.Holding{}, holding.Holding{}, nil, nil, apierrors.New("TX_QUANTITY_EXCEEDS_HOLDING", "卖出数量不能超过当前持仓数量")
	}
	oldCost := optionalDecimal(item.CostAmount)
	oldMarketValue := mustDecimal(item.MarketValue)
	soldCost := decimal.Zero
	var soldCostPtr *string
	var realizedPtr *string
	if item.CostAmount != nil && oldCost.IsPositive() {
		lots, err := s.currentHoldingCostLots(ctx, tx, item)
		if err != nil {
			return holding.Holding{}, holding.Holding{}, nil, nil, err
		}
		if _, lotSoldCost, ok := consumeHIFOCostLots(lots, sellQty); ok {
			soldCost = lotSoldCost
		} else {
			soldCost = oldCost.Mul(sellQty).Div(oldQty)
		}
		realized := amount.Sub(fee).Sub(soldCost)
		soldCostPtr = decimalPtr(soldCost, 4)
		realizedPtr = decimalPtr(realized, 4)
	}
	remainingQty := oldQty.Sub(sellQty)
	remainingCost := oldCost.Sub(soldCost)
	remainingMarketValue := decimal.Zero
	if oldQty.IsPositive() {
		remainingMarketValue = oldMarketValue.Mul(remainingQty).Div(oldQty)
	}
	item.Quantity = decimalPtr(remainingQty, 8)
	if item.CostAmount != nil {
		item.CostAmount = decimalPtr(remainingCost, 4)
	}
	item.MarketValue = remainingMarketValue.StringFixed(4)
	setTransactionLatestPrice(&item, input.Price)
	updateFloatingAndReturn(&item)
	if remainingQty.IsZero() {
		item.Status = "cleared"
	}
	if err := tx.SaveHolding(ctx, &item); err != nil {
		return holding.Holding{}, holding.Holding{}, nil, nil, err
	}
	return before, item, soldCostPtr, realizedPtr, nil
}

func (s TransactionService) reverseBuy(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction, amount decimal.Decimal, fee decimal.Decimal) (holding.Holding, error) {
	if txItem.HoldingID == nil {
		return holding.Holding{}, nil
	}
	item, err := tx.FindActiveHolding(ctx, txItem.AccountID, txItem.AssetID)
	if err != nil {
		return holding.Holding{}, mapRepositoryError(err, "HOLDING_NOT_FOUND", "当前持仓不存在")
	}
	if txItem.Quantity != nil && item.Quantity != nil {
		qty := optionalDecimal(item.Quantity).Sub(optionalDecimal(txItem.Quantity))
		if qty.IsNegative() {
			qty = decimal.Zero
		}
		item.Quantity = decimalPtr(qty, 8)
	}
	if item.CostAmount != nil {
		cost := optionalDecimal(item.CostAmount).Sub(amount).Sub(fee)
		if cost.IsNegative() {
			cost = decimal.Zero
		}
		item.CostAmount = decimalPtr(cost, 4)
	}
	mv := mustDecimal(item.MarketValue).Sub(amount)
	if mv.IsNegative() {
		mv = decimal.Zero
	}
	item.MarketValue = mv.StringFixed(4)
	updateFloatingAndReturn(&item)
	if item.Quantity != nil && optionalDecimal(item.Quantity).IsZero() {
		item.Status = "cleared"
	}
	return item, tx.SaveHolding(ctx, &item)
}

func (s TransactionService) reverseSell(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction, amount decimal.Decimal, fee decimal.Decimal) (holding.Holding, error) {
	var item holding.Holding
	var err error
	if txItem.HoldingID != nil {
		if before, auditErr := tx.GetHoldingBeforeAudit(ctx, *txItem.HoldingID, "transaction_sell_applied", transactionAuditRef(txItem.ID)); auditErr == nil {
			before.Status = "holding"
			return before, tx.SaveHolding(ctx, &before)
		} else if !repository.IsNotFound(auditErr) {
			return holding.Holding{}, auditErr
		}
		item, err = tx.GetHoldingForUpdate(ctx, *txItem.HoldingID)
	} else {
		item, err = tx.FindActiveHolding(ctx, txItem.AccountID, txItem.AssetID)
	}
	if repository.IsNotFound(err) {
		item = holding.Holding{
			AccountID: txItem.AccountID, AssetID: txItem.AssetID,
			Currency: txItem.Currency, ExchangeRate: txItem.ExchangeRate,
			MarketValue: "0.0000", Status: "holding", Source: "transaction",
		}
		if err := tx.CreateHolding(ctx, &item); err != nil {
			return holding.Holding{}, err
		}
	} else if err != nil {
		return holding.Holding{}, err
	}
	currentQty := optionalDecimal(item.Quantity)
	sellQty := optionalDecimal(txItem.Quantity)
	currentMarketValue := mustDecimal(item.MarketValue)
	item.Quantity = addOptionalDecimal(item.Quantity, txItem.Quantity, 8)
	if txItem.CostAmount != nil {
		cost := optionalDecimal(item.CostAmount).Add(optionalDecimal(txItem.CostAmount))
		item.CostAmount = decimalPtr(cost, 4)
	}
	if currentQty.IsPositive() && sellQty.IsPositive() {
		item.MarketValue = currentMarketValue.Mul(currentQty.Add(sellQty)).Div(currentQty).StringFixed(4)
	} else {
		item.MarketValue = currentMarketValue.Add(amount).StringFixed(4)
	}
	updateFloatingAndReturn(&item)
	item.Status = "holding"
	return item, tx.SaveHolding(ctx, &item)
}

func (s TransactionService) rebuildHoldingAfterTransactionVoid(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction) (holding.Holding, error) {
	current, hasCurrent, err := s.lockHoldingForRebuild(ctx, tx, txItem)
	if err != nil {
		return holding.Holding{}, err
	}
	base := zeroHoldingForTransaction(txItem, current)
	replayFrom := ""
	var replayAfterTransactionID *uint64
	includeReplayDate := false

	if hasCurrent {
		anchor, anchorErr := tx.LatestEffectiveHoldingCorrection(ctx, current.ID)
		if anchorErr == nil {
			base, err = holdingFromJSON(anchor.AfterJSON)
			replayFrom = anchor.CorrectionDate
			replayAfterTransactionID = anchor.AnchorTransactionID
			includeReplayDate = anchor.AnchorTransactionID == nil
		} else if repository.IsNotFound(anchorErr) {
			var setupErr error
			base, replayFrom, replayAfterTransactionID, includeReplayDate, setupErr = s.holdingSetupOrTransactionAnchor(ctx, tx, txItem, current)
			if setupErr != nil {
				return holding.Holding{}, setupErr
			}
		} else {
			return holding.Holding{}, anchorErr
		}
	}
	if err != nil {
		return holding.Holding{}, err
	}

	rebuilt, err := s.replayHoldingTransactionsAfterAnchor(ctx, tx, base, replayFrom, replayAfterTransactionID, includeReplayDate)
	if err != nil {
		return holding.Holding{}, err
	}
	if hasCurrent {
		rebuilt.ID = current.ID
		rebuilt.CreatedAt = current.CreatedAt
		rebuilt.StrategyType = current.StrategyType
		if rebuilt.Source == "" {
			rebuilt.Source = current.Source
		}
		rebuilt.SourceRefID = current.SourceRefID
		if err := tx.SaveHolding(ctx, &rebuilt); err != nil {
			return holding.Holding{}, err
		}
		return rebuilt, nil
	}
	if holdingHasAccountingValue(rebuilt) {
		if err := tx.CreateHolding(ctx, &rebuilt); err != nil {
			return holding.Holding{}, err
		}
	}
	return rebuilt, nil
}

func (s TransactionService) lockHoldingForRebuild(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction) (holding.Holding, bool, error) {
	if txItem.HoldingID != nil {
		item, err := tx.GetHoldingForUpdate(ctx, *txItem.HoldingID)
		if err != nil {
			return holding.Holding{}, false, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
		}
		return item, true, nil
	}
	item, err := tx.FindActiveHolding(ctx, txItem.AccountID, txItem.AssetID)
	if repository.IsNotFound(err) {
		return holding.Holding{}, false, nil
	}
	if err != nil {
		return holding.Holding{}, false, err
	}
	return item, true, nil
}

func (s TransactionService) holdingSetupOrTransactionAnchor(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction, current holding.Holding) (holding.Holding, string, *uint64, bool, error) {
	if setupJSON, setupDate, err := tx.GetSetupInitialHoldingAnchor(ctx, current.ID); err == nil {
		base, parseErr := holdingFromJSON(setupJSON)
		return base, setupDate, nil, true, parseErr
	} else if !repository.IsNotFound(err) {
		return holding.Holding{}, "", nil, false, err
	}
	if txItem.TxType == "sell" && txItem.HoldingID != nil {
		if before, err := tx.GetHoldingBeforeAudit(ctx, *txItem.HoldingID, "transaction_sell_applied", transactionAuditRef(txItem.ID)); err == nil {
			return before, txItem.TxDate, &txItem.ID, false, nil
		} else if !repository.IsNotFound(err) {
			return holding.Holding{}, "", nil, false, err
		}
	}
	return zeroHoldingForTransaction(txItem, current), "", nil, false, nil
}

func (s TransactionService) replayHoldingTransactionsAfterAnchor(ctx context.Context, tx repository.TransactionRepository, base holding.Holding, dateFrom string, afterTransactionID *uint64, includeDate bool) (holding.Holding, error) {
	items, err := tx.ListNormalTransactionsForHoldingRebuild(ctx, base.AccountID, base.AssetID, dateFrom, afterTransactionID, includeDate)
	if err != nil {
		return holding.Holding{}, err
	}
	result := base
	lots := holdingCostLotsFromBase(base)
	for _, item := range items {
		var replayErr error
		result, lots, replayErr = replayHoldingTransactionWithLots(result, lots, item)
		if replayErr != nil {
			return holding.Holding{}, replayErr
		}
	}
	if result.Quantity != nil && optionalDecimal(result.Quantity).IsZero() && mustDecimal(result.MarketValue).IsZero() {
		result.Status = "cleared"
	}
	return result, nil
}

type holdingCostLot struct {
	Quantity         decimal.Decimal
	Cost             decimal.Decimal
	OriginalQuantity decimal.Decimal
	Source           string
	TransactionID    uint64
	Date             string
	Sequence         int
}

func (s TransactionService) currentHoldingCostLots(ctx context.Context, tx repository.TransactionRepository, item holding.Holding) ([]holdingCostLot, error) {
	base := zeroHoldingForCostLots(item)
	dateFrom := ""
	var afterTransactionID *uint64
	includeDate := false

	if anchor, err := tx.LatestEffectiveHoldingCorrection(ctx, item.ID); err == nil {
		parsed, parseErr := holdingFromJSON(anchor.AfterJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		base = parsed
		dateFrom = anchor.CorrectionDate
		afterTransactionID = anchor.AnchorTransactionID
		includeDate = anchor.AnchorTransactionID == nil
	} else if !repository.IsNotFound(err) {
		return nil, err
	} else if setupJSON, setupDate, setupErr := tx.GetSetupInitialHoldingAnchor(ctx, item.ID); setupErr == nil {
		parsed, parseErr := holdingFromJSON(setupJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		base = parsed
		dateFrom = setupDate
		includeDate = true
	} else if !repository.IsNotFound(setupErr) {
		return nil, setupErr
	}

	lots := holdingCostLotsFromBase(base)
	items, err := tx.ListNormalTransactionsForHoldingRebuild(ctx, item.AccountID, item.AssetID, dateFrom, afterTransactionID, includeDate)
	if err != nil {
		return nil, err
	}
	state := base
	for _, txItem := range items {
		var replayErr error
		state, lots, replayErr = replayHoldingTransactionWithLots(state, lots, txItem)
		if replayErr != nil {
			return nil, replayErr
		}
	}
	return lots, nil
}

func zeroHoldingForCostLots(item holding.Holding) holding.Holding {
	base := item
	zeroQty := "0.00000000"
	base.Quantity = &zeroQty
	base.CostAmount = decimalPtr(decimal.Zero, 4)
	base.MarketValue = "0.0000"
	base.Source = "transaction_rebuild"
	return base
}

func holdingCostLotsFromBase(base holding.Holding) []holdingCostLot {
	qty, ok := parseOptionalPositive(base.Quantity)
	cost := optionalDecimal(base.CostAmount)
	if !ok || !qty.IsPositive() || !cost.IsPositive() {
		return []holdingCostLot{}
	}
	source := defaultString(base.Source, "base")
	return []holdingCostLot{{Quantity: qty, Cost: cost, OriginalQuantity: qty, Source: source, Date: "-", Sequence: 0}}
}

func replayHoldingTransactionWithLots(result holding.Holding, lots []holdingCostLot, item txdomain.Transaction) (holding.Holding, []holdingCostLot, error) {
	amount := mustDecimal(item.Amount)
	fee := mustDecimal(item.Fee)
	switch item.TxType {
	case "buy":
		result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
		cost := amount.Add(fee)
		result.CostAmount = decimalPtr(optionalDecimal(result.CostAmount).Add(cost), 4)
		result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
		setTransactionLatestPrice(&result, item.Price)
		result.Status = "holding"
		lots = appendTransactionCostLot(lots, item, cost)
	case "sell":
		if item.Quantity == nil {
			return holding.Holding{}, nil, transactionReplayInvalidError(item, "卖出交易缺少数量，无法重放持仓")
		}
		oldQty := optionalDecimal(result.Quantity)
		sellQty := optionalDecimal(item.Quantity)
		if !oldQty.IsPositive() || sellQty.GreaterThan(oldQty) {
			return holding.Holding{}, nil, transactionReplayInvalidError(item, fmt.Sprintf("卖出数量 %s 超过可用持仓 %s，无法重放持仓", sellQty.StringFixed(8), oldQty.StringFixed(8)))
		}
		oldCost := optionalDecimal(result.CostAmount)
		oldMarket := mustDecimal(result.MarketValue)
		remainingQty := oldQty.Sub(sellQty)
		if result.CostAmount != nil && oldCost.IsPositive() {
			nextLots, soldCost, ok := consumeHIFOCostLots(lots, sellQty)
			if !ok {
				soldCost = oldCost.Mul(sellQty).Div(oldQty)
				nextLots = aggregateCostLotAfterFallback(remainingQty, oldCost.Sub(soldCost), len(lots)+1)
			}
			lots = nextLots
			result.CostAmount = decimalPtr(oldCost.Sub(soldCost), 4)
		}
		result.Quantity = decimalPtr(remainingQty, 8)
		result.MarketValue = oldMarket.Mul(remainingQty).Div(oldQty).StringFixed(4)
		setTransactionLatestPrice(&result, item.Price)
		if remainingQty.IsZero() {
			result.Status = "cleared"
		}
	case "dividend":
		if isShareChangingDividendType(item.DividendType) {
			result.Quantity = addOptionalDecimal(result.Quantity, item.Quantity, 8)
			result.CostAmount = decimalPtr(optionalDecimal(result.CostAmount).Add(amount), 4)
			result.MarketValue = mustDecimal(result.MarketValue).Add(amount).StringFixed(4)
			setTransactionLatestPrice(&result, item.Price)
			result.Status = "holding"
			lots = appendTransactionCostLot(lots, item, amount)
		}
	}
	updateFloatingAndReturn(&result)
	return result, lots, nil
}

func appendTransactionCostLot(lots []holdingCostLot, item txdomain.Transaction, cost decimal.Decimal) []holdingCostLot {
	qty, ok := parseOptionalPositive(item.Quantity)
	if !ok || !qty.IsPositive() || !cost.IsPositive() {
		return lots
	}
	source := item.TxType
	if item.TxType == "dividend" && isShareChangingDividendType(item.DividendType) {
		if item.DividendType == "share_increase" {
			source = "dividend_share_increase"
		} else {
			source = "dividend_reinvest"
		}
	}
	return append(lots, holdingCostLot{
		Quantity: qty, Cost: cost, OriginalQuantity: qty,
		Source: source, TransactionID: item.ID, Date: item.TxDate,
		Sequence: len(lots) + 1,
	})
}

func consumeHIFOCostLots(lots []holdingCostLot, sellQty decimal.Decimal) ([]holdingCostLot, decimal.Decimal, bool) {
	if !sellQty.IsPositive() {
		return lots, decimal.Zero, true
	}
	next := make([]holdingCostLot, len(lots))
	copy(next, lots)
	indexes := make([]int, 0, len(next))
	available := decimal.Zero
	for index, lot := range next {
		if lot.Quantity.IsPositive() && lot.Cost.IsPositive() {
			indexes = append(indexes, index)
			available = available.Add(lot.Quantity)
		}
	}
	if sellQty.GreaterThan(available) {
		return lots, decimal.Zero, false
	}
	sort.SliceStable(indexes, func(i, j int) bool {
		left := next[indexes[i]]
		right := next[indexes[j]]
		leftPriority := costLotPriority(left.Source)
		rightPriority := costLotPriority(right.Source)
		if leftPriority != rightPriority {
			return leftPriority < rightPriority
		}
		leftUnit := left.Cost.Div(left.Quantity)
		rightUnit := right.Cost.Div(right.Quantity)
		if !leftUnit.Equal(rightUnit) {
			return leftUnit.GreaterThan(rightUnit)
		}
		return left.Sequence < right.Sequence
	})

	remainingSellQty := sellQty
	soldCost := decimal.Zero
	for _, index := range indexes {
		if remainingSellQty.IsZero() {
			break
		}
		lot := next[index]
		takeQty := minDecimal(remainingSellQty, lot.Quantity)
		takeCost := lot.Cost
		if takeQty.LessThan(lot.Quantity) {
			takeCost = lot.Cost.Mul(takeQty).Div(lot.Quantity)
		}
		next[index].Quantity = lot.Quantity.Sub(takeQty)
		next[index].Cost = lot.Cost.Sub(takeCost)
		soldCost = soldCost.Add(takeCost)
		remainingSellQty = remainingSellQty.Sub(takeQty)
	}
	if !remainingSellQty.IsZero() {
		return lots, decimal.Zero, false
	}
	compacted := make([]holdingCostLot, 0, len(next))
	for _, lot := range next {
		if lot.Quantity.IsPositive() && lot.Cost.IsPositive() {
			compacted = append(compacted, lot)
		}
	}
	return compacted, soldCost, true
}

func aggregateCostLotAfterFallback(quantity decimal.Decimal, cost decimal.Decimal, sequence int) []holdingCostLot {
	if !quantity.IsPositive() || !cost.IsPositive() {
		return []holdingCostLot{}
	}
	return []holdingCostLot{{Quantity: quantity, Cost: cost, OriginalQuantity: quantity, Source: "fallback_average", Date: "-", Sequence: sequence}}
}

func costLotPriority(source string) int {
	switch source {
	case "dividend_reinvest", "dividend_share_increase":
		return 3
	default:
		return 1
	}
}

func minDecimal(left decimal.Decimal, right decimal.Decimal) decimal.Decimal {
	if left.LessThan(right) {
		return left
	}
	return right
}

func transactionReplayInvalidError(item txdomain.Transaction, message string) error {
	return apierrors.New("TX_REPLAY_INVALID", fmt.Sprintf("交易重放失败：交易 %d %s", item.ID, message))
}

func (s TransactionService) rebuildAccountCashAfterTransactionVoid(ctx context.Context, tx repository.TransactionRepository, accountID uint64) ([]string, error) {
	baseCash := decimal.Zero
	replayFrom := ""
	var replayAfterTransactionID *uint64
	var replayAfterCapitalFlowID *uint64
	includeReplayTransactionDate := false
	includeReplayCapitalFlowDate := false

	anchor, err := tx.LatestEffectiveAccountCorrection(ctx, accountID)
	if err == nil {
		state, parseErr := accountStateFromJSON(anchor.AfterJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		baseCash = mustDecimal(state.CashBalance)
		replayFrom = anchor.CorrectionDate
		replayAfterTransactionID = anchor.AnchorTransactionID
		includeReplayTransactionDate = anchor.AnchorTransactionID == nil
		replayAfterCapitalFlowID = anchor.AnchorCapitalFlowID
		includeReplayCapitalFlowDate = anchor.AnchorCapitalFlowID == nil
	} else if repository.IsNotFound(err) {
		if cashBalance, setupDate, setupErr := tx.GetSetupCashAnchor(ctx, accountID); setupErr == nil {
			baseCash = mustDecimal(cashBalance)
			replayFrom = setupDate
			includeReplayTransactionDate = true
			includeReplayCapitalFlowDate = true
		} else if !repository.IsNotFound(setupErr) {
			return nil, setupErr
		}
	} else {
		return nil, err
	}

	target, err := s.replayAccountCashEventsAfterAnchor(ctx, tx, accountID, baseCash, replayFrom, replayAfterTransactionID, includeReplayTransactionDate, replayAfterCapitalFlowID, includeReplayCapitalFlowDate)
	if err != nil {
		return nil, err
	}
	return s.setCashBalanceFromRebuild(ctx, tx, accountID, target)
}

func (s TransactionService) replayAccountCashEventsAfterAnchor(ctx context.Context, tx repository.TransactionRepository, accountID uint64, baseCash decimal.Decimal, dateFrom string, afterTransactionID *uint64, includeTransactionDate bool, afterCapitalFlowID *uint64, includeCapitalFlowDate bool) (decimal.Decimal, error) {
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
			if !isShareChangingDividendType(item.DividendType) {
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

func (s TransactionService) setCashBalanceFromRebuild(ctx context.Context, tx repository.TransactionRepository, accountID uint64, target decimal.Decimal) ([]string, error) {
	cashAsset, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return nil, mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	item, err := tx.FindCashHolding(ctx, accountID, cashAsset.ID)
	if repository.IsNotFound(err) {
		item = holding.Holding{
			AccountID: accountID, AssetID: cashAsset.ID, Currency: "CNY", ExchangeRate: "1",
			MarketValue: target.StringFixed(4), Status: "holding", Source: "transaction_cash_rebuild",
		}
		if err := tx.CreateHolding(ctx, &item); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		item.MarketValue = target.StringFixed(4)
		item.Status = "holding"
		if err := tx.SaveHolding(ctx, &item); err != nil {
			return nil, err
		}
	}
	if target.IsNegative() {
		return []string{"账户现金为负，请后续校正或补录资金来源"}, nil
	}
	return []string{}, nil
}

func zeroHoldingForTransaction(txItem txdomain.Transaction, current holding.Holding) holding.Holding {
	base := current
	if base.AccountID == 0 {
		base.AccountID = txItem.AccountID
		base.AssetID = txItem.AssetID
		base.Currency = txItem.Currency
		base.ExchangeRate = txItem.ExchangeRate
		base.Source = "transaction_rebuild"
	}
	zeroQty := "0.00000000"
	base.Quantity = &zeroQty
	base.MarketValue = "0.0000"
	base.CostAmount = decimalPtr(decimal.Zero, 4)
	base.FloatingPNL = decimalPtr(decimal.Zero, 4)
	base.ReturnRate = nil
	base.Status = "cleared"
	return base
}

func holdingHasAccountingValue(item holding.Holding) bool {
	return mustDecimal(item.MarketValue).IsPositive() || optionalDecimal(item.Quantity).IsPositive() || optionalDecimal(item.CostAmount).IsPositive()
}

func transactionAuditRef(transactionID uint64) string {
	return fmt.Sprintf("transaction_id:%d", transactionID)
}

func (s TransactionService) updateCash(ctx context.Context, tx repository.TransactionRepository, accountID uint64, delta decimal.Decimal) ([]string, error) {
	cashAsset, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return nil, mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	item, err := tx.FindCashHolding(ctx, accountID, cashAsset.ID)
	if repository.IsNotFound(err) {
		item = holding.Holding{
			AccountID: accountID, AssetID: cashAsset.ID, Currency: "CNY", ExchangeRate: "1",
			MarketValue: "0.0000", Status: "holding", Source: "transaction_cash",
		}
		if err := tx.CreateHolding(ctx, &item); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	next := mustDecimal(item.MarketValue).Add(delta)
	item.MarketValue = next.StringFixed(4)
	item.Status = "holding"
	if err := tx.SaveHolding(ctx, &item); err != nil {
		return nil, err
	}
	if next.IsNegative() {
		return []string{"账户现金为负，请后续校正或补录资金来源"}, nil
	}
	return []string{}, nil
}

func (s TransactionService) validateTradeDate(ctx context.Context, tx repository.TransactionRepository, date string) error {
	if strings.TrimSpace(date) == "" {
		return apierrors.New("DATE_REQUIRED", "日期必填")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	_, err := tx.GetConfirmedSetupAnchor(ctx, date)
	if err != nil {
		return mapRepositoryError(err, "SETUP_ANCHOR_NOT_FOUND", "请先完成建账确认，或检查交易日期是否早于最早建账确认日")
	}
	return nil
}

func (s TransactionService) validateSettlementYearOpen(ctx context.Context, tx repository.TransactionRepository, date string) error {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	hasSettlement, err := tx.HasConfirmedSettlementForYear(ctx, parsed.Year())
	if err != nil {
		return err
	}
	if hasSettlement {
		return apierrors.New("SETTLEMENT_YEAR_LOCKED", "该年份年度分账已确认，请先作废年度分账后再修改交易或资金流水")
	}
	hasYearEndSnapshot, err := tx.HasConfirmedYearEndSnapshotForYear(ctx, parsed.Year())
	if err != nil {
		return err
	}
	if hasYearEndSnapshot {
		return apierrors.New("YEAR_END_SNAPSHOT_LOCKED", "该年份年末快照已确认，请先重建或作废年末快照后再修改交易或资金流水")
	}
	hasConfirmedSnapshot, err := tx.HasConfirmedSnapshotOnOrAfterDate(ctx, date)
	if err != nil {
		return err
	}
	if hasConfirmedSnapshot {
		return apierrors.New("SNAPSHOT_LOCKED", "该日期之后已有已确认快照，请先重建或作废相关快照后再修改交易或资金流水")
	}
	return nil
}

func (s TransactionService) validateNewTransactionCorrectionAnchors(ctx context.Context, tx repository.TransactionRepository, input TransactionInput) error {
	if transactionInputAffectsHolding(input) {
		hasLater, err := tx.HasLaterNormalTransactionAfterDate(ctx, input.AccountID, input.AssetID, input.TxDate)
		if err != nil {
			return err
		}
		if hasLater {
			return apierrors.New("TRANSACTION_BEFORE_LATER_TRANSACTION", "交易日期早于同账户同标的已有正常交易，请先处理后续交易或使用校正机制")
		}
		anchored, err := tx.HasEffectiveHoldingCorrectionBlockingNewTransaction(ctx, input.AccountID, input.AssetID, input.TxDate)
		if err != nil {
			return err
		}
		if anchored {
			return apierrors.New("TRANSACTION_BEFORE_CORRECTION_ANCHOR", "交易日期早于已有持仓校正，请先作废对应校正或新增新的校正记录")
		}
	}
	if transactionInputAffectsCash(input) {
		anchored, err := tx.HasEffectiveAccountCorrectionBlockingNewTransaction(ctx, input.AccountID, input.TxDate)
		if err != nil {
			return err
		}
		if anchored {
			return apierrors.New("TRANSACTION_BEFORE_ACCOUNT_CORRECTION_ANCHOR", "交易日期早于已有账户校正，请先作废对应校正或新增新的校正记录")
		}
	}
	return nil
}

func (s TransactionService) validateNewCapitalFlowCorrectionAnchors(ctx context.Context, tx repository.TransactionRepository, input CapitalFlowInput) error {
	accountIDs := make([]uint64, 0, 2)
	if input.FromAccountID != nil {
		accountIDs = append(accountIDs, *input.FromAccountID)
	}
	if input.ToAccountID != nil && (input.FromAccountID == nil || *input.ToAccountID != *input.FromAccountID) {
		accountIDs = append(accountIDs, *input.ToAccountID)
	}
	for _, accountID := range accountIDs {
		anchored, err := tx.HasEffectiveAccountCorrectionBlockingNewCapitalFlow(ctx, accountID, input.FlowDate)
		if err != nil {
			return err
		}
		if anchored {
			return apierrors.New("CAPITAL_FLOW_BEFORE_ACCOUNT_CORRECTION_ANCHOR", "资金流水日期早于已有账户校正，请先作废对应校正或新增新的校正记录")
		}
	}
	return nil
}

func isSystemCashAsset(market string, code *string) bool {
	return market == "system" && code != nil && *code == "CASH"
}

func isShareChangingDividendType(dividendType string) bool {
	switch defaultString(dividendType, "cash") {
	case "reinvest", "share_increase":
		return true
	default:
		return false
	}
}

func transactionInputAffectsHolding(input TransactionInput) bool {
	return input.TxType == "buy" || input.TxType == "sell" || (input.TxType == "dividend" && isShareChangingDividendType(input.DividendType))
}

func transactionInputAffectsCash(input TransactionInput) bool {
	if input.TxType == "dividend" {
		return !isShareChangingDividendType(input.DividendType)
	}
	return input.TxType == "buy" || input.TxType == "sell" || input.TxType == "interest" || input.TxType == "fee"
}

func transactionAffectsHolding(item txdomain.Transaction) bool {
	return item.TxType == "buy" || item.TxType == "sell" || (item.TxType == "dividend" && isShareChangingDividendType(item.DividendType))
}

func transactionItemAffectsCash(item txdomain.Transaction) bool {
	if item.TxType == "dividend" {
		return !isShareChangingDividendType(item.DividendType)
	}
	return item.TxType == "buy" || item.TxType == "sell" || item.TxType == "interest" || item.TxType == "fee"
}

func (s TransactionService) correctionAnchors(ctx context.Context, tx repository.TransactionRepository, txItem txdomain.Transaction) (bool, bool, error) {
	holdingAnchored := false
	if txItem.HoldingID != nil && transactionAffectsHolding(txItem) {
		hasAnchor, err := tx.HasEffectiveHoldingCorrectionAfterTransaction(ctx, *txItem.HoldingID, txItem.TxDate, txItem.ID)
		if err != nil {
			return false, false, err
		}
		holdingAnchored = hasAnchor
	}
	accountAnchored, err := tx.HasEffectiveAccountCorrectionAfterTransaction(ctx, txItem.AccountID, txItem.TxDate, txItem.ID)
	if err != nil {
		return false, false, err
	}
	return holdingAnchored, accountAnchored, nil
}

func buildTransaction(input TransactionInput, holdingID uint64, costAmount *string, realizedPNL *string) txdomain.Transaction {
	var holdingIDPtr *uint64
	if holdingID > 0 {
		holdingIDPtr = &holdingID
	}
	reviewStatus := "pending"
	if input.TxType != "buy" && input.TxType != "sell" {
		reviewStatus = "reviewed"
	}
	return txdomain.Transaction{
		AccountID: input.AccountID, AssetID: input.AssetID, HoldingID: holdingIDPtr,
		TxType: input.TxType, TxDate: input.TxDate, Currency: defaultString(input.Currency, "CNY"),
		ExchangeRate: defaultString(input.ExchangeRate, "1"), AmountNative: input.AmountNative,
		FeeNative: input.FeeNative, Amount: input.Amount, Quantity: input.Quantity,
		Price: input.Price, Fee: defaultString(input.Fee, "0"), CostAmount: costAmount,
		RealizedPNL: realizedPNL, DividendType: input.DividendType, Reason: input.Reason,
		Expectation: input.Expectation, RiskNote: input.RiskNote, Emotion: input.Emotion,
		ReviewStatus: reviewStatus, Status: "normal",
	}
}

func applyTransactionMetadataUpdate(item txdomain.Transaction, input TransactionUpdateInput) (txdomain.Transaction, error) {
	reason := strings.TrimSpace(input.Reason)
	if (item.TxType == "buy" || item.TxType == "sell") && reason == "" {
		return txdomain.Transaction{}, apierrors.New("TX_REASON_REQUIRED", "买入/卖出理由必填")
	}
	reviewStatus := strings.TrimSpace(input.ReviewStatus)
	if reviewStatus == "" {
		reviewStatus = item.ReviewStatus
	}
	if reviewStatus != "pending" && reviewStatus != "reviewed" {
		return txdomain.Transaction{}, apierrors.New("REVIEW_STATUS_INVALID", "交易复盘状态非法")
	}
	item.Reason = reason
	item.Expectation = input.Expectation
	item.RiskNote = input.RiskNote
	item.Emotion = input.Emotion
	item.ReviewStatus = reviewStatus
	return item, nil
}

func validateCapitalFlowOwnership(flowType string, ownershipType string) (string, error) {
	ownership := strings.TrimSpace(ownershipType)
	switch flowType {
	case "external_in", "external_out":
		if ownership == "" {
			return "", apierrors.New("OWNERSHIP_TYPE_REQUIRED", "外部投入/取出必须选择资金权属")
		}
		if ownership != "my_equity" && ownership != "family_trust" {
			return "", apierrors.New("OWNERSHIP_TYPE_INVALID", "资金权属只支持 my_equity 或 family_trust")
		}
		return ownership, nil
	case "internal_transfer":
		return "", nil
	default:
		return "", apierrors.New("CAPITAL_FLOW_TYPE_INVALID", "资金流水类型不支持")
	}
}

func capitalFlowReversalEntry(flowType string, amount string) (string, string) {
	value := mustDecimal(amount)
	if flowType == "external_in" {
		value = value.Neg()
	}
	return "reversal", value.StringFixed(4)
}

func parseAmountFee(amountValue string, feeValue string) (decimal.Decimal, decimal.Decimal, error) {
	amount, err := parsePositiveDecimal(amountValue, "TX_AMOUNT_INVALID", "交易金额格式错误")
	if err != nil {
		return decimal.Zero, decimal.Zero, err
	}
	fee, err := parseNonNegativeDecimal(defaultString(feeValue, "0"), "TX_FEE_INVALID", "手续费格式错误")
	if err != nil {
		return decimal.Zero, decimal.Zero, err
	}
	return amount, fee, nil
}

func normalizeTransactionDecimals(input *TransactionInput) error {
	exchangeRate, err := normalizePositiveRequiredDecimal(defaultString(input.ExchangeRate, "1"), 8, "DECIMAL_INVALID", "金额或汇率格式错误")
	if err != nil {
		return err
	}
	amountNative, err := normalizePositiveOptionalDecimalPtr(input.AmountNative, 4, "TX_AMOUNT_NATIVE_INVALID", "原币金额格式错误")
	if err != nil {
		return err
	}
	feeNative, err := normalizeOptionalDecimalPtr(input.FeeNative, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "TX_FEE_NATIVE_INVALID", Message: "原币手续费格式错误"})
	if err != nil {
		return err
	}
	price, err := normalizePositiveOptionalDecimalPtr(input.Price, 8, "TX_PRICE_INVALID", "价格格式错误")
	if err != nil {
		return err
	}
	var quantity *string
	if input.TxType == "sell" {
		normalized, _, err := requirePositiveDecimalPtr(input.Quantity, 8, "TX_QUANTITY_INVALID", "交易数量格式错误")
		if err != nil {
			return err
		}
		quantity = normalized
	} else {
		quantity, err = normalizePositiveOptionalDecimalPtr(input.Quantity, 8, "TX_QUANTITY_INVALID", "交易数量格式错误")
		if err != nil {
			return err
		}
	}
	input.ExchangeRate = exchangeRate
	input.AmountNative = amountNative
	input.FeeNative = feeNative
	input.Price = price
	input.Quantity = quantity
	return nil
}

func normalizeCapitalFlowDecimals(input *CapitalFlowInput) error {
	exchangeRate, err := normalizePositiveRequiredDecimal(defaultString(input.ExchangeRate, "1"), 8, "DECIMAL_INVALID", "金额或汇率格式错误")
	if err != nil {
		return err
	}
	amountNative, err := normalizePositiveOptionalDecimalPtr(input.AmountNative, 4, "CAPITAL_FLOW_AMOUNT_NATIVE_INVALID", "原币金额格式错误")
	if err != nil {
		return err
	}
	input.ExchangeRate = exchangeRate
	input.AmountNative = amountNative
	return nil
}

func parsePositiveDecimal(value string, code string, message string) (decimal.Decimal, error) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || !parsed.IsPositive() {
		return decimal.Zero, apierrors.New(code, message)
	}
	return parsed, nil
}

func parseNonNegativeDecimal(value string, code string, message string) (decimal.Decimal, error) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || parsed.IsNegative() {
		return decimal.Zero, apierrors.New(code, message)
	}
	return parsed, nil
}

func optionalDecimal(value *string) decimal.Decimal {
	if value == nil {
		return decimal.Zero
	}
	parsed, err := decimal.NewFromString(*value)
	if err != nil {
		return decimal.Zero
	}
	return parsed
}

func parseOptionalPositive(value *string) (decimal.Decimal, bool) {
	if value == nil {
		return decimal.Zero, false
	}
	parsed, err := decimal.NewFromString(*value)
	if err != nil || parsed.IsNegative() {
		return decimal.Zero, false
	}
	return parsed, true
}

func addOptionalDecimal(left *string, right *string, places int32) *string {
	if right == nil {
		return left
	}
	result := optionalDecimal(left).Add(optionalDecimal(right))
	return decimalPtr(result, places)
}

func decimalPtr(value decimal.Decimal, places int32) *string {
	result := value.StringFixed(places)
	return &result
}

func writeTransactionAudit(ctx context.Context, tx repository.TransactionRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	beforeJSON := marshalTransactionAuditJSON(before)
	afterJSON := marshalTransactionAuditJSON(after)
	return tx.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: beforeJSON, AfterJSON: afterJSON, Remark: remark,
	})
}

func marshalTransactionAuditJSON(value any) string {
	if value == nil {
		return ""
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}
