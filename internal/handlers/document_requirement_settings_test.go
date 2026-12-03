package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

func TestGeneralSettingsExposesDocumentRequirements(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() {
		models.SetSettingsPolicy(previous)
	})

	r := generalSettingsTestRouter(services.NewGeneralSettingsService(&stubGeneralSettingsRepo{}, nil))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	settings := decodeSettingsResponse(t, rec)
	if !settings.RequireIdentityDocument || !settings.RequireTaxDocument {
		t.Errorf("the DNI and the RTN default to required: %+v", settings)
	}
	if settings.RequireIncomeProof {
		t.Error("the income proof defaults to optional")
	}
}

func TestGeneralSettingsUpdatesDocumentRequirements(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() {
		models.SetSettingsPolicy(previous)
	})

	repo := &stubGeneralSettingsRepo{}
	r := generalSettingsTestRouter(services.NewGeneralSettingsService(repo, nil))

	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings",
		strings.NewReader(`{"settings":{"require_identity_document":false,"require_income_proof":true}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	settings := decodeSettingsResponse(t, rec)
	if settings.RequireIdentityDocument {
		t.Error("the identity document must now be optional")
	}
	if !settings.RequireIncomeProof {
		t.Error("the income proof must now be required")
	}
	if !settings.RequireTaxDocument {
		t.Error("an omitted requirement keeps its stored value")
	}

	// The process-wide policy is refreshed, so contract creation honours the
	// change without a restart.
	policy := models.SettingsPolicySnapshot()
	if policy.RequireIdentityDocument || !policy.RequireIncomeProof {
		t.Errorf("policy snapshot not refreshed: %+v", policy)
	}
}

func TestGeneralSettingsRejectsNonBooleanDocumentRequirements(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() {
		models.SetSettingsPolicy(previous)
	})

	r := generalSettingsTestRouter(services.NewGeneralSettingsService(&stubGeneralSettingsRepo{}, nil))

	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings",
		strings.NewReader(`{"settings":{"require_identity_document":"yes"}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}
