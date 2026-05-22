package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/setup"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type SetupService struct {
	setup repository.SetupRepository
}

func NewSetupService(setup repository.SetupRepository) SetupService {
	return SetupService{setup: setup}
}

type SetupBatchView struct {
	ID           uint64     `json:"id"`
	Name         string     `json:"name"`
	StartYear    int        `json:"start_year"`
	SetupDate    string     `json:"setup_date"`
	Status       string     `json:"status"`
	AccountCount int64      `json:"account_count"`
	ConfirmedAt  *time.Time `json:"confirmed_at"`
}

type SetupAccountInput struct {
	OwnerID            uint64 `json:"owner_id"`
	ChannelID          uint64 `json:"channel_id"`
	AccountName        string `json:"account_name"`
	AccountType        string `json:"account_type"`
	Currency           string `json:"currency"`
	CurrentTotalAssets string `json:"current_total_assets"`
	YTDProfit          string `json:"ytd_profit"`
	YTDExternalIn      string `json:"ytd_external_in"`
	YTDExternalOut     string `json:"ytd_external_out"`
	ConsumeAmount      string `json:"consume_amount"`
	MyYTDExternalIn    string `json:"my_ytd_external_in"`
	MyYTDExternalOut   string `json:"my_ytd_external_out"`
	MyConsumeAmount    string `json:"my_consume_amount"`
	Remark             string `json:"remark"`
}

type SetupHoldingInput struct {
	AssetID           uint64   `json:"asset_id"`
	Currency          string   `json:"currency"`
	ExchangeRate      string   `json:"exchange_rate"`
	Quantity          *string  `json:"quantity"`
	MarketValueNative *string  `json:"market_value_native"`
	CostAmountNative  *string  `json:"cost_amount_native"`
	FloatingPNLNative *string  `json:"floating_pnl_native"`
	MarketValue       string   `json:"market_value"`
	CostAmount        *string  `json:"cost_amount"`
	FloatingPNL       *string  `json:"floating_pnl"`
	LatestPrice       *string  `json:"latest_price"`
	StrategyType      string   `json:"strategy_type"`
	TagIDs            []uint64 `json:"tag_ids"`
}

type normalizedSetupHoldingFields struct {
	ExchangeRate      string
	Quantity          *string
	MarketValueNative *string
	CostAmountNative  *string
	FloatingPNLNative *string
	MarketValue       string
	CostAmount        *string
	FloatingPNL       *string
	LatestPrice       *string
}

type SetupAccountView struct {
	ItemID                      uint64             `json:"item_id"`
	AccountID                   uint64             `json:"account_id"`
	AccountName                 string             `json:"account_name"`
	OwnerID                     uint64             `json:"owner_id"`
	OwnerName                   string             `json:"owner_name"`
	ChannelID                   uint64             `json:"channel_id"`
	ChannelName                 string             `json:"channel_name"`
	AccountType                 string             `json:"account_type"`
	CurrentTotalAssets          string             `json:"current_total_assets"`
	YTDProfit                   string             `json:"ytd_profit"`
	YTDExternalIn               string             `json:"ytd_external_in"`
	YTDExternalOut              string             `json:"ytd_external_out"`
	ConsumeAmount               string             `json:"consume_amount"`
	MyYTDExternalIn             string             `json:"my_ytd_external_in"`
	MyYTDExternalOut            string             `json:"my_ytd_external_out"`
	MyConsumeAmount             string             `json:"my_consume_amount"`
	EffectiveExternalOut        string             `json:"effective_external_out"`
	HoldingMarketValueSum       string             `json:"holding_market_value_sum"`
	CashBalance                 string             `json:"cash_balance"`
	EstimatedBeginningPrincipal string             `json:"estimated_beginning_principal"`
	DataQualityFlags            []string           `json:"data_quality_flags"`
	Remark                      string             `json:"remark"`
	Status                      string             `json:"status"`
	Holdings                    []SetupHoldingView `json:"holdings,omitempty"`
}

type SetupHoldingView struct {
	ID          uint64               `json:"id"`
	AssetID     uint64               `json:"asset_id"`
	AssetName   string               `json:"asset_name"`
	AssetClass  string               `json:"asset_class"`
	AssetCode   *string              `json:"asset_code"`
	Currency    string               `json:"currency"`
	MarketValue string               `json:"market_value"`
	CostAmount  *string              `json:"cost_amount"`
	FloatingPNL *string              `json:"floating_pnl"`
	ReturnRate  *string              `json:"return_rate"`
	Quantity    *string              `json:"quantity"`
	Status      string               `json:"status"`
	Tags        []repository.TagView `json:"tags"`
}

type SetupHoldingCreateResult struct {
	HoldingID            uint64           `json:"holding_id"`
	AccountRecalculation SetupAccountView `json:"account_recalculation"`
}

type SetupReport struct {
	BatchID                     uint64             `json:"batch_id"`
	StartYear                   int                `json:"start_year"`
	Status                      string             `json:"status"`
	TotalAssets                 string             `json:"total_assets"`
	TotalYTDProfit              string             `json:"total_ytd_profit"`
	TotalExternalIn             string             `json:"total_external_in"`
	TotalEffectiveExternalOut   string             `json:"total_effective_external_out"`
	EstimatedBeginningPrincipal string             `json:"estimated_beginning_principal"`
	MyInitialEquity             string             `json:"my_initial_equity"`
	FamilyInitialTrust          string             `json:"family_initial_trust"`
	BlockingErrors              []string           `json:"blocking_errors"`
	Warnings                    []string           `json:"warnings"`
	Accounts                    []SetupAccountView `json:"accounts"`
}

