package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Mock Repositories

type mockContractRepo struct {
	mock.Mock
	// identityLinks records the links of the last transactional creation.
	identityLinks []models.ContractIdentityDocument
}

func (m *mockContractRepo) FindByID(ctx context.Context, id uint) (*models.Contract, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindByIDWithDetails(ctx context.Context, id uint) (*models.Contract, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindByIDWithDetailsForUpdate(ctx context.Context, id uint) (*models.Contract, error) {
	return m.FindByIDWithDetails(ctx, id)
}

// LockByID is a no-op in unit tests: focused tests run the service without a
// transaction runner, so the locking branch never calls it, and the locked
// transaction paths are covered by the live-database tests.
func (m *mockContractRepo) LockByID(ctx context.Context, id uint) error {
	return nil
}

func (m *mockContractRepo) FindByGUIDWithDetails(ctx context.Context, guid string) (*models.Contract, error) {
	args := m.Called(ctx, guid)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindByGUIDWithDetailsForUpdate(ctx context.Context, guid string) (*models.Contract, error) {
	return m.FindByGUIDWithDetails(ctx, guid)
}

func (m *mockContractRepo) FindByLot(ctx context.Context, lotID uint) ([]models.Contract, error) {
	args := m.Called(ctx, lotID)
	return args.Get(0).([]models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindByUser(ctx context.Context, userID uint) ([]models.Contract, error) {
	args := m.Called(ctx, userID)
	return args.Get(0).([]models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindByUserIDs(ctx context.Context, userIDs []uint) ([]models.Contract, error) {
	args := m.Called(ctx, userIDs)
	return args.Get(0).([]models.Contract), args.Error(1)
}

func (m *mockContractRepo) Create(ctx context.Context, contract *models.Contract) error {
	args := m.Called(ctx, contract)
	// Mirror what GORM does on insert so the tests can assert the links carry
	// a real contract id.
	if contract.ID == 0 {
		contract.ID = 1
	}
	return args.Error(0)
}

// CreateWithIdentityDocuments delegates to Create so the existing expectations
// of the tests that create contracts keep working, and stamps the contract id
// on the links the way the real repository does inside its transaction.
func (m *mockContractRepo) CreateWithIdentityDocuments(ctx context.Context, contract *models.Contract, links []models.ContractIdentityDocument) error {
	if err := m.Create(ctx, contract); err != nil {
		return err
	}
	for i := range links {
		links[i].ContractID = contract.ID
	}
	m.identityLinks = links
	return nil
}

func (m *mockContractRepo) Update(ctx context.Context, contract *models.Contract) error {
	args := m.Called(ctx, contract)
	return args.Error(0)
}

func (m *mockContractRepo) UpdateBalance(ctx context.Context, id uint, balance float64) error {
	args := m.Called(ctx, id, balance)
	return args.Error(0)
}

func (m *mockContractRepo) UpdateClose(ctx context.Context, id uint, closedAt time.Time) error {
	args := m.Called(ctx, id, closedAt)
	return args.Error(0)
}

func (m *mockContractRepo) UpdateCancellation(ctx context.Context, contract *models.Contract) error {
	return m.Update(ctx, contract)
}

func (m *mockContractRepo) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockContractRepo) List(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
	args := m.Called(ctx, query)
	return args.Get(0).([]models.Contract), args.Get(1).(int64), args.Error(2)
}

// StreamForCommissions is only used by the commissions report, which these
// contract/payment service tests do not exercise. Provided so the fakes still
// satisfy the interface; returns no rows.
func (m *mockContractRepo) StreamForCommissions(context.Context, *repository.ContractQuery, int, func([]models.Contract) error) error {
	return nil
}

func (m *mockContractRepo) FindActiveByLot(ctx context.Context, lotID uint) (*models.Contract, error) {
	args := m.Called(ctx, lotID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindPendingReservations(ctx context.Context, olderThan int) ([]models.Contract, error) {
	args := m.Called(ctx, olderThan)
	return args.Get(0).([]models.Contract), args.Error(1)
}

func (m *mockContractRepo) FindReservationsAwaitingVoucher(ctx context.Context, olderThanHours int) ([]models.Contract, error) {
	args := m.Called(ctx, olderThanHours)
	return args.Get(0).([]models.Contract), args.Error(1)
}

func (m *mockContractRepo) MarkReservationReminderSent(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockContractRepo) MarkCommissionPaid(ctx context.Context, id uint, paidBy uint, amount float64) (float64, *uint, error) {
	args := m.Called(ctx, id, paidBy, amount)
	if args.Get(1) == nil {
		return args.Get(0).(float64), nil, args.Error(2)
	}
	sellerID := args.Get(1).(*uint)
	return args.Get(0).(float64), sellerID, args.Error(2)
}

func (m *mockContractRepo) GetStats(ctx context.Context, sellerID uint, financingType string) (*repository.ContractStats, error) {
	args := m.Called(ctx, sellerID, financingType)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*repository.ContractStats), args.Error(1)
}

func (m *mockContractRepo) HasActiveContracts(ctx context.Context, userID uint) (bool, error) {
	args := m.Called(ctx, userID)
	return args.Bool(0), args.Error(1)
}

func (m *mockContractRepo) PortfolioContractsByApplicants(ctx context.Context, userIDs []uint) ([]models.PortfolioContractRow, error) {
	args := m.Called(ctx, userIDs)
	if rows := args.Get(0); rows != nil {
		return rows.([]models.PortfolioContractRow), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *mockContractRepo) ClientIDsWithOverdueInstallments(ctx context.Context, userIDs []uint) (map[uint]bool, error) {
	args := m.Called(ctx, userIDs)
	if found := args.Get(0); found != nil {
		return found.(map[uint]bool), args.Error(1)
	}
	return nil, args.Error(1)
}

type mockUserRepoForContract struct {
	mock.Mock
}

func (m *mockUserRepoForContract) FindByID(ctx context.Context, id uint) (*models.User, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.User), args.Error(1)
}

func (m *mockUserRepoForContract) FindByIDs(ctx context.Context, ids []uint) ([]models.User, error) {
	args := m.Called(ctx, ids)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]models.User), args.Error(1)
}

func (m *mockUserRepoForContract) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	args := m.Called(ctx, email)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.User), args.Error(1)
}

func (m *mockUserRepoForContract) FindByIdentity(ctx context.Context, identity string) (*models.User, error) {
	args := m.Called(ctx, identity)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.User), args.Error(1)
}

func (m *mockUserRepoForContract) Create(ctx context.Context, user *models.User) error {
	args := m.Called(ctx, user)
	return args.Error(0)
}

func (m *mockUserRepoForContract) CreateHistoricalClient(ctx context.Context, user *models.User) error {
	return nil
}

func (m *mockUserRepoForContract) CountHistoricalClients(ctx context.Context) (int64, error) {
	return 0, nil
}

func (m *mockUserRepoForContract) Update(ctx context.Context, user *models.User) error {
	args := m.Called(ctx, user)
	return args.Error(0)
}

func (m *mockUserRepoForContract) UpdateCreditScore(ctx context.Context, userID uint, score int) error {
	args := m.Called(ctx, userID, score)
	return args.Error(0)
}

func (m *mockUserRepoForContract) SetRecoveryCode(ctx context.Context, userID uint, code string, sentAt time.Time) error {
	args := m.Called(ctx, userID, code, sentAt)
	return args.Error(0)
}

func (m *mockUserRepoForContract) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockUserRepoForContract) SoftDelete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockUserRepoForContract) Restore(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockUserRepoForContract) List(ctx context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
	args := m.Called(ctx, query)
	return args.Get(0).([]models.User), args.Get(1).(int64), args.Error(2)
}

