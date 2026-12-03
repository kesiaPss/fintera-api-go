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

func documentPolicy(dni, rtn, income bool) models.SettingsPolicy {
	policy := previewPricingPolicy()
	policy.RequireIdentityDocument = dni
	policy.RequireTaxDocument = rtn
	policy.RequireIncomeProof = income
	return policy
}

func TestRequiredKindsComeFromTheSettingsPolicy(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(true, false, true))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, false)
	dni, rtn, income := svc.RequiredKinds()
	assert.True(t, dni)
	assert.False(t, rtn, "the RTN is optional for this deployment")
	assert.True(t, income)
}

func TestExplicitEnvFlagOverridesTheDNIandRTNSettings(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(false, false, true))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, true, true)
	dni, rtn, income := svc.RequiredKinds()
	assert.True(t, dni)
	assert.True(t, rtn)
	// The flag predates the income proof, so it never touches it.
	assert.True(t, income, "the income proof stays under the settings")

	svcOff := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, true)
	dni, rtn, _ = svcOff.RequiredKinds()
	assert.False(t, dni)
	assert.False(t, rtn)
}

func TestCheckRequirementOnlyNamesTheRequiredMissingKinds(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(false, true, false))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, false)

	err := svc.CheckRequirement(context.Background(), 7, nil, 0)
	require.Error(t, err)

	var required ErrIdentityDocumentsRequired
	require.True(t, errors.As(err, &required))
	assert.Equal(t, []string{models.IdentityDocumentKindRTN}, required.Missing)
}

func TestIncomeProofIsSatisfiedByAnyAttachment(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(true, true, true))

	svc := newIdentityTestServiceWithOverride(t, newFakeIdentityRepo(), &fakeContractRepo{}, false, false)

	uploads := []IdentityDocumentUpload{
		{Kind: models.IdentityDocumentKindDNI},
		{Kind: models.IdentityDocumentKindRTN},
	}

	missing, err := svc.MissingKinds(context.Background(), 7, uploads, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{DocumentRequirementIncome}, missing)

	missing, err = svc.MissingKinds(context.Background(), 7, uploads, 1)
	require.NoError(t, err)
	assert.Empty(t, missing)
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

	last := preview.Payments[len(preview.Payments)-1]
	assert.Equal(t, models.PaymentTypeInstallment, last.PaymentType)
	assert.Equal(t, last.DueDate.Day(), preview.Summary.DueDay)
	assert.Equal(t, last.Amount, preview.Summary.Monthly)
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
