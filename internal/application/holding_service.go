package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/holding"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type HoldingInput struct {
	AccountID         uint64   `json:"account_id"`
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
	StrategyType      *string  `json:"strategy_type"`
	Source            string   `json:"source"`
	TagIDs            []uint64 `json:"tag_ids"`
}

type HoldingView struct {
	holding.Holding
	AccountName string               `json:"account_name"`
	AssetName   string               `json:"asset_name"`
	AssetClass  string               `json:"asset_class"`
	AssetCode   *string              `json:"asset_code"`
	Tags        []repository.TagView `json:"tags"`
}

type HoldingService struct {
	holdings     repository.HoldingRepository
	accounts     repository.AccountRepository
	assets       repository.AssetRepository
	tags         repository.TagRepository
	transactions repository.TransactionRepository
}

func NewHoldingService(
	holdings repository.HoldingRepository,
	accounts repository.AccountRepository,
	assets repository.AssetRepository,
	tags repository.TagRepository,
	transactions ...repository.TransactionRepository,
) HoldingService {
	var transactionRepo repository.TransactionRepository
	if len(transactions) > 0 {
		transactionRepo = transactions[0]
	}
	return HoldingService{holdings: holdings, accounts: accounts, assets: assets, tags: tags, transactions: transactionRepo}
}

func (s HoldingService) List(ctx context.Context, filters repository.HoldingFilters) (ListResult[HoldingView], error) {
	items, err := s.holdings.List(ctx, filters)
	if err != nil {
		return ListResult[HoldingView]{}, err
	}
	views, err := s.buildViews(ctx, items)
	if err != nil {
		return ListResult[HoldingView]{}, err
	}
	return listResult(views), nil
}

