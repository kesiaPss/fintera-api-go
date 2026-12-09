package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func conditionsContract(status string) *models.Contract {
	amount, down, reserve := 400000.0, 200000.0, 120000.0
	return &models.Contract{
		ID:            16,
		GUID:          "contract-16",
		Status:        status,
		FinancingType: models.FinancingTypeDirect,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
		PaymentTerm:   12,
	}
}

func configureConditionsTransaction(service *ContractService, gdb *gorm.DB) {
	repos := repository.NewRepositories(gdb)
	repos.Contract = service.repo
	repos.Payment = service.paymentRepo
	repos.Ledger = service.ledgerRepo
	service.SetTransactionRunner(func(ctx context.Context, fn func(*repository.Repositories) error) error {
		return fn(repos)
	})
}

func TestAdjustConditionsGuards(t *testing.T) {
	ctx := context.Background()

	for _, status := range []string{
		models.ContractStatusPending,
		models.ContractStatusSubmitted,
		models.ContractStatusRejected,
		models.ContractStatusCancelled,
		models.ContractStatusClosed,
	} {
		t.Run("state "+status, func(t *testing.T) {
			service, contractRepo, _, _, _, _, _ := newContractServiceForActions(t)
			configureConditionsTransaction(service, service.auditSvc.db)
			contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(conditionsContract(status), nil)

			_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 420000, DownPaymentPercent: 50})
			assert.ErrorIs(t, err, ErrConditionsState)
			contractRepo.AssertNotCalled(t, "Update", ctx, mock.Anything)
		})
	}

	t.Run("payments in review", func(t *testing.T) {
		service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
		configureConditionsTransaction(service, service.auditSvc.db)
		contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(conditionsContract(models.ContractStatusApproved), nil)
		paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
			{ID: 1, Status: models.PaymentStatusSubmitted, PaymentType: models.PaymentTypeInstallment},
		}, nil)

		_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 420000, DownPaymentPercent: 50})
		assert.ErrorIs(t, err, ErrPaymentsInReview)
		contractRepo.AssertNotCalled(t, "Update", ctx, mock.Anything)
	})

	t.Run("invalid price", func(t *testing.T) {
		service, contractRepo, _, _, _, _, _ := newContractServiceForActions(t)
		configureConditionsTransaction(service, service.auditSvc.db)
		contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(conditionsContract(models.ContractStatusApproved), nil)

		_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 0, DownPaymentPercent: 50})
		assert.ErrorIs(t, err, ErrInvalidConditionsPrice)
	})
}

func TestAdjustConditionsPricingCodes(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		percent float64
		reserve float64
		want    string
	}{
		{"below the minimum", 5, 120000, PricingErrDownPaymentBelowMinimum},
		{"above the maximum", 90, 120000, PricingErrDownPaymentAboveMaximum},
		{"reservation above the new prima", 10, 120000, PricingErrReserveAboveDownPayment},
		{"reservation below its share", 50, 40000, PricingErrReserveBelowMinPercent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
			configureConditionsTransaction(service, service.auditSvc.db)
			contract := conditionsContract(models.ContractStatusApproved)
			contract.ReserveAmount = &tc.reserve
			contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
			paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{}, nil)

			_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 400000, DownPaymentPercent: tc.percent})
			require.Error(t, err)
			var pricingErr *PricingError
			require.ErrorAs(t, err, &pricingErr)
			assert.Equal(t, tc.want, pricingErr.Code)
			contractRepo.AssertNotCalled(t, "Update", ctx, mock.Anything)
		})
	}
}

