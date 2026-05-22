package application

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/channel"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

type ChannelInput struct {
	Name        string `json:"name"`
	ChannelType string `json:"channel_type"`
	Remark      string `json:"remark"`
}

type ChannelService struct {
	channels repository.ChannelRepository
}

func NewChannelService(channels repository.ChannelRepository) ChannelService {
	return ChannelService{channels: channels}
}

func (s ChannelService) List(ctx context.Context) (ListResult[channel.Channel], error) {
	items, err := s.channels.List(ctx)
	if err != nil {
		return ListResult[channel.Channel]{}, err
	}
	return listResult(items), nil
}

func (s ChannelService) Create(ctx context.Context, input ChannelInput) (channel.Channel, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || input.ChannelType == "" {
		return channel.Channel{}, apierrors.New("CHANNEL_INVALID", "渠道名称和类型必填")
	}
	item := channel.Channel{Name: name, ChannelType: input.ChannelType, Remark: input.Remark, Enabled: true}
	if err := s.channels.Transaction(ctx, func(tx repository.ChannelRepository) error {
		if err := tx.Create(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "channel", item.ID, "channel_created", nil, item, input.Remark)
	}); err != nil {
		return channel.Channel{}, err
	}
	return item, nil
}

func (s ChannelService) Update(ctx context.Context, id uint64, input ChannelInput) (channel.Channel, error) {
	item, err := s.channels.Get(ctx, id)
	if err != nil {
		return channel.Channel{}, mapRepositoryError(err, "CHANNEL_NOT_FOUND", "渠道不存在")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || input.ChannelType == "" {
		return channel.Channel{}, apierrors.New("CHANNEL_INVALID", "渠道名称和类型必填")
	}
	before := item
	item.Name = name
	item.ChannelType = input.ChannelType
	item.Remark = input.Remark
	if err := s.channels.Transaction(ctx, func(tx repository.ChannelRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "channel", item.ID, "channel_updated", before, item, input.Remark)
	}); err != nil {
		return channel.Channel{}, err
	}
	return item, nil
}

func (s ChannelService) SetEnabled(ctx context.Context, id uint64, enabled bool) (channel.Channel, error) {
	item, err := s.channels.Get(ctx, id)
	if err != nil {
		return channel.Channel{}, mapRepositoryError(err, "CHANNEL_NOT_FOUND", "渠道不存在")
	}
	before := item
	item.Enabled = enabled
	if err := s.channels.Transaction(ctx, func(tx repository.ChannelRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Enabled != item.Enabled {
			return writeMasterDataAudit(ctx, tx, "channel", item.ID, "channel_enabled_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return channel.Channel{}, err
	}
	return item, nil
}
