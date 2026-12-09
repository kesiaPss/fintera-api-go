package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func previewPricingPolicy() models.SettingsPolicy {
	return models.SettingsPolicy{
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
	}
}

func documentPolicy(dni, rtn bool) models.SettingsPolicy {
	policy := previewPricingPolicy()
	policy.RequireIdentityDocument = dni
	policy.RequireTaxDocument = rtn
	return policy
}

func TestRequiredKindsComeFromTheSettingsPolicy(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(true, false))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, false)
	dni, rtn := svc.RequiredKinds()
	assert.True(t, dni)
	assert.False(t, rtn, "the RTN is optional for this deployment")
}

func TestExplicitEnvFlagOverridesTheDNIandRTNSettings(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(false, false))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, true, true)
	dni, rtn := svc.RequiredKinds()
	assert.True(t, dni)
	assert.True(t, rtn)

	svcOff := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, true)
	dni, rtn = svcOff.RequiredKinds()
	assert.False(t, dni)
	assert.False(t, rtn)
}

func TestCheckRequirementOnlyNamesTheRequiredMissingKinds(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(false, true))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, false)

	err := svc.CheckRequirement(context.Background(), 7, nil)
	require.Error(t, err)

	var required ErrIdentityDocumentsRequired
	require.True(t, errors.As(err, &required))
	assert.Equal(t, []string{models.IdentityDocumentKindRTN}, required.Missing)
}

func TestPreviewDirectAppliesReserveToPrima(t *testing.T) {
	withSchedulePolicy(t, previewPricingPolicy())

	price := 200000.0
	prima := 60000.0
	reserve := 30000.0
	contract := &models.Contract{
		Amount:        &price,
		DownPayment:   &prima,
		ReserveAmount: &reserve,
		PaymentTerm:   12,
		FinancingType: models.FinancingTypeDirect,
	}

	preview, err := NewPaymentScheduleService().Preview(context.Background(), contract)
	require.NoError(t, err)

	assert.Equal(t, 14, preview.Summary.PaymentCount, "reserve + prima balance + 12 installments")
	assert.Equal(t, 30000.0, preview.Summary.PrimaBalance)
	assert.Equal(t, 140000.0, preview.Summary.Financed)
	assert.Equal(t, 12, preview.Summary.Term)
	assert.Greater(t, preview.Summary.Monthly, 0.0)

	var first, last *models.Payment
	for i := range preview.Payments {
		if preview.Payments[i].PaymentType != models.PaymentTypeInstallment {
			continue
		}
		if first == nil {
			first = &preview.Payments[i]
		}
		last = &preview.Payments[i]
	}
	require.NotNil(t, first)
	assert.Equal(t, first.DueDate.Day(), preview.Summary.DueDay)
	assert.Equal(t, first.Amount, preview.Summary.Monthly, "monthly reports the regular installment, not the last row")
	require.NotNil(t, last)
	var installments float64
	for _, payment := range preview.Payments {
		if payment.PaymentType == models.PaymentTypeInstallment {
			installments += payment.Amount
		}
	}
	assert.InDelta(t, 140000.0, installments, 0.001, "the last row absorbs the remainder so the installments sum to the financed amount")
}

func TestPreviewSkipsThePrimaRowWhenTheReserveCoversIt(t *testing.T) {
	withSchedulePolicy(t, previewPricingPolicy())

	price := 100000.0
	prima := 25000.0
	reserve := 25000.0
	contract := &models.Contract{
		Amount:        &price,
		DownPayment:   &prima,
		ReserveAmount: &reserve,
		PaymentTerm:   6,
		FinancingType: models.FinancingTypeDirect,
	}

	preview, err := NewPaymentScheduleService().Preview(context.Background(), contract)
	require.NoError(t, err)

	assert.Equal(t, 0.0, preview.Summary.PrimaBalance)
	assert.Equal(t, 75000.0, preview.Summary.Financed)
	assert.Equal(t, 7, preview.Summary.PaymentCount, "reserve + 6 installments")
}

func TestPreviewBankAndCashUseTheReserveAsTheOnlyAdvance(t *testing.T) {
	withSchedulePolicy(t, previewPricingPolicy())

	price := 100000.0
	reserve := 5000.0
	due := previewTestDate()
	contract := &models.Contract{
		Amount:         &price,
		DownPayment:    ptrFloat(0),
		ReserveAmount:  &reserve,
		PaymentTerm:    6,
		FinancingType:  models.FinancingTypeBank,
		MaxPaymentDate: &due,
	}

	preview, err := NewPaymentScheduleService().Preview(context.Background(), contract)
	require.NoError(t, err)

	assert.Equal(t, 95000.0, preview.Summary.Financed)
	assert.Equal(t, 0.0, preview.Summary.PrimaBalance)
	assert.Len(t, preview.Payments, 2)
}

func TestPreviewRejectsPlansThePolicyRefuses(t *testing.T) {
	withSchedulePolicy(t, previewPricingPolicy())

	price := 100000.0
	reserve := 1000.0
	prima := 50000.0
	contract := &models.Contract{
		Amount:        &price,
		DownPayment:   &prima,
		ReserveAmount: &reserve,
		PaymentTerm:   12,
		FinancingType: models.FinancingTypeDirect,
	}

	// The reserve is under 50% of the prima: the schedule itself would build,
	// so the pricing rule is what guards the endpoint.
	err := ValidateContractPricing(contract)
	var pricingErr *PricingError
	require.ErrorAs(t, err, &pricingErr)
	assert.Equal(t, PricingErrReserveBelowMinPercent, pricingErr.Code)

	preview, err := NewPaymentScheduleService().Preview(context.Background(), contract)
	require.NoError(t, err)
	assert.Len(t, preview.Payments, 14)
}

func newIdentityTestServiceWithOverride(t *testing.T, repo *fakeIdentityRepo, contractRepo *fakeContractRepo, required bool, requiredSet bool) *IdentityDocumentService {
	t.Helper()
	return NewIdentityDocumentService(repo, contractRepo, newIdentityTestStorage(t), nil, required, requiredSet)
}

func previewTestDate() time.Time {
	return time.Now().AddDate(0, 0, 30)
}

func ptrFloat(value float64) *float64 {
	return &value
}
