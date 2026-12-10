package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"gorm.io/gorm"
)

type fakeBankRepository struct {
	banks      []models.Bank
	nextID     uint
	references map[uint]int64
}

func newFakeBankRepository() *fakeBankRepository {
	return &fakeBankRepository{nextID: 1, references: map[uint]int64{}}
}

func (r *fakeBankRepository) FindByID(ctx context.Context, id uint) (*models.Bank, error) {
	for i := range r.banks {
		if r.banks[i].ID == id {
			bank := r.banks[i]
			return &bank, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *fakeBankRepository) FindByName(ctx context.Context, name string) (*models.Bank, error) {
	for i := range r.banks {
		if strings.EqualFold(models.NormalizeBankName(r.banks[i].Name), models.NormalizeBankName(name)) {
			bank := r.banks[i]
			return &bank, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *fakeBankRepository) List(ctx context.Context) ([]models.Bank, error) {
	return r.banks, nil
}

func (r *fakeBankRepository) ListActive(ctx context.Context) ([]models.Bank, error) {
	var active []models.Bank
	for i := range r.banks {
		if r.banks[i].Active {
			active = append(active, r.banks[i])
		}
	}
	return active, nil
}

func (r *fakeBankRepository) Create(ctx context.Context, bank *models.Bank) error {
	bank.ID = r.nextID
	r.nextID++
	r.banks = append(r.banks, *bank)
	return nil
}

func (r *fakeBankRepository) Update(ctx context.Context, bank *models.Bank) error {
	for i := range r.banks {
		if r.banks[i].ID == bank.ID {
			r.banks[i] = *bank
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (r *fakeBankRepository) CountContracts(ctx context.Context, bankID uint) (int64, error) {
	return r.references[bankID], nil
}

func bankInput(name string, percent float64) BankInput {
	return BankInput{Name: &name, ReferenceDownPaymentPercent: &percent}
}

func TestBankService_Create(t *testing.T) {
	ctx := context.Background()
	repo := newFakeBankRepository()
	service := NewBankService(repo, nil)

	bank, err := service.Create(ctx, 1, bankInput("  BAC Credomatic  ", 10))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if bank.ID == 0 || bank.Name != "BAC Credomatic" || bank.ReferenceDownPaymentPercent != 10 || !bank.Active {
		t.Errorf("bank = %+v", bank)
	}
}

func TestBankService_CreateRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	repo := newFakeBankRepository()
	service := NewBankService(repo, nil)

	if _, err := service.Create(ctx, 1, BankInput{ReferenceDownPaymentPercent: floatPtr(10)}); !errors.Is(err, ErrBankNameRequired) {
		t.Errorf("missing name error = %v", err)
	}
	if _, err := service.Create(ctx, 1, BankInput{Name: stringPtr("BAC")}); !errors.Is(err, ErrBankPercentRequired) {
		t.Errorf("missing percent error = %v", err)
	}
	for _, percent := range []float64{-1, 101} {
		if _, err := service.Create(ctx, 1, bankInput("BAC", percent)); !errors.Is(err, ErrBankInvalidPercent) {
			t.Errorf("percent %v error = %v, want %v", percent, err, ErrBankInvalidPercent)
		}
	}

	if _, err := service.Create(ctx, 1, bankInput("BAC", 10)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := service.Create(ctx, 1, bankInput("bac", 15)); !errors.Is(err, ErrBankDuplicateName) {
		t.Errorf("duplicate error = %v, want %v", err, ErrBankDuplicateName)
	}
}

func TestBankService_UpdateKeepsUnsentFields(t *testing.T) {
	ctx := context.Background()
	repo := newFakeBankRepository()
	service := NewBankService(repo, nil)
	bank, _ := service.Create(ctx, 1, bankInput("BAC", 10))

	active := false
	updated, err := service.Update(ctx, bank.ID, 1, BankInput{Active: &active})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Active || updated.Name != "BAC" || updated.ReferenceDownPaymentPercent != 10 {
		t.Errorf("updated = %+v", updated)
	}
}

func TestBankService_DeleteDeactivatesOrGuardsReferences(t *testing.T) {
	ctx := context.Background()
	repo := newFakeBankRepository()
	service := NewBankService(repo, nil)

	bank, _ := service.Create(ctx, 1, bankInput("BAC", 10))
	if err := service.Delete(ctx, bank.ID, 1); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	stored, _ := service.FindByID(ctx, bank.ID)
	if stored.Active {
		t.Error("expected the bank to be deactivated, not deleted")
	}

	referenced, _ := service.Create(ctx, 1, bankInput("Atlántida", 15))
	repo.references[referenced.ID] = 1
	if err := service.Delete(ctx, referenced.ID, 1); !errors.Is(err, ErrBankInUse) {
		t.Errorf("error = %v, want %v", err, ErrBankInUse)
	}
}

func TestBankService_ResolveActive(t *testing.T) {
	ctx := context.Background()
	repo := newFakeBankRepository()
	service := NewBankService(repo, nil)
	bank, _ := service.Create(ctx, 1, bankInput("BAC", 10))
	inactive, _ := service.Create(ctx, 1, BankInput{Name: stringPtr("Viejo"), ReferenceDownPaymentPercent: floatPtr(5), Active: boolPtr(false)})

	if resolved, err := service.ResolveActive(ctx, bank.ID); err != nil || resolved.ID != bank.ID {
		t.Fatalf("ResolveActive = %v, %v", resolved, err)
	}
	if _, err := service.ResolveActive(ctx, inactive.ID); !errors.Is(err, ErrBankInactive) {
		t.Errorf("inactive error = %v, want %v", err, ErrBankInactive)
	}
	if _, err := service.Resolve(ctx, inactive.ID); err != nil {
		t.Errorf("receipts accept inactive banks: %v", err)
	}
	if _, err := service.ResolveActive(ctx, 999); !errors.Is(err, ErrBankNotFound) {
		t.Errorf("unknown error = %v, want %v", err, ErrBankNotFound)
	}
}

func floatPtr(value float64) *float64 { return &value }
func boolPtr(value bool) *bool        { return &value }