func TestAdjustConditionsRegeneratesOnlyUnpaidRows(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	configureConditionsTransaction(service, service.auditSvc.db)

	contract := conditionsContract(models.ContractStatusApproved)
	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)

	paidDue := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	firstPending := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	secondPending := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
		{ID: 1, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeReservation, Amount: 120000, DueDate: paidDue},
		{ID: 2, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeInstallment, Amount: 16666.67, DueDate: paidDue},
		{ID: 3, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment, Amount: 16666.67, DueDate: firstPending},
		{ID: 4, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment, Amount: 16666.67, DueDate: secondPending},
	}, nil)
	var deleted []uint
	paymentRepo.On("Delete", ctx, mock.AnythingOfType("uint")).
		Run(func(args mock.Arguments) { deleted = append(deleted, args.Get(1).(uint)) }).
		Return(nil)
	var created []models.Payment
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) { created = append(created, *args.Get(1).(*models.Payment)) }).
		Return(nil)

	ledgerRepo.On("Create", ctx, mock.MatchedBy(func(entry *models.ContractLedgerEntry) bool {
		return entry.EntryType == models.EntryTypeAdjustment && entry.Amount == -20000
	})).Return(nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(16)).Return(-205000.0, nil)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	updated, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 420000, DownPaymentPercent: 50, ActorID: 1})
	require.NoError(t, err)
	require.NotNil(t, updated)

	assert.Equal(t, []uint{3, 4}, deleted, "only the unpaid installments are removed")
	assert.Equal(t, 420000.0, *contract.Amount)
	assert.Equal(t, 210000.0, *contract.DownPayment)
	assert.Equal(t, -205000.0, *contract.Balance)

	// 1 prima balance + 11 installments: one installment is already paid, so the
	// regenerated rows amortize the remainder over the remaining term.
	require.Len(t, created, 12)
	assert.Equal(t, models.PaymentTypeDownPayment, created[0].PaymentType)
	assert.Equal(t, 90000.0, created[0].Amount)
	assert.True(t, created[0].DueDate.Equal(firstPending), "the prima balance keeps the first unpaid due date")
	var sum float64
	for _, row := range created[1:] {
		assert.Equal(t, models.PaymentTypeInstallment, row.PaymentType)
		sum += row.Amount
	}
	assert.InDelta(t, 193333.33, sum, 0.01, "the regenerated installments amortize the paid remainder")
	assert.True(t, created[1].DueDate.Equal(firstPending.AddDate(0, 1, 0)))
}

func TestAdjustConditionsBankKeepsBalanceDate(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	configureConditionsTransaction(service, service.auditSvc.db)

	contract := conditionsContract(models.ContractStatusSigned)
	contract.FinancingType = models.FinancingTypeBank
	maxDate := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	contract.MaxPaymentDate = &maxDate
	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
		{ID: 1, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeReservation, Amount: 120000},
		{ID: 2, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeDownPayment, Amount: 80000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
		{ID: 3, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeFull, Amount: 200000, DueDate: maxDate},
	}, nil)
	paymentRepo.On("Delete", ctx, mock.AnythingOfType("uint")).Return(nil)
	var created []models.Payment
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) { created = append(created, *args.Get(1).(*models.Payment)) }).
		Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(16)).Return(-205000.0, nil)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 420000, DownPaymentPercent: 50, ActorID: 1})
	require.NoError(t, err)
	require.Len(t, created, 2)
	assert.Equal(t, models.PaymentTypeDownPayment, created[0].PaymentType)
	assert.Equal(t, 90000.0, created[0].Amount)
	assert.Equal(t, models.PaymentTypeFull, created[1].PaymentType)
	assert.Equal(t, 210000.0, created[1].Amount)
	assert.True(t, created[1].DueDate.Equal(maxDate), "the balance keeps max_payment_date")
}

func TestAdjustConditionsRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, _ := newContractServiceForActions(t)

	contract := conditionsContract(models.ContractStatusApproved)
	repos := repository.NewRepositories(service.auditSvc.db)
	repos.Contract = contractRepo
	repos.Payment = paymentRepo
	repos.Ledger = ledgerRepo
	service.SetTransactionRunner(func(ctx context.Context, fn func(*repository.Repositories) error) error {
		before := *contract
		err := fn(repos)
		if err != nil {
			*contract = before
		}
		return err
	})

	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
		{ID: 3, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment, DueDate: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}, nil)
	paymentRepo.On("Delete", ctx, mock.AnythingOfType("uint")).Return(nil)
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).Return(errors.New("db down"))
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(16)).Return(-205000.0, nil)

	_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{LotPrice: 420000, DownPaymentPercent: 50, ActorID: 1})
	require.Error(t, err)
	assert.Equal(t, 400000.0, *contract.Amount, "a failed adjustment leaves the stored price untouched")
	assert.Equal(t, 200000.0, *contract.DownPayment)
}

