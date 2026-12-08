package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/handlers"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/services"
)

const routerTestSecret = "router-test-secret"

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)
	gin.DefaultWriter, gin.DefaultErrorWriter = io.Discard, io.Discard

	cfg := &config.Config{
		JWTSecret:        routerTestSecret,
		StoragePath:      t.TempDir(),
		MaxJSONBodyBytes: 2 << 20,
		AllowedOrigins:   []string{"*"},
	}
	return setupRouter(handlers.NewHandlers(&services.Services{}, nil), cfg)
}

func bearerToken(t *testing.T, role string, userID uint) string {
	t.Helper()

	claims := middleware.Claims{
		UserID: userID,
		Email:  "user@example.com",
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(routerTestSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func routerRequest(t *testing.T, router *gin.Engine, role string, userID uint, method, path, body string) int {
	t.Helper()

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken(t, role, userID))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Code
}

func TestRouter_UnauthenticatedIsRejectedBeforeRole(t *testing.T) {
	router := newTestRouter(t)

	for _, path := range []string{"/api/v1/audits", "/api/v1/users", "/api/v1/users/5", "/api/v1/assignments/pending"} {
		if status := routerRequest(t, router, "", 0, http.MethodGet, path, ""); status != http.StatusUnauthorized {
			t.Fatalf("%s status = %d, want 401", path, status)
		}
	}
}

func TestRouter_OperationalAccessForStaff(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		name       string
		role       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{name: "collaborator creates users", role: "collaborator", method: http.MethodPost, path: "/api/v1/users", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "seller creates users", role: "seller", method: http.MethodPost, path: "/api/v1/users", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "admin creates users", role: "admin", method: http.MethodPost, path: "/api/v1/users", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "customer cannot create users", role: "user", method: http.MethodPost, path: "/api/v1/users", body: `{}`, wantStatus: http.StatusForbidden},
		{name: "collaborator manages projects", role: "collaborator", method: http.MethodPost, path: "/api/v1/projects", body: `not-json`, wantStatus: http.StatusBadRequest},
		{name: "seller cannot manage projects", role: "seller", method: http.MethodPost, path: "/api/v1/projects", body: `not-json`, wantStatus: http.StatusForbidden},
		{name: "collaborator updates settings", role: "collaborator", method: http.MethodPut, path: "/api/v1/settings", body: `not-json`, wantStatus: http.StatusBadRequest},
		{name: "collaborator updates branding", role: "collaborator", method: http.MethodPut, path: "/api/v1/branding", body: `not-json`, wantStatus: http.StatusBadRequest},
		{name: "seller cannot update settings", role: "seller", method: http.MethodPut, path: "/api/v1/settings", body: `not-json`, wantStatus: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if status := routerRequest(t, router, tt.role, 3, tt.method, tt.path, tt.body); status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
		})
	}
}

func TestRouter_ExcludedModulesRejectCollaborators(t *testing.T) {
	router := newTestRouter(t)

	excluded := []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/api/v1/audits"},
		{method: http.MethodGet, path: "/api/v1/analytics/overview"},
		{method: http.MethodGet, path: "/api/v1/analytics/distribution"},
		{method: http.MethodGet, path: "/api/v1/commissions/rules"},
		{method: http.MethodPut, path: "/api/v1/commissions/rules", body: `{}`},
		{method: http.MethodGet, path: "/api/v1/commissions/exceptions"},
		{method: http.MethodGet, path: "/api/v1/commissions/credits"},
		{method: http.MethodPost, path: "/api/v1/commissions/credits/1/apply"},
		{method: http.MethodPatch, path: "/api/v1/contracts/some-guid/commission/pay"},
		{method: http.MethodGet, path: "/api/v1/contracts/some-guid/commission/payout-preview"},
		{method: http.MethodGet, path: "/api/v1/reports/commissions"},
		{method: http.MethodGet, path: "/api/v1/reports/commissions_export"},
		{method: http.MethodGet, path: "/api/v1/dashboard/seller"},
	}

	for _, tt := range excluded {
		t.Run(tt.path, func(t *testing.T) {
			if status := routerRequest(t, router, "collaborator", 3, tt.method, tt.path, tt.body); status != http.StatusForbidden {
				t.Fatalf("collaborator status = %d, want 403", status)
			}
		})
	}

	// Administrators keep the excluded modules.
	for _, path := range []string{"/api/v1/audits", "/api/v1/analytics/overview", "/api/v1/commissions/rules"} {
		if status := routerRequest(t, router, "admin", 1, http.MethodGet, path, ""); status == http.StatusForbidden {
			t.Fatalf("admin was rejected from %s", path)
		}
	}
	// Sellers keep their existing analytics, audits and commission reads.
	for _, path := range []string{"/api/v1/audits", "/api/v1/analytics/overview", "/api/v1/commissions/rules", "/api/v1/commissions/credits"} {
		if status := routerRequest(t, router, "seller", 2, http.MethodGet, path, ""); status == http.StatusForbidden {
			t.Fatalf("seller lost access to %s", path)
		}
	}
}

