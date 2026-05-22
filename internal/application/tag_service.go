package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/tag"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type TagInput struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type TagService struct {
	tags repository.TagRepository
}

func NewTagService(tags repository.TagRepository) TagService {
	return TagService{tags: tags}
}

func (s TagService) List(ctx context.Context) (ListResult[tag.Tag], error) {
	items, err := s.tags.List(ctx)
	if err != nil {
		return ListResult[tag.Tag]{}, err
	}
	return listResult(items), nil
}

func (s TagService) Create(ctx context.Context, input TagInput) (tag.Tag, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return tag.Tag{}, apierrors.New("TAG_NAME_REQUIRED", "标签名称必填")
	}
	item := tag.Tag{Name: name, Color: input.Color, Enabled: true}
	if err := s.tags.Transaction(ctx, func(tx repository.TagRepository) error {
		if err := tx.Create(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "tag", item.ID, "tag_created", nil, item, "")
	}); err != nil {
		return tag.Tag{}, err
	}
	return item, nil
}

func (s TagService) Update(ctx context.Context, id uint64, input TagInput) (tag.Tag, error) {
	item, err := s.tags.Get(ctx, id)
	if err != nil {
		return tag.Tag{}, mapRepositoryError(err, "TAG_NOT_FOUND", "标签不存在")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return tag.Tag{}, apierrors.New("TAG_NAME_REQUIRED", "标签名称必填")
	}
	before := item
	item.Name = name
	item.Color = input.Color
	if err := s.tags.Transaction(ctx, func(tx repository.TagRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "tag", item.ID, "tag_updated", before, item, "")
	}); err != nil {
		return tag.Tag{}, err
	}
	return item, nil
}

func (s TagService) SetEnabled(ctx context.Context, id uint64, enabled bool) (tag.Tag, error) {
	item, err := s.tags.Get(ctx, id)
	if err != nil {
		return tag.Tag{}, mapRepositoryError(err, "TAG_NOT_FOUND", "标签不存在")
	}
	before := item
	item.Enabled = enabled
	if err := s.tags.Transaction(ctx, func(tx repository.TagRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Enabled != item.Enabled {
			return writeMasterDataAudit(ctx, tx, "tag", item.ID, "tag_enabled_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return tag.Tag{}, err
	}
	return item, nil
}