func TestRebuildUnpaidRoundingAndShapes(t *testing.T) {
	schedule := NewPaymentScheduleService()
	amount, down, reserve := 400000.0, 200000.0, 120000.0
	anchor := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	direct := &models.Contract{ID: 1, FinancingType: models.FinancingTypeDirect, Amount: &amount, DownPayment: &down, ReserveAmount: &reserve, PaymentTerm: 12}
	rows, err := schedule.RebuildUnpaid(direct, anchor, RebuildUnpaidOptions{})
	require.NoError(t, err)
	require.Len(t, rows, 13)
	var sum float64
	for _, row := range rows[1:] {
		sum += row.Amount
	}
	assert.InDelta(t, 200000.0, sum, 0.001)
	assert.InDelta(t, 16700, rows[1].Amount, 0.001, "regular installments are rounded to the nearest 100")
	assert.InDelta(t, 16300, rows[12].Amount, 0.001, "the last installment absorbs the remainder")

	maxDate := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	bank := &models.Contract{ID: 1, FinancingType: models.FinancingTypeBank, Amount: &amount, DownPayment: &down, ReserveAmount: &reserve, PaymentTerm: 6, MaxPaymentDate: &maxDate}
	bankRows, err := schedule.RebuildUnpaid(bank, anchor, RebuildUnpaidOptions{})
	require.NoError(t, err)
	require.Len(t, bankRows, 2)
	assert.Equal(t, models.PaymentTypeFull, bankRows[1].PaymentType)
	assert.True(t, bankRows[1].DueDate.Equal(maxDate))

	cash := &models.Contract{ID: 1, FinancingType: models.FinancingTypeCash, Amount: &amount, DownPayment: &down, ReserveAmount: &reserve, MaxPaymentDate: &maxDate}
	cashRows, err := schedule.RebuildUnpaid(cash, anchor, RebuildUnpaidOptions{})
	require.NoError(t, err)
	require.Len(t, cashRows, 2)
	assert.True(t, cashRows[1].DueDate.Equal(maxDate))

	// A zero anchor falls back to the policy window instead of panicking.
	fallback, err := schedule.RebuildUnpaid(direct, time.Time{}, RebuildUnpaidOptions{})
	require.NoError(t, err)
	require.NotEmpty(t, fallback)
}

func TestApplyApproveConditions(t *testing.T) {
	ctx := context.Background()

	newPending := func() *models.Contract {
		contract := conditionsContract(models.ContractStatusPending)
		return contract
	}
	floatPtr := func(v float64) *float64 { return &v }
	intPtr := func(v int) *int { return &v }

	t.Run("applies the negotiated values", func(t *testing.T) {
		service, _, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
		contract := newPending()
		paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{}, nil)

		err := service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{
			LotPrice:           floatPtr(420000),
			DownPaymentPercent: floatPtr(50),
			ReserveAmount:      floatPtr(120000),
			PaymentTerm:        intPtr(18),
		})
		require.NoError(t, err)
		assert.Equal(t, 420000.0, *contract.Amount)
		assert.Equal(t, 210000.0, *contract.DownPayment)
		assert.Equal(t, 120000.0, *contract.ReserveAmount)
		assert.Equal(t, 18, contract.PaymentTerm)
	})

	t.Run("rejects a reservation once its payment was paid", func(t *testing.T) {
		service, _, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
		contract := newPending()
		paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
			{ID: 1, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeReservation, Amount: 120000},
		}, nil)

		err := service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{
			ReserveAmount: floatPtr(150000),
		})
		assert.ErrorIs(t, err, ErrReservationLocked)
		assert.Equal(t, 120000.0, *contract.ReserveAmount, "the stored reservation is untouched")
	})

	t.Run("keeps the pricing policy", func(t *testing.T) {
		service, _, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
		contract := newPending()
		paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{}, nil)

		err := service.applyApproveConditions(ctx, contract, &ApproveConditionsInput{
			LotPrice:           floatPtr(420000),
			DownPaymentPercent: floatPtr(5),
		})
		var pricing *PricingError
		require.ErrorAs(t, err, &pricing)
		assert.Equal(t, PricingErrDownPaymentBelowMinimum, pricing.Code)
	})

	t.Run("nil input is a no-op", func(t *testing.T) {
		service, _, _, _, _, _, _ := newContractServiceForActions(t)
		contract := newPending()
		require.NoError(t, service.applyApproveConditions(ctx, contract, nil))
		assert.Equal(t, 400000.0, *contract.Amount)
		assert.Equal(t, 200000.0, *contract.DownPayment)
	})
}

