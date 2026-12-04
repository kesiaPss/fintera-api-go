package services

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Mock ContractRepository
type mockContractRepository struct {
	repository.ContractRepository
	mockFindByIDWithDetails func(ctx context.Context, id uint) (*models.Contract, error)
	mockFindByUser          func(ctx context.Context, userID uint) ([]models.Contract, error)
	mockList                func(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error)
}

func (m *mockContractRepository) FindByID(ctx context.Context, id uint) (*models.Contract, error) {
	return nil, nil
}
func (m *mockContractRepository) FindByIDWithDetails(ctx context.Context, id uint) (*models.Contract, error) {
	if m.mockFindByIDWithDetails != nil {
		return m.mockFindByIDWithDetails(ctx, id)
	}
	return nil, nil
}
func (m *mockContractRepository) FindByLot(ctx context.Context, lotID uint) ([]models.Contract, error) {
	return nil, nil
}
func (m *mockContractRepository) FindByUser(ctx context.Context, userID uint) ([]models.Contract, error) {
	if m.mockFindByUser != nil {
		return m.mockFindByUser(ctx, userID)
	}
	return nil, nil
}

func (m *mockContractRepository) PortfolioContractsByApplicants(ctx context.Context, userIDs []uint) ([]models.PortfolioContractRow, error) {
	return nil, nil
}

func (m *mockContractRepository) ClientIDsWithOverdueInstallments(ctx context.Context, userIDs []uint) (map[uint]bool, error) {
	return nil, nil
}
func (m *mockContractRepository) Create(ctx context.Context, contract *models.Contract) error {
	return nil
}
func (m *mockContractRepository) Update(ctx context.Context, contract *models.Contract) error {
	return nil
}
func (m *mockContractRepository) Delete(ctx context.Context, id uint) error { return nil }
func (m *mockContractRepository) List(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
	if m.mockList != nil {
		return m.mockList(ctx, query)
	}
	return nil, 0, nil
}

// StreamForCommissions delegates to mockList and chunks the result, so
// existing GenerateCommissions fixtures keep working unchanged.
func (m *mockContractRepository) StreamForCommissions(ctx context.Context, query *repository.ContractQuery, batchSize int, fn func(batch []models.Contract) error) error {
	if m.mockList == nil {
		return nil
	}
	contracts, _, err := m.mockList(ctx, query)
	if err != nil {
		return err
	}
	if batchSize <= 0 {
		batchSize = repository.PaymentScanBatchSize
	}
	for start := 0; start < len(contracts); start += batchSize {
		end := start + batchSize
		if end > len(contracts) {
			end = len(contracts)
		}
		if err := fn(contracts[start:end]); err != nil {
			return err
		}
	}
	return nil
}
func (m *mockContractRepository) FindActiveByLot(ctx context.Context, lotID uint) (*models.Contract, error) {
	return nil, nil
}
func (m *mockContractRepository) FindPendingReservations(ctx context.Context, olderThan int) ([]models.Contract, error) {
	return nil, nil
}

func TestGenerateCustomerRecordPDF(t *testing.T) {
	mockRepo := &mockContractRepository{}
	service := NewReportService(nil, mockRepo, nil, nil)

	// Setup mock data
	mockRepo.mockFindByIDWithDetails = func(ctx context.Context, id uint) (*models.Contract, error) {
		reserve := 5000.00
		down := 20000.00
		amount := 1000.00
		measureUnit := "V2"

		now := time.Now()

		return &models.Contract{
			ID:            101,
			FinancingType: models.FinancingTypeDirect,
			PaymentTerm:   12,
			ReserveAmount: &reserve,
			DownPayment:   &down,
			CreatedAt:     now,
			ApplicantUser: models.User{
				ID:       10,
				FullName: "Juan Perez",
				Identity: "0801-1990-12345",
				Phone:    "9999-9999",
				Email:    "juan@example.com",
			},
			Lot: models.Lot{
				ID:              50,
				Name:            "Lote 5",
				Length:          20,
				Width:           10,
				Price:           100000,
				MeasurementUnit: &measureUnit,
				Project: models.Project{
					ID:              5,
					Name:            "Residencial Las Colinas",
					MeasurementUnit: "V2",
				},
			},
			Payments: []models.Payment{
				{
					PaymentType: models.PaymentTypeInstallment,
					Amount:      amount,
					DueDate:     now.AddDate(0, 1, 0),
				},
				{
					PaymentType: models.PaymentTypeInstallment,
					Amount:      amount,
					DueDate:     now.AddDate(0, 12, 0), // Last payment
				},
			},
		}, nil
	}

	// Execute
	buf, err := service.GenerateCustomerRecordPDF(context.Background(), 101)
	require.NoError(t, err)
	require.NotNil(t, buf)

	content := buf.Bytes()
	assert.True(t, bytes.HasPrefix(content, []byte("%PDF-")))
	assert.Greater(t, len(content), 1024)
	assert.GreaterOrEqual(t, reportPDFPageCount(content), 1)
}