func TestRouter_SellerWorkspaceStaysSellerScoped(t *testing.T) {
	router := newTestRouter(t)

	workspace := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/v1/assignments/pending"},
		{method: http.MethodPost, path: "/api/v1/assignments/1/accept"},
		{method: http.MethodPost, path: "/api/v1/assignments/1/reject"},
		{method: http.MethodGet, path: "/api/v1/vendedor/referrals"},
		{method: http.MethodGet, path: "/api/v1/vendedor/referrals/reservations"},
		{method: http.MethodGet, path: "/api/v1/historical_sales"},
		{method: http.MethodGet, path: "/api/v1/historical_sales/1"},
	}

	for _, tt := range workspace {
		t.Run(tt.path, func(t *testing.T) {
			if status := routerRequest(t, router, "collaborator", 3, tt.method, tt.path, ""); status != http.StatusForbidden {
				t.Fatalf("collaborator status = %d, want 403", status)
			}
		})
	}

	// Sellers and admins keep the workspace.
	for _, role := range []string{"seller", "admin"} {
		if status := routerRequest(t, router, role, 2, http.MethodGet, "/api/v1/assignments/pending", ""); status == http.StatusForbidden {
			t.Fatalf("%s was rejected from the assignment inbox", role)
		}
	}
}

func TestRouter_UserDataGuards(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		name       string
		role       string
		userID     uint
		method     string
		path       string
		wantStatus int
	}{
		{name: "collaborator reads user data", role: "collaborator", userID: 3, method: http.MethodGet, path: "/api/v1/users/5", wantStatus: http.StatusInternalServerError},
		{name: "owner reads own data", role: "user", userID: 5, method: http.MethodGet, path: "/api/v1/users/5", wantStatus: http.StatusInternalServerError},
		{name: "customer cannot read another user", role: "user", userID: 9, method: http.MethodGet, path: "/api/v1/users/5", wantStatus: http.StatusForbidden},
		{name: "collaborator reaches profile update", role: "collaborator", userID: 3, method: http.MethodPut, path: "/api/v1/users/5", wantStatus: http.StatusInternalServerError},
		{name: "seller cannot update another profile", role: "seller", userID: 2, method: http.MethodPut, path: "/api/v1/users/5", wantStatus: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := ""
			if tt.method == http.MethodPut {
				body = `{}`
			}
			if status := routerRequest(t, router, tt.role, tt.userID, tt.method, tt.path, body); status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
		})
	}
}