func (m *mockUserRepoForContract) FindAdmins(ctx context.Context) ([]models.User, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.User), args.Error(1)
}

func (m *mockUserRepoForContract) CountByRole(ctx context.Context) (map[string]int64, error) {
	return map[string]int64{}, nil
}

func (m *mockUserRepoForContract) CountActiveClientsByCreator(ctx context.Context, creatorIDs []uint) (map[uint]int64, error) {
	return map[uint]int64{}, nil
}

func (m *mockUserRepoForContract) CountAllClientsByCreator(ctx context.Context, creatorIDs []uint) (map[uint]int64, error) {
	return map[uint]int64{}, nil
}

func (m *mockUserRepoForContract) ListClientsByCreator(ctx context.Context, creatorID uint, search string, page, perPage int) ([]models.User, int64, error) {
	return nil, 0, nil
}

func (m *mockUserRepoForContract) FindClientsOwnedBy(ctx context.Context, ownerID uint, clientIDs []uint) ([]models.User, error) {
	return nil, nil
}

func (m *mockUserRepoForContract) ReassignClients(ctx context.Context, clientIDs []uint, fromID, toID uint) (int64, error) {
	return 0, nil
}

func (m *mockUserRepoForContract) FindAll(ctx context.Context) ([]models.User, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.User), args.Error(1)
}

type mockPaymentRepo struct {
	mock.Mock
}

func (m *mockPaymentRepo) FindByID(ctx context.Context, id uint) (*models.Payment, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Payment), args.Error(1)
}

// FindByIDForUpdate delegates to FindByID so tests that stub the plain read
// keep working; the real locking behavior is exercised by the live-database
// concurrency tests.
func (m *mockPaymentRepo) FindByIDForUpdate(ctx context.Context, id uint) (*models.Payment, error) {
	return m.FindByID(ctx, id)
}

// LockPendingIDs reports every candidate as still pending in unit tests.
func (m *mockPaymentRepo) LockPendingIDs(ctx context.Context, ids []uint) ([]uint, error) {
	return ids, nil
}

func (m *mockPaymentRepo) FindByContract(ctx context.Context, contractID uint) ([]models.Payment, error) {
	args := m.Called(ctx, contractID)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) Create(ctx context.Context, payment *models.Payment) error {
	args := m.Called(ctx, payment)
	return args.Error(0)
}

func (m *mockPaymentRepo) Update(ctx context.Context, payment *models.Payment) error {
	args := m.Called(ctx, payment)
	return args.Error(0)
}

func (m *mockPaymentRepo) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockPaymentRepo) DeleteByContract(ctx context.Context, contractID uint) error {
	args := m.Called(ctx, contractID)
	return args.Error(0)
}

func (m *mockPaymentRepo) UpdateStatusByContract(ctx context.Context, contractID uint, fromStatuses []string, toStatus string) error {
	args := m.Called(ctx, contractID, fromStatuses, toStatus)
	return args.Error(0)
}

func (m *mockPaymentRepo) List(ctx context.Context, query *repository.ListQuery) ([]models.Payment, int64, error) {
	args := m.Called(ctx, query)
	return args.Get(0).([]models.Payment), args.Get(1).(int64), args.Error(2)
}

func (m *mockPaymentRepo) FindOverdue(ctx context.Context) ([]models.Payment, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) StreamPaidForReport(context.Context, *time.Time, *time.Time, *uint, uint, bool, int, func([]models.Payment) error) error {
	return nil
}

// FindOverdueInBatches delegates to FindOverdue and chunks the result so the
// testify mock keeps a single expectation for the overdue dataset.
func (m *mockPaymentRepo) FindOverdueInBatches(ctx context.Context, batchSize int, fn func(batch []models.Payment) error) error {
	payments, err := m.FindOverdue(ctx)
	if err != nil {
		return err
	}
	if batchSize <= 0 {
		batchSize = 1
	}
	for start := 0; start < len(payments); start += batchSize {
		end := start + batchSize
		if end > len(payments) {
			end = len(payments)
		}
		if err := fn(payments[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockPaymentRepo) FindOverdueReminders(ctx context.Context) ([]models.Payment, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) FindUpcomingReminders(ctx context.Context, leadDays int) ([]models.Payment, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) MarkOverdueReminderSent(ctx context.Context, paymentIDs []uint) error {
	args := m.Called(ctx, paymentIDs)
	return args.Error(0)
}

func (m *mockPaymentRepo) MarkUpcomingReminderSent(ctx context.Context, paymentIDs []uint) error {
	args := m.Called(ctx, paymentIDs)
	return args.Error(0)
}

func (m *mockPaymentRepo) FindPendingByUser(ctx context.Context, userID uint) ([]models.Payment, error) {
	args := m.Called(ctx, userID)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) FindPaidByMonth(ctx context.Context, month, year int) ([]models.Payment, error) {
	args := m.Called(ctx, month, year)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) GetMonthlyStats(ctx context.Context) (*repository.PaymentStats, error) {
	args := m.Called(ctx)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*repository.PaymentStats), args.Error(1)
}

func (m *mockPaymentRepo) FindByUserID(ctx context.Context, userID uint) ([]models.Payment, error) {
	args := m.Called(ctx, userID)
	return args.Get(0).([]models.Payment), args.Error(1)
}

func (m *mockPaymentRepo) BatchUpdateInterest(ctx context.Context, updates map[uint]float64) error {
	args := m.Called(ctx, updates)
	return args.Error(0)
}

type mockLedgerRepo struct {
	mock.Mock
}

func (m *mockLedgerRepo) Create(ctx context.Context, entry *models.ContractLedgerEntry) error {
	args := m.Called(ctx, entry)
	return args.Error(0)
}

func (m *mockLedgerRepo) FindByContractID(ctx context.Context, contractID uint) ([]models.ContractLedgerEntry, error) {
	args := m.Called(ctx, contractID)
	return args.Get(0).([]models.ContractLedgerEntry), args.Error(1)
}

func (m *mockLedgerRepo) FindByPaymentID(ctx context.Context, paymentID uint) ([]models.ContractLedgerEntry, error) {
	args := m.Called(ctx, paymentID)
	return args.Get(0).([]models.ContractLedgerEntry), args.Error(1)
}

func (m *mockLedgerRepo) CalculateBalance(ctx context.Context, contractID uint) (float64, error) {
	args := m.Called(ctx, contractID)
	return args.Get(0).(float64), args.Error(1)
}

func (m *mockLedgerRepo) FindOrCreateByPaymentAndType(ctx context.Context, entry *models.ContractLedgerEntry) error {
	args := m.Called(ctx, entry)
	return args.Error(0)
}

func (m *mockLedgerRepo) BatchUpsertInterest(ctx context.Context, entries []models.ContractLedgerEntry) error {
	args := m.Called(ctx, entries)
	return args.Error(0)
}

func (m *mockLedgerRepo) DeleteByContractID(ctx context.Context, contractID uint) error {
	args := m.Called(ctx, contractID)
	return args.Error(0)
}

func TestContractService_Create(t *testing.T) {
	// Initialize logger to avoid nil pointer dereference
	logger.Setup("test")

	ctx := context.Background()
	mockContractRepo := new(mockContractRepo)
	mockLotRepo := new(mockLotRepo)
	mockUserRepo := new(mockUserRepoForContract)
	mockPaymentRepo := new(mockPaymentRepo)
	mockLedgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	worker := jobs.NewWorker(1)

	// Create notification and email services with their respective stubs
	// For simplicity, we can pass nil for services that aren't strictly accessed if we mock well,
	// but emailSvc and notificationSvc methods are called in background jobs.
	// Since we are mocking worker.EnqueueAsync or letting the background job run and fail,
	// we should probably just test the synchronous part and ignore background job errors
	// or provide proper stubs. Let's pass nil and intercept worker if needed.

	notificationSvc := NewNotificationService(nil, nil)

	// EmailSvc requires auth config
	cfg := &config.Config{ResendAPIKey: "mock-key"}
	emailSvc := NewEmailService(cfg)

	service := NewContractService(mockContractRepo, mockLotRepo, mockUserRepo, mockPaymentRepo, mockLedgerRepo, notificationSvc, emailSvc, auditSvc, worker)

	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  10000,
		Project: models.Project{
			Name: "Test Project",
		},
	}

	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
	}

	applicant := &models.User{
		ID:       2,
		FullName: "Test User",
	}

	mockLotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)
	mockLotRepo.On("ReserveIfAvailable", ctx, uint(1)).Return(true, nil)

	mockContractRepo.On("Create", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	mockUserRepo.On("FindByID", ctx, uint(2)).Return(applicant, nil)

	err := service.Create(ctx, contract)

	assert.NoError(t, err)
	assert.NotEmpty(t, contract.GUID)
	assert.Equal(t, 10000.0, *contract.Amount)
	assert.Equal(t, -10000.0, *contract.Balance)
	assert.Equal(t, uint(2), contract.ApplicantUser.ID, "applicant must be attached for the submitted email")
	assert.Equal(t, "Test User", contract.ApplicantUser.FullName)

	mockLotRepo.AssertExpectations(t)
	mockContractRepo.AssertExpectations(t)
	mockUserRepo.AssertExpectations(t)
}

