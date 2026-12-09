package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// contractRepoStub is a configurable in-memory ContractRepository for handler
// tests. It records writes so the tests can assert what the service persisted.
type contractRepoStub struct {
	byID              *models.Contract
	byGUID            *models.Contract
	err               error
	list              []models.Contract
	total             int64
	stats             *repository.ContractStats
	lastQuery         *repository.ContractQuery
	lastFinancingType string
	updated           []*models.Contract
	deleted           []uint
	pending           []models.Contract
	awaiting          []models.Contract
}

type commissionPayoutRepoStub struct {
	repository.CommissionRepository
	payout  *models.CommissionPayout
	preview *models.CommissionPayoutPreview
}

func (s *commissionPayoutRepoStub) PayCommissionWithCredits(context.Context, uint, uint, float64) (*models.CommissionPayout, error) {
	return s.payout, nil
}

func (s *commissionPayoutRepoStub) PreviewCommissionPayout(context.Context, *uint, float64) (*models.CommissionPayoutPreview, error) {
	return s.preview, nil
}

func (s *contractRepoStub) FindByID(context.Context, uint) (*models.Contract, error) {
	return s.byID, s.err
}

func (s *contractRepoStub) FindByIDWithDetails(context.Context, uint) (*models.Contract, error) {
	return s.byID, s.err
}

func (s *contractRepoStub) FindByIDWithDetailsForUpdate(ctx context.Context, id uint) (*models.Contract, error) {
	return s.FindByIDWithDetails(ctx, id)
}

func (s *contractRepoStub) LockByID(context.Context, uint) error {
	return s.err
}

func (s *contractRepoStub) UpdateBalance(context.Context, uint, float64) error {
	return s.err
}

func (s *contractRepoStub) UpdateClose(context.Context, uint, time.Time) error {
	return s.err
}

func (s *contractRepoStub) FindByUserIDs(context.Context, []uint) ([]models.Contract, error) {
	return nil, s.err
}

func (s *contractRepoStub) FindByGUIDWithDetails(context.Context, string) (*models.Contract, error) {
	return s.byGUID, s.err
}

func (s *contractRepoStub) FindByGUIDWithDetailsForUpdate(ctx context.Context, guid string) (*models.Contract, error) {
	return s.FindByGUIDWithDetails(ctx, guid)
}

func (s *contractRepoStub) FindByLot(context.Context, uint) ([]models.Contract, error) {
	return nil, s.err
}

func (s *contractRepoStub) FindByUser(context.Context, uint) ([]models.Contract, error) {
	return s.list, s.err
}

func (s *contractRepoStub) Create(_ context.Context, contract *models.Contract) error {
	if contract.ID == 0 {
		contract.ID = 1
	}
	return s.err
}

func (s *contractRepoStub) CreateWithIdentityDocuments(ctx context.Context, contract *models.Contract, _ []models.ContractIdentityDocument) error {
	return s.Create(ctx, contract)
}

func (s *contractRepoStub) Update(_ context.Context, contract *models.Contract) error {
	s.updated = append(s.updated, contract)
	return s.err
}

func (s *contractRepoStub) UpdateCancellation(ctx context.Context, contract *models.Contract) error {
	return s.Update(ctx, contract)
}

func (s *contractRepoStub) Delete(_ context.Context, id uint) error {
	s.deleted = append(s.deleted, id)
	return s.err
}

func (s *contractRepoStub) List(_ context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
	s.lastQuery = query
	return s.list, s.total, s.err
}

// StreamForCommissions belongs to the commissions report, which the contract
// handler tests never exercise; it exists to satisfy the interface.
func (s *contractRepoStub) StreamForCommissions(_ context.Context, _ *repository.ContractQuery, _ int, fn func([]models.Contract) error) error {
	if len(s.list) > 0 {
		return fn(s.list)
	}
	return nil
}

func (s *contractRepoStub) FindActiveByLot(context.Context, uint) (*models.Contract, error) {
	return s.byID, s.err
}

func (s *contractRepoStub) FindPendingReservations(context.Context, int) ([]models.Contract, error) {
	return s.pending, s.err
}

func (s *contractRepoStub) FindReservationsAwaitingVoucher(context.Context, int) ([]models.Contract, error) {
	return s.awaiting, s.err
}

func (s *contractRepoStub) MarkReservationReminderSent(context.Context, uint) error {
	return s.err
}

func (s *contractRepoStub) MarkCommissionPaid(_ context.Context, _ uint, _ uint, amount float64) (float64, *uint, error) {
	if s.byID != nil {
		return amount, s.byID.SellerID, s.err
	}
	return amount, nil, s.err
}

func (s *contractRepoStub) GetStats(_ context.Context, _ uint, financingType string) (*repository.ContractStats, error) {
	s.lastFinancingType = financingType
	return s.stats, s.err
}

func (s *contractRepoStub) HasActiveContracts(context.Context, uint) (bool, error) {
	return false, s.err
}

