package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/account"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type AccountInput struct {
	OwnerID     uint64 `json:"owner_id"`
	ChannelID   uint64 `json:"channel_id"`
	Name        string `json:"name"`
	AccountType string `json:"account_type"`
	Currency    string `json:"currency"`
	Remark      string `json:"remark"`
}

type AccountView struct {
	ID               uint64 `json:"id"`
	OwnerID          uint64 `json:"owner_id"`
	OwnerName        string `json:"owner_name"`
	ChannelID        uint64 `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Name             string `json:"name"`
	AccountType      string `json:"account_type"`
	Currency         string `json:"currency"`
	Status           string `json:"status"`
	Remark           string `json:"remark"`
	TotalMarketValue string `json:"total_market_value"`
	CashMarketValue  string `json:"cash_market_value"`
	HoldingCount     int64  `json:"holding_count"`
}

type AccountService struct {
	accounts repository.AccountRepository
	owners   repository.OwnerRepository
	channels repository.ChannelRepository
	assets   repository.AssetRepository
	holdings repository.HoldingRepository
}

func NewAccountService(
	accounts repository.AccountRepository,
	owners repository.OwnerRepository,
	channels repository.ChannelRepository,
	assets repository.AssetRepository,
	holdings repository.HoldingRepository,
) AccountService {
	return AccountService{accounts: accounts, owners: owners, channels: channels, assets: assets, holdings: holdings}
}

func (s AccountService) List(ctx context.Context, filters repository.AccountFilters) (ListResult[AccountView], error) {
	items, err := s.accounts.List(ctx, filters)
	if err != nil {
		return ListResult[AccountView]{}, err
	}
	views := make([]AccountView, 0, len(items))
	for _, item := range items {
		view, err := s.buildView(ctx, item)
		if err != nil {
			return ListResult[AccountView]{}, err
		}
		views = append(views, view)
	}
	return listResult(views), nil
}

func (s AccountService) Get(ctx context.Context, id uint64) (AccountView, error) {
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return AccountView{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	return s.buildView(ctx, item)
}

func (s AccountService) Create(ctx context.Context, input AccountInput) (account.Account, error) {
	if err := s.validateOwnerChannel(ctx, input.OwnerID, input.ChannelID); err != nil {
		return account.Account{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || input.AccountType == "" {
		return account.Account{}, apierrors.New("ACCOUNT_INVALID", "账户名称和类型必填")
	}
	item := account.Account{
		OwnerID:     input.OwnerID,
		ChannelID:   input.ChannelID,
		Name:        name,
		AccountType: input.AccountType,
		Currency:    defaultString(input.Currency, "CNY"),
		Status:      "normal",
		Remark:      input.Remark,
	}
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Create(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_created", nil, item, input.Remark)
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func (s AccountService) Update(ctx context.Context, id uint64, input AccountInput) (account.Account, error) {
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return account.Account{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	before := item
	if err := s.validateOwnerChannel(ctx, input.OwnerID, input.ChannelID); err != nil {
		return account.Account{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || input.AccountType == "" {
		return account.Account{}, apierrors.New("ACCOUNT_INVALID", "账户名称和类型必填")
	}
	normalizedCurrency := defaultString(input.Currency, "CNY")
	if accountIdentityChanged(item, input, normalizedCurrency) {
		locked, err := s.accounts.HasBusinessReferences(ctx, id)
		if err != nil {
			return account.Account{}, err
		}
		if locked {
			return account.Account{}, apierrors.New("ACCOUNT_IDENTITY_LOCKED", "账户已有业务记录，只允许修改名称和备注")
		}
	}
	item.OwnerID = input.OwnerID
	item.ChannelID = input.ChannelID
	item.Name = name
	item.AccountType = input.AccountType
	item.Currency = normalizedCurrency
	item.Remark = input.Remark
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_updated", before, item, input.Remark)
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func accountIdentityChanged(item account.Account, input AccountInput, normalizedCurrency string) bool {
	return item.OwnerID != input.OwnerID ||
		item.ChannelID != input.ChannelID ||
		item.AccountType != input.AccountType ||
		item.Currency != normalizedCurrency
}

func (s AccountService) SetStatus(ctx context.Context, id uint64, status string) (account.Account, error) {
	if err := validateAccountStatus(status); err != nil {
		return account.Account{}, err
	}
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return account.Account{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	before := item
	item.Status = status
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Status != item.Status {
			return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_status_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func (s AccountService) validateOwnerChannel(ctx context.Context, ownerID uint64, channelID uint64) error {
	if _, err := s.owners.GetEnabled(ctx, ownerID); err != nil {
		return mapRepositoryError(err, "OWNER_NOT_FOUND", "归属人不存在或已停用")
	}
	if _, err := s.channels.GetEnabled(ctx, channelID); err != nil {
		return mapRepositoryError(err, "CHANNEL_NOT_FOUND", "渠道不存在或已停用")
	}
	return nil
}

func (s AccountService) buildView(ctx context.Context, item account.Account) (AccountView, error) {
	ownerItem, err := s.owners.Get(ctx, item.OwnerID)
	if err != nil {
		return AccountView{}, err
	}
	channelItem, err := s.channels.Get(ctx, item.ChannelID)
	if err != nil {
		return AccountView{}, err
	}
	holdings, err := s.holdings.ListActiveByAccount(ctx, item.ID)
	if err != nil {
		return AccountView{}, err
	}
	total := decimal.Zero
	cash := decimal.Zero
	for _, holdingItem := range holdings {
		value, _ := decimal.NewFromString(defaultString(holdingItem.MarketValue, "0"))
		total = total.Add(value)
		assetItem, err := s.assets.Get(ctx, holdingItem.AssetID)
		if err == nil && assetItem.AssetClass == "cash" {
			cash = cash.Add(value)
		}
	}
	return AccountView{
		ID: item.ID, OwnerID: item.OwnerID, OwnerName: ownerItem.Name, ChannelID: item.ChannelID,
		ChannelName: channelItem.Name, Name: item.Name, AccountType: item.AccountType, Currency: item.Currency,
		Status: item.Status, Remark: item.Remark, TotalMarketValue: total.StringFixed(4),
		CashMarketValue: cash.StringFixed(4), HoldingCount: int64(len(holdings)),
	}, nil
}