func TestContractService_CreateWithAssignmentUsesReferralGUID(t *testing.T) {
	logger.Setup("test")

	ctx := context.Background()
	contractRepo := new(mockContractRepo)
	lotRepo := new(mockLotRepo)
	userRepo := new(mockUserRepoForContract)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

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

	guid := "8f14e45f-ceea-4a67-9c0f-1f2d3e4a5b6c"
	seller := &models.User{ID: 9, FullName: "Carlos Ruiz", Role: models.RoleSeller, Status: models.StatusActive, ReferralGUID: &guid}
	referralSvc := NewReferralService(&fakeReferralRepo{}, newFakeSellerRepo(seller), &config.Config{})
	service.SetAssignmentServices(referralSvc, nil)

	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  10000,
		Project: models.Project{
			Name: "Test Project",
		},
	}
	contract := &models.Contract{
		LotID:           1,
		ApplicantUserID: 2,
	}
	applicant := &models.User{ID: 2, FullName: "Test User"}

	lotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)
	lotRepo.On("ReserveIfAvailable", ctx, uint(1)).Return(true, nil)
	contractRepo.On("Create", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	userRepo.On("FindByID", ctx, uint(2)).Return(applicant, nil)

	err := service.CreateWithAssignment(ctx, contract, ContractAssignmentInput{ReferralGUID: guid})

	assert.NoError(t, err)
	if contract.ReferralGUID == nil || *contract.ReferralGUID != guid {
		t.Fatalf("referral_guid = %v, want %q", contract.ReferralGUID, guid)
	}
	if contract.SellerID == nil || *contract.SellerID != seller.ID {
		t.Fatalf("seller_id = %v, want %d", contract.SellerID, seller.ID)
	}
	assert.Equal(t, models.AssignmentOriginReferral, contract.AssignmentOrigin)
	assert.Equal(t, models.AssignmentStatusAccepted, contract.AssignmentStatus)
}

func TestContractService_CreateWithAssignmentAutoAcceptsSellerCreator(t *testing.T) {
	logger.Setup("test")

	ctx := context.Background()
	contractRepo := new(mockContractRepo)
	lotRepo := new(mockLotRepo)
	userRepo := new(mockUserRepoForContract)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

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

	seller := &models.User{
		ID:         9,
		FullName:   "Carlos Ruiz",
		Role:       models.RoleSeller,
		Status:     models.StatusActive,
		ScoreLevel: models.ScoreLevelHigh,
	}
	assignmentRepo := newFakeAssignmentRepo()
	assignmentSvc := newTestAssignmentService(assignmentRepo, seller)
	service.SetAssignmentServices(nil, assignmentSvc)

	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusAvailable,
		Price:  10000,
		Project: models.Project{
			Name: "Test Project",
		},
	}
	creatorID := seller.ID
	contract := &models.Contract{
		ID:              7,
		LotID:           1,
		ApplicantUserID: 2,
		CreatorID:       &creatorID,
	}
	applicant := &models.User{ID: 2, FullName: "Test User"}

	lotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)
	lotRepo.On("ReserveIfAvailable", ctx, uint(1)).Return(true, nil)
	contractRepo.On("Create", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	userRepo.On("FindByID", ctx, uint(2)).Return(applicant, nil)

	err := service.CreateWithAssignment(ctx, contract, ContractAssignmentInput{
		Origin:     models.AssignmentOriginManual,
		SellerID:   &seller.ID,
		AutoAccept: true,
	})

	assert.NoError(t, err)
	if assert.NotNil(t, contract.SellerID) {
		assert.Equal(t, seller.ID, *contract.SellerID)
	}
	assert.Equal(t, models.AssignmentOriginManual, contract.AssignmentOrigin)
	assert.Equal(t, models.AssignmentStatusAccepted, contract.AssignmentStatus)
	assert.Nil(t, contract.AcceptDeadlineAt)
	if assert.NotNil(t, contract.RespondedAt) {
		assert.False(t, contract.RespondedAt.IsZero())
	}

	assignment := assignmentRepo.assignments[1]
	if assert.NotNil(t, assignment) {
		assert.Equal(t, seller.ID, assignment.SellerID)
		assert.Equal(t, models.AssignmentStatusAccepted, assignment.Status)
	}
}

func TestContractService_CreateWithAssignmentRejectsWithoutActiveSellers(t *testing.T) {
	logger.Setup("test")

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

	assignmentRepo := newFakeAssignmentRepo()
	assignmentSvc := newTestAssignmentService(assignmentRepo)
	service.SetAssignmentServices(nil, assignmentSvc)

	contract := &models.Contract{
		ID:              7,
		LotID:           1,
		ApplicantUserID: 2,
	}

	err := service.CreateWithAssignment(ctx, contract, ContractAssignmentInput{Origin: models.AssignmentOriginManual})

	if !errors.Is(err, ErrNoActiveSellers) {
		t.Fatalf("err = %v, want ErrNoActiveSellers", err)
	}
	// The guard fires before the insert: no contract row and no side effects.
	contractRepo.AssertNotCalled(t, "Create", ctx, mock.AnythingOfType("*models.Contract"))
	lotRepo.AssertNotCalled(t, "FindByID", ctx, uint(1))
}