func TestGenerateRescissionContractPDF(t *testing.T) {
	mockRepo := &mockContractRepository{}
	service := NewReportService(nil, mockRepo, nil, nil)

	// Setup mock data
	mockRepo.mockFindByIDWithDetails = func(ctx context.Context, id uint) (*models.Contract, error) {
		measureUnit := "V2"
		now := time.Now()
		return &models.Contract{
			ID:        101,
			CreatedAt: now,
			ApplicantUser: models.User{
				ID:       10,
				FullName: "Juan Perez",
				Identity: "0801-1990-12345",
				Address:  func() *string { s := "Col. Kennedy"; return &s }(),
			},
			Lot: models.Lot{
				ID:              50,
				Name:            "Lote 5",
				Length:          20,
				Width:           10,
				MeasurementUnit: &measureUnit,
				Project: models.Project{
					ID:      5,
					Name:    "Residencial Las Colinas",
					Address: "Tegucigalpa",
				},
			},
		}, nil
	}

	// Execute with sample refund and penalty
	buf, err := service.GenerateRescissionContractPDF(context.Background(), 101, 5000.0, 1000.0)
	require.NoError(t, err)
	require.NotNil(t, buf)

	content := buf.Bytes()
	assert.True(t, bytes.HasPrefix(content, []byte("%PDF-")))
	assert.Greater(t, len(content), 1024)
	assert.GreaterOrEqual(t, reportPDFPageCount(content), 1)
}

func TestGenerateCommissions(t *testing.T) {
	mockRepo := &mockContractRepository{}
	service := NewReportService(nil, mockRepo, nil, nil)

	// Setup mock data
	mockRepo.mockList = func(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
		amount := 100000.00
		contracts := []models.Contract{
			{
				ID:               1,
				FinancingType:    models.FinancingTypeDirect,
				Amount:           &amount,
				CommissionAmount: 0, // Should be calculated
				Lot: models.Lot{
					Project: models.Project{
						ID:                   1,
						CommissionRateDirect: 4.0,
					},
				},
			},
			{
				ID:               2,
				FinancingType:    models.FinancingTypeBank,
				Amount:           &amount,
				CommissionAmount: 0, // Should be calculated
				Lot: models.Lot{
					Project: models.Project{
						ID:                 1,
						CommissionRateBank: 6.0,
					},
				},
			},
			{
				ID:               3,
				FinancingType:    models.FinancingTypeCash,
				Amount:           &amount,
				CommissionAmount: 0, // Should be calculated
				Lot: models.Lot{
					Project: models.Project{
						ID:                 1,
						CommissionRateCash: 7.0,
					},
				},
			},
			{
				ID:               4,
				FinancingType:    models.FinancingTypeDirect,
				Amount:           &amount,
				CommissionAmount: 500.0, // Should be used directly
				Lot: models.Lot{
					Project: models.Project{
						ID:                   1,
						CommissionRateDirect: 4.0,
					},
				},
			},
		}
		return contracts, int64(len(contracts)), nil
	}

	// Execute
	items, err := service.GenerateCommissions(context.Background(), "", "", 0, false)
	assert.NoError(t, err)
	assert.Len(t, items, 4)

	// Verify Calculations
	// 1. Direct: 4% of 100,000 = 4,000
	assert.Equal(t, "Directo", items[0].FinancingType)
	assert.InDelta(t, 4000.0, items[0].Commission, 0.01)

	// 2. Bank: 6% of 100,000 = 6,000
	assert.Equal(t, "Bancario", items[1].FinancingType)
	assert.InDelta(t, 6000.0, items[1].Commission, 0.01)

	// 3. Cash: 7% of 100,000 = 7,000
	assert.Equal(t, "Contado", items[2].FinancingType)
	assert.InDelta(t, 7000.0, items[2].Commission, 0.01)

	// 4. Pre-calculated: 500
	assert.Equal(t, "Directo", items[3].FinancingType)
	assert.InDelta(t, 500.0, items[3].Commission, 0.01)
}

