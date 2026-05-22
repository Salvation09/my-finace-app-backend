package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/owner"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type OwnerInput struct {
	Name   string `json:"name"`
	Remark string `json:"remark"`
}

type OwnerService struct {
	owners repository.OwnerRepository
}

func NewOwnerService(owners repository.OwnerRepository) OwnerService {
	return OwnerService{owners: owners}
}

func (s OwnerService) List(ctx context.Context) (ListResult[owner.Owner], error) {
	items, err := s.owners.List(ctx)
	if err != nil {
		return ListResult[owner.Owner]{}, err
	}
	return listResult(items), nil
}

func (s OwnerService) Create(ctx context.Context, input OwnerInput) (owner.Owner, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return owner.Owner{}, apierrors.New("OWNER_NAME_REQUIRED", "归属人名称必填")
	}
	item := owner.Owner{Name: name, Remark: input.Remark, Enabled: true}
	if err := s.owners.Transaction(ctx, func(tx repository.OwnerRepository) error {
		if err := tx.Create(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "owner", item.ID, "owner_created", nil, item, input.Remark)
	}); err != nil {
		return owner.Owner{}, err
	}
	return item, nil
}

func (s OwnerService) Update(ctx context.Context, id uint64, input OwnerInput) (owner.Owner, error) {
	item, err := s.owners.Get(ctx, id)
	if err != nil {
		return owner.Owner{}, mapRepositoryError(err, "OWNER_NOT_FOUND", "归属人不存在")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return owner.Owner{}, apierrors.New("OWNER_NAME_REQUIRED", "归属人名称必填")
	}
	before := item
	item.Name = name
	item.Remark = input.Remark
	if err := s.owners.Transaction(ctx, func(tx repository.OwnerRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "owner", item.ID, "owner_updated", before, item, input.Remark)
	}); err != nil {
		return owner.Owner{}, err
	}
	return item, nil
}

func (s OwnerService) SetEnabled(ctx context.Context, id uint64, enabled bool) (owner.Owner, error) {
	item, err := s.owners.Get(ctx, id)
	if err != nil {
		return owner.Owner{}, mapRepositoryError(err, "OWNER_NOT_FOUND", "归属人不存在")
	}
	before := item
	item.Enabled = enabled
	if err := s.owners.Transaction(ctx, func(tx repository.OwnerRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Enabled != item.Enabled {
			return writeMasterDataAudit(ctx, tx, "owner", item.ID, "owner_enabled_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return owner.Owner{}, err
	}
	return item, nil
}