func TestContractService_Reject(t *testing.T) {
	// Initialize logger to avoid nil pointer dereference
	logger.Setup("test")

	ctx := context.Background()
	mockContractRepo := new(mockContractRepo)
	mockLotRepo := new(mockLotRepo)
	mockUserRepo := new(mockUserRepoForContract)
	mockPaymentRepo := new(mockPaymentRepo)
	mockLedgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	worker := jobs.NewWorker(1)

	cfg := &config.Config{ResendAPIKey: "mock-key"}
	emailSvc := NewEmailService(cfg)
	service := NewContractService(mockContractRepo, mockLotRepo, mockUserRepo, mockPaymentRepo, mockLedgerRepo, nil, emailSvc, auditSvc, worker)

	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusPending,
		ApplicantUserID: 2,
	}

	lot := &models.Lot{
		ID:     1,
		Status: models.LotStatusReserved,
	}

	mockContractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	mockContractRepo.On("Update", ctx, mock.MatchedBy(func(c *models.Contract) bool {
		return c.Status == models.ContractStatusRejected && *c.RejectionReason == "Bad credit"
	})).Return(nil)

	mockLotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)
	mockLotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.Status == models.LotStatusAvailable
	})).Return(nil)

	result, err := service.Reject(ctx, 1, "Bad credit", 1)

	assert.NoError(t, err)
	assert.Equal(t, models.ContractStatusRejected, result.Status)

	mockContractRepo.AssertExpectations(t)
	mockLotRepo.AssertExpectations(t)
}

func TestContractService_Cancel_ApprovedPreservesHistory(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)

	amount, paid := 10000.0, 3000.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusApproved,
		ApplicantUserID: 2,
		Amount:          &amount,
		LedgerEntries: []models.ContractLedgerEntry{
			{ID: 1, ContractID: 1, Amount: -amount, EntryType: models.EntryTypeInitial},
			{ID: 2, ContractID: 1, Amount: paid, EntryType: models.EntryTypePayment},
		},
		Payments: []models.Payment{
			{ID: 1, Status: models.PaymentStatusPending},
			{ID: 2, Status: models.PaymentStatusSubmitted},
			{ID: 3, Status: models.PaymentStatusPaid, PaidAmount: &paid},
		},
	}

	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs(uint(9), "CANCEL", "Contract", uint(1), sqlmock.AnyArg(), "", "", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.MatchedBy(func(c *models.Contract) bool {
		return c.Status == models.ContractStatusCancelled &&
			!c.Active &&
			c.Note != nil && *c.Note == "User requested" &&
			c.Balance != nil && *c.Balance == 0
	})).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(1),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)

	var createdEntries []*models.ContractLedgerEntry
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).
		Run(func(args mock.Arguments) {
			createdEntries = append(createdEntries, args.Get(1).(*models.ContractLedgerEntry))
		}).
		Return(nil)

	contractRepo.On("FindActiveByLot", ctx, uint(1)).Return(nil, gorm.ErrRecordNotFound)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1, Status: models.LotStatusFinanced}, nil)
	lotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.Status == models.LotStatusAvailable
	})).Return(nil)

	result, err := service.Cancel(ctx, 1, "User requested", 9)

	assert.NoError(t, err)
	assert.Equal(t, models.ContractStatusCancelled, result.Status)
	assert.False(t, result.Active)

	// History is preserved: rows and ledger entries are never deleted.
	paymentRepo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
	paymentRepo.AssertNotCalled(t, "DeleteByContract", mock.Anything, mock.Anything)
	ledgerRepo.AssertNotCalled(t, "DeleteByContractID", mock.Anything, mock.Anything)

	// Refund (-paid) plus write-off (+amount) settle the existing ledger to zero.
	assert.Len(t, createdEntries, 2)
	balance := -amount + paid
	for _, entry := range createdEntries {
		balance += entry.Amount
	}
	assert.InDelta(t, 0, balance, 0.0001)
	assert.Equal(t, models.PaymentStatusCancelled, result.Payments[0].Status)
	assert.Equal(t, models.PaymentStatusCancelled, result.Payments[1].Status)
	assert.Equal(t, models.PaymentStatusPaid, result.Payments[2].Status)

	contractRepo.AssertExpectations(t)
	lotRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
	assert.NoError(t, mockSQL.ExpectationsWereMet())
}

func TestContractService_Cancel_SignedContract(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount := 10000.0
	contract := &models.Contract{
		ID:              3,
		LotID:           3,
		Status:          models.ContractStatusSigned,
		ApplicantUserID: 2,
		Amount:          &amount,
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(3)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.MatchedBy(func(c *models.Contract) bool {
		return c.Status == models.ContractStatusCancelled && !c.Active
	})).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(3),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)
	ledgerRepo.On("Create", ctx, mock.MatchedBy(func(e *models.ContractLedgerEntry) bool {
		return e.EntryType == models.EntryTypeAdjustment && e.Amount == amount
	})).Return(nil)
	contractRepo.On("FindActiveByLot", ctx, uint(3)).Return(nil, gorm.ErrRecordNotFound)
	lotRepo.On("FindByID", ctx, uint(3)).Return(nil, nil)

	result, err := service.Cancel(ctx, 3, "Signed sale cancelled", 9)

	assert.NoError(t, err)
	assert.Equal(t, models.ContractStatusCancelled, result.Status)
	contractRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
}

func TestContractService_Cancel_DoesNotReleaseLotWithAnotherActiveContract(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount := 10000.0
	contract := &models.Contract{
		ID:              4,
		LotID:           4,
		Status:          models.ContractStatusApproved,
		ApplicantUserID: 2,
		Amount:          &amount,
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(4)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(4),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	contractRepo.On("FindActiveByLot", ctx, uint(4)).Return(&models.Contract{ID: 99, LotID: 4, Active: true}, nil)

	_, err := service.Cancel(ctx, 4, "Duplicate sale", 9)

	assert.NoError(t, err)
	lotRepo.AssertNotCalled(t, "FindByID", mock.Anything, mock.Anything)
	lotRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
}

func newPrepaymentService() (*ContractService, *mockContractRepo, *mockPaymentRepo, *mockLedgerRepo) {
	contractRepo := new(mockContractRepo)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)
	service := NewContractService(
		contractRepo,
		new(mockLotRepo),
		new(mockUserRepoForContract),
		paymentRepo,
		ledgerRepo,
		nil,
		nil,
		nil,
		nil,
	)
	return service, contractRepo, paymentRepo, ledgerRepo
}