func (s HoldingService) Get(ctx context.Context, id uint64) (HoldingView, error) {
	item, err := s.holdings.Get(ctx, id)
	if err != nil {
		return HoldingView{}, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	views, err := s.buildViews(ctx, []holding.Holding{item})
	if err != nil {
		return HoldingView{}, err
	}
	return views[0], nil
}

func (s HoldingService) Create(ctx context.Context, input HoldingInput) (holding.Holding, error) {
	item, err := s.buildHolding(ctx, input)
	if err != nil {
		return holding.Holding{}, err
	}
	if err := s.ensureManualHoldingCreateAllowed(ctx); err != nil {
		return holding.Holding{}, err
	}
	if err := s.holdings.Transaction(ctx, func(tx repository.HoldingRepository) error {
		count, err := tx.CountActive(ctx, item.AccountID, item.AssetID, 0)
		if err != nil {
			return err
		}
		if count > 0 {
			return apierrors.New("HOLDING_ACTIVE_DUPLICATED", "同一账户同一标的已有当前持仓")
		}
		if err := tx.CreateWithTags(ctx, &item, input.TagIDs); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "holding", item.ID, "holding_created", nil, item, "")
	}); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s HoldingService) Update(ctx context.Context, id uint64, input HoldingInput) (holding.Holding, error) {
	item, err := s.holdings.Get(ctx, id)
	if err != nil {
		return holding.Holding{}, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	if err := validateHoldingMetadataUpdate(input); err != nil {
		return holding.Holding{}, err
	}
	before := item
	if input.StrategyType != nil {
		item.StrategyType = strings.TrimSpace(*input.StrategyType)
	}
	if err := s.holdings.Transaction(ctx, func(tx repository.HoldingRepository) error {
		var saveErr error
		if input.TagIDs == nil {
			saveErr = tx.Save(ctx, &item)
		} else {
			saveErr = tx.SaveWithTags(ctx, &item, input.TagIDs)
		}
		if saveErr != nil {
			return mapRepositoryError(saveErr, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "holding", item.ID, "holding_metadata_updated", before, item, "")
	}); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s HoldingService) SetStatus(ctx context.Context, id uint64, status string) (holding.Holding, error) {
	if err := validateHoldingStatus(status); err != nil {
		return holding.Holding{}, err
	}
	item, err := s.holdings.Get(ctx, id)
	if err != nil {
		return holding.Holding{}, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	if item.Status != status {
		if err := s.ensureHoldingStatusMutationAllowed(ctx); err != nil {
			return holding.Holding{}, err
		}
	}
	assetItem, err := s.assets.Get(ctx, item.AssetID)
	if err != nil {
		return holding.Holding{}, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
	}
	if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "不能通过持仓状态接口修改"); err != nil {
		return holding.Holding{}, err
	}
	before := item
	if status == "holding" {
		count, err := s.holdings.CountActive(ctx, item.AccountID, item.AssetID, item.ID)
		if err != nil {
			return holding.Holding{}, err
		}
		if count > 0 {
			return holding.Holding{}, apierrors.New("HOLDING_ACTIVE_DUPLICATED", "同一账户同一标的已有当前持仓")
		}
	}
	item.Status = status
	if err := s.holdings.Transaction(ctx, func(tx repository.HoldingRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Status != item.Status {
			return writeMasterDataAudit(ctx, tx, "holding", item.ID, "holding_status_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return holding.Holding{}, err
	}
	return item, nil
}

func (s HoldingService) ensureManualHoldingCreateAllowed(ctx context.Context) error {
	hasConfirmedSetup, err := s.holdings.HasConfirmedSetup(ctx)
	if err != nil {
		return err
	}
	if hasConfirmedSetup {
		return apierrors.New("HOLDING_MANUAL_CREATE_LOCKED", "建账确认后请通过交易或校正维护当前持仓")
	}
	return s.ensureHoldingStatusMutationAllowed(ctx)
}

func (s HoldingService) ensureHoldingStatusMutationAllowed(ctx context.Context) error {
	hasConfirmedSetup, err := s.holdings.HasConfirmedSetup(ctx)
	if err != nil {
		return err
	}
	if hasConfirmedSetup {
		return apierrors.New("HOLDING_STATUS_LOCKED", "建账确认后请通过交易或校正改变持仓状态")
	}
	hasSnapshot, err := s.holdings.HasAnyConfirmedSnapshot(ctx)
	if err != nil {
		return err
	}
	if hasSnapshot {
		return apierrors.New("SNAPSHOT_LOCKED", "已有已确认快照，请先重建或作废相关快照后再修改持仓状态")
	}
	hasSettlement, err := s.holdings.HasAnyFinalSettlement(ctx)
	if err != nil {
		return err
	}
	if hasSettlement {
		return apierrors.New("SETTLEMENT_YEAR_LOCKED", "已有确认或调整后的年度分账，不能直接修改持仓状态")
	}
	return nil
}

func (s HoldingService) buildHolding(ctx context.Context, input HoldingInput) (holding.Holding, error) {
	if _, err := s.accounts.GetNormal(ctx, input.AccountID); err != nil {
		return holding.Holding{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在或已停用")
	}
	assetItem, err := s.assets.GetNormal(ctx, input.AssetID)
	if err != nil {
		return holding.Holding{}, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在或已停用")
	}
	if err := ensureNotSystemCashAsset(assetItem.Market, assetItem.Code, "不能作为普通持仓录入"); err != nil {
		return holding.Holding{}, err
	}
	if input.MarketValue == "" {
		return holding.Holding{}, apierrors.New("HOLDING_MARKET_VALUE_REQUIRED", "持仓市值必填")
	}
	currency := defaultString(input.Currency, assetItem.Currency)
	exchangeRate, err := normalizePositiveRequiredDecimal(defaultString(input.ExchangeRate, "1"), 8, "DECIMAL_INVALID", "金额或汇率格式错误")
	if err != nil {
		return holding.Holding{}, err
	}
	marketValue, err := normalizeRequiredDecimal(input.MarketValue, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额或汇率格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	quantity, err := normalizeOptionalDecimalPtr(input.Quantity, optionalDecimalRule{Places: 8, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "数量格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	marketValueNative, err := normalizeOptionalDecimalPtr(input.MarketValueNative, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	costAmountNative, err := normalizeOptionalDecimalPtr(input.CostAmountNative, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	floatingPNLNative, err := normalizeOptionalDecimalPtr(input.FloatingPNLNative, optionalDecimalRule{Places: 4, AllowNegative: true, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	costAmount, err := normalizeOptionalDecimalPtr(input.CostAmount, optionalDecimalRule{Places: 4, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	floatingPNL, err := normalizeOptionalDecimalPtr(input.FloatingPNL, optionalDecimalRule{Places: 4, AllowNegative: true, Code: "DECIMAL_INVALID", Message: "金额格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	latestPrice, err := normalizeOptionalDecimalPtr(input.LatestPrice, optionalDecimalRule{Places: 8, AllowNegative: false, Code: "DECIMAL_INVALID", Message: "价格格式错误"})
	if err != nil {
		return holding.Holding{}, err
	}
	source := defaultString(input.Source, "manual")
	item := holding.Holding{
		AccountID: input.AccountID, AssetID: input.AssetID, Currency: currency, ExchangeRate: exchangeRate,
		Quantity: quantity, MarketValueNative: marketValueNative, CostAmountNative: costAmountNative,
		FloatingPNLNative: floatingPNLNative, MarketValue: marketValue, CostAmount: costAmount,
		FloatingPNL: floatingPNL, ReturnRate: holding.CalculateReturnRate(costAmount, floatingPNL),
		LatestPrice: latestPrice, StrategyType: stringValue(input.StrategyType), Status: "holding", Source: source,
	}
	fillMissingHoldingAccountingFields(&item)
	return item, nil
}

func validateHoldingMetadataUpdate(input HoldingInput) error {
	if input.AccountID != 0 || input.AssetID != 0 ||
		strings.TrimSpace(input.Currency) != "" || strings.TrimSpace(input.ExchangeRate) != "" ||
		input.Quantity != nil || input.MarketValueNative != nil || input.CostAmountNative != nil ||
		input.FloatingPNLNative != nil || strings.TrimSpace(input.MarketValue) != "" ||
		input.CostAmount != nil || input.FloatingPNL != nil || input.LatestPrice != nil ||
		strings.TrimSpace(input.Source) != "" {
		return apierrors.New("HOLDING_ACCOUNTING_UPDATE_FORBIDDEN", "持仓金额、成本、数量、价格等账务字段请通过校正模块修改")
	}
	return nil
}

func (s HoldingService) buildViews(ctx context.Context, items []holding.Holding) ([]HoldingView, error) {
	views := make([]HoldingView, 0, len(items))
	for _, item := range items {
		accountItem, err := s.accounts.Get(ctx, item.AccountID)
		if err != nil {
			return nil, err
		}
		assetItem, err := s.assets.Get(ctx, item.AssetID)
		if err != nil {
			return nil, err
		}
		tags, err := s.tags.LoadViews(ctx, "holding", item.ID)
		if err != nil {
			return nil, err
		}
		views = append(views, HoldingView{
			Holding: item, AccountName: accountItem.Name, AssetName: assetItem.Name,
			AssetClass: assetItem.AssetClass, AssetCode: assetItem.Code, Tags: tags,
		})
	}
	return views, nil
}