type SetupConfirmInput struct {
	MyInitialEquity string `json:"my_initial_equity"`
	ConfirmRemark   string `json:"confirm_remark"`
}

type SetupConfirmResult struct {
	BatchID     uint64     `json:"batch_id"`
	Status      string     `json:"status"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

type setupMoneyFields struct {
	CurrentTotalAssets string
	YTDProfit          string
	YTDExternalIn      string
	YTDExternalOut     string
	ConsumeAmount      string
	MyYTDExternalIn    string
	MyYTDExternalOut   string
	MyConsumeAmount    string
}

func (s SetupService) CurrentBatch(ctx context.Context, year int) (SetupBatchView, error) {
	if year == 0 {
		year = 2026
	}
	var result SetupBatchView
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		batch, err := tx.GetBatchByYear(ctx, year)
		if repository.IsNotFound(err) {
			today := time.Now().Format("2006-01-02")
			batch = setup.Batch{
				Name: fmt.Sprintf("%d 建账批次", year), StartYear: year,
				SetupDate: today, Status: "draft",
			}
			if err := tx.CreateBatch(ctx, &batch); err != nil {
				return mapRepositoryError(err, "", "")
			}
			if err := writeSetupAudit(ctx, tx, "setup_batch", batch.ID, "setup_batch_created", nil, batch, ""); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		count, err := tx.CountAccountItems(ctx, batch.ID)
		if err != nil {
			return err
		}
		result = batchView(batch, count)
		return nil
	})
	return result, err
}

func (s SetupService) CreateAccountItem(ctx context.Context, batchID uint64, input SetupAccountInput) (SetupAccountView, error) {
	var result SetupAccountView
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		batch, err := tx.GetBatch(ctx, batchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		item, err := s.buildAccountItem(ctx, tx, batch, input)
		if err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		if err := tx.CreateAccountItem(ctx, &item); err != nil {
			if repository.IsDuplicated(err) {
				return apierrors.New("SETUP_ACCOUNT_DUPLICATED", "同批次账户已存在")
			}
			return err
		}
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return err
		}
		if err := syncSystemCash(ctx, tx, item); err != nil {
			return err
		}
		if batch.Status == "confirmed" {
			if err := syncSetupYTDMyEquityEntries(ctx, tx, batch, item, input.Remark); err != nil {
				return err
			}
		}
		if err := writeSetupAudit(ctx, tx, "setup_account_item", item.ID, "setup_account_item_created", nil, item, input.Remark); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = view
		return nil
	})
	return result, err
}

func (s SetupService) UpdateAccountItem(ctx context.Context, itemID uint64, input SetupAccountInput) (SetupAccountView, error) {
	var result SetupAccountView
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		item, err := tx.GetAccountItem(ctx, itemID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_ACCOUNT_NOT_FOUND", "账户初始化项不存在")
		}
		before := item
		batch, err := tx.GetBatch(ctx, item.SetupBatchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		money, err := parseSetupMoney(input)
		if err != nil {
			return err
		}
		item.CurrentTotalAssets = money.CurrentTotalAssets
		item.YTDProfit = money.YTDProfit
		item.YTDExternalIn = money.YTDExternalIn
		item.YTDExternalOut = money.YTDExternalOut
		item.ConsumeAmount = money.ConsumeAmount
		item.MyYTDExternalIn = money.MyYTDExternalIn
		item.MyYTDExternalOut = money.MyYTDExternalOut
		item.MyConsumeAmount = money.MyConsumeAmount
		item.Remark = input.Remark
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return err
		}
		if err := syncSystemCash(ctx, tx, item); err != nil {
			return err
		}
		if batch.Status == "confirmed" {
			if err := syncSetupYTDMyEquityEntries(ctx, tx, batch, item, input.Remark); err != nil {
				return err
			}
		}
		if err := writeSetupAudit(ctx, tx, "setup_account_item", item.ID, "setup_account_item_updated", before, item, input.Remark); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = view
		return nil
	})
	return result, err
}

func (s SetupService) RemoveAccountItem(ctx context.Context, itemID uint64) (SetupAccountView, error) {
	var result SetupAccountView
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		item, err := tx.GetAccountItem(ctx, itemID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_ACCOUNT_NOT_FOUND", "账户初始化项不存在")
		}
		batch, err := tx.GetBatch(ctx, item.SetupBatchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		before := item
		holdings, err := tx.ListSetupHoldings(ctx, item.ID)
		if err != nil {
			return err
		}
		for _, holdingItem := range holdings {
			holdingBefore := holdingItem
			holdingItem.Status = "archived"
			if err := tx.SaveHolding(ctx, &holdingItem, nil); err != nil {
				return err
			}
			if err := writeSetupAudit(ctx, tx, "holding", holdingItem.ID, "setup_initial_holding_removed", holdingBefore, holdingItem, ""); err != nil {
				return err
			}
		}
		cashAsset, err := tx.GetSystemCashAsset(ctx)
		if err != nil {
			return mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
		}
		if err := tx.ArchiveSystemCashHolding(ctx, item.AccountID, cashAsset.ID); err != nil {
			return err
		}
		item.Status = "removed"
		if err := tx.SaveAccountItem(ctx, &item); err != nil {
			return err
		}
		if batch.Status == "confirmed" {
			if err := syncSetupYTDMyEquityEntries(ctx, tx, batch, item, "移除建账账户项"); err != nil {
				return err
			}
		}
		if err := writeSetupAudit(ctx, tx, "setup_account_item", item.ID, "setup_account_item_removed", before, item, ""); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = view
		return nil
	})
	return result, err
}

func (s SetupService) CreateInitialHolding(ctx context.Context, itemID uint64, input SetupHoldingInput) (SetupHoldingCreateResult, error) {
	var result SetupHoldingCreateResult
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		item, err := tx.GetAccountItem(ctx, itemID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_ACCOUNT_NOT_FOUND", "账户初始化项不存在")
		}
		batch, err := tx.GetBatch(ctx, item.SetupBatchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		assetItem, err := tx.GetAsset(ctx, input.AssetID)
		if err != nil {
			return mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
		}
		if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "不能作为初始化普通持仓录入"); err != nil {
			return err
		}
		normalized, err := normalizeSetupHoldingInput(input)
		if err != nil {
			return err
		}
		count, err := tx.CountActiveHolding(ctx, item.AccountID, input.AssetID, 0)
		if err != nil {
			return err
		}
		if count > 0 {
			return apierrors.New("HOLDING_ACTIVE_DUPLICATED", "同一账户同一标的已有当前持仓")
		}
		sourceRefID := item.ID
		holdingItem := holding.Holding{
			AccountID: item.AccountID, AssetID: input.AssetID,
			Currency: defaultString(input.Currency, assetItem.Currency), ExchangeRate: normalized.ExchangeRate,
			Quantity: normalized.Quantity, MarketValueNative: normalized.MarketValueNative,
			CostAmountNative: normalized.CostAmountNative, FloatingPNLNative: normalized.FloatingPNLNative,
			MarketValue: normalized.MarketValue, CostAmount: normalized.CostAmount, FloatingPNL: normalized.FloatingPNL,
			ReturnRate:  holding.CalculateReturnRate(normalized.CostAmount, normalized.FloatingPNL),
			LatestPrice: normalized.LatestPrice, StrategyType: input.StrategyType,
			Status: "holding", Source: "setup_initial", SourceRefID: &sourceRefID,
		}
		if err := tx.CreateHolding(ctx, &holdingItem, input.TagIDs); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return err
		}
		if err := syncSystemCash(ctx, tx, item); err != nil {
			return err
		}
		if err := writeSetupAudit(ctx, tx, "holding", holdingItem.ID, "setup_initial_holding_created", nil, holdingItem, ""); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = SetupHoldingCreateResult{HoldingID: holdingItem.ID, AccountRecalculation: view}
		return nil
	})
	return result, err
}

func (s SetupService) UpdateInitialHolding(ctx context.Context, holdingID uint64, input SetupHoldingInput) (SetupHoldingCreateResult, error) {
	var result SetupHoldingCreateResult
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		holdingItem, err := tx.GetHolding(ctx, holdingID)
		if err != nil {
			return mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
		}
		if holdingItem.Source != "setup_initial" || holdingItem.SourceRefID == nil {
			return apierrors.New("SETUP_HOLDING_INVALID_SOURCE", "只能修改初始化持仓")
		}
		before := holdingItem
		item, err := tx.GetAccountItem(ctx, *holdingItem.SourceRefID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_ACCOUNT_NOT_FOUND", "账户初始化项不存在")
		}
		batch, err := tx.GetBatch(ctx, item.SetupBatchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		if err := ensureSetupHoldingNoDownstreamActivity(ctx, tx, batch, holdingItem); err != nil {
			return err
		}
		assetID := input.AssetID
		if assetID == 0 {
			assetID = holdingItem.AssetID
		}
		assetItem, err := tx.GetAsset(ctx, assetID)
		if err != nil {
			return mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
		}
		if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "不能作为初始化普通持仓录入"); err != nil {
			return err
		}
		normalized, err := normalizeSetupHoldingInput(input)
		if err != nil {
			return err
		}
		count, err := tx.CountActiveHolding(ctx, item.AccountID, assetID, holdingItem.ID)
		if err != nil {
			return err
		}
		if count > 0 {
			return apierrors.New("HOLDING_ACTIVE_DUPLICATED", "同一账户同一标的已有当前持仓")
		}
		holdingItem.AssetID = assetID
		holdingItem.Currency = defaultString(input.Currency, assetItem.Currency)
		holdingItem.ExchangeRate = normalized.ExchangeRate
		holdingItem.Quantity = normalized.Quantity
		holdingItem.MarketValueNative = normalized.MarketValueNative
		holdingItem.CostAmountNative = normalized.CostAmountNative
		holdingItem.FloatingPNLNative = normalized.FloatingPNLNative
		holdingItem.MarketValue = normalized.MarketValue
		holdingItem.CostAmount = normalized.CostAmount
		holdingItem.FloatingPNL = normalized.FloatingPNL
		holdingItem.ReturnRate = holding.CalculateReturnRate(normalized.CostAmount, normalized.FloatingPNL)
		holdingItem.LatestPrice = normalized.LatestPrice
		holdingItem.StrategyType = input.StrategyType
		holdingItem.Status = "holding"
		if err := tx.SaveHolding(ctx, &holdingItem, input.TagIDs); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return err
		}
		if err := syncSystemCash(ctx, tx, item); err != nil {
			return err
		}
		if err := writeSetupAudit(ctx, tx, "holding", holdingItem.ID, "setup_initial_holding_updated", before, holdingItem, ""); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = SetupHoldingCreateResult{HoldingID: holdingItem.ID, AccountRecalculation: view}
		return nil
	})
	return result, err
}

func (s SetupService) RemoveInitialHolding(ctx context.Context, holdingID uint64) (SetupHoldingCreateResult, error) {
	var result SetupHoldingCreateResult
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		holdingItem, err := tx.GetHolding(ctx, holdingID)
		if err != nil {
			return mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
		}
		if holdingItem.Source != "setup_initial" || holdingItem.SourceRefID == nil {
			return apierrors.New("SETUP_HOLDING_INVALID_SOURCE", "只能移除初始化持仓")
		}
		before := holdingItem
		item, err := tx.GetAccountItem(ctx, *holdingItem.SourceRefID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_ACCOUNT_NOT_FOUND", "账户初始化项不存在")
		}
		batch, err := tx.GetBatch(ctx, item.SetupBatchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, item.AccountID); err != nil {
			return err
		}
		if err := ensureSetupHoldingNoDownstreamActivity(ctx, tx, batch, holdingItem); err != nil {
			return err
		}
		holdingItem.Status = "archived"
		if err := tx.SaveHolding(ctx, &holdingItem, nil); err != nil {
			return err
		}
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return err
		}
		if err := syncSystemCash(ctx, tx, item); err != nil {
			return err
		}
		if err := writeSetupAudit(ctx, tx, "holding", holdingItem.ID, "setup_initial_holding_removed", before, holdingItem, ""); err != nil {
			return err
		}
		view, err := s.buildAccountView(ctx, tx, item, false)
		if err != nil {
			return err
		}
		result = SetupHoldingCreateResult{HoldingID: holdingItem.ID, AccountRecalculation: view}
		return nil
	})
	return result, err
}

func (s SetupService) Report(ctx context.Context, batchID uint64) (SetupReport, error) {
	var result SetupReport
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		report, err := s.buildReport(ctx, tx, batchID)
		if err != nil {
			return err
		}
		result = report
		return nil
	})
	return result, err
}

func (s SetupService) Confirm(ctx context.Context, batchID uint64, input SetupConfirmInput) (SetupConfirmResult, error) {
	var result SetupConfirmResult
	err := s.setup.Transaction(ctx, func(tx repository.SetupRepository) error {
		batch, err := tx.GetBatch(ctx, batchID)
		if err != nil {
			return mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
		}
		before := batch
		if err := ensureSetupMutationAllowed(ctx, tx, batch); err != nil {
			return err
		}
		items, err := tx.ListAccountItems(ctx, batch.ID)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return apierrors.New("SETUP_EMPTY_BATCH", "建账批次至少需要一个账户初始化项")
		}
		myEquity, err := parseMoney(input.MyInitialEquity, false, "SETUP_MY_EQUITY_INVALID", "我的权益初始值格式错误")
		if err != nil {
			return err
		}
		for i := range items {
			if err := ensureSetupAccountNoDownstreamActivity(ctx, tx, batch, items[i].AccountID); err != nil {
				return err
			}
			if err := recalculateAccountItem(ctx, tx, &items[i]); err != nil {
				return err
			}
			if err := ensureSetupAccountHasNoUnboundHoldings(ctx, tx, items[i]); err != nil {
				return err
			}
			if err := syncSystemCash(ctx, tx, items[i]); err != nil {
				return err
			}
		}
		report, err := s.buildReportWithInitialEquity(ctx, tx, batchID, &myEquity)
		if err != nil {
			return err
		}
		if len(report.BlockingErrors) > 0 {
			return apierrors.New("SETUP_BLOCKING_ERRORS", strings.Join(report.BlockingErrors, "；"))
		}
		totalBeginning, _ := decimal.NewFromString(report.EstimatedBeginningPrincipal)
		myEquityValue, _ := decimal.NewFromString(myEquity)
		if myEquityValue.GreaterThan(totalBeginning) {
			return apierrors.New("SETUP_MY_EQUITY_EXCEEDS_TOTAL", "我的权益初始值不能大于年初本金估算")
		}
		now := time.Now()
		batch.Status = "confirmed"
		batch.ConfirmedAt = &now
		if err := tx.SaveBatch(ctx, &batch); err != nil {
			return err
		}
		initialEquityDate := fmt.Sprintf("%04d-01-01", batch.StartYear)
		equityEntry, beforeEquityEntry, err := tx.ReplaceInitialEquityEntry(ctx, batch.ID, initialEquityDate, myEquity, input.ConfirmRemark)
		if err != nil {
			return err
		}
		if err := writeEquityLedgerAudit(ctx, tx, equityEntry, equityLedgerAuditAction(equityEntry.EntryType, beforeEquityEntry == nil), beforeEquityEntry, input.ConfirmRemark); err != nil {
			return err
		}
		for _, item := range items {
			if err := syncSetupYTDMyEquityEntries(ctx, tx, batch, item, input.ConfirmRemark); err != nil {
				return err
			}
		}
		if err := writeSetupAudit(ctx, tx, "setup_batch", batch.ID, "setup_batch_confirmed", before, batch, input.ConfirmRemark); err != nil {
			return err
		}
		result = SetupConfirmResult{BatchID: batch.ID, Status: batch.Status, ConfirmedAt: batch.ConfirmedAt}
		return nil
	})
	return result, err
}

func ensureSetupBatchEditable(batch setup.Batch) error {
	if batch.Status != "draft" && batch.Status != "confirmed" {
		return apierrors.New("SETUP_BATCH_NOT_EDITABLE", "当前建账批次状态不允许修改")
	}
	return nil
}

func ensureSetupMutationAllowed(ctx context.Context, tx repository.SetupRepository, batch setup.Batch) error {
	if err := ensureSetupBatchEditable(batch); err != nil {
		return err
	}
	if batch.Status != "confirmed" {
		return ensureSetupNoConfirmedSnapshotDependency(ctx, tx, batch)
	}
	hasFinalSettlement, err := tx.HasFinalSettlementForYear(ctx, batch.StartYear)
	if err != nil {
		return err
	}
	if hasFinalSettlement {
		return apierrors.New("SETUP_CONFIRMED_SETTLEMENT_EXISTS", "该建账年份已存在确认或调整后的年度分账，请先作废分账后再修改初始化数据")
	}
	hasYearEndSnapshot, err := tx.HasConfirmedYearEndSnapshotForYear(ctx, batch.StartYear)
	if err != nil {
		return err
	}
	if hasYearEndSnapshot {
		return apierrors.New("YEAR_END_SNAPSHOT_LOCKED", "该建账年份年末快照已确认，请先重建或作废年末快照后再修改初始化数据")
	}
	return ensureSetupNoConfirmedSnapshotDependency(ctx, tx, batch)
}

func ensureSetupNoConfirmedSnapshotDependency(ctx context.Context, tx repository.SetupRepository, batch setup.Batch) error {
	hasSnapshot, err := tx.HasConfirmedSnapshotOnOrAfterDate(ctx, batch.SetupDate)
	if err != nil {
		return err
	}
	if hasSnapshot {
		return apierrors.New("SNAPSHOT_LOCKED", "该建账日期之后已有已确认快照，请先重建或作废相关快照后再修改初始化数据")
	}
	return nil
}

func ensureSetupAccountNoDownstreamActivity(ctx context.Context, tx repository.SetupRepository, batch setup.Batch, accountID uint64) error {
	if batch.Status != "confirmed" {
		return nil
	}
	hasActivity, err := tx.HasAccountActivityAfterDate(ctx, accountID, batch.SetupDate)
	if err != nil {
		return err
	}
	if hasActivity {
		return apierrors.New("SETUP_DOWNSTREAM_ACTIVITY_EXISTS", "建账确认后该账户已有交易、资金流水或校正记录，请通过交易/校正机制修正当前状态")
	}
	return nil
}

func ensureSetupHoldingNoDownstreamActivity(ctx context.Context, tx repository.SetupRepository, batch setup.Batch, item holding.Holding) error {
	if batch.Status != "confirmed" {
		return nil
	}
	hasActivity, err := tx.HasHoldingActivityAfterDate(ctx, item.AccountID, item.AssetID, item.ID, batch.SetupDate)
	if err != nil {
		return err
	}
	if hasActivity {
		return apierrors.New("SETUP_DOWNSTREAM_ACTIVITY_EXISTS", "建账确认后该持仓已有交易或校正记录，请通过交易/校正机制修正当前状态")
	}
	return nil
}

func ensureSetupAccountHasNoUnboundHoldings(ctx context.Context, tx repository.SetupRepository, item setup.AccountItem) error {
	count, err := tx.CountUnboundActiveHoldingsForSetupAccount(ctx, item.AccountID, item.ID)
	if err != nil {
		return err
	}
	if count > 0 {
		return apierrors.New("SETUP_UNBOUND_HOLDINGS_EXIST", "建账账户存在未绑定到初始化明细的当前持仓，请先通过建账初始化录入或归档这些持仓")
	}
	return nil
}

func (s SetupService) buildAccountItem(ctx context.Context, tx repository.SetupRepository, batch setup.Batch, input SetupAccountInput) (setup.AccountItem, error) {
	if _, err := tx.GetOwner(ctx, input.OwnerID); err != nil {
		return setup.AccountItem{}, mapRepositoryError(err, "OWNER_NOT_FOUND", "归属人不存在")
	}
	if _, err := tx.GetChannel(ctx, input.ChannelID); err != nil {
		return setup.AccountItem{}, mapRepositoryError(err, "CHANNEL_NOT_FOUND", "渠道不存在")
	}
	accountName := strings.TrimSpace(input.AccountName)
	if accountName == "" {
		return setup.AccountItem{}, apierrors.New("ACCOUNT_NAME_REQUIRED", "账户名称必填")
	}
	accountItem, err := tx.FindAccount(ctx, input.OwnerID, input.ChannelID, accountName)
	if repository.IsNotFound(err) {
		accountItem = account.Account{
			OwnerID: input.OwnerID, ChannelID: input.ChannelID, Name: accountName,
			AccountType: defaultString(input.AccountType, "bank"), Currency: defaultString(input.Currency, "CNY"),
			Status: "normal",
		}
		if err := tx.CreateAccount(ctx, &accountItem); err != nil {
			return setup.AccountItem{}, mapRepositoryError(err, "", "")
		}
	} else if err != nil {
		return setup.AccountItem{}, err
	}
	money, err := parseSetupMoney(input)
	if err != nil {
		return setup.AccountItem{}, err
	}
	return setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: accountItem.ID,
		CurrentTotalAssets: money.CurrentTotalAssets, YTDProfit: money.YTDProfit,
		YTDExternalIn: money.YTDExternalIn, YTDExternalOut: money.YTDExternalOut, ConsumeAmount: money.ConsumeAmount,
		MyYTDExternalIn: money.MyYTDExternalIn, MyYTDExternalOut: money.MyYTDExternalOut, MyConsumeAmount: money.MyConsumeAmount,
		Remark: input.Remark, Status: "active",
	}, nil
}

func (s SetupService) buildReport(ctx context.Context, tx repository.SetupRepository, batchID uint64) (SetupReport, error) {
	return s.buildReportWithInitialEquity(ctx, tx, batchID, nil)
}

func (s SetupService) buildReportWithInitialEquity(ctx context.Context, tx repository.SetupRepository, batchID uint64, initialEquityOverride *string) (SetupReport, error) {
	batch, err := tx.GetBatch(ctx, batchID)
	if err != nil {
		return SetupReport{}, mapRepositoryError(err, "SETUP_BATCH_NOT_FOUND", "建账批次不存在")
	}
	items, err := tx.ListAccountItems(ctx, batchID)
	if err != nil {
		return SetupReport{}, err
	}
	accounts := make([]SetupAccountView, 0, len(items))
	totalAssets := decimal.Zero
	totalYTDProfit := decimal.Zero
	totalExternalIn := decimal.Zero
	totalEffectiveOut := decimal.Zero
	totalBeginning := decimal.Zero
	blocking := make([]string, 0)
	warnings := make([]string, 0)

	for _, item := range items {
		if err := recalculateAccountItem(ctx, tx, &item); err != nil {
			return SetupReport{}, err
		}
		view, err := s.buildAccountView(ctx, tx, item, true)
		if err != nil {
			return SetupReport{}, err
		}
		accounts = append(accounts, view)
		totalAssets = totalAssets.Add(mustDecimal(item.CurrentTotalAssets))
		totalYTDProfit = totalYTDProfit.Add(mustDecimal(item.YTDProfit))
		totalExternalIn = totalExternalIn.Add(mustDecimal(item.YTDExternalIn))
		totalEffectiveOut = totalEffectiveOut.Add(mustDecimal(item.EffectiveExternalOut))
		totalBeginning = totalBeginning.Add(mustDecimal(item.EstimatedBeginningPrincipal))

		if mustDecimal(item.CashBalance).IsNegative() {
			blocking = append(blocking, fmt.Sprintf("%s 持仓市值合计超过账户当前总资产", view.AccountName))
		}
		if mustDecimal(item.EstimatedBeginningPrincipal).IsNegative() {
			blocking = append(blocking, fmt.Sprintf("%s 年初本金估算为负", view.AccountName))
		}
		for _, flag := range view.DataQualityFlags {
			if flag == "YTD_PROFIT_ZERO" {
				warnings = append(warnings, fmt.Sprintf("%s 今年以来收益为 0，请确认口径", view.AccountName))
			}
			if flag == "NO_HOLDINGS" {
				warnings = append(warnings, fmt.Sprintf("%s 尚未录入普通持仓，当前总资产将主要表现为系统现金", view.AccountName))
			}
		}
	}
	myEquity := ""
	if initialEquityOverride != nil {
		myEquity = *initialEquityOverride
	} else {
		myEquity, err = tx.GetInitialEquityAmount(ctx, batchID)
		if err != nil {
			return SetupReport{}, err
		}
	}
	myEquityDecimal := mustDecimal(myEquity)
	familyTrust := totalBeginning.Sub(myEquityDecimal)
	if familyTrust.IsNegative() {
		blocking = append(blocking, "我的权益初始值不能大于年初本金估算")
	}
	if len(accounts) == 0 {
		blocking = append(blocking, "建账批次至少需要一个账户初始化项")
	}
	return SetupReport{
		BatchID: batch.ID, StartYear: batch.StartYear, Status: batch.Status,
		TotalAssets: totalAssets.StringFixed(4), TotalYTDProfit: totalYTDProfit.StringFixed(4),
		TotalExternalIn: totalExternalIn.StringFixed(4), TotalEffectiveExternalOut: totalEffectiveOut.StringFixed(4),
		EstimatedBeginningPrincipal: totalBeginning.StringFixed(4), MyInitialEquity: myEquity,
		FamilyInitialTrust: familyTrust.StringFixed(4), BlockingErrors: blocking, Warnings: warnings, Accounts: accounts,
	}, nil
}

func (s SetupService) buildAccountView(ctx context.Context, tx repository.SetupRepository, item setup.AccountItem, includeHoldings bool) (SetupAccountView, error) {
	accountItem, err := tx.GetAccount(ctx, item.AccountID)
	if err != nil {
		return SetupAccountView{}, err
	}
	ownerItem, err := tx.GetOwner(ctx, accountItem.OwnerID)
	if err != nil {
		return SetupAccountView{}, err
	}
	channelItem, err := tx.GetChannel(ctx, accountItem.ChannelID)
	if err != nil {
		return SetupAccountView{}, err
	}
	flags := decodeFlags(item.DataQualityFlags)
	view := SetupAccountView{
		ItemID: item.ID, AccountID: item.AccountID, AccountName: accountItem.Name,
		OwnerID: accountItem.OwnerID, OwnerName: ownerItem.Name,
		ChannelID: accountItem.ChannelID, ChannelName: channelItem.Name, AccountType: accountItem.AccountType,
		CurrentTotalAssets: item.CurrentTotalAssets, YTDProfit: item.YTDProfit,
		YTDExternalIn: item.YTDExternalIn, YTDExternalOut: item.YTDExternalOut,
		ConsumeAmount: item.ConsumeAmount, MyYTDExternalIn: item.MyYTDExternalIn,
		MyYTDExternalOut: item.MyYTDExternalOut, MyConsumeAmount: item.MyConsumeAmount,
		EffectiveExternalOut:  item.EffectiveExternalOut,
		HoldingMarketValueSum: item.HoldingMarketValueSum, CashBalance: item.CashBalance,
		EstimatedBeginningPrincipal: item.EstimatedBeginningPrincipal,
		DataQualityFlags:            flags, Remark: item.Remark, Status: item.Status,
	}
	if includeHoldings {
		holdings, err := tx.ListSetupHoldings(ctx, item.ID)
		if err != nil {
			return SetupAccountView{}, err
		}
		view.Holdings = make([]SetupHoldingView, 0, len(holdings))
		for _, holdingItem := range holdings {
			assetItem, err := tx.GetAsset(ctx, holdingItem.AssetID)
			if err != nil {
				return SetupAccountView{}, err
			}
			tags, err := tx.LoadTags(ctx, "holding", holdingItem.ID)
			if err != nil {
				return SetupAccountView{}, err
			}
			view.Holdings = append(view.Holdings, SetupHoldingView{
				ID: holdingItem.ID, AssetID: assetItem.ID, AssetName: assetItem.Name,
				AssetClass: assetItem.AssetClass, AssetCode: assetItem.Code, Currency: holdingItem.Currency,
				MarketValue: holdingItem.MarketValue, CostAmount: holdingItem.CostAmount,
				FloatingPNL: holdingItem.FloatingPNL, ReturnRate: holdingItem.ReturnRate,
				Quantity: holdingItem.Quantity, Status: holdingItem.Status, Tags: tags,
			})
		}
	}
	return view, nil
}

func recalculateAccountItem(ctx context.Context, tx repository.SetupRepository, item *setup.AccountItem) error {
	holdings, err := tx.ListSetupHoldings(ctx, item.ID)
	if err != nil {
		return err
	}
	holdingSum := decimal.Zero
	for _, holdingItem := range holdings {
		holdingSum = holdingSum.Add(mustDecimal(holdingItem.MarketValue))
	}
	currentTotal := mustDecimal(item.CurrentTotalAssets)
	ytdProfit := mustDecimal(item.YTDProfit)
	externalIn := mustDecimal(item.YTDExternalIn)
	effectiveOut := mustDecimal(item.YTDExternalOut).Add(mustDecimal(item.ConsumeAmount))
	cashBalance := currentTotal.Sub(holdingSum)
	beginning := currentTotal.Sub(ytdProfit).Sub(externalIn).Add(effectiveOut)

	flags := make([]string, 0)
	if ytdProfit.IsZero() {
		flags = append(flags, "YTD_PROFIT_ZERO")
	}
	if beginning.IsNegative() {
		flags = append(flags, "NEGATIVE_BEGINNING_PRINCIPAL")
	}
	if cashBalance.IsNegative() {
		flags = append(flags, "HOLDING_SUM_EXCEEDS_TOTAL")
	}
	if holdingSum.IsZero() {
		flags = append(flags, "NO_HOLDINGS")
	}
	item.EffectiveExternalOut = effectiveOut.StringFixed(4)
	item.HoldingMarketValueSum = holdingSum.StringFixed(4)
	item.CashBalance = cashBalance.StringFixed(4)
	item.EstimatedBeginningPrincipal = beginning.StringFixed(4)
	item.DataQualityFlags = encodeFlags(flags)
	return tx.SaveAccountItem(ctx, item)
}

func syncSystemCash(ctx context.Context, tx repository.SetupRepository, item setup.AccountItem) error {
	cashAsset, err := tx.GetSystemCashAsset(ctx)
	if err != nil {
		return mapRepositoryError(err, "SYSTEM_CASH_ASSET_NOT_FOUND", "系统现金标的不存在")
	}
	cash := mustDecimal(item.CashBalance)
	if cash.IsPositive() {
		return tx.UpsertSystemCashHolding(ctx, item.AccountID, cashAsset.ID, item.ID, cash.StringFixed(4))
	}
	return tx.ArchiveSystemCashHolding(ctx, item.AccountID, cashAsset.ID)
}

func syncSetupYTDMyEquityEntries(ctx context.Context, tx repository.SetupRepository, batch setup.Batch, item setup.AccountItem, remark string) error {
	entryDate := fmt.Sprintf("%04d-01-01", batch.StartYear)
	myIn := mustDecimal(item.MyYTDExternalIn)
	myOut := mustDecimal(item.MyYTDExternalOut).Add(mustDecimal(item.MyConsumeAmount))
	if item.Status != "active" {
		myIn = decimal.Zero
		myOut = decimal.Zero
	}
	changes := []struct {
		source    string
		entryType string
		amount    decimal.Decimal
	}{
		{source: "setup_ytd_contribution", entryType: "contribution", amount: myIn},
		{source: "setup_ytd_withdrawal", entryType: "withdrawal", amount: myOut.Neg()},
	}
	for _, change := range changes {
		entry, before, changed, err := tx.ReplaceSetupYTDEquityEntry(ctx, item.ID, item.AccountID, change.source, entryDate, change.entryType, change.amount.StringFixed(4), remark)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		if err := writeEquityLedgerAudit(ctx, tx, entry, equityLedgerAuditAction(entry.EntryType, before == nil), before, remark); err != nil {
			return err
		}
	}
	return nil
}

func parseSetupMoney(input SetupAccountInput) (setupMoneyFields, error) {
	currentTotalAssets, err := parseMoney(input.CurrentTotalAssets, false, "SETUP_TOTAL_ASSET_INVALID", "当前总资产格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	ytdProfit, err := parseMoney(input.YTDProfit, true, "SETUP_YTD_PROFIT_INVALID", "今年以来收益格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	externalIn, err := parseMoney(defaultString(input.YTDExternalIn, "0"), false, "SETUP_EXTERNAL_IN_INVALID", "外部投入格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	externalOut, err := parseMoney(defaultString(input.YTDExternalOut, "0"), false, "SETUP_EXTERNAL_OUT_INVALID", "外部取出格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	consume, err := parseMoney(defaultString(input.ConsumeAmount, "0"), false, "SETUP_CONSUME_INVALID", "消费/取用格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	myExternalIn, err := parseMoney(defaultString(input.MyYTDExternalIn, "0"), false, "SETUP_MY_EXTERNAL_IN_INVALID", "我的外部投入格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	myExternalOut, err := parseMoney(defaultString(input.MyYTDExternalOut, "0"), false, "SETUP_MY_EXTERNAL_OUT_INVALID", "我的外部取出格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	myConsume, err := parseMoney(defaultString(input.MyConsumeAmount, "0"), false, "SETUP_MY_CONSUME_INVALID", "我的消费/取用格式错误")
	if err != nil {
		return setupMoneyFields{}, err
	}
	if mustDecimal(myExternalIn).GreaterThan(mustDecimal(externalIn)) {
		return setupMoneyFields{}, apierrors.New("SETUP_MY_EXTERNAL_IN_EXCEEDS_TOTAL", "我的外部投入不能大于账户外部投入总额")
	}
	if mustDecimal(myExternalOut).GreaterThan(mustDecimal(externalOut)) {
		return setupMoneyFields{}, apierrors.New("SETUP_MY_EXTERNAL_OUT_EXCEEDS_TOTAL", "我的外部取出不能大于账户外部取出总额")
	}
	if mustDecimal(myConsume).GreaterThan(mustDecimal(consume)) {
		return setupMoneyFields{}, apierrors.New("SETUP_MY_CONSUME_EXCEEDS_TOTAL", "我的消费/取用不能大于账户消费/取用总额")
	}
	return setupMoneyFields{
		CurrentTotalAssets: currentTotalAssets, YTDProfit: ytdProfit,
		YTDExternalIn: externalIn, YTDExternalOut: externalOut, ConsumeAmount: consume,
		MyYTDExternalIn: myExternalIn, MyYTDExternalOut: myExternalOut, MyConsumeAmount: myConsume,
	}, nil
}

func parseMoney(value string, allowNegative bool, code string, message string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", apierrors.New(code, message)
	}
	parsed, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil {
		return "", apierrors.New(code, message)
	}
	if !allowNegative && parsed.IsNegative() {
		return "", apierrors.New(code, message)
	}
	return parsed.StringFixed(4), nil
}

func normalizeSetupHoldingInput(input SetupHoldingInput) (normalizedSetupHoldingFields, error) {
	if strings.TrimSpace(input.MarketValue) == "" {
		return normalizedSetupHoldingFields{}, apierrors.New("HOLDING_MARKET_VALUE_REQUIRED", "持仓市值必填")
	}
	marketValue, err := parseMoney(input.MarketValue, false, "HOLDING_MARKET_VALUE_INVALID", "持仓市值格式错误")
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	exchangeRate, err := normalizePositiveRequiredDecimal(defaultString(input.ExchangeRate, "1"), 8, "DECIMAL_INVALID", "金额或汇率格式错误")
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	quantity, err := normalizeOptionalDecimalPtr(input.Quantity, optionalDecimalRule{Places: 8, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "数量格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	marketValueNative, err := normalizeOptionalDecimalPtr(input.MarketValueNative, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	costAmountNative, err := normalizeOptionalDecimalPtr(input.CostAmountNative, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	floatingPNLNative, err := normalizeOptionalDecimalPtr(input.FloatingPNLNative, optionalDecimalRule{Places: 4, AllowNegative: true, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	costAmount, err := normalizeOptionalDecimalPtr(input.CostAmount, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	floatingPNL, err := normalizeOptionalDecimalPtr(input.FloatingPNL, optionalDecimalRule{Places: 4, AllowNegative: true, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	latestPrice, err := normalizeOptionalDecimalPtr(input.LatestPrice, optionalDecimalRule{Places: 8, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "价格格式错误"})
	if err != nil {
		return normalizedSetupHoldingFields{}, err
	}
	item := holding.Holding{
		MarketValue:       marketValue,
		MarketValueNative: marketValueNative,
		CostAmountNative:  costAmountNative,
		FloatingPNLNative: floatingPNLNative,
		CostAmount:        costAmount,
		FloatingPNL:       floatingPNL,
		Quantity:          quantity,
		LatestPrice:       latestPrice,
		ExchangeRate:      exchangeRate,
	}
	fillMissingHoldingAccountingFields(&item)
	return normalizedSetupHoldingFields{
		ExchangeRate: exchangeRate, Quantity: item.Quantity, MarketValueNative: item.MarketValueNative,
		CostAmountNative: item.CostAmountNative, FloatingPNLNative: item.FloatingPNLNative,
		MarketValue: item.MarketValue, CostAmount: item.CostAmount, FloatingPNL: item.FloatingPNL, LatestPrice: item.LatestPrice,
	}, nil
}

func mustDecimal(value string) decimal.Decimal {
	result, err := decimal.NewFromString(defaultString(value, "0"))
	if err != nil {
		return decimal.Zero
	}
	return result
}

func encodeFlags(flags []string) string {
	data, _ := json.Marshal(flags)
	return string(data)
}

func decodeFlags(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{}
	}
	var flags []string
	if err := json.Unmarshal([]byte(value), &flags); err != nil {
		return []string{}
	}
	return flags
}

func batchView(batch setup.Batch, count int64) SetupBatchView {
	return SetupBatchView{
		ID: batch.ID, Name: batch.Name, StartYear: batch.StartYear,
		SetupDate: batch.SetupDate, Status: batch.Status, AccountCount: count, ConfirmedAt: batch.ConfirmedAt,
	}
}

func writeSetupAudit(ctx context.Context, tx repository.SetupRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	beforeJSON := marshalAuditJSON(before)
	afterJSON := marshalAuditJSON(after)
	return tx.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: beforeJSON, AfterJSON: afterJSON, Remark: remark,
	})
}

func marshalAuditJSON(value any) string {
	if value == nil {
		return ""
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}
