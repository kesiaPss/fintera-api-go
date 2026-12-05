package services

import (
	"context"
	"errors"
	"testing"

	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/mock"
)

func pricingContract(financing string, amount, down, reserve float64, term int) *models.Contract {
	a, d, r := amount, down, reserve
	return &models.Contract{
		Amount:        &a,
		DownPayment:   &d,
		ReserveAmount: &r,
		PaymentTerm:   term,
		FinancingType: financing,
	}
}

func pricingCode(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var pricing *PricingError
	if !errors.As(err, &pricing) {
		t.Fatalf("error = %v, want *PricingError", err)
	}
	return pricing.Code
}

func TestValidateContractPricing(t *testing.T) {
	t.Cleanup(func() { models.SetSettingsPolicy(models.SettingsPolicySnapshot()) })
	withSchedulePolicy(t, models.SettingsPolicy{
		MinAmount:                         5000,
		ReservationDueDays:                7,
		DownPaymentDueDays:                14,
		DownPaymentDueDaysWithReservation: 21,
		DownPaymentMinPercent:             20,
		DownPaymentMaxPercent:             80,
		PaymentTermMin:                    3,
		PaymentTermMax:                    24,
		ReservationMinPercent:             50,
		DefaultCurrency:                   "HNL",
	})

	cases := []struct {
		name     string
		contract *models.Contract
		wantCode string
	}{
		{
			name:     "valid direct contract",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 30000, 20000, 12),
		},
		{
			name:     "prima at the minimum percent",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 20000, 20000, 3),
		},
		{
			name:     "prima at the maximum percent",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 80000, 40000, 24),
		},
		{
			name:     "prima below the minimum percent",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 19999, 10000, 12),
			wantCode: PricingErrDownPaymentBelowMinimum,
		},
		{
			name:     "prima above the maximum percent",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 80001, 80001, 12),
			wantCode: PricingErrDownPaymentAboveMaximum,
		},
		{
			name:     "reserve below the minimum percent of the prima",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 40000, 19999, 12),
			wantCode: PricingErrReserveBelowMinPercent,
		},
		{
			name:     "reserve above the prima",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 40000, 40001, 12),
			wantCode: PricingErrReserveAboveDownPayment,
		},
		{
			name:     "term below the minimum",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 30000, 20000, 2),
			wantCode: PricingErrPaymentTermOutOfRange,
		},
		{
			name:     "term above the maximum",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 30000, 20000, 25),
			wantCode: PricingErrPaymentTermOutOfRange,
		},
		{
			name:     "direct contract without a term",
			contract: pricingContract(models.FinancingTypeDirect, 100000, 30000, 20000, 0),
			wantCode: PricingErrPaymentTermOutOfRange,
		},
		{
			name:     "bank financing without a prima keeps the legacy rules",
			contract: pricingContract(models.FinancingTypeBank, 100000, 0, 1000, 0),
		},
		{
			name:     "bank financing validates a declared prima",
			contract: pricingContract(models.FinancingTypeBank, 100000, 80000, 40000, 0),
		},
		{
			name:     "bank prima below the minimum percent",
			contract: pricingContract(models.FinancingTypeBank, 100000, 19999, 10000, 0),
			wantCode: PricingErrDownPaymentBelowMinimum,
		},
		{
			name:     "bank reserve below the share of the prima",
			contract: pricingContract(models.FinancingTypeBank, 100000, 40000, 19999, 0),
			wantCode: PricingErrReserveBelowMinPercent,
		},
		{
			name:     "cash reserve below the derived prima share",
			contract: pricingContract(models.FinancingTypeCash, 100000, 0, 1000, 0),
			wantCode: PricingErrReserveBelowMinPercent,
		},
		{
			name:     "cash reserve inside the derived range",
			contract: pricingContract(models.FinancingTypeCash, 100000, 0, 10000, 0),
		},
		{
			name:     "cash reserve above the derived prima",
			contract: pricingContract(models.FinancingTypeCash, 100000, 0, 20001, 0),
			wantCode: PricingErrReserveAboveDownPayment,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pricingCode(t, ValidateContractPricing(tc.contract))
			if got != tc.wantCode {
				t.Errorf("code = %q, want %q", got, tc.wantCode)
			}
		})
	}

	t.Run("nil contract is skipped", func(t *testing.T) {
		if err := ValidateContractPricing(nil); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("unknown price skips the percent checks", func(t *testing.T) {
		contract := pricingContract(models.FinancingTypeDirect, 0, 0, 0, 12)
		if err := ValidateContractPricing(contract); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("missing pointers are not invented", func(t *testing.T) {
		contract := &models.Contract{FinancingType: models.FinancingTypeBank, PaymentTerm: 60}
		if err := ValidateContractPricing(contract); err != nil {
			t.Errorf("bank contracts keep their existing validation: %v", err)
		}
		contract.FinancingType = models.FinancingTypeDirect
		if got := pricingCode(t, ValidateContractPricing(contract)); got != PricingErrPaymentTermOutOfRange {
			t.Errorf("code = %q, want %q", got, PricingErrPaymentTermOutOfRange)
		}
	})

	t.Run("zero policy fields fall back to defaults", func(t *testing.T) {
		withSchedulePolicy(t, models.SettingsPolicy{})
		contract := pricingContract(models.FinancingTypeDirect, 100000, 10000, 5000, 12)
		if got := pricingCode(t, ValidateContractPricing(contract)); got != PricingErrDownPaymentBelowMinimum {
			t.Errorf("code = %q, want %q", got, PricingErrDownPaymentBelowMinimum)
		}
	})
}

// TestContractService_CreateRejectsInvalidPricing pins that a direct contract
// whose prima misses the configured window is refused before the lot is
// claimed, so a hand-built request cannot bypass the portal validation.
func TestContractService_CreateRejectsInvalidPricing(t *testing.T) {
	ctx := context.Background()
	contractRepo := new(mockContractRepo)
	lotRepo := new(mockLotRepo)
	userRepo := new(mockUserRepoForContract)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)

	gdb, _ := setupMockDB(t)
	auditSvc := NewAuditService(gdb)
	worker := jobs.NewWorker(1)
	t.Cleanup(func() { _ = worker.Shutdown(context.Background()) })

	service := NewContractService(
		contractRepo,
		lotRepo,
		userRepo,
		paymentRepo,
		ledgerRepo,
		NewNotificationService(nil, nil),
		NewEmailService(&config.Config{EnableEmailNotifications: false}),
		auditSvc,
		worker,
	)

	lot := &models.Lot{ID: 1, Status: models.LotStatusAvailable, Price: 100000}
	lotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)

	amount := 100000.0
	down := 10000.0
	reserve := 5000.0
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
		FinancingType:   models.FinancingTypeDirect,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     12,
	}

	err := service.Create(ctx, contract)
	if got := pricingCode(t, err); got != PricingErrDownPaymentBelowMinimum {
		t.Fatalf("code = %q, want %q (%v)", got, PricingErrDownPaymentBelowMinimum, err)
	}
	lotRepo.AssertNotCalled(t, "ReserveIfAvailable", ctx, uint(1))
	contractRepo.AssertNotCalled(t, "Create", ctx, mock.Anything)
}