func (s *contractRepoStub) PortfolioContractsByApplicants(context.Context, []uint) ([]models.PortfolioContractRow, error) {
	return nil, s.err
}

func (s *contractRepoStub) ClientIDsWithOverdueInstallments(context.Context, []uint) (map[uint]bool, error) {
	return nil, s.err
}

type paymentStatusUpdate struct {
	contractID   uint
	fromStatuses []string
	toStatus     string
}

type paymentRepoStub struct {
	byContract        []models.Payment
	created           []*models.Payment
	deleted           []uint
	deletedByContract []uint
	updatedStatuses   []paymentStatusUpdate
	updated           []*models.Payment
	err               error
}

func (s *paymentRepoStub) FindByID(context.Context, uint) (*models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) FindByIDForUpdate(ctx context.Context, id uint) (*models.Payment, error) {
	return s.FindByID(ctx, id)
}

func (s *paymentRepoStub) LockPendingIDs(_ context.Context, ids []uint) ([]uint, error) {
	return ids, nil
}

func (s *paymentRepoStub) FindByContract(context.Context, uint) ([]models.Payment, error) {
	return s.byContract, s.err
}

func (s *paymentRepoStub) Create(_ context.Context, payment *models.Payment) error {
	if payment.ID == 0 {
		payment.ID = uint(len(s.created) + 1)
	}
	s.created = append(s.created, payment)
	return s.err
}

func (s *paymentRepoStub) Update(_ context.Context, payment *models.Payment) error {
	s.updated = append(s.updated, payment)
	return s.err
}

func (s *paymentRepoStub) Delete(_ context.Context, id uint) error {
	s.deleted = append(s.deleted, id)
	return s.err
}

func (s *paymentRepoStub) DeleteByContract(_ context.Context, contractID uint) error {
	s.deletedByContract = append(s.deletedByContract, contractID)
	return s.err
}

func (s *paymentRepoStub) UpdateStatusByContract(_ context.Context, contractID uint, fromStatuses []string, toStatus string) error {
	s.updatedStatuses = append(s.updatedStatuses, paymentStatusUpdate{
		contractID:   contractID,
		fromStatuses: fromStatuses,
		toStatus:     toStatus,
	})
	return s.err
}

func (s *paymentRepoStub) List(context.Context, *repository.ListQuery) ([]models.Payment, int64, error) {
	return nil, 0, s.err
}

func (s *paymentRepoStub) FindOverdue(context.Context) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) FindOverdueInBatches(context.Context, int, func([]models.Payment) error) error {
	return s.err
}

func (s *paymentRepoStub) StreamPaidForReport(context.Context, *time.Time, *time.Time, *uint, uint, bool, int, func([]models.Payment) error) error {
	return s.err
}

func (s *paymentRepoStub) FindOverdueReminders(context.Context) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) FindUpcomingReminders(context.Context, int) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) MarkOverdueReminderSent(context.Context, []uint) error { return s.err }

func (s *paymentRepoStub) MarkUpcomingReminderSent(context.Context, []uint) error { return s.err }

func (s *paymentRepoStub) FindPendingByUser(context.Context, uint) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) FindPaidByMonth(context.Context, int, int) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) GetMonthlyStats(context.Context) (*repository.PaymentStats, error) {
	return nil, s.err
}

func (s *paymentRepoStub) FindByUserID(context.Context, uint) ([]models.Payment, error) {
	return nil, s.err
}

func (s *paymentRepoStub) BatchUpdateInterest(context.Context, map[uint]float64) error { return s.err }

type ledgerRepoStub struct {
	entries []models.ContractLedgerEntry
	balance float64
	err     error
	created []*models.ContractLedgerEntry
	deleted []uint
}

func (s *ledgerRepoStub) Create(_ context.Context, entry *models.ContractLedgerEntry) error {
	s.created = append(s.created, entry)
	return s.err
}

func (s *ledgerRepoStub) FindByContractID(context.Context, uint) ([]models.ContractLedgerEntry, error) {
	return s.entries, s.err
}

func (s *ledgerRepoStub) FindByPaymentID(context.Context, uint) ([]models.ContractLedgerEntry, error) {
	return nil, s.err
}

func (s *ledgerRepoStub) CalculateBalance(context.Context, uint) (float64, error) {
	return s.balance, s.err
}

func (s *ledgerRepoStub) FindOrCreateByPaymentAndType(context.Context, *models.ContractLedgerEntry) error {
	return s.err
}

func (s *ledgerRepoStub) BatchUpsertInterest(context.Context, []models.ContractLedgerEntry) error {
	return s.err
}

func (s *ledgerRepoStub) DeleteByContractID(_ context.Context, contractID uint) error {
	s.deleted = append(s.deleted, contractID)
	return s.err
}

type userRepoStub struct {
	user    *models.User
	err     error
	created []*models.User
	updated []*models.User
}

