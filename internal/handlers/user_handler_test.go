package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCreateUserRequestBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		payload        map[string]interface{}
		expectedStatus int
		expectedName   string
		expectError    bool
	}{
		{
			name: "Support full_name (snake_case)",
			payload: map[string]interface{}{
				"email":     "test@example.com",
				"password":  "password123",
				"full_name": "Snake Case User",
			},
			expectedStatus: http.StatusOK, // We'll mock the rest so it doesn't fail on service call
			expectedName:   "Snake Case User",
		},
		{
			name: "Support FullName (PascalCase)",
			payload: map[string]interface{}{
				"email":    "test@example.com",
				"password": "password123",
				"FullName": "Pascal Case User",
			},
			expectedStatus: http.StatusOK,
			expectedName:   "Pascal Case User",
		},
		{
			name: "Error when both missing",
			payload: map[string]interface{}{
				"email":    "test@example.com",
				"password": "password123",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)

			jsonBytes, _ := json.Marshal(tt.payload)
			c.Request, _ = http.NewRequest("POST", "/users", bytes.NewBuffer(jsonBytes))
			c.Request.Header.Set("Content-Type", "application/json")

			var req CreateUserRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				if !tt.expectError {
					t.Errorf("Unexpected error binding: %v", err)
				}
				return
			}

			if req.FullName == "" && req.FullNamePascal != "" {
				req.FullName = req.FullNamePascal
			}

			if tt.expectError {
				if req.FullName != "" {
					t.Errorf("Expected validation error but got FullName: %s", req.FullName)
				}
			} else {
				assert.Equal(t, tt.expectedName, req.FullName)
			}
		})
	}
}

type mockUserRepo struct {
	repository.UserRepository
	mockList            func(ctx context.Context, query *repository.ListQuery) ([]models.User, int64, error)
	mockFindByID        func(ctx context.Context, id uint) (*models.User, error)
	mockFindByIDs       func(ctx context.Context, ids []uint) ([]models.User, error)
	mockCreate          func(ctx context.Context, user *models.User) error
	mockUpdate          func(ctx context.Context, user *models.User) error
	mockDelete          func(ctx context.Context, id uint) error
	mockClientCount     func(ctx context.Context, creatorIDs []uint) (map[uint]int64, error)
	mockCountByRole     func(ctx context.Context) (map[string]int64, error)
	mockHistoricalCount func(ctx context.Context) (int64, error)
	mockListClients     func(ctx context.Context, creatorID uint, search string, page, perPage int) ([]models.User, int64, error)
	mockOwnedClients    func(ctx context.Context, ownerID uint, clientIDs []uint) ([]models.User, error)
	mockReassign        func(ctx context.Context, clientIDs []uint, fromID, toID uint) (int64, error)
	mockAllClientCount  func(ctx context.Context, creatorIDs []uint) (map[uint]int64, error)
}

func (m *mockUserRepo) ListClientsByCreator(ctx context.Context, creatorID uint, search string, page, perPage int) ([]models.User, int64, error) {
	if m.mockListClients != nil {
		return m.mockListClients(ctx, creatorID, search, page, perPage)
	}
	return nil, 0, nil
}

func (m *mockUserRepo) FindClientsOwnedBy(ctx context.Context, ownerID uint, clientIDs []uint) ([]models.User, error) {
	if m.mockOwnedClients != nil {
		return m.mockOwnedClients(ctx, ownerID, clientIDs)
	}
	return nil, nil
}

func (m *mockUserRepo) ReassignClients(ctx context.Context, clientIDs []uint, fromID, toID uint) (int64, error) {
	if m.mockReassign != nil {
		return m.mockReassign(ctx, clientIDs, fromID, toID)
	}
	return 0, nil
}

func (m *mockUserRepo) CountAllClientsByCreator(ctx context.Context, creatorIDs []uint) (map[uint]int64, error) {
	if m.mockAllClientCount != nil {
		return m.mockAllClientCount(ctx, creatorIDs)
	}
	return map[uint]int64{}, nil
}

