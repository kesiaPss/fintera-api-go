package repository

import (
	"context"

	"github.com/sjperalta/fintera-api/internal/models"
	"gorm.io/gorm"
)

// BankRepository defines the persistence of the financing bank registry.
type BankRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Bank, error)
	// FindByName resolves a bank by its case-insensitive name.
	FindByName(ctx context.Context, name string) (*models.Bank, error)
	List(ctx context.Context) ([]models.Bank, error)
	ListActive(ctx context.Context) ([]models.Bank, error)
	Create(ctx context.Context, bank *models.Bank) error
	Update(ctx context.Context, bank *models.Bank) error
	// CountContracts reports how many contracts reference the bank, so it can
	// be deactivated instead of deleted.
	CountContracts(ctx context.Context, bankID uint) (int64, error)
}

type bankRepository struct {
	db *gorm.DB
}

// NewBankRepository creates the bank registry repository.
func NewBankRepository(db *gorm.DB) BankRepository {
	return &bankRepository{db: db}
}

func (r *bankRepository) FindByID(ctx context.Context, id uint) (*models.Bank, error) {
	var bank models.Bank
	if err := r.db.WithContext(ctx).First(&bank, id).Error; err != nil {
		return nil, err
	}
	return &bank, nil
}

func (r *bankRepository) FindByName(ctx context.Context, name string) (*models.Bank, error) {
	var bank models.Bank
	err := r.db.WithContext(ctx).
		Where("LOWER(name) = LOWER(?)", models.NormalizeBankName(name)).
		First(&bank).Error
	if err != nil {
		return nil, err
	}
	return &bank, nil
}

func (r *bankRepository) List(ctx context.Context) ([]models.Bank, error) {
	var banks []models.Bank
	err := r.db.WithContext(ctx).Order("name ASC").Find(&banks).Error
	return banks, err
}

func (r *bankRepository) ListActive(ctx context.Context) ([]models.Bank, error) {
	var banks []models.Bank
	err := r.db.WithContext(ctx).
		Where("active = ?", true).
		Order("name ASC").
		Find(&banks).Error
	return banks, err
}

func (r *bankRepository) Create(ctx context.Context, bank *models.Bank) error {
	return r.db.WithContext(ctx).Create(bank).Error
}

func (r *bankRepository) Update(ctx context.Context, bank *models.Bank) error {
	return r.db.WithContext(ctx).Save(bank).Error
}

func (r *bankRepository) CountContracts(ctx context.Context, bankID uint) (int64, error) {
	var total int64
	err := r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("bank_id = ?", bankID).
		Count(&total).Error
	return total, err
}