func TestGenerateCommissionsReportsCreditAdjustment(t *testing.T) {
	mockRepo := &mockContractRepository{}
	commissionRepo := newFakeCommissionRepository()
	service := NewReportService(nil, mockRepo, nil, nil)
	service.SetCommissionRepository(commissionRepo)

	amount := 100000.0
	paidAt := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
	approved := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	sellerID := uint(7)
	mockRepo.mockList = func(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
		contracts := []models.Contract{
			{ID: 1, GUID: "netted", Status: models.ContractStatusApproved,
				Amount: &amount, CommissionAmount: 16800, CommissionPaidAt: &paidAt,
				CommissionAccrualDate: &approved, SellerID: &sellerID},
			{ID: 2, GUID: "cash", Status: models.ContractStatusApproved,
				Amount: &amount, CommissionAmount: 3000, CommissionPaidAt: &paidAt,
				CommissionAccrualDate: &approved, SellerID: &sellerID},
		}
		return contracts, int64(len(contracts)), nil
	}

	// Contract 1 was settled with 13,800 of seller credit; contract 2 in cash.
	commissionRepo.applications[5] = []models.CreditApplication{{
		ID: 5, CreditID: 5, ContractID: 1, Amount: 13800, CreatedAt: time.Now(),
	}}

	items, err := service.GenerateCommissions(context.Background(), "", "", 0, false)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.InDelta(t, 13800.0, items[0].CreditApplied, 0.01)
	assert.InDelta(t, 0.0, items[1].CreditApplied, 0.01)
}

func TestGenerateCommissionsIncludesCancelledContracts(t *testing.T) {
	mockRepo := &mockContractRepository{}
	service := NewReportService(nil, mockRepo, nil, nil)

	amount := 100000.0
	paidAt := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
	approved := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	sellerID := uint(7)
	mockRepo.mockList = func(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
		contracts := []models.Contract{
			{
				ID: 1, GUID: "approved-1", Status: models.ContractStatusApproved,
				Amount: &amount, CommissionAmount: 3000, CommissionPaidAt: &paidAt,
				CommissionAccrualDate: &approved, SellerID: &sellerID,
			},
			{
				ID: 2, GUID: "cancelled-paid", Status: models.ContractStatusCancelled,
				Amount: &amount, CommissionAmount: 3000, CommissionPaidAt: &paidAt,
				CommissionAccrualDate: &approved, SellerID: &sellerID,
			},
			{
				ID: 3, GUID: "cancelled-unpaid", Status: models.ContractStatusCancelled,
				Amount: &amount, CommissionAmount: 3000,
				CommissionAccrualDate: &approved, SellerID: &sellerID,
			},
		}
		return contracts, int64(len(contracts)), nil
	}

	items, err := service.GenerateCommissions(context.Background(), "", "", 0, false)
	require.NoError(t, err)
	require.Len(t, items, 3)

	assert.Equal(t, models.ContractStatusApproved, items[0].ContractStatus)
	assert.Equal(t, models.ContractStatusCancelled, items[1].ContractStatus)
	assert.Equal(t, models.ContractStatusCancelled, items[2].ContractStatus)
	assert.Equal(t, "paid", items[1].CommissionStatus)
	assert.Equal(t, "pending", items[2].CommissionStatus)

	totals := CommissionTotalsFor(items, 0)
	assert.InDelta(t, 6000.0, totals.Paid, 0.01)
	assert.InDelta(t, 3000.0, totals.Pending, 0.01)
}

type mockBalanceUserRepository struct {
	repository.UserRepository
	user *models.User
}

