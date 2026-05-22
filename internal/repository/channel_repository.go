package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/channel"

	"gorm.io/gorm"
)

type ChannelRepository struct {
	db *gorm.DB
}

func NewChannelRepository(db *gorm.DB) ChannelRepository {
	return ChannelRepository{db: db}
}

func (r ChannelRepository) Transaction(ctx context.Context, fn func(tx ChannelRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(ChannelRepository{db: tx})
	})
}

func (r ChannelRepository) List(ctx context.Context) ([]channel.Channel, error) {
	var channels []channel.Channel
	err := r.db.WithContext(ctx).Order("id asc").Find(&channels).Error
	return channels, err
}

func (r ChannelRepository) Get(ctx context.Context, id uint64) (channel.Channel, error) {
	var item channel.Channel
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r ChannelRepository) GetEnabled(ctx context.Context, id uint64) (channel.Channel, error) {
	var item channel.Channel
	err := r.db.WithContext(ctx).Where("enabled = ?", true).First(&item, id).Error
	return item, err
}

func (r ChannelRepository) Create(ctx context.Context, item *channel.Channel) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r ChannelRepository) Save(ctx context.Context, item *channel.Channel) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r ChannelRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
