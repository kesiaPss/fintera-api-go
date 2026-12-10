package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"gorm.io/gorm"
)

// Bank registry validation errors.
var (
	ErrBankNotFound        = errors.New("banco no encontrado")
	ErrBankInactive        = errors.New("el banco no está activo")
	ErrBankRequired        = errors.New("el financiamiento bancario requiere seleccionar un banco")
	ErrBankNameRequired    = errors.New("el nombre del banco es requerido")
	ErrBankNameTooLong     = errors.New("el nombre del banco no puede superar los 120 caracteres")
	ErrBankDuplicateName   = errors.New("ya existe un banco con ese nombre")
	ErrBankPercentRequired = errors.New("el porcentaje de prima de referencia es requerido")
	ErrBankInvalidPercent  = errors.New("el porcentaje de prima de referencia debe estar entre 0 y 100")
	ErrBankInUse           = errors.New("el banco está referenciado por contratos y no se puede eliminar")
)

// MaxBankNameLength is the longest accepted bank name, shared with the
// contracts and receipts that store the readable label.
const MaxBankNameLength = 120

// BankInput carries the optional fields of a bank create/update. A nil pointer
// means "not sent".
type BankInput struct {
	Name                        *string
	ReferenceDownPaymentPercent *float64
	Active                      *bool
}

// BankService owns the financing bank registry.
type BankService struct {
	repo  repository.BankRepository
	audit *AuditService
}

// NewBankService creates the bank registry service.
func NewBankService(repo repository.BankRepository, audit *AuditService) *BankService {
	return &BankService{repo: repo, audit: audit}
}

// List returns every bank for the admin catalog, active or not.
func (s *BankService) List(ctx context.Context) ([]models.Bank, error) {
	return s.repo.List(ctx)
}

// PublicList returns the active banks ordered by name.
func (s *BankService) PublicList(ctx context.Context) ([]models.Bank, error) {
	return s.repo.ListActive(ctx)
}

// FindByID returns one bank or ErrBankNotFound.
func (s *BankService) FindByID(ctx context.Context, id uint) (*models.Bank, error) {
	bank, err := s.repo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBankNotFound
		}
		return nil, err
	}
	return bank, nil
}

// Resolve returns an existing bank, active or not. Receipts accept any existing
// bank because the payment may have been made before the bank was deactivated.
func (s *BankService) Resolve(ctx context.Context, id uint) (*models.Bank, error) {
	return s.FindByID(ctx, id)
}

// ResolveActive returns an existing active bank. New bank financing requires an
// active registry bank.
func (s *BankService) ResolveActive(ctx context.Context, id uint) (*models.Bank, error) {
	bank, err := s.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !bank.Active {
		return nil, ErrBankInactive
	}
	return bank, nil
}

// Create validates and stores a bank.
func (s *BankService) Create(ctx context.Context, actorID uint, input BankInput) (*models.Bank, error) {
	name, err := validateBankName(input.Name)
	if err != nil {
		return nil, err
	}
	if input.ReferenceDownPaymentPercent == nil {
		return nil, ErrBankPercentRequired
	}
	percent := *input.ReferenceDownPaymentPercent
	if percent < 0 || percent > models.MaxSettingsPercent {
		return nil, ErrBankInvalidPercent
	}
	if err := s.ensureUniqueName(ctx, name, 0); err != nil {
		return nil, err
	}
	bank := &models.Bank{
		Name:                        name,
		ReferenceDownPaymentPercent: percent,
		Active:                      true,
	}
	if input.Active != nil {
		bank.Active = *input.Active
	}
	if err := s.repo.Create(ctx, bank); err != nil {
		return nil, err
	}
	s.logAudit(ctx, actorID, "CREATE", bank.ID, fmt.Sprintf("Banco creado: %s", bank.Name))
	return bank, nil
}

// Update merges the sent fields into a bank. An omitted field keeps its stored
// value; an explicit name change is checked for uniqueness.
func (s *BankService) Update(ctx context.Context, id, actorID uint, input BankInput) (*models.Bank, error) {
	bank, err := s.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if input.Name != nil {
		name, err := validateBankName(input.Name)
		if err != nil {
			return nil, err
		}
		if err := s.ensureUniqueName(ctx, name, bank.ID); err != nil {
			return nil, err
		}
		bank.Name = name
	}
	if input.ReferenceDownPaymentPercent != nil {
		percent := *input.ReferenceDownPaymentPercent
		if percent < 0 || percent > models.MaxSettingsPercent {
			return nil, ErrBankInvalidPercent
		}
		bank.ReferenceDownPaymentPercent = percent
	}
	if input.Active != nil {
		bank.Active = *input.Active
	}
	if err := s.repo.Update(ctx, bank); err != nil {
		return nil, err
	}
	s.logAudit(ctx, actorID, "UPDATE", bank.ID, fmt.Sprintf("Banco actualizado: %s", bank.Name))
	return bank, nil
}

// Delete deactivates a bank, or refuses when a contract already references it.
// Banks are never hard-deleted so history stays readable.
func (s *BankService) Delete(ctx context.Context, id, actorID uint) error {
	bank, err := s.FindByID(ctx, id)
	if err != nil {
		return err
	}
	references, err := s.repo.CountContracts(ctx, bank.ID)
	if err != nil {
		return err
	}
	if references > 0 {
		return ErrBankInUse
	}
	if bank.Active {
		bank.Active = false
		if err := s.repo.Update(ctx, bank); err != nil {
			return err
		}
	}
	s.logAudit(ctx, actorID, "DEACTIVATE", bank.ID, fmt.Sprintf("Banco desactivado: %s", bank.Name))
	return nil
}

func (s *BankService) ensureUniqueName(ctx context.Context, name string, exceptID uint) error {
	existing, err := s.repo.FindByName(ctx, name)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if existing.ID != exceptID {
		return ErrBankDuplicateName
	}
	return nil
}

func validateBankName(value *string) (string, error) {
	if value == nil {
		return "", ErrBankNameRequired
	}
	name := models.NormalizeBankName(*value)
	if name == "" {
		return "", ErrBankNameRequired
	}
	if len([]rune(name)) > MaxBankNameLength {
		return "", ErrBankNameTooLong
	}
	return name, nil
}

func (s *BankService) logAudit(ctx context.Context, actorID uint, action string, bankID uint, detail string) {
	if s.audit == nil {
		return
	}
	logIgnoredError("audit bank change", s.audit.Log(ctx, actorID, action, "Bank", bankID, detail, "", ""))
}

// IsBankValidationError reports whether err is a bank-input rejection that the
// API should answer with 400.
func IsBankValidationError(err error) bool {
	return errors.Is(err, ErrBankNameRequired) ||
		errors.Is(err, ErrBankNameTooLong) ||
		errors.Is(err, ErrBankDuplicateName) ||
		errors.Is(err, ErrBankPercentRequired) ||
		errors.Is(err, ErrBankInvalidPercent)
}
