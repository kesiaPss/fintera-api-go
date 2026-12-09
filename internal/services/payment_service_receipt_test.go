package services

import (
	"context"
	"errors"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func receiptBankService(t *testing.T) (*BankService, *models.Bank) {
	t.Helper()
	service := NewBankService(newFakeBankRepository(), nil)
	bank, err := service.Create(context.Background(), 1, bankInput("BAC Credomatic", 10))
	require.NoError(t, err)
	return service, bank
}

func TestPaymentService_UpdateReceiptStoresTheRegistryBank(t *testing.T) {
	ctx := context.Background()
	bankSvc, bank := receiptBankService(t)
	paymentRepo := new(mockPaymentRepo)
	service := &PaymentService{repo: paymentRepo, bankSvc: bankSvc}

	paymentRepo.On("FindByID", ctx, uint(1)).Return(&models.Payment{
		ID: 1, ContractID: 0, Status: models.PaymentStatusPending,
	}, nil)
	paymentRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Payment) bool {
		return p.BankID != nil && *p.BankID == bank.ID &&
			p.BankName != nil && *p.BankName == "BAC Credomatic"
	})).Return(nil)

	err := service.UpdateReceipt(ctx, 1, "receipts/2026/12/a.pdf", PaymentReceiptDetails{BankID: &bank.ID}, 0)
	assert.NoError(t, err)
	paymentRepo.AssertExpectations(t)
}

func TestPaymentService_UpdateReceiptStoresAnOtherBank(t *testing.T) {
	ctx := context.Background()
	bankSvc, _ := receiptBankService(t)
	paymentRepo := new(mockPaymentRepo)
	service := &PaymentService{repo: paymentRepo, bankSvc: bankSvc}

	paymentRepo.On("FindByID", ctx, uint(1)).Return(&models.Payment{
		ID: 1, ContractID: 0, Status: models.PaymentStatusPending,
	}, nil)
	paymentRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Payment) bool {
		return p.BankID == nil && p.BankName != nil && *p.BankName == "Banco del Pacífico"
	})).Return(nil)

	err := service.UpdateReceipt(ctx, 1, "receipts/2026/12/a.pdf", PaymentReceiptDetails{BankName: "Banco del Pacífico"}, 0)
	assert.NoError(t, err)
	paymentRepo.AssertExpectations(t)
}

func TestPaymentService_UpdateReceiptRejectsInvalidBankReferences(t *testing.T) {
	ctx := context.Background()
	bankSvc, bank := receiptBankService(t)
	unknown := uint(999)

	cases := []struct {
		name    string
		details PaymentReceiptDetails
		want    error
	}{
		{"missing bank", PaymentReceiptDetails{}, ErrReceiptBankRequired},
		{"both references", PaymentReceiptDetails{BankID: &bank.ID, BankName: "BAC"}, ErrReceiptBankInvalid},
		{"unknown bank id", PaymentReceiptDetails{BankID: &unknown}, ErrReceiptBankInvalid},
		{"long other name", PaymentReceiptDetails{BankName: string(make([]rune, MaxBankNameLength+1))}, ErrReceiptBankInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paymentRepo := new(mockPaymentRepo)
			service := &PaymentService{repo: paymentRepo, bankSvc: bankSvc}
			paymentRepo.On("FindByID", ctx, uint(1)).Return(&models.Payment{
				ID: 1, ContractID: 0, Status: models.PaymentStatusPending,
			}, nil)

			err := service.UpdateReceipt(ctx, 1, "receipts/2026/12/a.pdf", tc.details, 0)
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			paymentRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
		})
	}
}

func TestPaymentResponseExposesLegacyNullBankFields(t *testing.T) {
	response := (&models.Payment{ID: 1}).ToResponse()
	if response.BankID != nil || response.BankName != nil {
		t.Errorf("legacy payment bank fields = %v / %v, want nulls", response.BankID, response.BankName)
	}
}

func TestPaymentService_ValidateReceiptUpload(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects an already paid payment", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusPaid,
		}

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.ErrorContains(t, err, "ya no admite comprobante")
		ledgerRepo.AssertNotCalled(t, "CalculateBalance", ctx, uint(7))
	})

	t.Run("rejects a closed contract", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusPending,
			Contract:   models.Contract{ID: 7, Status: models.ContractStatusClosed},
		}

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.ErrorContains(t, err, "liquidado")
		ledgerRepo.AssertNotCalled(t, "CalculateBalance", ctx, uint(7))
	})

	t.Run("rejects a cancelled payment", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusCancelled,
			Contract:   models.Contract{ID: 7, Status: models.ContractStatusApproved},
		}

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.ErrorContains(t, err, "ya no admite comprobante")
		ledgerRepo.AssertNotCalled(t, "CalculateBalance", ctx, uint(7))
	})

	t.Run("rejects a cancelled contract", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusPending,
			Contract:   models.Contract{ID: 7, Status: models.ContractStatusCancelled},
		}

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.ErrorContains(t, err, "cancelado")
		ledgerRepo.AssertNotCalled(t, "CalculateBalance", ctx, uint(7))
	})

	t.Run("rejects an approved contract without outstanding balance", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusPending,
			Contract:   models.Contract{ID: 7, Status: models.ContractStatusApproved},
		}

		ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(0.0, nil)

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.ErrorContains(t, err, "no tiene saldo pendiente")
		ledgerRepo.AssertExpectations(t)
	})

	t.Run("allows an approved contract with debt", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:         1,
			ContractID: 7,
			Status:     models.PaymentStatusPending,
			Contract:   models.Contract{ID: 7, Status: models.ContractStatusApproved},
		}

		ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(-65000.0, nil)

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.NoError(t, err)
		ledgerRepo.AssertExpectations(t)
	})

	t.Run("allows the reservation of a pending contract", func(t *testing.T) {
		ledgerRepo := new(mockLedgerRepo)
		service := &PaymentService{ledgerRepo: ledgerRepo}
		payment := &models.Payment{
			ID:          1,
			ContractID:  7,
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeReservation,
			Contract:    models.Contract{ID: 7, Status: models.ContractStatusPending},
		}

		err := service.ValidateReceiptUpload(ctx, payment)

		assert.NoError(t, err)
		ledgerRepo.AssertNotCalled(t, "CalculateBalance", ctx, uint(7))
	})
}
