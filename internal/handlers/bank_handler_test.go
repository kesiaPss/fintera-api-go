package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
	"gorm.io/gorm"
)

type handlerBankRepo struct {
	banks []models.Bank
	refs  map[uint]int64
}

func (r *handlerBankRepo) FindByID(ctx context.Context, id uint) (*models.Bank, error) {
	for i := range r.banks {
		if r.banks[i].ID == id {
			bank := r.banks[i]
			return &bank, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *handlerBankRepo) FindByName(ctx context.Context, name string) (*models.Bank, error) {
	for i := range r.banks {
		if strings.EqualFold(r.banks[i].Name, strings.TrimSpace(name)) {
			bank := r.banks[i]
			return &bank, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *handlerBankRepo) List(ctx context.Context) ([]models.Bank, error) { return r.banks, nil }

func (r *handlerBankRepo) ListActive(ctx context.Context) ([]models.Bank, error) {
	var active []models.Bank
	for i := range r.banks {
		if r.banks[i].Active {
			active = append(active, r.banks[i])
		}
	}
	return active, nil
}

func (r *handlerBankRepo) Create(ctx context.Context, bank *models.Bank) error {
	bank.ID = uint(len(r.banks) + 1)
	r.banks = append(r.banks, *bank)
	return nil
}

func (r *handlerBankRepo) Update(ctx context.Context, bank *models.Bank) error {
	for i := range r.banks {
		if r.banks[i].ID == bank.ID {
			r.banks[i] = *bank
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (r *handlerBankRepo) CountContracts(ctx context.Context, bankID uint) (int64, error) {
	return r.refs[bankID], nil
}

func bankHandlerTestRouter(repo *handlerBankRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewBankHandler(services.NewBankService(repo, nil))
	r := gin.New()
	r.GET("/api/v1/banks", handler.Index)
	r.POST("/api/v1/banks", handler.Create)
	r.PATCH("/api/v1/banks/:id", handler.Update)
	r.DELETE("/api/v1/banks/:id", handler.Delete)
	r.GET("/api/v1/public/banks", handler.PublicIndex)
	return r
}

func TestBankHandler_CreateAndPublicList(t *testing.T) {
	repo := &handlerBankRepo{refs: map[uint]int64{}}
	r := bankHandlerTestRouter(repo)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/banks",
		strings.NewReader(`{"name":"BAC Credomatic","reference_down_payment_percent":10}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Bank models.BankResponse `json:"bank"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Bank.ID == 0 || created.Bank.Name != "BAC Credomatic" || !created.Bank.Active {
		t.Errorf("bank = %+v", created.Bank)
	}

	// A deactivated bank is hidden from the public listing.
	if _, err := services.NewBankService(repo, nil).Update(context.Background(), created.Bank.ID, 1, services.BankInput{
		Active: boolPointer(false),
	}); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/banks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public list: expected 200, got %d", rec.Code)
	}
	var body struct {
		Banks []models.PublicBankResponse `json:"banks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Banks) != 0 {
		t.Errorf("public banks = %+v, want none", body.Banks)
	}
}

func TestBankHandler_RejectsInvalidInput(t *testing.T) {
	repo := &handlerBankRepo{refs: map[uint]int64{}}
	r := bankHandlerTestRouter(repo)

	cases := []string{
		`{"reference_down_payment_percent":10}`,
		`{"name":"BAC","reference_down_payment_percent":-1}`,
		`{"name":"BAC","reference_down_payment_percent":101}`,
	}
	for _, payload := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/banks", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d: %s", payload, rec.Code, rec.Body.String())
		}
	}
}

func boolPointer(value bool) *bool { return &value }
