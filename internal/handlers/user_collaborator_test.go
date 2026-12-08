package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newCollaboratorUserService(t *testing.T, repo *mockUserRepo, contractRepo repository.ContractRepository) (*services.UserService, sqlmock.Sqlmock) {
	t.Helper()

	db, mockDB, err := sqlmock.New()
	require.NoError(t, err)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db, DriverName: "postgres"}), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)

	emailSvc := services.NewEmailService(&config.Config{EnableEmailNotifications: false})
	service := services.NewUserService(repo, contractRepo, nil, emailSvc, services.NewAuditService(gdb), nil)
	return service, mockDB
}

func expectUserAudit(mockDB sqlmock.Sqlmock) *sqlmock.ExpectedQuery {
	return mockDB.ExpectQuery(`INSERT INTO "audit_logs"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
}

func performCreate(h *UserHandler, role string, actorID uint, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/users", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("userID", actorID)
	c.Set("userRole", role)
	h.Create(c)
	return w
}

func performUpdate(h *UserHandler, role string, actorID, targetID uint, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPut, "/users/"+itoa(targetID), strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "user_id", Value: itoa(targetID)}}
	c.Set("userID", actorID)
	c.Set("userRole", role)
	h.Update(c)
	return w
}

func itoa(value uint) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 10)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestUserHandler_Create_RoleMatrix(t *testing.T) {
	tests := []struct {
		name       string
		actorRole  string
		role       string
		wantStatus int
	}{
		{name: "admin creates admin", actorRole: models.RoleAdmin, role: models.RoleAdmin, wantStatus: http.StatusCreated},
		{name: "admin creates seller", actorRole: models.RoleAdmin, role: models.RoleSeller, wantStatus: http.StatusCreated},
		{name: "collaborator creates user", actorRole: models.RoleCollaborator, role: models.RoleUser, wantStatus: http.StatusCreated},
		{name: "collaborator creates seller", actorRole: models.RoleCollaborator, role: models.RoleSeller, wantStatus: http.StatusCreated},
		{name: "collaborator creates collaborator", actorRole: models.RoleCollaborator, role: models.RoleCollaborator, wantStatus: http.StatusCreated},
		{name: "collaborator cannot create admin", actorRole: models.RoleCollaborator, role: models.RoleAdmin, wantStatus: http.StatusForbidden},
		{name: "seller cannot create seller", actorRole: models.RoleSeller, role: models.RoleSeller, wantStatus: http.StatusForbidden},
		{name: "seller cannot create admin", actorRole: models.RoleSeller, role: models.RoleAdmin, wantStatus: http.StatusForbidden},
		{name: "unknown role is rejected", actorRole: models.RoleAdmin, role: "wizard", wantStatus: http.StatusUnprocessableEntity},
		{name: "collaborator unknown role is rejected", actorRole: models.RoleCollaborator, role: "wizard", wantStatus: http.StatusUnprocessableEntity},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockUserRepo{}
			var created *models.User
			repo.mockCreate = func(_ context.Context, user *models.User) error {
				created = user
				return nil
			}
			service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
			if tt.wantStatus == http.StatusCreated {
				expectUserAudit(mockDB)
			}
			handler := NewUserHandler(service, nil, nil, nil)

			body := `{"email":"nuevo@example.com","full_name":"Nuevo Usuario","role":"` + tt.role + `"}`
			w := performCreate(handler, tt.actorRole, 9, body)

			require.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			if tt.wantStatus == http.StatusCreated {
				require.NotNil(t, created)
				assert.Equal(t, tt.role, created.Role)
				assert.NoError(t, mockDB.ExpectationsWereMet())
			} else {
				assert.Nil(t, created, "no account must be created for a rejected request")
			}
		})
	}
}

func TestUserHandler_Create_CollaboratorAssignsSeller(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 7, Role: models.RoleSeller, Status: models.StatusActive}, nil
	}
	var created *models.User
	repo.mockCreate = func(_ context.Context, user *models.User) error {
		created = user
		return nil
	}
	service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
	expectUserAudit(mockDB)
	handler := NewUserHandler(service, nil, nil, nil)

	w := performCreate(handler, models.RoleCollaborator, 9,
		`{"email":"cliente@example.com","full_name":"Cliente","role":"user","seller_id":7}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotNil(t, created)
	require.NotNil(t, created.CreatedBy)
	assert.Equal(t, uint(7), *created.CreatedBy, "the client must land in the assigned seller's portfolio")
	assert.NoError(t, mockDB.ExpectationsWereMet())
}

func TestUserHandler_Create_RejectsInvalidSellerForCollaborator(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 7, Role: models.RoleUser, Status: models.StatusActive}, nil
	}
	created := false
	repo.mockCreate = func(context.Context, *models.User) error {
		created = true
		return nil
	}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	w := performCreate(handler, models.RoleCollaborator, 9,
		`{"email":"cliente@example.com","full_name":"Cliente","role":"user","seller_id":7}`)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.False(t, created, "the client must not be created for an invalid seller")
}