func (s *userRepoStub) FindByID(context.Context, uint) (*models.User, error) {
	return s.user, s.err
}

func (s *userRepoStub) FindByIDs(context.Context, []uint) ([]models.User, error) {
	if s.user == nil {
		return nil, s.err
	}
	return []models.User{*s.user}, s.err
}

func (s *userRepoStub) FindByEmail(context.Context, string) (*models.User, error) {
	return s.user, s.err
}

func (s *userRepoStub) FindByIdentity(context.Context, string) (*models.User, error) {
	return s.user, s.err
}

func (s *userRepoStub) Create(_ context.Context, user *models.User) error {
	s.created = append(s.created, user)
	return s.err
}

func (s *userRepoStub) CreateHistoricalClient(ctx context.Context, user *models.User) error {
	return s.Create(ctx, user)
}

func (s *userRepoStub) CountHistoricalClients(context.Context) (int64, error) {
	return 0, s.err
}

func (s *userRepoStub) Update(_ context.Context, user *models.User) error {
	s.updated = append(s.updated, user)
	return s.err
}

func (s *userRepoStub) UpdateCreditScore(context.Context, uint, int) error {
	return s.err
}

func (s *userRepoStub) SetRecoveryCode(context.Context, uint, string, time.Time) error {
	return s.err
}

func (s *userRepoStub) Delete(context.Context, uint) error { return s.err }

func (s *userRepoStub) SoftDelete(context.Context, uint) error { return s.err }

func (s *userRepoStub) Restore(context.Context, uint) error { return s.err }

func (s *userRepoStub) CountByRole(context.Context) (map[string]int64, error) {
	return map[string]int64{}, s.err
}

func (s *userRepoStub) CountActiveClientsByCreator(context.Context, []uint) (map[uint]int64, error) {
	return map[uint]int64{}, s.err
}

func (s *userRepoStub) CountAllClientsByCreator(context.Context, []uint) (map[uint]int64, error) {
	return map[uint]int64{}, s.err
}

func (s *userRepoStub) ListClientsByCreator(context.Context, uint, string, int, int) ([]models.User, int64, error) {
	return nil, 0, s.err
}

func (s *userRepoStub) FindClientsOwnedBy(context.Context, uint, []uint) ([]models.User, error) {
	return nil, s.err
}

func (s *userRepoStub) ReassignClients(context.Context, []uint, uint, uint) (int64, error) {
	return 0, s.err
}

func (s *userRepoStub) List(context.Context, *repository.ListQuery) ([]models.User, int64, error) {
	return nil, 0, s.err
}

func (s *userRepoStub) FindAdmins(context.Context) ([]models.User, error) { return nil, s.err }

func (s *userRepoStub) FindAll(context.Context) ([]models.User, error) { return nil, s.err }

func newContractHandlerForTest(t *testing.T) (*ContractHandler, *contractRepoStub, *paymentRepoStub, *ledgerRepoStub, *userRepoStub, sqlmock.Sqlmock) {
	t.Helper()

	contractRepo := &contractRepoStub{}
	paymentRepo := &paymentRepoStub{}
	ledgerRepo := &ledgerRepoStub{}
	userRepo := &userRepoStub{}

	db, mockSQL, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db, DriverName: "postgres"}), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("gorm open: %v", err)
	}

	worker := jobs.NewWorker(1)
	t.Cleanup(func() { _ = worker.Shutdown(context.Background()) })

	service := services.NewContractService(
		contractRepo,
		&stubLotRepo{},
		userRepo,
		paymentRepo,
		ledgerRepo,
		services.NewNotificationService(nil, nil),
		services.NewEmailService(&config.Config{EnableEmailNotifications: false}),
		services.NewAuditService(gdb),
		worker,
	)

	return NewContractHandler(service, nil), contractRepo, paymentRepo, ledgerRepo, userRepo, mockSQL
}

func contractTestContext(method, body string, params gin.Params, userID uint, role string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
	context.Request.Header.Set("Content-Type", "application/json")
	context.Params = params
	context.Set("userID", userID)
	context.Set("userRole", role)
	return context, recorder
}