func (m *mockUserRepo) FindByIDs(ctx context.Context, ids []uint) ([]models.User, error) {
	if m.mockFindByIDs != nil {
		return m.mockFindByIDs(ctx, ids)
	}
	return []models.User{}, nil
}

func (m *mockUserRepo) List(ctx context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
	if m.mockList != nil {
		return m.mockList(ctx, query)
	}
	return []models.User{}, 0, nil
}

func (m *mockUserRepo) FindByID(ctx context.Context, id uint) (*models.User, error) {
	if m.mockFindByID != nil {
		return m.mockFindByID(ctx, id)
	}
	return nil, nil
}

func (m *mockUserRepo) Update(ctx context.Context, user *models.User) error {
	if m.mockUpdate != nil {
		return m.mockUpdate(ctx, user)
	}
	return nil
}

func (m *mockUserRepo) Create(ctx context.Context, user *models.User) error {
	if m.mockCreate != nil {
		return m.mockCreate(ctx, user)
	}
	return nil
}

func (m *mockUserRepo) Delete(ctx context.Context, id uint) error {
	if m.mockDelete != nil {
		return m.mockDelete(ctx, id)
	}
	return nil
}

func (m *mockUserRepo) CountActiveClientsByCreator(ctx context.Context, creatorIDs []uint) (map[uint]int64, error) {
	if m.mockClientCount != nil {
		return m.mockClientCount(ctx, creatorIDs)
	}
	return map[uint]int64{}, nil
}

func (m *mockUserRepo) CountByRole(ctx context.Context) (map[string]int64, error) {
	if m.mockCountByRole != nil {
		return m.mockCountByRole(ctx)
	}
	return map[string]int64{}, nil
}

func (m *mockUserRepo) CountHistoricalClients(ctx context.Context) (int64, error) {
	if m.mockHistoricalCount != nil {
		return m.mockHistoricalCount(ctx)
	}
	return 0, nil
}

func TestUserHandler_Index_DefaultStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil) // Updated with nil ContractRepo and ImageService
	handler := NewUserHandler(userService, nil, nil, nil)

	var capturedStatus string
	mockRepo.mockList = func(ctx context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
		capturedStatus = query.Filters["status"]
		return []models.User{}, 0, nil
	}

	// Test Case 1: No status provided -> should default to "active"
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users", nil)
	handler.Index(c)
	assert.Equal(t, models.StatusActive, capturedStatus)

	// Test Case 2: Status "all" provided -> should be empty string (no filter)
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users?status=all", nil)
	handler.Index(c)
	assert.Equal(t, "", capturedStatus)

	// Test Case 3: Specific status provided -> should use it
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users?status=inactive", nil)
	handler.Index(c)
	assert.Equal(t, "inactive", capturedStatus)
}

func TestUserHandler_Index_HistoricalFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	var capturedHistorical string
	mockRepo.mockList = func(_ context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
		capturedHistorical = query.Filters["historical"]
		return []models.User{}, 0, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users?historical=1", nil)
	handler.Index(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "1", capturedHistorical)
}