func TestContractService_CapitalRepayment_RequiresApprovedContract(t *testing.T) {
	logger.Setup("test")
	ctx := context.Background()
	service, contractRepo, paymentRepo, ledgerRepo := newPrepaymentService()

	contractRepo.On("FindByIDWithDetails", ctx, uint(7)).Return(&models.Contract{
		ID:     7,
		Status: models.ContractStatusSubmitted,
	}, nil)

	err := service.CapitalRepayment(ctx, 7, 1000, 1, "", "")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "approved")
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
	ledgerRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestContractService_CapitalRepayment_RejectsAmountAboveBalance(t *testing.T) {
	logger.Setup("test")
	ctx := context.Background()
	service, contractRepo, paymentRepo, ledgerRepo := newPrepaymentService()

	contractRepo.On("FindByIDWithDetails", ctx, uint(7)).Return(&models.Contract{
		ID:     7,
		Status: models.ContractStatusApproved,
	}, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(-1000.0, nil)

	err := service.CapitalRepayment(ctx, 7, 1500, 1, "", "")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "superar el saldo")
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
	ledgerRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestContractService_CapitalRepayment_RejectsContractWithoutBalance(t *testing.T) {
	logger.Setup("test")
	ctx := context.Background()
	service, contractRepo, paymentRepo, ledgerRepo := newPrepaymentService()

	contractRepo.On("FindByIDWithDetails", ctx, uint(7)).Return(&models.Contract{
		ID:     7,
		Status: models.ContractStatusApproved,
	}, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(0.0, nil)

	err := service.CapitalRepayment(ctx, 7, 1000, 1, "", "")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no tiene saldo pendiente")
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestContractService_CreatePrepaymentRequest(t *testing.T) {
	logger.Setup("test")
	ctx := context.Background()
	service, contractRepo, paymentRepo, ledgerRepo := newPrepaymentService()

	contract := &models.Contract{
		ID:              7,
		GUID:            "contract-guid",
		Status:          models.ContractStatusApproved,
		ApplicantUserID: 2,
	}

	contractRepo.On("FindByGUIDWithDetails", ctx, "contract-guid").Return(contract, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(-10000.0, nil)
	paymentRepo.On("FindByContract", ctx, uint(7)).Return([]models.Payment{}, nil)
	paymentRepo.On("Create", ctx, mock.MatchedBy(func(p *models.Payment) bool {
		return p.ContractID == 7 &&
			p.Amount == 2500 &&
			p.Status == models.PaymentStatusSubmitted &&
			p.PaymentType == models.PaymentTypeCapitalRepayment
	})).Return(nil)

	payment, err := service.CreatePrepaymentRequest(ctx, "contract-guid", 2500)

	assert.NoError(t, err)
	assert.Equal(t, 2500.0, payment.Amount)
	assert.Equal(t, models.PaymentStatusSubmitted, payment.Status)
	assert.Equal(t, models.PaymentTypeCapitalRepayment, payment.PaymentType)

	contractRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
}

func TestContractService_CreatePrepaymentRequest_Validation(t *testing.T) {
	logger.Setup("test")
	ctx := context.Background()

	tests := []struct {
		name       string
		amount     float64
		status     string
		balance    float64
		payments   []models.Payment
		errorMatch string
	}{
		{
			name:       "non-positive amount",
			amount:     0,
			status:     models.ContractStatusApproved,
			balance:    -10000,
			errorMatch: "mayor a cero",
		},
		{
			name:       "contract not approved",
			amount:     1000,
			status:     models.ContractStatusSubmitted,
			balance:    -10000,
			errorMatch: "contrato aprobado",
		},
		{
			name:       "no outstanding balance",
			amount:     1000,
			status:     models.ContractStatusApproved,
			balance:    0,
			errorMatch: "no tiene saldo pendiente",
		},
		{
			name:       "amount exceeds balance",
			amount:     12000,
			status:     models.ContractStatusApproved,
			balance:    -10000,
			errorMatch: "no puede superar el saldo",
		},
		{
			name:    "duplicate request in review",
			amount:  1000,
			status:  models.ContractStatusApproved,
			balance: -10000,
			payments: []models.Payment{
				{ID: 9, Status: models.PaymentStatusSubmitted, PaymentType: models.PaymentTypeCapitalRepayment},
			},
			errorMatch: "en revisión",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service, contractRepo, paymentRepo, ledgerRepo := newPrepaymentService()
			contract := &models.Contract{
				ID:     7,
				GUID:   "contract-guid",
				Status: tc.status,
			}

			contractRepo.On("FindByGUIDWithDetails", ctx, "contract-guid").Return(contract, nil)
			if tc.amount > 0 {
				ledgerRepo.On("CalculateBalance", ctx, uint(7)).Return(tc.balance, nil).Maybe()
			}
			if tc.status == models.ContractStatusApproved && tc.balance < 0 {
				paymentRepo.On("FindByContract", ctx, uint(7)).Return(tc.payments, nil).Maybe()
			}

			_, err := service.CreatePrepaymentRequest(ctx, "contract-guid", tc.amount)

			assert.ErrorContains(t, err, tc.errorMatch)
			paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
		})
	}
}

// newContractServiceForActions wires a ContractService with testify repository
// mocks and a real AuditService backed by sqlmock. Email delivery is disabled so
// background jobs never make network calls.
func newContractServiceForActions(t *testing.T) (*ContractService, *mockContractRepo, *mockLotRepo, *mockUserRepoForContract, *mockPaymentRepo, *mockLedgerRepo, sqlmock.Sqlmock) {
	t.Helper()
	logger.Setup("test")

	contractRepo := new(mockContractRepo)
	lotRepo := new(mockLotRepo)
	userRepo := new(mockUserRepoForContract)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	auditSvc := NewAuditService(gdb)
	worker := jobs.NewWorker(1)
	t.Cleanup(func() { _ = worker.Shutdown(context.Background()) })

	emailSvc := NewEmailService(&config.Config{EnableEmailNotifications: false})
	notificationSvc := NewNotificationService(nil, nil)

	service := NewContractService(contractRepo, lotRepo, userRepo, paymentRepo, ledgerRepo, notificationSvc, emailSvc, auditSvc, worker)
	return service, contractRepo, lotRepo, userRepo, paymentRepo, ledgerRepo, mockSQL
}

func TestContractService_Approve(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount, down, reserve := 10000.0, 1000.0, 500.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusPending,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     2,
		FinancingType:   models.FinancingTypeDirect,
		ApplicantUserID: 2,
		Lot:             models.Lot{ID: 1, Name: "Lote 1", Project: models.Project{Name: "Proyecto"}},
		ApplicantUser:   models.User{ID: 2, FullName: "Cliente"},
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.MatchedBy(func(entry *models.ContractLedgerEntry) bool {
		return entry.EntryType == models.EntryTypeInitial && entry.Amount == -amount
	})).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{}, nil)
	created := 0
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(mock.Arguments) { created++ }).
		Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	approved, err := service.Approve(ctx, 1, 1)

	assert.NoError(t, err)
	assert.Equal(t, models.ContractStatusApproved, approved.Status)
	assert.NotNil(t, approved.ApprovedAt)
	assert.True(t, approved.Active)
	assert.Positive(t, created, "the generated payment schedule must be persisted")

	contractRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
	lotRepo.AssertExpectations(t)
}

func TestContractService_Approve_KeepsExistingReservation(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount, down, reserve := 10000.0, 1000.0, 500.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusPending,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     2,
		FinancingType:   models.FinancingTypeDirect,
		ApplicantUserID: 2,
		Lot:             models.Lot{ID: 1, Name: "Lote 1", Project: models.Project{Name: "Proyecto"}},
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{
		{ID: 9, ContractID: 1, PaymentType: models.PaymentTypeReservation, Status: models.PaymentStatusPending},
	}, nil)

	var createdTypes []string
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) {
			createdTypes = append(createdTypes, args.Get(1).(*models.Payment).PaymentType)
		}).
		Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	_, err := service.Approve(ctx, 1, 1)

	assert.NoError(t, err)
	assert.NotContains(t, createdTypes, models.PaymentTypeReservation,
		"the reservation payment created at contract creation must not be duplicated")
	assert.Positive(t, len(createdTypes))
}

func TestContractService_Approve_RejectsInvalidState(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)

	amount := 10000.0
	contract := &models.Contract{ID: 1, Status: models.ContractStatusApproved, Amount: &amount}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)

	_, err := service.Approve(ctx, 1, 1)

	assert.ErrorContains(t, err, "cannot approve contract")
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
	contractRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
}

