package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/asset"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type AssetInput struct {
	Name       string   `json:"name"`
	Code       string   `json:"code"`
	AssetClass string   `json:"asset_class"`
	SubType    string   `json:"sub_type"`
	Market     string   `json:"market"`
	Currency   string   `json:"currency"`
	Remark     string   `json:"remark"`
	TagIDs     []uint64 `json:"tag_ids"`
}

type AssetService struct {
	assets repository.AssetRepository
}

func NewAssetService(assets repository.AssetRepository) AssetService {
	return AssetService{assets: assets}
}

func (s AssetService) List(ctx context.Context, filters repository.AssetFilters) (ListResult[asset.Asset], error) {
	items, err := s.assets.List(ctx, filters)
	if err != nil {
		return ListResult[asset.Asset]{}, err
	}
	return listResult(items), nil
}

func (s AssetService) Get(ctx context.Context, id uint64) (asset.Asset, error) {
	item, err := s.assets.Get(ctx, id)
	return item, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
}

func (s AssetService) Create(ctx context.Context, input AssetInput) (asset.Asset, error) {
	item, err := buildAsset(input)
	if err != nil {
		return asset.Asset{}, err
	}
	if err := ensureNotSystemCashAsset(item.Market, item.Code, "不能手工创建"); err != nil {
		return asset.Asset{}, err
	}
	if err := s.assets.Transaction(ctx, func(tx repository.AssetRepository) error {
		if err := tx.CreateWithTags(ctx, &item, input.TagIDs); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "asset", item.ID, "asset_created", nil, item, input.Remark)
	}); err != nil {
		return asset.Asset{}, err
	}
	return item, nil
}

func (s AssetService) Update(ctx context.Context, id uint64, input AssetInput) (asset.Asset, error) {
	item, err := s.assets.Get(ctx, id)
	if err != nil {
		return asset.Asset{}, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
	}
	before := item
	if err := ensureNotSystemCashAsset(item.Market, item.Code, "不能编辑"); err != nil {
		return asset.Asset{}, err
	}
	next, err := buildAsset(input)
	if err != nil {
		return asset.Asset{}, err
	}
	if err := ensureNotSystemCashAsset(next.Market, next.Code, "不能改为系统现金"); err != nil {
		return asset.Asset{}, err
	}
	if err := s.assets.Transaction(ctx, func(tx repository.AssetRepository) error {
		hasReferences, err := tx.HasBusinessReferences(ctx, item.ID)
		if err != nil {
			return err
		}
		if hasReferences && assetIdentityChanged(item, next) {
			return apierrors.New("ASSET_IDENTITY_LOCKED", "标的已有持仓、交易、快照或校正引用，只能修改名称、备注和标签")
		}
		item.Name = next.Name
		item.Code = next.Code
		item.AssetClass = next.AssetClass
		item.SubType = next.SubType
		item.Market = next.Market
		item.Currency = next.Currency
		item.Remark = next.Remark
		if err := tx.SaveWithTags(ctx, &item, input.TagIDs); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "asset", item.ID, "asset_updated", before, item, input.Remark)
	}); err != nil {
		return asset.Asset{}, err
	}
	return item, nil
}

func (s AssetService) SetStatus(ctx context.Context, id uint64, status string) (asset.Asset, error) {
	if err := validateAssetStatus(status); err != nil {
		return asset.Asset{}, err
	}
	item, err := s.assets.Get(ctx, id)
	if err != nil {
		return asset.Asset{}, mapRepositoryError(err, "ASSET_NOT_FOUND", "标的不存在")
	}
	if err := ensureNotSystemCashAsset(item.Market, item.Code, "不能启停"); err != nil {
		return asset.Asset{}, err
	}
	before := item
	item.Status = status
	if err := s.assets.Transaction(ctx, func(tx repository.AssetRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Status != item.Status {
			return writeMasterDataAudit(ctx, tx, "asset", item.ID, "asset_status_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return asset.Asset{}, err
	}
	return item, nil
}

func buildAsset(input AssetInput) (asset.Asset, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || input.AssetClass == "" {
		return asset.Asset{}, apierrors.New("ASSET_INVALID", "标的名称和资产大类必填")
	}
	var code *string
	if value := strings.TrimSpace(input.Code); value != "" {
		code = &value
	}
	return asset.Asset{
		Name: name, Code: code, AssetClass: input.AssetClass,
		SubType: input.SubType, Market: defaultString(input.Market, "other"),
		Currency: defaultString(input.Currency, "CNY"), Status: "normal", Remark: input.Remark,
	}, nil
}

func assetIdentityChanged(before asset.Asset, next asset.Asset) bool {
	return assetCodeValue(before.Code) != assetCodeValue(next.Code) ||
		before.AssetClass != next.AssetClass ||
		before.SubType != next.SubType ||
		before.Market != next.Market ||
		before.Currency != next.Currency
}

func assetCodeValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