func TestUserHandler_Index_IncludesHistoricalClientFlag(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockList = func(context.Context, *repository.ListQuery) ([]models.User, int64, error) {
		return []models.User{
			{ID: 30, FullName: "Cliente Histórico", Role: models.RoleUser, HistoricalClient: true},
		}, 1, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users?historical=1", nil)
	handler.Index(c)

	var payload struct {
		Users []struct {
			HistoricalClient bool `json:"historical_client"`
		} `json:"users"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Users, 1)
	assert.True(t, payload.Users[0].HistoricalClient)
}

func TestUserHandler_Stats_IncludesHistoricalCount(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockCountByRole = func(context.Context) (map[string]int64, error) {
		return map[string]int64{"admin": 1, "seller": 2, "user": 7}, nil
	}
	mockRepo.mockHistoricalCount = func(context.Context) (int64, error) {
		return 3, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/stats", nil)
	handler.Stats(c)

	require.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		Total      int64 `json:"total"`
		Historical int64 `json:"historical"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Equal(t, int64(10), payload.Total)
	assert.Equal(t, int64(3), payload.Historical)
}

func TestUserHandler_Index_CountsOnlySellers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	var countedIDs []uint
	mockRepo.mockList = func(context.Context, *repository.ListQuery) ([]models.User, int64, error) {
		return []models.User{
			{ID: 10, FullName: "Seller One", Role: models.RoleSeller},
			{ID: 11, FullName: "Admin One", Role: models.RoleAdmin},
			{ID: 12, FullName: "Client One", Role: models.RoleUser},
		}, 3, nil
	}
	mockRepo.mockClientCount = func(_ context.Context, creatorIDs []uint) (map[uint]int64, error) {
		countedIDs = creatorIDs
		return map[uint]int64{10: 3}, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users", nil)
	handler.Index(c)

	require.Equal(t, http.StatusOK, w.Code)
	// Only the seller row is counted: admins and clients own no portfolio.
	assert.Equal(t, []uint{10}, countedIDs)

	var payload struct {
		Users []struct {
			ID           uint   `json:"id"`
			ClientsCount *int64 `json:"clients_count"`
		} `json:"users"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Users, 3)
	require.NotNil(t, payload.Users[0].ClientsCount)
	assert.Equal(t, int64(3), *payload.Users[0].ClientsCount)
	assert.Nil(t, payload.Users[1].ClientsCount)
	assert.Nil(t, payload.Users[2].ClientsCount)
}

func TestUserHandler_Show_IncludesCreator(t *testing.T) {
	gin.SetMode(gin.TestMode)

	creatorID := uint(4)
	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(_ context.Context, id uint) (*models.User, error) {
		if id == creatorID {
			return &models.User{ID: 4, FullName: "Cristofer Hernandez", Role: models.RoleSeller, Status: models.StatusActive}, nil
		}
		return &models.User{ID: 9, FullName: "Milton Perez", Role: models.RoleUser, CreatedBy: &creatorID}, nil
	}
	mockRepo.mockFindByIDs = func(_ context.Context, ids []uint) ([]models.User, error) {
		return []models.User{{ID: 4, FullName: "Cristofer Hernandez", Role: models.RoleSeller, Status: models.StatusActive}}, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/9", nil)
	c.Params = []gin.Param{{Key: "user_id", Value: "9"}}
	handler.Show(c)

	require.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		User struct {
			CreatorID   *uint  `json:"creator_id"`
			CreatorName string `json:"creator_name"`
			CreatorRole string `json:"creator_role"`
		} `json:"user"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.NotNil(t, payload.User.CreatorID)
	assert.Equal(t, uint(4), *payload.User.CreatorID)
	assert.Equal(t, "Cristofer Hernandez", payload.User.CreatorName)
	assert.Equal(t, models.RoleSeller, payload.User.CreatorRole)
}

func TestUserHandler_Index_IncludesClientsCount(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	var countedIDs []uint
	mockRepo.mockList = func(context.Context, *repository.ListQuery) ([]models.User, int64, error) {
		return []models.User{
			{ID: 10, FullName: "Seller One", Role: models.RoleSeller},
			{ID: 11, FullName: "Seller Two", Role: models.RoleSeller},
		}, 2, nil
	}
	mockRepo.mockClientCount = func(_ context.Context, creatorIDs []uint) (map[uint]int64, error) {
		countedIDs = creatorIDs
		return map[uint]int64{10: 3}, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users", nil)
	handler.Index(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.ElementsMatch(t, []uint{10, 11}, countedIDs)

	var payload struct {
		Users []struct {
			ID           uint  `json:"id"`
			ClientsCount int64 `json:"clients_count"`
		} `json:"users"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Len(t, payload.Users, 2)
	assert.Equal(t, int64(3), payload.Users[0].ClientsCount)
	assert.Equal(t, int64(0), payload.Users[1].ClientsCount)
}

func TestUserHandler_Index_ClientsCountNullOnFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockList = func(context.Context, *repository.ListQuery) ([]models.User, int64, error) {
		return []models.User{{ID: 20, Role: models.RoleSeller}}, 1, nil
	}
	mockRepo.mockClientCount = func(context.Context, []uint) (map[uint]int64, error) {
		return nil, errors.New("count failed")
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users", nil)
	handler.Index(c)

	var payload struct {
		Users []struct {
			ClientsCount *int64 `json:"clients_count"`
		} `json:"users"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Users, 1)
	assert.Nil(t, payload.Users[0].ClientsCount)
}

func TestUserHandler_Show_IncludesClientsCount(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 4, FullName: "Seller", Role: models.RoleSeller}, nil
	}
	mockRepo.mockClientCount = func(context.Context, []uint) (map[uint]int64, error) {
		return map[uint]int64{4: 7}, nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/4", nil)
	c.Params = []gin.Param{{Key: "user_id", Value: "4"}}
	handler.Show(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		User struct {
			ClientsCount int64 `json:"clients_count"`
		} `json:"user"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Equal(t, int64(7), payload.User.ClientsCount)
}

func TestUserHandler_Update_EmailNotifications(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db, mockDB, err := sqlmock.New()
	require.NoError(t, err)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db, DriverName: "postgres"}), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)
	mockDB.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	user := &models.User{ID: 5, Email: "cliente@example.com", Role: models.RoleUser, EmailNotifications: true}
	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return user, nil
	}
	var updated *models.User
	mockRepo.mockUpdate = func(_ context.Context, u *models.User) error {
		updated = u
		return nil
	}

	userService := services.NewUserService(mockRepo, nil, nil, nil, services.NewAuditService(gdb), nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPut, "/users/5", bytes.NewBufferString(`{"email_notifications": false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "user_id", Value: "5"}}
	c.Set("userID", uint(5))
	c.Set("userRole", models.RoleUser) // owner, not admin

	handler.Update(c)

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, updated)
	assert.False(t, updated.EmailNotifications, "owner should be able to opt out")

	var payload struct {
		User struct {
			EmailNotifications bool `json:"email_notifications"`
		} `json:"user"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.False(t, payload.User.EmailNotifications, "response must expose the stored preference")
	assert.NoError(t, mockDB.ExpectationsWereMet())
}

func TestUploadProfilePicture(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Create temp dir for uploads
	tempDir := t.TempDir()
	imageService := services.NewImageService(tempDir)

	mockRepo := &mockUserRepo{}
	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, imageService)
	handler := NewUserHandler(userService, nil, nil, nil)

	userID := uint(1)
	mockUser := &models.User{ID: userID, Email: "test@example.com"}

	mockRepo.mockFindByID = func(ctx context.Context, id uint) (*models.User, error) {
		if id == userID {
			return mockUser, nil
		}
		return nil, nil
	}

	mockRepo.mockUpdate = func(ctx context.Context, user *models.User) error {
		assert.NotNil(t, user.ProfilePicture)
		assert.NotNil(t, user.ProfilePictureThumb)
		return nil
	}

	// Mock file upload
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Minimal valid 1x1 PNG
	minimalPNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, // Magic
		0x00, 0x00, 0x00, 0x0d, // IHDR length
		0x49, 0x48, 0x44, 0x52, // IHDR chunk type
		0x00, 0x00, 0x00, 0x01, // Width: 1
		0x00, 0x00, 0x00, 0x01, // Height: 1
		0x08, 0x06, 0x00, 0x00, 0x00, // Bit depth, Color type, Compression, Filter, Interlace
		0x1f, 0x15, 0xc4, 0x89, // CRC
		0x00, 0x00, 0x00, 0x0a, // IDAT length
		0x49, 0x44, 0x41, 0x54, // IDAT chunk type
		0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01, // Compressed data
		0x0d, 0x0a, 0x2d, 0xb4, // CRC
		0x00, 0x00, 0x00, 0x00, // IEND length
		0x49, 0x45, 0x4e, 0x44, // IEND chunk type
		0xae, 0x42, 0x60, 0x82, // CRC
	}
	part, err := writer.CreateFormFile("image", "test.png")
	assert.NoError(t, err)
	_, err = part.Write(minimalPNG)
	assert.NoError(t, err)
	assert.NoError(t, writer.Close())

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/users/1/picture", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	c.Params = []gin.Param{{Key: "user_id", Value: "1"}}
	c.Set("userID", uint(1)) // Mock authenticated user (self update)

	handler.UploadProfilePicture(c)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestUserHandler_Clients_ReturnsPortfolioAndSummary(t *testing.T) {
	gin.SetMode(gin.TestMode)

	creatorID := uint(1)
	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 1, FullName: "Cristofer Hernandez", Role: models.RoleSeller, Status: models.StatusActive}, nil
	}
	mockRepo.mockListClients = func(context.Context, uint, string, int, int) ([]models.User, int64, error) {
		return []models.User{
			{ID: 10, FullName: "Milton Perez", Role: models.RoleUser, CreatedBy: &creatorID},
			{ID: 11, FullName: "Ana Torres", Role: models.RoleUser, CreatedBy: &creatorID},
		}, 2, nil
	}
	mockRepo.mockFindByIDs = func(context.Context, []uint) ([]models.User, error) {
		return []models.User{{ID: 1, FullName: "Cristofer Hernandez", Role: models.RoleSeller}}, nil
	}

	userService := services.NewUserService(mockRepo, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/1/clients", nil)
	c.Params = []gin.Param{{Key: "user_id", Value: "1"}}
	handler.Clients(c)

	require.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		Clients []struct {
			ID          uint   `json:"id"`
			State       string `json:"state"`
			CreatorName string `json:"creator_name"`
		} `json:"clients"`
		Summary struct {
			Clients   int64 `json:"clients"`
			Prospects int64 `json:"prospects"`
		} `json:"summary"`
		Seller struct {
			FullName string `json:"full_name"`
		} `json:"seller"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Clients, 2)
	// The stub repo reports no contracts, so every client is a prospect.
	assert.Equal(t, models.ClientStateProspect, payload.Clients[0].State)
	assert.Equal(t, "Cristofer Hernandez", payload.Clients[0].CreatorName)
	assert.Equal(t, int64(2), payload.Summary.Clients)
	assert.Equal(t, int64(2), payload.Summary.Prospects)
	assert.Equal(t, "Cristofer Hernandez", payload.Seller.FullName)
}

func TestUserHandler_Clients_RejectsNonSellers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 9, Role: models.RoleUser}, nil
	}

	userService := services.NewUserService(mockRepo, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/9/clients", nil)
	c.Params = []gin.Param{{Key: "user_id", Value: "9"}}
	handler.Clients(c)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestUserHandler_ReassignClients_MovesPortfolio(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(_ context.Context, id uint) (*models.User, error) {
		if id == 1 {
			return &models.User{ID: 1, FullName: "Cristofer", Role: models.RoleSeller, Status: models.StatusActive}, nil
		}
		return &models.User{ID: 2, FullName: "Daniela", Role: models.RoleSeller, Status: models.StatusActive}, nil
	}
	mockRepo.mockOwnedClients = func(context.Context, uint, []uint) ([]models.User, error) {
		return []models.User{{ID: 10, FullName: "Milton", Role: models.RoleUser}}, nil
	}
	var reassigned []uint
	mockRepo.mockReassign = func(_ context.Context, ids []uint, _, _ uint) (int64, error) {
		reassigned = ids
		return int64(len(ids)), nil
	}
	mockRepo.mockAllClientCount = func(context.Context, []uint) (map[uint]int64, error) {
		return map[uint]int64{1: 0}, nil
	}

	userService := services.NewUserService(mockRepo, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/users/1/clients/reassign",
		strings.NewReader(`{"target_seller_id":2,"client_ids":[10],"reason":"cambio de zona"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = []gin.Param{{Key: "user_id", Value: "1"}}
	handler.ReassignClients(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []uint{10}, reassigned)
	var payload struct {
		Reassigned int64 `json:"reassigned"`
		Remaining  int64 `json:"remaining"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Equal(t, int64(1), payload.Reassigned)
	assert.Equal(t, int64(0), payload.Remaining)
}

func TestUserHandler_ReassignClients_RejectsInactiveTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(_ context.Context, id uint) (*models.User, error) {
		if id == 1 {
			return &models.User{ID: 1, Role: models.RoleSeller, Status: models.StatusActive}, nil
		}
		return &models.User{ID: 2, Role: models.RoleSeller, Status: models.StatusInactive}, nil
	}

	userService := services.NewUserService(mockRepo, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/users/1/clients/reassign",
		strings.NewReader(`{"target_seller_id":2,"client_ids":[10]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = []gin.Param{{Key: "user_id", Value: "1"}}
	handler.ReassignClients(c)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestUserHandler_Create_RejectsSellerIDForNonAdmins(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/users",
		strings.NewReader(`{"email":"nuevo@example.com","FullName":"Nuevo Cliente","Role":"user","seller_id":7}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("userID", uint(5))
	c.Set("userRole", models.RoleSeller)
	handler.Create(c)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestUserHandler_Create_RejectsUnavailableSeller(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := &mockUserRepo{}
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 7, Role: models.RoleUser, Status: models.StatusActive}, nil
	}
	userService := services.NewUserService(mockRepo, nil, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/users",
		strings.NewReader(`{"email":"nuevo@example.com","FullName":"Nuevo Cliente","Role":"user","seller_id":7}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("userID", uint(5))
	c.Set("userRole", models.RoleAdmin)
	handler.Create(c)

	// The target is not a seller, so the client must not be created.
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestUserHandler_AllClients(t *testing.T) {
	gin.SetMode(gin.TestMode)

	creatorID := uint(1)
	mockRepo := &mockUserRepo{}
	mockRepo.mockListClients = func(context.Context, uint, string, int, int) ([]models.User, int64, error) {
		return []models.User{
			{ID: 10, FullName: "Milton Perez", Role: models.RoleUser, CreatedBy: &creatorID},
		}, 1, nil
	}
	mockRepo.mockFindByIDs = func(context.Context, []uint) ([]models.User, error) {
		return []models.User{{ID: 1, FullName: "Cristofer Hernandez", Role: models.RoleSeller}}, nil
	}

	userService := services.NewUserService(mockRepo, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	// Unfiltered: every seller's clients, and no seller block.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/clients", nil)
	handler.AllClients(c)

	require.Equal(t, http.StatusOK, w.Code)
	var unfiltered struct {
		Clients []struct {
			ID          uint   `json:"id"`
			CreatorName string `json:"creator_name"`
		} `json:"clients"`
		Seller  *struct{} `json:"seller"`
		Summary struct {
			Clients int64 `json:"clients"`
		} `json:"summary"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &unfiltered))
	require.Len(t, unfiltered.Clients, 1)
	assert.Equal(t, "Cristofer Hernandez", unfiltered.Clients[0].CreatorName)
	assert.Nil(t, unfiltered.Seller)
	assert.Equal(t, int64(1), unfiltered.Summary.Clients)

	// With seller_id the handler validates the seller and reports it.
	wFiltered := httptest.NewRecorder()
	cFiltered, _ := gin.CreateTestContext(wFiltered)
	cFiltered.Request, _ = http.NewRequest("GET", "/users/clients?seller_id=1", nil)
	mockRepo.mockFindByID = func(context.Context, uint) (*models.User, error) {
		return &models.User{ID: 1, FullName: "Cristofer Hernandez", Role: models.RoleSeller, Status: models.StatusActive}, nil
	}
	handler.AllClients(cFiltered)

	require.Equal(t, http.StatusOK, wFiltered.Code)
	var filtered struct {
		Seller struct {
			ID       uint   `json:"id"`
			FullName string `json:"full_name"`
		} `json:"seller"`
	}
	assert.NoError(t, json.Unmarshal(wFiltered.Body.Bytes(), &filtered))
	assert.Equal(t, uint(1), filtered.Seller.ID)
	assert.Equal(t, "Cristofer Hernandez", filtered.Seller.FullName)
}

func TestUserHandler_AllClients_RejectsInvalidSellerID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	userService := services.NewUserService(&mockUserRepo{}, &contractRepoStub{}, nil, nil, nil, nil)
	handler := NewUserHandler(userService, nil, nil, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/users/clients?seller_id=abc", nil)
	handler.AllClients(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}