func TestRouter_StaffReadsAdmitCollaborators(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		name string
		path string
	}{
		{name: "users list", path: "/api/v1/users?role=collaborator"},
		{name: "users stats", path: "/api/v1/users/stats"},
		{name: "seller lookup", path: "/api/v1/sellers"},
		{name: "contracts", path: "/api/v1/contracts"},
		{name: "contract stats", path: "/api/v1/contracts/stats"},
		{name: "payments", path: "/api/v1/payments"},
		{name: "payment stats", path: "/api/v1/payments/stats"},
		{name: "projects", path: "/api/v1/projects"},
		{name: "non-commission report", path: "/api/v1/reports/operations_export"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if status := routerRequest(t, router, "collaborator", 3, http.MethodGet, tt.path, ""); status == http.StatusForbidden {
				t.Fatalf("collaborator was rejected from %s", tt.path)
			}
			if status := routerRequest(t, router, "seller", 2, http.MethodGet, tt.path, ""); status == http.StatusForbidden {
				t.Fatalf("seller lost access to %s", tt.path)
			}
			if status := routerRequest(t, router, "user", 5, http.MethodGet, tt.path, ""); status != http.StatusForbidden {
				t.Fatalf("customer status for %s = %d, want 403", tt.path, status)
			}
		})
	}
}

func TestRouter_ContractLifecycleAdmitsCollaborators(t *testing.T) {
	router := newTestRouter(t)

	// The handlers are wired with nil services, so an admitted request reaches
	// the handler and fails there (500) instead of being rejected by RBAC.
	lifecycle := []struct {
		method string
		path   string
	}{
		{method: http.MethodPost, path: "/api/v1/payments/1/approve"},
		{method: http.MethodPost, path: "/api/v1/payments/1/reject"},
		{method: http.MethodPost, path: "/api/v1/payments/1/undo"},
		{method: http.MethodPost, path: "/api/v1/projects/1/lots/1/contracts/1/approve"},
		{method: http.MethodPost, path: "/api/v1/projects/1/lots/1/contracts/1/reject"},
		{method: http.MethodPost, path: "/api/v1/projects/1/lots/1/contracts/1/cancel"},
		{method: http.MethodPost, path: "/api/v1/projects/1/lots/1/contracts/1/capital_repayment"},
		{method: http.MethodDelete, path: "/api/v1/users/5"},
		{method: http.MethodPut, path: "/api/v1/users/5/toggle_status"},
		{method: http.MethodGet, path: "/api/v1/users/clients"},
	}

	for _, tt := range lifecycle {
		t.Run(tt.path, func(t *testing.T) {
			if status := routerRequest(t, router, "collaborator", 3, tt.method, tt.path, `{}`); status == http.StatusForbidden {
				t.Fatalf("collaborator was rejected from %s", tt.path)
			}
			if status := routerRequest(t, router, "seller", 2, tt.method, tt.path, `{}`); status != http.StatusForbidden {
				t.Fatalf("seller status for %s = %d, want 403", tt.path, status)
			}
			if status := routerRequest(t, router, "user", 5, tt.method, tt.path, `{}`); status != http.StatusForbidden {
				t.Fatalf("customer status for %s = %d, want 403", tt.path, status)
			}
		})
	}
}

func TestRouter_AdminOnlyUserAndJobRoutes(t *testing.T) {
	router := newTestRouter(t)

	adminOnly := []struct {
		method string
		path   string
	}{
		{method: http.MethodPost, path: "/api/v1/users/5/restore"},
		{method: http.MethodPatch, path: "/api/v1/users/5/score"},
		{method: http.MethodGet, path: "/api/v1/jobs/status"},
		{method: http.MethodPost, path: "/api/v1/assignments/backfill"},
		{method: http.MethodPost, path: "/api/v1/historical_sales/1/validate"},
	}

	for _, tt := range adminOnly {
		t.Run(tt.path, func(t *testing.T) {
			if status := routerRequest(t, router, "collaborator", 3, tt.method, tt.path, `{}`); status != http.StatusForbidden {
				t.Fatalf("collaborator status = %d, want 403", status)
			}
			if status := routerRequest(t, router, "seller", 2, tt.method, tt.path, `{}`); status != http.StatusForbidden {
				t.Fatalf("seller status = %d, want 403", status)
			}
			if status := routerRequest(t, router, "admin", 1, tt.method, tt.path, `{}`); status == http.StatusForbidden {
				t.Fatalf("admin was rejected from %s", tt.path)
			}
		})
	}
}