func TestUserHandler_Update_CollaboratorEditsNonAdministrator(t *testing.T) {
	repo := &mockUserRepo{}
	target := &models.User{
		ID:       5,
		Email:    "cliente@example.com",
		Role:     models.RoleUser,
		Status:   models.StatusActive,
		FullName: "Cliente",
	}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) { return target, nil }
	updates := 0
	repo.mockUpdate = func(_ context.Context, user *models.User) error {
		updates++
		return nil
	}
	service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
	expectUserAudit(mockDB)
	handler := NewUserHandler(service, nil, nil, nil)

	w := performUpdate(handler, models.RoleCollaborator, 9, 5,
		`{"full_name":"Nombre Nuevo","email":"nuevo@example.com","role":"admin","status":"inactive","password":"otra-clave"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Nombre Nuevo", target.FullName)
	assert.Equal(t, "nuevo@example.com", target.Email)
	assert.Equal(t, models.RoleUser, target.Role, "collaborators cannot change roles")
	assert.Equal(t, models.StatusActive, target.Status, "collaborators cannot change status")
	assert.Equal(t, 1, updates, "the password must not trigger a separate forced reset")
	assert.NoError(t, mockDB.ExpectationsWereMet())
}

func TestUserHandler_Update_CollaboratorCannotTargetAdministrator(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 5, Role: models.RoleAdmin}, nil
	}
	updated := false
	repo.mockUpdate = func(context.Context, *models.User) error {
		updated = true
		return nil
	}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	w := performUpdate(handler, models.RoleCollaborator, 9, 5, `{"full_name":"Intento"}`)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.False(t, updated)
}

func TestUserHandler_Update_AdminRoleChangesStayValidated(t *testing.T) {
	repo := &mockUserRepo{}
	target := &models.User{ID: 5, Role: models.RoleUser}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) { return target, nil }
	repo.mockUpdate = func(context.Context, *models.User) error { return nil }
	service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
	expectUserAudit(mockDB)
	handler := NewUserHandler(service, nil, nil, nil)

	w := performUpdate(handler, models.RoleAdmin, 1, 5, `{"role":"collaborator"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, models.RoleCollaborator, target.Role)
	assert.NoError(t, mockDB.ExpectationsWereMet())

	// Unknown roles never reach the database.
	invalidTarget := &models.User{ID: 6, Role: models.RoleUser}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) { return invalidTarget, nil }
	w = performUpdate(handler, models.RoleAdmin, 1, 6, `{"role":"wizard"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, models.RoleUser, invalidTarget.Role)
}

func TestUserHandler_ChangePassword_CollaboratorCannotResetAnotherUser(t *testing.T) {
	repo := &mockUserRepo{}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPatch, "/users/5/change_password",
		strings.NewReader(`{"new_password":"nueva-clave"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "user_id", Value: "5"}}
	c.Set("userID", uint(9))
	c.Set("userRole", models.RoleCollaborator)
	handler.ChangePassword(c)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestUserHandler_Delete_CollaboratorTargetPolicy(t *testing.T) {
	tests := []struct {
		name       string
		actorID    uint
		target     *models.User
		wantStatus int
		wantDelete bool
	}{
		{
			name:       "cannot delete an administrator",
			actorID:    9,
			target:     &models.User{ID: 5, Role: models.RoleAdmin},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "cannot delete self",
			actorID:    9,
			target:     &models.User{ID: 9, Role: models.RoleCollaborator},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "deletes a client",
			actorID:    9,
			target:     &models.User{ID: 5, Role: models.RoleUser},
			wantStatus: http.StatusOK,
			wantDelete: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockUserRepo{}
			repo.mockFindByID = func(context.Context, uint) (*models.User, error) { return tt.target, nil }
			deleted := false
			repo.mockDelete = func(context.Context, uint) error {
				deleted = true
				return nil
			}
			service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
			if tt.wantDelete {
				expectUserAudit(mockDB)
			}
			handler := NewUserHandler(service, nil, nil, nil)

			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request, _ = http.NewRequest(http.MethodDelete, "/users/5", nil)
			c.Params = gin.Params{{Key: "user_id", Value: "5"}}
			c.Set("userID", tt.actorID)
			c.Set("userRole", models.RoleCollaborator)
			handler.Delete(c)

			assert.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			assert.Equal(t, tt.wantDelete, deleted)
			if tt.wantDelete {
				assert.NoError(t, mockDB.ExpectationsWereMet())
			}
		})
	}
}

type activeContractsRepo struct {
	repository.ContractRepository
}

func (activeContractsRepo) HasActiveContracts(context.Context, uint) (bool, error) {
	return true, nil
}