func TestContractService_Approve_PropagatesLedgerError(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, _ := newContractServiceForActions(t)

	amount := 10000.0
	down := 2000.0
	reserve := 1000.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusPending,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     2,
		ApplicantUserID: 2,
	}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.MatchedBy(func(entry *models.ContractLedgerEntry) bool {
		return entry.EntryType == models.EntryTypeInitial && entry.Amount == -amount
	})).Return(errors.New("ledger unavailable"))

	_, err := service.Approve(ctx, 1, 1)

	assert.ErrorContains(t, err, "failed to create initial ledger entry")
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

// TestContractService_UpdatePaymentDate_MovesOnlyPendingFull pins the
// reschedule rule: the bank's date moves the pending balance payment and
// leaves submitted or settled ones untouched.
func TestContractService_UpdatePaymentDate_MovesOnlyPendingFull(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)

	amount, down, reserve := 300000.0, 90000.0, 45000.0
	old := time.Now().AddDate(0, 0, 10)
	contract := &models.Contract{
		ID:             1,
		Status:         models.ContractStatusApproved,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeBank,
		MaxPaymentDate: &old,
	}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil).Twice()
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)

	newDate := time.Now().AddDate(0, 0, 40)
	newDay := time.Date(newDate.Year(), newDate.Month(), newDate.Day(), 0, 0, 0, 0, time.UTC)
	pendingFull := models.Payment{ID: 11, PaymentType: models.PaymentTypeFull, Status: models.PaymentStatusPending, DueDate: old}
	paidFull := models.Payment{ID: 12, PaymentType: models.PaymentTypeFull, Status: models.PaymentStatusPaid, DueDate: old}
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{pendingFull, paidFull}, nil)
	paymentRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Payment) bool {
		return p.ID == 11 && p.DueDate.Equal(newDay)
	})).Return(nil).Once()

	updated, err := service.UpdatePaymentDate(ctx, 1, newDate)

	assert.NoError(t, err)
	assert.NotNil(t, updated)
	assert.True(t, updated.MaxPaymentDate.Equal(newDay))
	paymentRepo.AssertNumberOfCalls(t, "Update", 1)
}

// TestContractService_UpdatePaymentDate_RejectsOtherModalities: the date only
// applies to bank and cash contracts.
func TestContractService_UpdatePaymentDate_RejectsOtherModalities(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, _, _, _ := newContractServiceForActions(t)

	contract := &models.Contract{ID: 1, FinancingType: models.FinancingTypeDirect, Status: models.ContractStatusApproved}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)

	_, err := service.UpdatePaymentDate(ctx, 1, time.Now())

	assert.ErrorContains(t, err, "bancario o de contado")
}

// TestContractService_RepairSchedule_CreatesMissingPayments pins the repair:
// an approved bank contract that only has its reservation gets the missing
// rows without duplicating anything.
func TestContractService_RepairSchedule_CreatesMissingPayments(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount, down, reserve := 300000.0, 90000.0, 45000.0
	contract := &models.Contract{
		ID:            1,
		Status:        models.ContractStatusApproved,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
		FinancingType: models.FinancingTypeBank,
	}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil).Twice()
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{
		{ID: 9, PaymentType: models.PaymentTypeReservation, Status: models.PaymentStatusPending},
	}, nil)
	var createdTypes []string
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) {
			createdTypes = append(createdTypes, args.Get(1).(*models.Payment).PaymentType)
		}).
		Return(nil)

	_, err := service.RepairSchedule(ctx, 1, 1)

	assert.NoError(t, err)
	assert.Equal(t, []string{models.PaymentTypeDownPayment, models.PaymentTypeFull}, createdTypes)
	assert.NotNil(t, contract.MaxPaymentDate, "the provisional bank date must be stored")
}

// TestContractService_RepairSchedule_RejectsNonApproved keeps the repair off
// the normal lifecycle.
func TestContractService_RepairSchedule_RejectsNonApproved(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, _, _, _ := newContractServiceForActions(t)

	contract := &models.Contract{ID: 1, Status: models.ContractStatusPending}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)

	_, err := service.RepairSchedule(ctx, 1, 1)

	assert.ErrorContains(t, err, "contrato aprobado")
}

// TestContractService_Approve_ScheduleFailureKeepsStatus pins the atomic
// approval: when the schedule cannot be generated nothing is persisted, so the
// contract keeps its status and the approval can simply be retried.
func TestContractService_Approve_ScheduleFailureKeepsStatus(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, _, _ := newContractServiceForActions(t)

	// A bank contract without the schedule inputs cannot build its plan.
	amount := 10000.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusSubmitted,
		Amount:          &amount,
		PaymentTerm:     2,
		FinancingType:   models.FinancingTypeBank,
		ApplicantUserID: 2,
	}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)

	_, err := service.Approve(ctx, 1, 1)

	assert.ErrorContains(t, err, "failed to generate payment schedule")
	assert.Equal(t, models.ContractStatusSubmitted, contract.Status, "the status must not move before the schedule exists")
	contractRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
	paymentRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

// TestContractService_Approve_BankWithoutDateGetsProvisional pins the
// provisional bank date: a bank contract approved without a payment date gets
// one from the policy and a complete schedule.
func TestContractService_Approve_BankWithoutDateGetsProvisional(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount, down, reserve := 300000.0, 90000.0, 45000.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusSubmitted,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		FinancingType:   models.FinancingTypeBank,
		ApplicantUserID: 2,
		Lot:             models.Lot{ID: 1, Name: "Lote 1", Project: models.Project{Name: "Proyecto"}},
		ApplicantUser:   models.User{ID: 2, FullName: "Cliente"},
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{}, nil)
	var createdTypes []string
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).
		Run(func(args mock.Arguments) {
			createdTypes = append(createdTypes, args.Get(1).(*models.Payment).PaymentType)
		}).
		Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	approved, err := service.Approve(ctx, 1, 1)

	assert.NoError(t, err)
	assert.NotNil(t, approved.MaxPaymentDate, "the provisional bank date must be stored")
	assert.Equal(t, []string{
		models.PaymentTypeReservation,
		models.PaymentTypeDownPayment,
		models.PaymentTypeFull,
	}, createdTypes)
}

func TestContractService_Close_RejectsOutstandingBalance(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, _, ledgerRepo, _ := newContractServiceForActions(t)

	balance := 0.0
	contract := &models.Contract{ID: 1, Status: models.ContractStatusApproved, Balance: &balance}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(1)).Return(-250.0, nil)

	_, err := service.Close(ctx, 1)

	assert.ErrorContains(t, err, "outstanding balance")
	contractRepo.AssertNotCalled(t, "UpdateClose", mock.Anything, mock.Anything, mock.Anything)
}

func TestContractService_Close_RejectsInvalidState(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, _, ledgerRepo, _ := newContractServiceForActions(t)

	balance := 0.0
	contract := &models.Contract{ID: 1, Status: models.ContractStatusSubmitted, Balance: &balance}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(1)).Return(0.0, nil)

	_, err := service.Close(ctx, 1)

	assert.ErrorContains(t, err, "cannot close contract")
	contractRepo.AssertNotCalled(t, "UpdateClose", mock.Anything, mock.Anything, mock.Anything)
}