func decodeContractResponse(t *testing.T, recorder *httptest.ResponseRecorder) struct {
	Contract models.ContractResponse `json:"contract"`
	Message  string                  `json:"message"`
} {
	t.Helper()
	var payload struct {
		Contract models.ContractResponse `json:"contract"`
		Message  string                  `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, recorder.Body.String())
	}
	return payload
}

func TestContractHandler_ShowByGUID(t *testing.T) {
	receipt := "receipts/detail.pdf"
	contract := &models.Contract{
		ID:              7,
		GUID:            "contract-guid",
		Status:          models.ContractStatusApproved,
		ApplicantUserID: 5,
		Payments: []models.Payment{{
			Status:       models.PaymentStatusSubmitted,
			DocumentPath: &receipt,
		}},
	}
	params := gin.Params{{Key: "guid", Value: "contract-guid"}}

	tests := []struct {
		name       string
		userID     uint
		role       string
		contract   *models.Contract
		err        error
		wantStatus int
	}{
		{name: "admin", userID: 1, role: "admin", contract: contract, wantStatus: http.StatusOK},
		{name: "seller", userID: 2, role: "seller", contract: contract, wantStatus: http.StatusOK},
		{name: "applicant", userID: 5, role: "user", contract: contract, wantStatus: http.StatusOK},
		{name: "unrelated user", userID: 99, role: "user", contract: contract, wantStatus: http.StatusForbidden},
		{name: "missing", userID: 1, role: "admin", err: errors.New("not found"), wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
			contractRepo.byGUID = tc.contract
			contractRepo.err = tc.err

			c, w := contractTestContext(http.MethodGet, "", params, tc.userID, tc.role)
			handler.ShowByGUID(c)

			assert.Equal(t, tc.wantStatus, w.Code, w.Body.String())
			if tc.wantStatus == http.StatusOK {
				payload := decodeContractResponse(t, w)
				assert.Equal(t, contract.GUID, payload.Contract.GUID)
				assert.Equal(t, 1, payload.Contract.PaymentsInReview)
			}
		})
	}
}

func TestContractHandler_PreviewCommissionPayoutIncludesCredits(t *testing.T) {
	handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
	contractRepo.byGUID = &models.Contract{
		ID:               19,
		GUID:             "commission-preview-guid",
		Status:           models.ContractStatusApproved,
		CommissionAmount: 8000,
	}
	payoutRepo := &commissionPayoutRepoStub{preview: &models.CommissionPayoutPreview{
		Commission:      8000,
		AvailableCredit: 3000,
		Applicable:      3000,
		NetCash:         5000,
		RemainingCredit: 0,
	}}
	commissionSvc := services.NewCommissionService(payoutRepo, nil, nil)
	handler.contractService.SetCommissionService(commissionSvc)

	router := gin.New()
	router.GET("/contracts/:guid/commission/payout-preview", handler.PreviewCommissionPayout)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/contracts/commission-preview-guid/commission/payout-preview", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var response models.CommissionPayoutPreview
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	assert.Equal(t, 8000.0, response.Commission)
	assert.Equal(t, 3000.0, response.AvailableCredit)
	assert.Equal(t, 3000.0, response.Applicable)
	assert.Equal(t, 5000.0, response.NetCash)
}

func TestContractHandler_PayCommissionIncludesPayoutBreakdown(t *testing.T) {
	handler, contractRepo, _, _, _, mockSQL := newContractHandlerForTest(t)
	contract := &models.Contract{
		ID:               19,
		GUID:             "commission-pay-guid",
		Status:           models.ContractStatusApproved,
		CommissionAmount: 8000,
	}
	contractRepo.byGUID = contract
	contractRepo.byID = contract
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	payoutRepo := &commissionPayoutRepoStub{payout: &models.CommissionPayout{
		Commission: 8000, AppliedTotal: 8000, NetCash: 0, RemainingCredit: 2000,
		Applications: []models.CreditApplicationResponse{{
			ID: 41, CreditID: 12, AppliedContractID: 19,
			AppliedContractGUID: "commission-pay-guid", Amount: 8000,
		}},
	}}
	commissionSvc := services.NewCommissionService(payoutRepo, nil, nil)
	handler.contractService.SetCommissionService(commissionSvc)

	router := gin.New()
	router.PATCH("/contracts/:guid/commission/pay", handler.PayCommission)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/contracts/commission-pay-guid/commission/pay", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Payout models.CommissionPayout `json:"payout"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, 8000.0, body.Payout.Commission)
	assert.Equal(t, 8000.0, body.Payout.AppliedTotal)
	assert.Equal(t, 0.0, body.Payout.NetCash)
	require.Len(t, body.Payout.Applications, 1)
	assert.Equal(t, "commission-pay-guid", body.Payout.Applications[0].AppliedContractGUID)
	require.NoError(t, mockSQL.ExpectationsWereMet())
}