func (m *mockBalanceUserRepository) FindByID(ctx context.Context, id uint) (*models.User, error) {
	return m.user, nil
}

func balanceTestUser() *models.User {
	address := "Barrio El Centro, Omoa"
	return &models.User{
		ID:       36,
		FullName: "Milton Perez",
		Identity: "0801-1990-12345",
		Phone:    "9999-8888",
		Email:    "milton@example.com",
		Address:  &address,
	}
}

func balanceTestContract() *models.Contract {
	amount := 1125000.0
	reserve := 5000.0
	down := 168750.0
	balance := -1120000.0
	paid := 5000.0
	unit := "m2"
	registration := "ABC-123"
	lotAddress := "Lote 12, Ciudad Jaguar"
	approved := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)

	return &models.Contract{
		ID:            15,
		GUID:          "a1b2c3d4-5939-47bb-b7be-2fa0a15bd622",
		Status:        models.ContractStatusApproved,
		FinancingType: models.FinancingTypeDirect,
		PaymentTerm:   84,
		Currency:      "HNL",
		Amount:        &amount,
		Balance:       &balance,
		ReserveAmount: &reserve,
		DownPayment:   &down,
		ApprovedAt:    &approved,
		Lot: models.Lot{
			ID:                 7,
			Name:               "Lote 12",
			Length:             15,
			Width:              30,
			MeasurementUnit:    &unit,
			RegistrationNumber: &registration,
			Address:            &lotAddress,
			Project: models.Project{
				ID:              2,
				Name:            "Ciudad Jaguar",
				Address:         "Omoa, Cortés",
				MeasurementUnit: "m2",
			},
		},
		Payments: []models.Payment{
			{
				ID:          190,
				PaymentType: models.PaymentTypeReservation,
				Amount:      5000,
				PaidAmount:  &paid,
				Status:      models.PaymentStatusPaid,
				DueDate:     time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
			},
			{
				ID:          191,
				PaymentType: models.PaymentTypeInstallment,
				Amount:      11358,
				Status:      models.PaymentStatusPending,
				DueDate:     time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			},
			{
				ID:          192,
				PaymentType: models.PaymentTypeInstallment,
				Amount:      11358,
				Status:      models.PaymentStatusPending,
				DueDate:     time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			},
		},
		LedgerEntries: []models.ContractLedgerEntry{
			{
				EntryType:   models.EntryTypeInitial,
				Amount:      -1125000,
				Description: "Monto Inicial del Contrato",
				EntryDate:   approved,
			},
			{
				EntryType:   models.EntryTypePayment,
				Amount:      5000,
				Description: "Pago de Reserva",
				EntryDate:   time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
			},
			{
				EntryType:   models.EntryTypeInterest,
				Amount:      -100,
				Description: "Interés por mora",
				EntryDate:   time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC),
			},
		},
	}
}

func TestPrepareBalancePDFData(t *testing.T) {
	service := NewReportService(nil, nil, nil, nil)
	now := time.Date(2026, 11, 11, 15, 30, 0, 0, time.UTC)

	data := service.prepareBalancePDFData(
		balanceTestUser(),
		[]*models.Contract{balanceTestContract()},
		now,
	)

	assert.Equal(t, "Milton Perez", data.Customer.FullName)
	assert.Equal(t, "EC-000036", data.Reference)
	assert.Equal(t, "11/11/2026", data.Date)
	assert.Equal(t, 1, data.Totals.Contracts)
	assert.Equal(t, "L 1,125,000.00", data.Totals.Financed)
	assert.Equal(t, "L 5,000.00", data.Totals.Paid)
	assert.Equal(t, "L 1,120,000.00", data.Totals.Balance)
	assert.Equal(t, "L 11,358.00", data.Totals.Overdue)
	assert.True(t, data.Totals.HasOverdue)

	contract := data.Contracts[0]
	assert.Equal(t, "#15", contract.Reference)
	assert.Equal(t, "Aprobado", contract.Status)
	assert.Equal(t, "Financiamiento directo", contract.FinancingType)
	assert.Equal(t, "84 meses", contract.PaymentTerm)
	assert.Equal(t, "L 11,358.00", contract.MonthlyPayment)
	assert.Equal(t, 3, contract.PaymentCount)
	assert.Equal(t, 1, contract.PaidCount)
	assert.Equal(t, 2, contract.PendingCount)
	assert.Equal(t, "Pagado", contract.Payments[0].Status)
	assert.Equal(t, "overdue", contract.Payments[1].StatusKey)
	assert.True(t, contract.HasLedger)
	assert.Len(t, contract.Ledger, 2)
	assert.Equal(t, "Pago", contract.Ledger[0].EntryType)
	assert.Equal(t, "+L 5,000.00", contract.Ledger[0].Amount)
	assert.Equal(t, "Interés", contract.Ledger[1].EntryType)
	assert.Equal(t, "-L 100.00", contract.Ledger[1].Amount)
}

