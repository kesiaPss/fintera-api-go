package services

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// createContractFixture wires the mocks a successful reservation creation
// needs, so each case only declares the lot and the contract it cares about.
func createContractFixture(t *testing.T, lot *models.Lot) (*ContractService, *mockContractRepo, *mockLotRepo, *mockUserRepoForContract, *mockPaymentRepo, sqlmock.Sqlmock) {
	t.Helper()
	service, contractRepo, lotRepo, userRepo, paymentRepo, _, mockSQL := newContractServiceForActions(t)

	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	lotRepo.On("FindByID", mock.Anything, lot.ID).Return(lot, nil)
	lotRepo.On("ReserveIfAvailable", mock.Anything, lot.ID).Return(true, nil)
	contractRepo.On("Create", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil)
	userRepo.On("FindByID", mock.Anything, uint(2)).Return(&models.User{ID: 2, FullName: "Cliente"}, nil)
	paymentRepo.On("Create", mock.Anything, mock.AnythingOfType("*models.Payment")).Return(nil)
	return service, contractRepo, lotRepo, userRepo, paymentRepo, mockSQL
}

func TestContractService_CreateAppliesTheProjectMarkupToDirect(t *testing.T) {
	ctx := context.Background()
	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  1000000,
		Project: models.Project{
			Name:                         "Proyecto",
			DirectFinancingMarkupPercent: 10,
		},
	}
	service, _, _, _, _, _ := createContractFixture(t, lot)

	down, reserve := 330000.0, 165000.0
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
		FinancingType:   models.FinancingTypeDirect,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     12,
	}

	require.NoError(t, service.Create(ctx, contract))
	assert.Equal(t, 1100000.0, *contract.Amount, "list price plus the 10%% project markup")
}

func TestContractService_CreateKeepsAnExplicitAmountNet(t *testing.T) {
	ctx := context.Background()
	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  1000000,
		Project: models.Project{
			Name:                         "Proyecto",
			DirectFinancingMarkupPercent: 10,
		},
	}
	service, _, _, _, _, _ := createContractFixture(t, lot)

	amount, down, reserve := 1000000.0, 300000.0, 150000.0
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
		FinancingType:   models.FinancingTypeDirect,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     12,
	}

	require.NoError(t, service.Create(ctx, contract))
	assert.Equal(t, 1000000.0, *contract.Amount, "an explicitly priced contract is already net and is not marked up again")
}

func TestContractService_NegotiatedPriceStaysNet(t *testing.T) {
	ctx := context.Background()
	service, _, _, _, _, _, _ := newContractServiceForActions(t)

	amount, down, reserve := 1000000.0, 300000.0, 200000.0
	contract := &models.Contract{
		FinancingType: models.FinancingTypeDirect,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
		PaymentTerm:   12,
	}

	price := 1234567.0
	percent := 30.0
	require.NoError(t, service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{
		LotPrice:           &price,
		DownPaymentPercent: &percent,
	}))
	assert.Equal(t, 1234567.0, *contract.Amount, "the negotiated price is used verbatim")
	assert.Equal(t, roundCents(1234567*0.3), *contract.DownPayment)
}

func TestContractService_CreateKeepsTheListPriceForCash(t *testing.T) {
	ctx := context.Background()
	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  1000000,
		Project: models.Project{
			Name:                         "Proyecto",
			DirectFinancingMarkupPercent: 10,
		},
	}
	service, _, _, _, _, _ := createContractFixture(t, lot)

	down, reserve := 300000.0, 150000.0
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
		FinancingType:   models.FinancingTypeCash,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
	}

	require.NoError(t, service.Create(ctx, contract))
	assert.Equal(t, 1000000.0, *contract.Amount, "cash keeps the list price")
}