func TestUserHandler_Delete_ActiveContractsStillConflict(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 5, Role: models.RoleUser}, nil
	}
	deleted := false
	repo.mockDelete = func(context.Context, uint) error {
		deleted = true
		return nil
	}
	service, _ := newCollaboratorUserService(t, repo, activeContractsRepo{})
	handler := NewUserHandler(service, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodDelete, "/users/5", nil)
	c.Params = gin.Params{{Key: "user_id", Value: "5"}}
	c.Set("userID", uint(9))
	c.Set("userRole", models.RoleCollaborator)
	handler.Delete(c)

	assert.Equal(t, http.StatusConflict, w.Code)
	assert.False(t, deleted)
}

func TestUserHandler_ToggleStatus_CollaboratorTargetPolicy(t *testing.T) {
	tests := []struct {
		name       string
		actorID    uint
		target     *models.User
		wantStatus int
	}{
		{
			name:       "cannot toggle an administrator",
			actorID:    9,
			target:     &models.User{ID: 5, Role: models.RoleAdmin, Status: models.StatusActive},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "cannot deactivate self",
			actorID:    9,
			target:     &models.User{ID: 9, Role: models.RoleCollaborator, Status: models.StatusActive},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "deactivates a client",
			actorID:    9,
			target:     &models.User{ID: 5, Role: models.RoleUser, Status: models.StatusActive},
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockUserRepo{}
			repo.mockFindByID = func(context.Context, uint) (*models.User, error) { return tt.target, nil }
			repo.mockUpdate = func(context.Context, *models.User) error { return nil }
			service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})
			if tt.wantStatus == http.StatusOK {
				expectUserAudit(mockDB)
			}
			handler := NewUserHandler(service, nil, nil, nil)

			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request, _ = http.NewRequest(http.MethodPut, "/users/5/toggle_status", nil)
			c.Params = gin.Params{{Key: "user_id", Value: "5"}}
			c.Set("userID", tt.actorID)
			c.Set("userRole", models.RoleCollaborator)
			handler.ToggleStatus(c)

			assert.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, models.StatusInactive, tt.target.Status)
				assert.NoError(t, mockDB.ExpectationsWereMet())
			}
		})
	}
}

func TestUserHandler_Stats_IncludesCollaboratorCount(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockCountByRole = func(context.Context) (map[string]int64, error) {
		return map[string]int64{
			models.RoleAdmin:        1,
			models.RoleCollaborator: 4,
			models.RoleSeller:       2,
			models.RoleUser:         7,
		}, nil
	}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/users/stats", nil)
	handler.Stats(c)

	require.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		Total        int64 `json:"total"`
		Collaborator int64 `json:"collaborator"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Equal(t, int64(14), payload.Total)
	assert.Equal(t, int64(4), payload.Collaborator)
}

func TestUserHandler_Index_FiltersCollaborators(t *testing.T) {
	repo := &mockUserRepo{}
	var capturedRole string
	repo.mockList = func(_ context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
		capturedRole = query.Filters["role"]
		return []models.User{{ID: 12, FullName: "Colaborador", Role: models.RoleCollaborator}}, 1, nil
	}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/users?role=collaborator", nil)
	c.Set("userID", uint(9))
	c.Set("userRole", models.RoleCollaborator)
	handler.Index(c)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, models.RoleCollaborator, capturedRole)
	var payload struct {
		Users []struct {
			Role string `json:"role"`
		} `json:"users"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Users, 1)
	assert.Equal(t, models.RoleCollaborator, payload.Users[0].Role)
}

func TestUserHandler_Index_KeepsSellerClientScope(t *testing.T) {
	repo := &mockUserRepo{}
	var capturedRole string
	repo.mockList = func(_ context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
		capturedRole = query.Filters["role"]
		return []models.User{}, 0, nil
	}
	service, _ := newCollaboratorUserService(t, repo, &contractRepoStub{})
	handler := NewUserHandler(service, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/users?role=collaborator", nil)
	c.Set("userID", uint(9))
	c.Set("userRole", models.RoleSeller)
	handler.Index(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, models.RoleUser, capturedRole)
}

func TestUserHandler_Update_AuditRecordsCollaboratorActor(t *testing.T) {
	repo := &mockUserRepo{}
	repo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 5, Email: "cliente@example.com", Role: models.RoleUser}, nil
	}
	repo.mockUpdate = func(context.Context, *models.User) error { return nil }
	service, mockDB := newCollaboratorUserService(t, repo, &contractRepoStub{})

	mockDB.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs(uint(42), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	handler := NewUserHandler(service, nil, nil, nil)
	w := performUpdate(handler, models.RoleCollaborator, 42, 5, `{"full_name":"Nombre"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NoError(t, mockDB.ExpectationsWereMet())
}