func TestContractService_Close_Success(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, _, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	balance := 0.0
	contract := &models.Contract{ID: 1, LotID: 1, Status: models.ContractStatusApproved, Balance: &balance, ApplicantUserID: 2}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	ledgerRepo.On("CalculateBalance", ctx, uint(1)).Return(0.0, nil)
	contractRepo.On("UpdateClose", ctx, uint(1), mock.AnythingOfType("time.Time")).Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1, Status: models.LotStatusFinanced}, nil)
	lotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.Status == models.LotStatusFullyPaid
	})).Return(nil)

	closed, err := service.Close(ctx, 1)

	assert.NoError(t, err)
	assert.Equal(t, models.ContractStatusClosed, closed.Status)
	assert.NotNil(t, closed.ClosedAt)
	assert.False(t, closed.Active)
	contractRepo.AssertExpectations(t)
	lotRepo.AssertExpectations(t)
}

func TestContractService_DeleteRejected(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	contract := &models.Contract{ID: 1, LotID: 1, Status: models.ContractStatusRejected, ApplicantUserID: 2}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	paymentRepo.On("DeleteByContract", ctx, uint(1)).Return(nil)
	ledgerRepo.On("DeleteByContractID", ctx, uint(1)).Return(nil)
	contractRepo.On("Delete", ctx, uint(1)).Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1, Status: models.LotStatusReserved}, nil)
	lotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.Status == models.LotStatusAvailable
	})).Return(nil)

	err := service.DeleteRejected(ctx, 1, 1)

	assert.NoError(t, err)
	contractRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
	lotRepo.AssertExpectations(t)
}

func TestContractService_DeleteRejected_RejectsOtherStates(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, _ := newContractServiceForActions(t)

	contract := &models.Contract{ID: 1, Status: models.ContractStatusPending}
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)

	err := service.DeleteRejected(ctx, 1, 1)

	assert.ErrorContains(t, err, "rechazado")
	paymentRepo.AssertNotCalled(t, "DeleteByContract", mock.Anything, mock.Anything)
	ledgerRepo.AssertNotCalled(t, "DeleteByContractID", mock.Anything, mock.Anything)
	contractRepo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
}

func TestContractService_ResendAccountSetup(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		service, contractRepo, _, userRepo, _, _, _ := newContractServiceForActions(t)
		contractRepo.On("FindByGUIDWithDetails", ctx, "guid").
			Return(&models.Contract{GUID: "guid", ApplicantUser: models.User{ID: 5, MustChangePassword: true}}, nil)
		userRepo.On("Update", ctx, mock.AnythingOfType("*models.User")).Return(nil)

		err := service.ResendAccountSetup(ctx, "guid")

		assert.NoError(t, err)
		userRepo.AssertExpectations(t)
	})

	t.Run("account already configured", func(t *testing.T) {
		service, contractRepo, _, userRepo, _, _, _ := newContractServiceForActions(t)
		contractRepo.On("FindByGUIDWithDetails", ctx, "guid").
			Return(&models.Contract{GUID: "guid", ApplicantUser: models.User{ID: 5, MustChangePassword: false}}, nil)

		err := service.ResendAccountSetup(ctx, "guid")

		assert.ErrorIs(t, err, ErrAccountAlreadyConfigured)
		userRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
	})

	t.Run("contract not found", func(t *testing.T) {
		service, contractRepo, _, userRepo, _, _, _ := newContractServiceForActions(t)
		contractRepo.On("FindByGUIDWithDetails", ctx, "missing").Return(nil, errors.New("not found"))

		err := service.ResendAccountSetup(ctx, "missing")

		assert.ErrorIs(t, err, ErrNotFound)
		userRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
	})
}

func TestContractService_CapitalRepayment_Success(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	contract := &models.Contract{ID: 7, Status: models.ContractStatusApproved, ApplicantUserID: 2}
	// The balance refresh runs on the worker context, so match any context.
	contractRepo.On("FindByIDWithDetails", mock.Anything, uint(7)).Return(contract, nil)
	ledgerRepo.On("CalculateBalance", mock.Anything, uint(7)).Return(-1000.0, nil)

	paymentRepo.On("Create", ctx, mock.MatchedBy(func(p *models.Payment) bool {
		return p.ContractID == 7 &&
			p.PaymentType == models.PaymentTypeCapitalRepayment &&
			p.Status == models.PaymentStatusPaid &&
			p.Amount == 1000
	})).Return(nil)
	ledgerRepo.On("Create", ctx, mock.MatchedBy(func(e *models.ContractLedgerEntry) bool {
		return e.ContractID == 7 &&
			e.EntryType == models.EntryTypePrepayment &&
			e.Amount == 1000
	})).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(7)).Return([]models.Payment{
		{ID: 20, ContractID: 7, Amount: 1000, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment},
		{ID: 21, ContractID: 7, Amount: 1000, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment},
	}, nil)
	paymentRepo.On("Delete", ctx, uint(21)).Return(nil)
	// The balance refresh happens asynchronously; make it optional for the
	// deterministic assertions below.
	contractRepo.On("Update", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil).Maybe()

	err := service.CapitalRepayment(ctx, 7, 1000, 1, "", "")

	assert.NoError(t, err)
	paymentRepo.AssertExpectations(t)
	ledgerRepo.AssertExpectations(t)
}

func TestContractService_CapitalRepayment_AutoClosesSettledContract(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, paymentRepo, ledgerRepo, _ := newContractServiceForActions(t)

	contract := &models.Contract{ID: 7, Status: models.ContractStatusApproved, ApplicantUserID: 2}
	// The auto-close path runs on the worker context, so match any context and
	// sequence the balance: outstanding first, settled afterwards.
	contractRepo.On("FindByIDWithDetails", mock.Anything, uint(7)).Return(contract, nil)
	ledgerRepo.On("CalculateBalance", mock.Anything, uint(7)).Return(-1000.0, nil).Once()
	ledgerRepo.On("CalculateBalance", mock.Anything, uint(7)).Return(0.0, nil).Maybe()
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(7)).Return([]models.Payment{}, nil)

	closed := make(chan struct{}, 1)
	contractRepo.On("Update", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil).Maybe()
	contractRepo.On("UpdateClose", mock.Anything, uint(7), mock.AnythingOfType("time.Time")).
		Run(func(args mock.Arguments) {
			select {
			case closed <- struct{}{}:
			default:
			}
		}).
		Return(nil).
		Maybe()

	err := service.CapitalRepayment(ctx, 7, 1000, 1, "", "")
	assert.NoError(t, err)

	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("expected the settled contract to be auto-closed")
	}
}

func TestContractService_Update(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, _, _, _, _, _ := newContractServiceForActions(t)

	contract := &models.Contract{ID: 1, Status: models.ContractStatusPending, PaymentTerm: 12}
	contractRepo.On("Update", ctx, contract).Return(nil)

	err := service.Update(ctx, contract)

	assert.NoError(t, err)
	contractRepo.AssertExpectations(t)
}

func TestContractService_ReleaseUnpaidReservations(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, _, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	stale := []models.Contract{
		{ID: 1, LotID: 1, Status: models.ContractStatusPending, ApplicantUserID: 2},
	}
	// The release window comes from the configured hold, not from a literal.
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	models.SetSettingsPolicy(func() models.SettingsPolicy {
		policy := models.SettingsPolicySnapshot()
		policy.HoldHours = 72
		return policy
	}())

	contractRepo.On("FindPendingReservations", ctx, 72).Return(stale, nil)
	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(&stale[0], nil)
	contractRepo.On("Update", ctx, mock.MatchedBy(func(c *models.Contract) bool {
		return c.Status == models.ContractStatusCancelled
	})).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(1),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)
	contractRepo.On("FindActiveByLot", ctx, uint(1)).Return(nil, gorm.ErrRecordNotFound)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1, Status: models.LotStatusReserved}, nil)
	lotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.Status == models.LotStatusAvailable
	})).Return(nil)

	err := service.ReleaseUnpaidReservations(ctx)

	assert.NoError(t, err)
	contractRepo.AssertExpectations(t)
	lotRepo.AssertExpectations(t)
	paymentRepo.AssertExpectations(t)
}