func TestContractService_CreateDerivesTheFixedBankPrima(t *testing.T) {
	ctx := context.Background()
	bankRepo := newFakeBankRepository()
	bankSvc := NewBankService(bankRepo, nil)
	bank, err := bankSvc.Create(ctx, 1, bankInput("BAC Credomatic", 10))
	require.NoError(t, err)

	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  1000000,
		Project: models.Project{
			Name:                         "Proyecto",
			DirectFinancingMarkupPercent: 10,
		},
	}
	service, _, _, _, _, _ := createContractFixture(t, lot)
	service.SetBankService(bankSvc)

	submittedDown, reserve := 500000.0, 50000.0
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
		FinancingType:   models.FinancingTypeBank,
		BankID:          &bank.ID,
		DownPayment:     &submittedDown,
		ReserveAmount:   &reserve,
	}

	require.NoError(t, service.Create(ctx, contract))
	assert.Equal(t, 1000000.0, *contract.Amount, "bank keeps the list price")
	assert.Equal(t, 100000.0, *contract.DownPayment, "the submitted prima is replaced by the registry percentage")
	require.NotNil(t, contract.BankName)
	assert.Equal(t, "BAC Credomatic", *contract.BankName)
	assert.Equal(t, bank.ID, *contract.BankID)
}

func TestContractService_CreateRequiresAnActiveBank(t *testing.T) {
	ctx := context.Background()
	bankRepo := newFakeBankRepository()
	bankSvc := NewBankService(bankRepo, nil)
	inactive, err := bankSvc.Create(ctx, 1, BankInput{
		Name:                        stringPtr("Viejo"),
		ReferenceDownPaymentPercent: floatPtr(10),
		Active:                      boolPtr(false),
	})
	require.NoError(t, err)

	lot := &models.Lot{ID: 1, Status: models.LotStatusAvailable, Price: 1000000}
	build := func(bankID *uint) *models.Contract {
		down, reserve := 100000.0, 50000.0
		return &models.Contract{
			LotID:           1,
			ApplicantUserID: 2,
			FinancingType:   models.FinancingTypeBank,
			BankID:          bankID,
			DownPayment:     &down,
			ReserveAmount:   &reserve,
		}
	}

	service, _, lotRepo, _, _, _ := createContractFixture(t, lot)
	service.SetBankService(bankSvc)
	if err := service.Create(ctx, build(nil)); !errors.Is(err, ErrBankRequired) {
		t.Errorf("missing bank error = %v, want %v", err, ErrBankRequired)
	}

	// Errors before the lot is claimed leave it available.
	lotRepo.AssertNotCalled(t, "ReserveIfAvailable", mock.Anything, lot.ID)

	service, _, _, _, _, _ = createContractFixture(t, lot)
	service.SetBankService(bankSvc)
	if err := service.Create(ctx, build(&inactive.ID)); !errors.Is(err, ErrBankInactive) {
		t.Errorf("inactive bank error = %v, want %v", err, ErrBankInactive)
	}

	service, _, _, _, _, _ = createContractFixture(t, lot)
	service.SetBankService(bankSvc)
	unknown := uint(999)
	if err := service.Create(ctx, build(&unknown)); !errors.Is(err, ErrBankNotFound) {
		t.Errorf("unknown bank error = %v, want %v", err, ErrBankNotFound)
	}
}

func TestContractService_NegotiatedBankPriceRederivesTheFixedPrima(t *testing.T) {
	ctx := context.Background()
	bankRepo := newFakeBankRepository()
	bankSvc := NewBankService(bankRepo, nil)
	bank, err := bankSvc.Create(ctx, 1, bankInput("BAC Credomatic", 10))
	require.NoError(t, err)

	service, _, _, _, _, _, _ := newContractServiceForActions(t)
	service.SetBankService(bankSvc)

	amount, down, reserve := 1500000.0, 150000.0, 100000.0
	contract := &models.Contract{
		ID:            1,
		FinancingType: models.FinancingTypeBank,
		BankID:        &bank.ID,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
	}

	price := 1600000.0
	percent := 10.0
	if err := service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{
		LotPrice:           &price,
		DownPaymentPercent: &percent,
	}); err != nil {
		t.Fatalf("applyApproveConditions: %v", err)
	}
	assert.Equal(t, 1600000.0, *contract.Amount)
	assert.Equal(t, 160000.0, *contract.DownPayment, "the prima follows the negotiated price")

	// A different percentage is refused with the stable code.
	other := 15.0
	err = service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{DownPaymentPercent: &other})
	var pricing *PricingError
	require.ErrorAs(t, err, &pricing)
	assert.Equal(t, PricingErrDownPaymentPercentFixedByBank, pricing.Code)
}