func TestAdjustConditionsTermAndReserveUsesRemainder(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	configureConditionsTransaction(service, service.auditSvc.db)

	contract := conditionsContract(models.ContractStatusApproved)
	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)

	anchor := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
		{ID: 1, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeReservation, Amount: 120000, DueDate: anchor},
		{ID: 2, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeInstallment, Amount: 16666.67, DueDate: anchor},
		{ID: 3, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment, Amount: 16666.67, DueDate: anchor.AddDate(0, 1, 0)},
	}, nil)
	var updatedReservation *models.Payment
	paymentRepo.On("Update", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) { updatedReservation = args.Get(1).(*models.Payment) }).
		Return(nil)
	paymentRepo.On("Delete", ctx, mock.AnythingOfType("uint")).Return(nil)
	var created []models.Payment
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) { created = append(created, *args.Get(1).(*models.Payment)) }).
		Return(nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(16)).Return(-280000.0, nil)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	reserve := 100000.0
	term := 18
	_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{
		LotPrice:           400000,
		DownPaymentPercent: 50,
		ReserveAmount:      &reserve,
		PaymentTerm:        &term,
		ActorID:            1,
	})
	require.NoError(t, err)
	require.NotNil(t, updatedReservation)
	assert.Equal(t, 100000.0, updatedReservation.Amount, "the unpaid reservation follows the new amount")
	assert.Equal(t, 18, contract.PaymentTerm)
	assert.Equal(t, 100000.0, *contract.ReserveAmount)

	// A paid installment is kept: the regenerated rows cover the remainder over
	// the remaining 17 months (one prima row + 17 installments).
	require.Len(t, created, 18)
	assert.Equal(t, models.PaymentTypeDownPayment, created[0].PaymentType)
	assert.Equal(t, 100000.0, created[0].Amount)
	var sum float64
	for _, row := range created[1:] {
		sum += row.Amount
	}
	assert.InDelta(t, 183333.33, sum, 0.01)
	ledgerRepo.AssertNotCalled(t, "Create", ctx, mock.Anything)
}

func TestAdjustConditionsReservationLocked(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
	configureConditionsTransaction(service, service.auditSvc.db)

	contract := conditionsContract(models.ContractStatusApproved)
	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{
		{ID: 1, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeReservation, Amount: 120000},
	}, nil)

	reserve := 100000.0
	_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{
		LotPrice:           400000,
		DownPaymentPercent: 50,
		ReserveAmount:      &reserve,
	})
	assert.ErrorIs(t, err, ErrReservationLocked)
	contractRepo.AssertNotCalled(t, "Update", ctx, mock.Anything)
}

func TestAdjustConditionsNoChangeSkipsWritesAndAudit(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)
	configureConditionsTransaction(service, service.auditSvc.db)

	contract := conditionsContract(models.ContractStatusApproved)
	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-16").Return(contract, nil)
	paymentRepo.On("FindByContract", ctx, uint(16)).Return([]models.Payment{}, nil)

	_, err := service.AdjustConditions(ctx, "contract-16", ContractConditionsInput{
		LotPrice:           400000,
		DownPaymentPercent: 50,
		ActorID:            1,
	})
	require.NoError(t, err)
	contractRepo.AssertNotCalled(t, "Update", ctx, mock.Anything)
	paymentRepo.AssertNotCalled(t, "Delete", ctx, mock.Anything)
}
