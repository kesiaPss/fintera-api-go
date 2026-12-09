package handlers

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/services"
)

func receiptDetailsContext(t *testing.T, values url.Values) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest("POST", "/", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatalf("ParseForm: %v", err)
	}
	c.Request = req
	return c
}

func TestReceiptDetailsRequiresABankReference(t *testing.T) {
	c := receiptDetailsContext(t, url.Values{})
	if _, err := receiptDetailsFromRequest(c); !errors.Is(err, services.ErrReceiptBankRequired) {
		t.Errorf("error = %v, want %v", err, services.ErrReceiptBankRequired)
	}
}

func TestReceiptDetailsRejectsBothReferences(t *testing.T) {
	c := receiptDetailsContext(t, url.Values{
		"bank_id":   {"1"},
		"bank_name": {"BAC"},
	})
	if _, err := receiptDetailsFromRequest(c); !errors.Is(err, services.ErrReceiptBankInvalid) {
		t.Errorf("error = %v, want %v", err, services.ErrReceiptBankInvalid)
	}
}

func TestReceiptDetailsParsesAValidBank(t *testing.T) {
	c := receiptDetailsContext(t, url.Values{
		"bank_id": {"42"},
	})
	details, err := receiptDetailsFromRequest(c)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if details.BankID == nil || *details.BankID != 42 || details.BankName != "" {
		t.Errorf("details = %+v", details)
	}

	c = receiptDetailsContext(t, url.Values{"bank_name": {"  Banco del Pacífico  "}})
	details, err = receiptDetailsFromRequest(c)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if details.BankID != nil || details.BankName != "Banco del Pacífico" {
		t.Errorf("details = %+v", details)
	}
}