// TestContractService_ReleaseUnpaidReservationsContinuesAfterFailure is
// harden-payment-concurrency task 2.3: a failing cancellation of one
// reservation must not stop the release of the others.
func TestContractService_ReleaseUnpaidReservationsContinuesAfterFailure(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, _, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(2))

	stale := []models.Contract{
		{ID: 11, LotID: 11, Status: models.ContractStatusSubmitted, ApplicantUserID: 2},
		{ID: 12, LotID: 12, Status: models.ContractStatusSubmitted, ApplicantUserID: 2},
		{ID: 13, LotID: 13, Status: models.ContractStatusSubmitted, ApplicantUserID: 2},
	}
	contractRepo.On("FindPendingReservations", ctx, mock.AnythingOfType("int")).Return(stale, nil)
	for i := range stale {
		c := stale[i]
		contractRepo.On("FindByIDWithDetails", ctx, c.ID).Return(&c, nil)
		if c.ID == 12 {
			// The middle cancellation fails.
			contractRepo.On("Update", mock.Anything, &c).Return(errors.New("boom"))
			continue
		}
		contractRepo.On("Update", mock.Anything, mock.MatchedBy(func(got *models.Contract) bool {
			return got.ID == c.ID && got.Status == models.ContractStatusCancelled
		})).Return(nil)
		paymentRepo.On("UpdateStatusByContract", ctx, c.ID,
			[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
			models.PaymentStatusCancelled).Return(nil)
		contractRepo.On("FindActiveByLot", ctx, c.LotID).Return(nil, gorm.ErrRecordNotFound)
		lotRepo.On("FindByID", ctx, c.LotID).Return(&models.Lot{ID: c.LotID, Status: models.LotStatusReserved}, nil)
		lotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
			return l.ID == c.LotID && l.Status == models.LotStatusAvailable
		})).Return(nil)
	}

	err := service.ReleaseUnpaidReservations(ctx)

	assert.NoError(t, err)
	// Contracts 11 and 13 completed; 12 was attempted and its failure did not
	// abort the loop.
	for _, id := range []uint{11, 12, 13} {
		contractRepo.AssertCalled(t, "FindByIDWithDetails", ctx, id)
	}
	paymentRepo.AssertNumberOfCalls(t, "UpdateStatusByContract", 2)
}

func TestContractService_MarkCommissionPaid(t *testing.T) {
	logger.Setup("test")

	ctx := context.Background()
	contractRepo := new(mockContractRepo)
	lotRepo := new(mockLotRepo)
	userRepo := new(mockUserRepoForContract)
	paymentRepo := new(mockPaymentRepo)
	ledgerRepo := new(mockLedgerRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	auditSvc := NewAuditService(gdb)
	worker := jobs.NewWorker(1)
	cfg := &config.Config{ResendAPIKey: "mock-key"}
	emailSvc := NewEmailService(cfg)
	service := NewContractService(contractRepo, lotRepo, userRepo, paymentRepo, ledgerRepo, nil, emailSvc, auditSvc, worker)

	amount := 400000.0
	paidSellerID := uint(7)
	contract := &models.Contract{
		ID:               7,
		Status:           models.ContractStatusApproved,
		CommissionAmount: 0,
		Amount:           &amount,
		SellerID:         &paidSellerID,
		Seller:           &models.User{ID: paidSellerID, FullName: "Seller"},
		FinancingType:    models.FinancingTypeDirect,
		Lot: models.Lot{
			Project: models.Project{ID: 3, CommissionRateDirect: 4},
		},
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(7)).Return(contract, nil)
	contractRepo.On("MarkCommissionPaid", ctx, uint(7), uint(9), 16000.0).Return(16000.0, &paidSellerID, nil)

	updated, payout, err := service.MarkCommissionPaid(ctx, 7, 9)

	assert.NoError(t, err)
	assert.Nil(t, payout)
	assert.Equal(t, 16000.0, updated.CommissionAmount)
	assert.NotNil(t, updated.CommissionPaidAt)
	assert.Equal(t, uint(9), *updated.CommissionPaidBy)
	contractRepo.AssertExpectations(t)
}

func TestContractService_MarkCommissionPaid_RejectsAlreadyPaid(t *testing.T) {
	logger.Setup("test")

	ctx := context.Background()
	contractRepo := new(mockContractRepo)
	service := NewContractService(contractRepo, new(mockLotRepo), new(mockUserRepoForContract), new(mockPaymentRepo), new(mockLedgerRepo), nil, nil, nil, jobs.NewWorker(1))

	paidAt := time.Now()
	contract := &models.Contract{
		ID:               8,
		Status:           models.ContractStatusApproved,
		CommissionAmount: 1000,
		CommissionPaidAt: &paidAt,
	}
	contractRepo.On("FindByIDWithDetails", ctx, uint(8)).Return(contract, nil)

	_, _, err := service.MarkCommissionPaid(ctx, 8, 9)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "ya fue marcada")
	contractRepo.AssertExpectations(t)
}

func TestContractService_CancelCreatesCommissionCreditWhenPaid(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	commissionRepo := newFakeCommissionRepository()
	service.SetCommissionService(NewCommissionService(commissionRepo, nil, nil))

	amount, commission := 10000.0, 1500.0
	sellerID := uint(7)
	paidAt := time.Now()
	contract := &models.Contract{
		ID:               1,
		LotID:            1,
		Status:           models.ContractStatusApproved,
		ApplicantUserID:  2,
		SellerID:         &sellerID,
		Amount:           &amount,
		CommissionAmount: commission,
		CommissionPaidAt: &paidAt,
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(1),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	contractRepo.On("FindActiveByLot", ctx, uint(1)).Return(nil, gorm.ErrRecordNotFound)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	_, err := service.Cancel(ctx, 1, "Sale cancelled", 9)

	assert.NoError(t, err)
	require.Len(t, commissionRepo.credits, 1)
	for _, credit := range commissionRepo.credits {
		assert.Equal(t, sellerID, credit.SellerID)
		assert.Equal(t, uint(1), credit.ContractID)
		assert.Equal(t, commission, credit.Amount)
		assert.Equal(t, models.CommissionCreditStatusPending, credit.Status)
	}
	assert.NoError(t, mockSQL.ExpectationsWereMet())
}

func TestContractService_CancelSkipsCommissionCreditWhenUnpaid(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	commissionRepo := newFakeCommissionRepository()
	service.SetCommissionService(NewCommissionService(commissionRepo, nil, nil))

	amount := 10000.0
	sellerID := uint(7)
	contract := &models.Contract{
		ID:               1,
		LotID:            1,
		Status:           models.ContractStatusApproved,
		ApplicantUserID:  2,
		SellerID:         &sellerID,
		Amount:           &amount,
		CommissionAmount: 1500,
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	paymentRepo.On("UpdateStatusByContract", ctx, uint(1),
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	contractRepo.On("FindActiveByLot", ctx, uint(1)).Return(nil, gorm.ErrRecordNotFound)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	_, err := service.Cancel(ctx, 1, "Sale cancelled", 9)

	assert.NoError(t, err)
	assert.Empty(t, commissionRepo.credits, "an unpaid commission must not create a credit")
}
