package handlers

import (
	"context"
	"encoding/json"
	"net/http"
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

func newConditionsHandler(t *testing.T) (*ContractHandler, *contractRepoStub, *paymentRepoStub, *ledgerRepoStub, sqlmock.Sqlmock, *gorm.DB) {
	t.Helper()
	contractRepo := &contractRepoStub{}
	paymentRepo := &paymentRepoStub{}
	ledgerRepo := &ledgerRepoStub{}
	userRepo := &userRepoStub{}

	db, mockSQL, err := sqlmock.New()
	require.NoError(t, err)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db, DriverName: "postgres"}), &gorm.Config{SkipDefaultTransaction: true})
	require.NoError(t, err)

	worker := jobs.NewWorker(1)
	t.Cleanup(func() { _ = worker.Shutdown(context.Background()) })

	service := services.NewContractService(
		contractRepo, &stubLotRepo{}, userRepo, paymentRepo, ledgerRepo,
		services.NewNotificationService(nil, nil),
		services.NewEmailService(&config.Config{EnableEmailNotifications: false}),
		services.NewAuditService(gdb), worker,
	)
	return NewContractHandler(service, nil), contractRepo, paymentRepo, ledgerRepo, mockSQL, gdb
}

func wireConditionsTx(handler *ContractHandler, contractRepo *contractRepoStub, paymentRepo *paymentRepoStub, ledgerRepo *ledgerRepoStub, gdb *gorm.DB) {
	repos := repository.NewRepositories(gdb)
	repos.Contract = contractRepo
	repos.Payment = paymentRepo
	repos.Ledger = ledgerRepo
	handler.contractService.SetTransactionRunner(func(ctx context.Context, fn func(*repository.Repositories) error) error {
		return fn(repos)
	})
}

func conditionsParams() gin.Params {
	return gin.Params{{Key: "guid", Value: "contract-16"}}
}

func TestAdjustConditionsHandlerRequiresFields(t *testing.T) {
	handler, _, _, _, _, _ := newConditionsHandler(t)
	c, w := contractTestContext(http.MethodPatch, `{"lot_price":400000}`, conditionsParams(), 1, "admin")
	handler.AdjustConditions(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAdjustConditionsHandlerErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
		code string
	}{
		{"payments in review", services.ErrPaymentsInReview, http.StatusConflict, "PAYMENTS_IN_REVIEW"},
		{"wrong state", services.ErrConditionsState, http.StatusUnprocessableEntity, ""},
		{"invalid price", services.ErrInvalidConditionsPrice, http.StatusBadRequest, ""},
		{"not found", services.ErrNotFound, http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, _, _, _, _, _ := newConditionsHandler(t)
			handler.contractService.SetTransactionRunner(func(context.Context, func(*repository.Repositories) error) error {
				return tc.err
			})
			c, w := contractTestContext(http.MethodPatch, `{"lot_price":420000,"down_payment_percent":50}`, conditionsParams(), 1, "admin")
			handler.AdjustConditions(c)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
			if tc.code != "" {
				var body map[string]any
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				assert.Equal(t, tc.code, body["code"])
			}
		})
	}

	t.Run("pricing code", func(t *testing.T) {
		handler, _, _, _, _, _ := newConditionsHandler(t)
		handler.contractService.SetTransactionRunner(func(context.Context, func(*repository.Repositories) error) error {
			return &services.PricingError{Code: "DOWN_PAYMENT_BELOW_MINIMUM", Message: "prima baja", Details: map[string]any{"min_percent": 10.0}}
		})
		c, w := contractTestContext(http.MethodPatch, `{"lot_price":420000,"down_payment_percent":5}`, conditionsParams(), 1, "admin")
		handler.AdjustConditions(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "DOWN_PAYMENT_BELOW_MINIMUM", body["code"])
	})
}

func TestAdjustConditionsHandlerSuccess(t *testing.T) {
	handler, contractRepo, paymentRepo, ledgerRepo, mockSQL, gdb := newConditionsHandler(t)
	wireConditionsTx(handler, contractRepo, paymentRepo, ledgerRepo, gdb)

	amount, down, reserve := 400000.0, 200000.0, 120000.0
	contract := &models.Contract{
		ID: 16, GUID: "contract-16", Status: models.ContractStatusApproved,
		FinancingType: models.FinancingTypeDirect,
		Amount:        &amount, DownPayment: &down, ReserveAmount: &reserve, PaymentTerm: 12,
	}
	contractRepo.byGUID = contract
	paymentRepo.byContract = []models.Payment{
		{ID: 1, Status: models.PaymentStatusPaid, PaymentType: models.PaymentTypeReservation, Amount: 120000},
		{ID: 3, Status: models.PaymentStatusPending, PaymentType: models.PaymentTypeInstallment, DueDate: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	ledgerRepo.balance = -205000
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	c, w := contractTestContext(http.MethodPatch, `{"lot_price":420000,"down_payment_percent":50}`, conditionsParams(), 1, "admin")
	handler.AdjustConditions(c)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	payload := decodeContractResponse(t, w)
	require.NotNil(t, payload.Contract.Amount)
	assert.Equal(t, 420000.0, *payload.Contract.Amount)
	assert.NotEmpty(t, paymentRepo.created)
	assert.Equal(t, []uint{3}, paymentRepo.deleted)
	require.Len(t, ledgerRepo.created, 1)
	assert.Equal(t, models.EntryTypeAdjustment, ledgerRepo.created[0].EntryType)
}