func TestContractHandler_RequestPrepayment(t *testing.T) {
	contract := &models.Contract{
		ID:              7,
		GUID:            "contract-guid",
		Status:          models.ContractStatusApproved,
		ApplicantUserID: 5,
	}
	params := gin.Params{{Key: "guid", Value: "contract-guid"}}

	t.Run("success", func(t *testing.T) {
		handler, contractRepo, paymentRepo, ledgerRepo, _, _ := newContractHandlerForTest(t)
		contractRepo.byGUID = contract
		ledgerRepo.balance = -10000

		c, w := contractTestContext(http.MethodPost, `{"amount":2500}`, params, 5, "user")
		handler.RequestPrepayment(c)

		assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		assert.Len(t, paymentRepo.created, 1)
		assert.Equal(t, 2500.0, paymentRepo.created[0].Amount)
		assert.Equal(t, models.PaymentTypeCapitalRepayment, paymentRepo.created[0].PaymentType)
	})

	t.Run("non-positive amount", func(t *testing.T) {
		handler, contractRepo, paymentRepo, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byGUID = contract

		c, w := contractTestContext(http.MethodPost, `{"amount":0}`, params, 5, "user")
		handler.RequestPrepayment(c)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Empty(t, paymentRepo.created)
	})

	t.Run("forbidden", func(t *testing.T) {
		handler, contractRepo, paymentRepo, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byGUID = contract

		c, w := contractTestContext(http.MethodPost, `{"amount":2500}`, params, 99, "user")
		handler.RequestPrepayment(c)

		assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		assert.Empty(t, paymentRepo.created)
	})

	t.Run("missing contract", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.err = errors.New("not found")

		c, w := contractTestContext(http.MethodPost, `{"amount":2500}`, params, 5, "user")
		handler.RequestPrepayment(c)

		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}

func TestContractHandler_Update(t *testing.T) {
	params := gin.Params{{Key: "contract_id", Value: "7"}}

	pendingContract := func() *models.Contract {
		return &models.Contract{
			ID:            7,
			Status:        models.ContractStatusPending,
			PaymentTerm:   12,
			FinancingType: models.FinancingTypeDirect,
		}
	}

	t.Run("flat body", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = pendingContract()

		c, w := contractTestContext(http.MethodPatch, `{"payment_term":6,"note":"hola"}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		assert.Equal(t, 6, contractRepo.updated[0].PaymentTerm)
	})

	t.Run("nested body", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = pendingContract()

		c, w := contractTestContext(http.MethodPatch, `{"contract":{"payment_term":9,"note":"nested"}}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		assert.Equal(t, 9, contractRepo.updated[0].PaymentTerm)
	})

	t.Run("schedule locked outside editable states", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, Status: models.ContractStatusApproved, PaymentTerm: 12}

		c, w := contractTestContext(http.MethodPatch, `{"payment_term":6}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		assert.Empty(t, contractRepo.updated)
	})

	t.Run("negative reserve amount", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = pendingContract()

		c, w := contractTestContext(http.MethodPatch, `{"reserve_amount":-1}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Empty(t, contractRepo.updated)
	})

	pricedContract := func() *models.Contract {
		amount, down, reserve := 100000.0, 30000.0, 20000.0
		return &models.Contract{
			ID:            7,
			Status:        models.ContractStatusPending,
			FinancingType: models.FinancingTypeDirect,
			Amount:        &amount,
			DownPayment:   &down,
			ReserveAmount: &reserve,
			PaymentTerm:   12,
		}
	}

	pricingCases := []struct {
		name     string
		body     string
		wantCode string
	}{
		{"reserve above the prima", `{"reserve_amount":40000}`, "RESERVE_ABOVE_DOWN_PAYMENT"},
		{"reserve below the prima percent", `{"reserve_amount":10000}`, "RESERVE_BELOW_MINIMUM_PERCENT"},
		{"prima below the minimum percent", `{"down_payment":5000}`, "DOWN_PAYMENT_BELOW_MINIMUM"},
		{"prima above the maximum percent", `{"down_payment":95000}`, "DOWN_PAYMENT_ABOVE_MAXIMUM"},
		{"term above the maximum", `{"payment_term":30}`, "PAYMENT_TERM_OUT_OF_RANGE"},
	}
	for _, tc := range pricingCases {
		t.Run(tc.name, func(t *testing.T) {
			handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
			contractRepo.byID = pricedContract()

			c, w := contractTestContext(http.MethodPatch, tc.body, params, 1, "admin")
			handler.Update(c)

			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			var body map[string]any
			assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, tc.wantCode, body["code"])
			assert.Empty(t, contractRepo.updated)
		})
	}

	t.Run("valid schedule update passes pricing", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = pricedContract()

		c, w := contractTestContext(http.MethodPatch, `{"reserve_amount":25000}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
	})

	t.Run("invalid max payment date", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, Status: models.ContractStatusPending, FinancingType: models.FinancingTypeBank}

		c, w := contractTestContext(http.MethodPatch, `{"max_payment_date":"15/01/2099"}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Empty(t, contractRepo.updated)
	})

	// The admin portal PATCHes the bank date with the nested shape; before the
	// nested detection included max_payment_date the request was silently
	// ignored with a 200.
	t.Run("nested max payment date reschedules an approved bank contract", func(t *testing.T) {
		handler, contractRepo, paymentRepo, _, _, _ := newContractHandlerForTest(t)
		amount, down, reserve := 300000.0, 90000.0, 45000.0
		old := time.Now().AddDate(0, 0, 21)
		contractRepo.byID = &models.Contract{
			ID:             7,
			Status:         models.ContractStatusApproved,
			FinancingType:  models.FinancingTypeBank,
			Amount:         &amount,
			DownPayment:    &down,
			ReserveAmount:  &reserve,
			MaxPaymentDate: &old,
		}
		paymentRepo.byContract = []models.Payment{
			{ID: 11, ContractID: 7, PaymentType: models.PaymentTypeFull, Status: models.PaymentStatusPending, Amount: 210000, DueDate: old},
		}

		c, w := contractTestContext(http.MethodPatch, `{"contract":{"max_payment_date":"2099-02-28"}}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		if updated := contractRepo.updated[0]; updated.MaxPaymentDate == nil ||
			updated.MaxPaymentDate.Format("2006-01-02") != "2099-02-28" {
			t.Fatalf("contract max_payment_date = %+v, want 2099-02-28", updated.MaxPaymentDate)
		}
		// Only the pending full payment moves; other payments keep their dates.
		if assert.Len(t, paymentRepo.updated, 1) {
			assert.Equal(t, uint(11), paymentRepo.updated[0].ID)
			assert.Equal(t, "2099-02-28", paymentRepo.updated[0].DueDate.Format("2006-01-02"))
		}
	})

	// Flat bodies keep working: the earlier behavior is preserved.
	t.Run("flat max payment date reschedules too", func(t *testing.T) {
		handler, contractRepo, paymentRepo, _, _, _ := newContractHandlerForTest(t)
		amount, down, reserve := 300000.0, 90000.0, 45000.0
		old := time.Now().AddDate(0, 0, 21)
		contractRepo.byID = &models.Contract{
			ID:             7,
			Status:         models.ContractStatusApproved,
			FinancingType:  models.FinancingTypeBank,
			Amount:         &amount,
			DownPayment:    &down,
			ReserveAmount:  &reserve,
			MaxPaymentDate: &old,
		}
		paymentRepo.byContract = []models.Payment{
			{ID: 11, ContractID: 7, PaymentType: models.PaymentTypeFull, Status: models.PaymentStatusPending, Amount: 210000, DueDate: old},
		}

		c, w := contractTestContext(http.MethodPatch, `{"max_payment_date":"2099-02-28"}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		assert.Len(t, paymentRepo.updated, 1)
	})

	t.Run("bank fields applied and cleared", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, Status: models.ContractStatusPending, FinancingType: models.FinancingTypeBank}

		c, w := contractTestContext(http.MethodPatch, `{"bank_name":"  BAC  ","bank_credit_status":" Approved "}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		assert.NotNil(t, contractRepo.updated[0].BankName)
		assert.Equal(t, "BAC", *contractRepo.updated[0].BankName)
		assert.NotNil(t, contractRepo.updated[0].BankCreditStatus)
		assert.Equal(t, models.BankCreditStatusApproved, *contractRepo.updated[0].BankCreditStatus)

		handler, contractRepo, _, _, _, _ = newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{
			ID:               7,
			Status:           models.ContractStatusPending,
			FinancingType:    models.FinancingTypeBank,
			BankName:         stringPtrForTest("BAC"),
			BankCreditStatus: stringPtrForTest(models.BankCreditStatusApproved),
		}

		c, w = contractTestContext(http.MethodPatch, `{"bank_name":"","bank_credit_status":""}`, params, 1, "admin")
		handler.Update(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Len(t, contractRepo.updated, 1)
		assert.Nil(t, contractRepo.updated[0].BankName)
		assert.Nil(t, contractRepo.updated[0].BankCreditStatus)
	})
}

func stringPtrForTest(value string) *string { return &value }

func TestContractHandler_StateActions(t *testing.T) {
	audit := func(mockSQL sqlmock.Sqlmock) {
		mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	}
	params := gin.Params{
		{Key: "project_id", Value: "1"},
		{Key: "lot_id", Value: "1"},
		{Key: "contract_id", Value: "7"},
	}

	t.Run("approve", func(t *testing.T) {
		handler, contractRepo, _, _, _, mockSQL := newContractHandlerForTest(t)
		amount, down, reserve := 10000.0, 1000.0, 500.0
		contractRepo.byID = &models.Contract{
			ID:              7,
			LotID:           1,
			Status:          models.ContractStatusPending,
			Amount:          &amount,
			DownPayment:     &down,
			ReserveAmount:   &reserve,
			PaymentTerm:     2,
			FinancingType:   models.FinancingTypeDirect,
			ApplicantUserID: 5,
			Lot:             models.Lot{ID: 1, Name: "Lote 1"},
		}
		audit(mockSQL)

		c, w := contractTestContext(http.MethodPost, "", params, 1, "admin")
		handler.Approve(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		payload := decodeContractResponse(t, w)
		assert.Equal(t, models.ContractStatusApproved, payload.Contract.Status)
	})

	t.Run("approve invalid state", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		amount := 10000.0
		contractRepo.byID = &models.Contract{ID: 7, Status: models.ContractStatusApproved, Amount: &amount}

		c, w := contractTestContext(http.MethodPost, "", params, 1, "admin")
		handler.Approve(c)

		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	})

	t.Run("reject", func(t *testing.T) {
		handler, contractRepo, _, _, _, mockSQL := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, LotID: 1, Status: models.ContractStatusPending, ApplicantUserID: 5}
		audit(mockSQL)

		c, w := contractTestContext(http.MethodPost, `{"reason":"Bad credit"}`, params, 1, "admin")
		handler.Reject(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		payload := decodeContractResponse(t, w)
		assert.Equal(t, models.ContractStatusRejected, payload.Contract.Status)
	})

	t.Run("cancel", func(t *testing.T) {
		handler, contractRepo, paymentRepo, _, _, mockSQL := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, LotID: 1, Status: models.ContractStatusSubmitted, ApplicantUserID: 5}
		audit(mockSQL)

		c, w := contractTestContext(http.MethodPost, `{"note":"User request"}`, params, 1, "admin")
		handler.Cancel(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		payload := decodeContractResponse(t, w)
		assert.Equal(t, models.ContractStatusCancelled, payload.Contract.Status)
		assert.Len(t, paymentRepo.updatedStatuses, 1)
		assert.Equal(t, models.PaymentStatusCancelled, paymentRepo.updatedStatuses[0].toStatus)
	})

	t.Run("reopen is not exposed", func(t *testing.T) {
		_, ok := reflect.TypeOf(&ContractHandler{}).MethodByName("Reopen")
		assert.False(t, ok, "the reopen action must not exist")
	})

	t.Run("delete rejected", func(t *testing.T) {
		handler, contractRepo, paymentRepo, ledgerRepo, _, mockSQL := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, LotID: 1, Status: models.ContractStatusRejected}
		audit(mockSQL)

		c, w := contractTestContext(http.MethodDelete, "", params, 1, "admin")
		handler.Delete(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, []uint{7}, contractRepo.deleted)
		assert.NotEmpty(t, paymentRepo.deletedByContract)
		assert.NotEmpty(t, ledgerRepo.deleted)
	})

	t.Run("delete only rejected", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7, Status: models.ContractStatusPending}

		c, w := contractTestContext(http.MethodDelete, "", params, 1, "admin")
		handler.Delete(c)

		assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		assert.Empty(t, contractRepo.deleted)
	})

	t.Run("delete missing", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.err = errors.New("record not found")

		c, w := contractTestContext(http.MethodDelete, "", params, 1, "admin")
		handler.Delete(c)

		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}

func TestContractHandler_IndexStatsLedger(t *testing.T) {
	t.Run("index", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.list = []models.Contract{{
			ID:               7,
			GUID:             "contract-guid",
			Status:           models.ContractStatusApproved,
			Amount:           floatPtrForTest(10000),
			PaymentsInReview: 2,
			NextPayment: &models.Payment{
				ID:          33,
				ContractID:  7,
				Amount:      4500,
				PaymentType: models.PaymentTypeInstallment,
				Status:      models.PaymentStatusPending,
				Description: stringPtrForHandlerTest("Cuota 2 de 12"),
			},
		}}
		contractRepo.total = 21

		c, w := contractTestContext(http.MethodGet, "", nil, 1, "admin")
		handler.Index(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var payload struct {
			Contracts  []models.ContractResponse `json:"contracts"`
			Pagination struct {
				Page       int   `json:"page"`
				PerPage    int   `json:"per_page"`
				Total      int64 `json:"total"`
				TotalPages int64 `json:"total_pages"`
			} `json:"pagination"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode: %v", err)
		}
		assert.Len(t, payload.Contracts, 1)
		assert.Equal(t, int64(21), payload.Pagination.Total)
		assert.Equal(t, int64(2), payload.Pagination.TotalPages)
		assert.Equal(t, 1, payload.Pagination.Page)
		assert.Equal(t, 20, payload.Pagination.PerPage)
		assert.Equal(t, "Cuota 2", payload.Contracts[0].NextPaymentLabel)
		assert.Equal(t, 2, payload.Contracts[0].PaymentsInReview)
		if assert.NotNil(t, payload.Contracts[0].NextPayment) {
			assert.Equal(t, uint(33), payload.Contracts[0].NextPayment.ID)
			assert.Equal(t, "Cuota 2", payload.Contracts[0].NextPayment.Label)
		}
	})

	t.Run("stats", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.stats = &repository.ContractStats{Total: 5, Pending: 2, Approved: 2, Rejected: 1}

		c, w := contractTestContext(http.MethodGet, "", nil, 1, "admin")
		handler.GetStats(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var stats repository.ContractStats
		if err := json.Unmarshal(w.Body.Bytes(), &stats); err != nil {
			t.Fatalf("decode: %v", err)
		}
		assert.Equal(t, int64(5), stats.Total)
		assert.Equal(t, int64(2), stats.Pending)
	})

	t.Run("stats financing filter", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.stats = &repository.ContractStats{Total: 3}

		c, w := contractTestContext(http.MethodGet, "", nil, 1, "admin")
		c.Request = httptest.NewRequest(http.MethodGet, "/contracts/stats?financing_type=Cash", nil)
		handler.GetStats(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, models.FinancingTypeCash, contractRepo.lastFinancingType)
	})

	t.Run("ledger", func(t *testing.T) {
		handler, contractRepo, _, ledgerRepo, _, _ := newContractHandlerForTest(t)
		contractRepo.byID = &models.Contract{ID: 7}
		ledgerRepo.entries = []models.ContractLedgerEntry{{
			ID: 1, ContractID: 7, Amount: -10000, EntryType: models.EntryTypeInitial, Description: "Monto inicial",
		}}

		c, w := contractTestContext(http.MethodGet, "", gin.Params{{Key: "contract_id", Value: "7"}}, 1, "admin")
		handler.Ledger(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var payload struct {
			LedgerEntries []models.ContractLedgerEntryResponse `json:"ledger_entries"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode: %v", err)
		}
		assert.Len(t, payload.LedgerEntries, 1)
	})

	t.Run("ledger missing contract", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)
		contractRepo.err = errors.New("not found")

		c, w := contractTestContext(http.MethodGet, "", gin.Params{{Key: "contract_id", Value: "7"}}, 1, "admin")
		handler.Ledger(c)

		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}

// The list forwards the financing filters to the repository. An unknown
// financing type is ignored so a bad query never returns an empty page.
func TestContractHandler_IndexFinancingFilters(t *testing.T) {
	newListRequest := func(target string) (*gin.Context, *httptest.ResponseRecorder) {
		c, w := contractTestContext(http.MethodGet, "", nil, 1, "admin")
		c.Request = httptest.NewRequest(http.MethodGet, target, nil)
		return c, w
	}

	t.Run("financing type and bank name", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)

		c, w := newListRequest("/contracts?financing_type=Bank&bank_name=Atl%C3%A1ntida")
		handler.Index(c)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		if assert.NotNil(t, contractRepo.lastQuery) {
			assert.Equal(t, models.FinancingTypeBank, contractRepo.lastQuery.Filters["financing_type"])
			assert.Equal(t, "Atlántida", contractRepo.lastQuery.Filters["bank_name"])
		}
	})

	t.Run("unknown financing type is ignored", func(t *testing.T) {
		handler, contractRepo, _, _, _, _ := newContractHandlerForTest(t)

		c, _ := newListRequest("/contracts?financing_type=lottery")
		handler.Index(c)

		if assert.NotNil(t, contractRepo.lastQuery) {
			assert.NotContains(t, contractRepo.lastQuery.Filters, "financing_type")
		}
	})
}

func floatPtrForTest(value float64) *float64 { return &value }

func stringPtrForHandlerTest(value string) *string { return &value }

func TestReservationAssignmentInput(t *testing.T) {
	otherSeller := uint(42)

	t.Run("seller is assigned to self and accepted", func(t *testing.T) {
		origin, sellerID, autoAccept := reservationAssignmentInput(
			models.RoleSeller, 7, models.AssignmentOriginReferral, &otherSeller,
		)

		assert.Equal(t, models.AssignmentOriginManual, origin)
		if assert.NotNil(t, sellerID) {
			assert.Equal(t, uint(7), *sellerID)
		}
		assert.True(t, autoAccept)
	})

	t.Run("admin keeps the explicit seller", func(t *testing.T) {
		origin, sellerID, autoAccept := reservationAssignmentInput(
			models.RoleAdmin, 1, models.AssignmentOriginManual, &otherSeller,
		)

		assert.Equal(t, models.AssignmentOriginManual, origin)
		if assert.NotNil(t, sellerID) {
			assert.Equal(t, otherSeller, *sellerID)
		}
		assert.False(t, autoAccept)
	})
}

func TestCreateGuestRejectsNonCustomerRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &ContractHandler{}

	for _, role := range []string{models.RoleAdmin, models.RoleSeller} {
		t.Run(role, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			c.Set("userID", uint(7))
			c.Set("userRole", role)

			handler.create(c, 1, true)

			assert.Equal(t, http.StatusForbidden, w.Code)
		})
	}
}

func TestWriteContractCreationError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("no active sellers is a 503", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

		writeContractCreationError(c, services.ErrNoActiveSellers, true)

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		var body map[string]string
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "No hay vendedores activos", body["error"])
		assert.Equal(t, "NO_ACTIVE_SELLERS", body["code"])
	})

	t.Run("inactive seller stays a 422", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

		writeContractCreationError(c, services.ErrAssignmentSellerInactive, true)

		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		var body map[string]string
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "SELLER_INACTIVE", body["code"])
	})
}
