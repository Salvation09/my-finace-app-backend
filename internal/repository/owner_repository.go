package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/owner"

	"gorm.io/gorm"
)

type OwnerRepository struct {
	db *gorm.DB
}

func NewOwnerRepository(db *gorm.DB) OwnerRepository {
	return OwnerRepository{db: db}
}

func (r OwnerRepository) Transaction(ctx context.Context, fn func(tx OwnerRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(OwnerRepository{db: tx})
	})
}

func (r OwnerRepository) List(ctx context.Context) ([]owner.Owner, error) {
	var owners []owner.Owner
	err := r.db.WithContext(ctx).Order("id asc").Find(&owners).Error
	return owners, err
}

func (r OwnerRepository) Get(ctx context.Context, id uint64) (owner.Owner, error) {
	var item owner.Owner
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r OwnerRepository) GetEnabled(ctx context.Context, id uint64) (owner.Owner, error) {
	var item owner.Owner
	err := r.db.WithContext(ctx).Where("enabled = ?", true).First(&item, id).Error
	return item, err
}

func (r OwnerRepository) Create(ctx context.Context, item *owner.Owner) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r OwnerRepository) Save(ctx context.Context, item *owner.Owner) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r OwnerRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
