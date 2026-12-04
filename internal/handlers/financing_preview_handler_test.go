package handlers

import (
	"encoding/json"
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
