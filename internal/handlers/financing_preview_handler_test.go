package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

func previewTestPolicy() {
	models.SetSettingsPolicy(models.SettingsPolicy{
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
}

func financingPreviewTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewFinancingPreviewHandler(services.NewPaymentScheduleService())
	r := gin.New()
	r.GET("/api/v1/public/financing/preview", handler.Show)
	return r
}

func TestFinancingPreviewReturnsTheGeneratedSchedule(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouter()
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=200000&reserve=30000&down_payment=60000&payment_term=12", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Payments []struct {
			PaymentType string `json:"payment_type"`
			Amount      float64
			DueDate     string `json:"due_date"`
			Description string
		}
		Summary struct {
			PaymentCount int `json:"payment_count"`
			Financed     float64
			Monthly      float64
			DueDay       int
			PrimaBalance float64 `json:"prima_balance"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if body.Summary.PaymentCount != 14 {
		t.Errorf("payment_count = %d, want 14", body.Summary.PaymentCount)
	}
	if body.Summary.Financed != 140000 {
		t.Errorf("financed = %.2f, want 140000 (price - prima)", body.Summary.Financed)
	}
	if body.Summary.PrimaBalance != 30000 {
		t.Errorf("prima_balance = %.2f, want 30000 (prima - reserve)", body.Summary.PrimaBalance)
	}
	if len(body.Payments) != 14 {
		t.Fatalf("got %d rows, want 14", len(body.Payments))
	}
	if body.Payments[0].PaymentType != "reservation" {
		t.Errorf("first row = %s, want reservation", body.Payments[0].PaymentType)
	}
	if body.Payments[1].PaymentType != "down_payment" || body.Payments[1].Amount != 30000 {
		t.Errorf("second row = %+v, want a down_payment of 30000", body.Payments[1])
	}
	if body.Payments[1].DueDate == "" {
		t.Error("the preview must carry due dates")
	}
}

func TestFinancingPreviewRejectsPlansThePolicyRefuses(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouter()
	// The reserve is under 50% of the prima.
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=100000&reserve=1000&down_payment=50000&payment_term=12", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body["code"] != "RESERVE_BELOW_MINIMUM_PERCENT" {
		t.Errorf("code = %v, want RESERVE_BELOW_MINIMUM_PERCENT", body["code"])
	}
}

type previewProjectStub struct {
	project *models.Project
	err     error
}

func (s previewProjectStub) FindByID(ctx context.Context, id uint) (*models.Project, error) {
	return s.project, s.err
}

func (s previewProjectStub) FindByGUID(ctx context.Context, guid string) (*models.Project, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.project == nil || s.project.GUID != guid {
		return nil, errors.New("project not found")
	}
	return s.project, nil
}

type previewBankStub struct {
	bank *models.Bank
	err  error
}

func (s previewBankStub) ResolveActive(ctx context.Context, id uint) (*models.Bank, error) {
	return s.bank, s.err
}

func financingPreviewTestRouterWith(projects previewProjectLookup, banks previewBankLookup) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewFinancingPreviewHandler(services.NewPaymentScheduleService())
	handler.SetServices(projects, banks)
	r := gin.New()
	r.GET("/api/v1/public/financing/preview", handler.Show)
	return r
}

func TestFinancingPreviewAppliesTheProjectMarkup(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouterWith(previewProjectStub{
		project: &models.Project{ID: 1, DirectFinancingMarkupPercent: 10},
	}, previewBankStub{})

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=1234000&project_id=1&reserve=200000&down_payment=400000&payment_term=12", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Summary struct {
			ListPrice float64 `json:"list_price"`
			Price     float64
			Monthly   float64
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body.Summary.ListPrice != 1234000 {
		t.Errorf("list_price = %v, want 1234000", body.Summary.ListPrice)
	}
	if body.Summary.Price != 1357000 {
		t.Errorf("price = %v, want 1357000 (list price plus 10%% rounded to 1,000)", body.Summary.Price)
	}
	if body.Summary.Monthly <= 0 {
		t.Errorf("monthly = %v", body.Summary.Monthly)
	}
}

func TestFinancingPreviewAppliesTheProjectMarkupByGUID(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouterWith(previewProjectStub{
		project: &models.Project{ID: 1, GUID: "project-guid-1", DirectFinancingMarkupPercent: 10},
	}, previewBankStub{})

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=1234000&project_id=project-guid-1&reserve=200000&down_payment=400000&payment_term=12", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Summary struct {
			ListPrice float64 `json:"list_price"`
			Price     float64
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body.Summary.ListPrice != 1234000 {
		t.Errorf("list_price = %v, want 1234000", body.Summary.ListPrice)
	}
	if body.Summary.Price != 1357000 {
		t.Errorf("price = %v, want 1357000 (list price plus 10%% rounded to 1,000)", body.Summary.Price)
	}
}

func TestFinancingPreviewUnknownProjectGUIDReturns400(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouterWith(previewProjectStub{}, previewBankStub{})

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=1234000&project_id=missing-guid&reserve=200000&down_payment=400000&payment_term=12", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body["error"] != "proyecto no encontrado" {
		t.Errorf("error = %v, want proyecto no encontrado", body["error"])
	}
}

func TestFinancingPreviewDerivesTheBankPrima(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouterWith(previewProjectStub{}, previewBankStub{
		bank: &models.Bank{ID: 1, Name: "BAC", ReferenceDownPaymentPercent: 10, Active: true},
	})

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=1000000&financing_type=bank&bank_id=1&reserve=50000&down_payment=1&payment_term=6&max_payment_date=2099-01-01", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Summary struct {
			ListPrice   float64 `json:"list_price"`
			Price       float64
			DownPayment float64 `json:"down_payment"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body.Summary.ListPrice != 1000000 || body.Summary.Price != 1000000 {
		t.Errorf("bank plan must keep the list price: %+v", body.Summary)
	}
	if body.Summary.DownPayment != 100000 {
		t.Errorf("down_payment = %v, want the fixed 10%% of 1,000,000", body.Summary.DownPayment)
	}
}

func TestFinancingPreviewRejectsAnUnknownBank(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouterWith(previewProjectStub{}, previewBankStub{
		err: services.ErrBankNotFound,
	})

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/public/financing/preview?price=1000000&financing_type=bank&bank_id=99&down_payment=100000&payment_term=6&max_payment_date=2099-01-01", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFinancingPreviewValidatesInputs(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	previewTestPolicy()

	r := financingPreviewTestRouter()
	cases := []string{
		"/api/v1/public/financing/preview?price=0&down_payment=0&payment_term=12",
		"/api/v1/public/financing/preview?price=abc&down_payment=0&payment_term=12",
		"/api/v1/public/financing/preview?price=100000&down_payment=20000&payment_term=abc",
		"/api/v1/public/financing/preview?price=100000&down_payment=20000&payment_term=12&financing_type=bank",
	}
	for _, target := range cases {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d: %s", target, rec.Code, rec.Body.String())
		}
	}
}