func TestGenerateUserBalancePDF(t *testing.T) {
	userRepo := &mockBalanceUserRepository{user: balanceTestUser()}
	contractRepo := &mockContractRepository{
		mockFindByUser: func(ctx context.Context, userID uint) ([]models.Contract, error) {
			return []models.Contract{*balanceTestContract()}, nil
		},
		mockFindByIDWithDetails: func(ctx context.Context, id uint) (*models.Contract, error) {
			return balanceTestContract(), nil
		},
	}
	service := NewReportService(nil, contractRepo, userRepo, nil)

	buf, err := service.GenerateUserBalancePDF(context.Background(), 36)
	require.NoError(t, err)
	require.NotNil(t, buf)

	content := buf.Bytes()
	assert.True(t, bytes.HasPrefix(content, []byte("%PDF-")), "output should be a PDF")
	assert.Greater(t, len(content), 1024, "PDF should not be tiny")
	assert.GreaterOrEqual(t, reportPDFPageCount(content), 1, "PDF should contain at least one page")
}

func TestGenerateUserBalancePDFUsesConfiguredBrand(t *testing.T) {
	userRepo := &mockBalanceUserRepository{user: balanceTestUser()}
	contractRepo := &mockContractRepository{
		mockFindByUser: func(ctx context.Context, userID uint) ([]models.Contract, error) {
			return []models.Contract{*balanceTestContract()}, nil
		},
		mockFindByIDWithDetails: func(ctx context.Context, id uint) (*models.Contract, error) {
			return balanceTestContract(), nil
		},
	}
	service := NewReportService(nil, contractRepo, userRepo, nil)
	service.SetBrandingRepository(stubPDFBrandingRepo{branding: &models.Branding{AppName: "Grupo Alpha"}})

	buf, err := service.GenerateUserBalancePDF(context.Background(), 36)
	require.NoError(t, err)
	require.NotNil(t, buf)

	content := buf.String()
	assert.Contains(t, content, "Grupo Alpha")
	assert.NotContains(t, content, "FINTERA", "the hardcoded brand must not remain")
}

func TestGetSellerDashboardStatsCommissionSplit(t *testing.T) {
	amountA := 300000.0
	amountB := 100000.0
	paidAt := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	paidAtOtherMonth := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	approvedAt := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

	contracts := []models.Contract{
		{
			ID:               1,
			Amount:           &amountA,
			CommissionAmount: 18000,
			CommissionPaidAt: &paidAt,
			ApprovedAt:       &approvedAt,
			Status:           models.ContractStatusApproved,
		},
		{
			ID:               2,
			Amount:           &amountB,
			CommissionAmount: 6000,
			CommissionPaidAt: &paidAtOtherMonth,
			ApprovedAt:       &approvedAt,
			Status:           models.ContractStatusApproved,
		},
	}
	mockRepo := &mockContractRepository{
		mockList: func(context.Context, *repository.ContractQuery) ([]models.Contract, int64, error) {
			return contracts, int64(len(contracts)), nil
		},
	}
	service := NewReportService(nil, mockRepo, nil, nil)

	stats, err := service.GetSellerDashboardStats(context.Background(), 3, 12, 2026)
	require.NoError(t, err)

	assert.Equal(t, 400000.0, stats.MonthSales)
	assert.Equal(t, 24000.0, stats.MonthCommission)
	assert.Equal(t, 24000.0, stats.AccumulatedCommission)
	assert.Equal(t, 18000.0, stats.PaidCommission)
}
