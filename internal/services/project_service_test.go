package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// Mock Repositories

type mockProjectRepo struct {
	mock.Mock
}

func (m *mockProjectRepo) FindByID(ctx context.Context, id uint) (*models.Project, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Project), args.Error(1)
}

func (m *mockProjectRepo) FindByGUID(ctx context.Context, guid string) (*models.Project, error) {
	return nil, nil
}

func (m *mockProjectRepo) FindPublishedByGUID(ctx context.Context, guid string) (*models.Project, error) {
	args := m.Called(ctx, guid)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Project), args.Error(1)
}

func (m *mockProjectRepo) ListPublished(ctx context.Context) ([]models.Project, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Project), args.Error(1)
}

func (m *mockProjectRepo) List(ctx context.Context, query *repository.ListQuery) ([]models.Project, int64, error) {
	args := m.Called(ctx, query)
	return args.Get(0).([]models.Project), args.Get(1).(int64), args.Error(2)
}

func (m *mockProjectRepo) FindAll(ctx context.Context) ([]models.Project, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Project), args.Error(1)
}

func (m *mockProjectRepo) FindAllSummaries(ctx context.Context) ([]models.Project, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Project), args.Error(1)
}

func (m *mockProjectRepo) Create(ctx context.Context, project *models.Project) error {
	args := m.Called(ctx, project)
	return args.Error(0)
}

func (m *mockProjectRepo) Update(ctx context.Context, project *models.Project) error {
	args := m.Called(ctx, project)
	return args.Error(0)
}

func (m *mockProjectRepo) UpdateProjectAndLots(ctx context.Context, project *models.Project, lots []models.Lot) error {
	args := m.Called(ctx, project, lots)
	return args.Error(0)
}

func (m *mockProjectRepo) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

type mockLotRepo struct {
	mock.Mock
}

func (m *mockLotRepo) FindByID(ctx context.Context, id uint) (*models.Lot, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Lot), args.Error(1)
}

func (m *mockLotRepo) ReserveIfAvailable(ctx context.Context, id uint) (bool, error) {
	args := m.Called(ctx, id)
	return args.Bool(0), args.Error(1)
}

func (m *mockLotRepo) FindByGUID(ctx context.Context, guid string) (*models.Lot, error) {
	args := m.Called(ctx, guid)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Lot), args.Error(1)
}

func (m *mockLotRepo) FindByProjectAndGUID(ctx context.Context, projectID uint, guid string) (*models.Lot, error) {
	args := m.Called(ctx, projectID, guid)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Lot), args.Error(1)
}

func (m *mockLotRepo) FindByProject(ctx context.Context, projectID uint) ([]models.Lot, error) {
	args := m.Called(ctx, projectID)
	return args.Get(0).([]models.Lot), args.Error(1)
}

func (m *mockLotRepo) List(ctx context.Context, projectID uint, query *repository.ListQuery) ([]models.Lot, int64, error) {
	args := m.Called(ctx, projectID, query)
	return args.Get(0).([]models.Lot), args.Get(1).(int64), args.Error(2)
}

func (m *mockLotRepo) Create(ctx context.Context, lot *models.Lot) error {
	args := m.Called(ctx, lot)
	return args.Error(0)
}

func (m *mockLotRepo) Update(ctx context.Context, lot *models.Lot) error {
	args := m.Called(ctx, lot)
	return args.Error(0)
}

func (m *mockLotRepo) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockLotRepo) BulkUpdate(ctx context.Context, lots []models.Lot) error {
	args := m.Called(ctx, lots)
	return args.Error(0)
}

func TestProjectService_Create(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	service := NewProjectService(mockProjRepo, mockLotRepo, auditSvc)

	project := &models.Project{
		Name:               "Test Project",
		LotCount:           2,
		PricePerSquareUnit: 100,
		MeasurementUnit:    "m2",
		IsPublished:        true,
	}

	mockProjRepo.On("Create", mock.Anything, mock.AnythingOfType("*models.Project")).Return(nil)

	err := service.Create(ctx, project, 1)

	assert.NoError(t, err)
	assert.NotEmpty(t, project.GUID)
	assert.False(t, project.IsPublished)
	assert.Len(t, project.Lots, 2)
	assert.Equal(t, "Lote 001", project.Lots[0].Name)
	assert.Equal(t, models.LotStatusAvailable, project.Lots[0].Status)
	assert.Equal(t, 20000.0, project.Lots[0].Price) // 20 * 10 * 100
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_CreateConvertsAutoLotPrices(t *testing.T) {
	cases := []struct {
		name         string
		unit         string
		pricePerUnit float64
		wantPrice    float64
	}{
		{"vara2", "vara2", 100, 28620}, // 200 m2 = 286.2 varas2 * 100
		{"ft2", "ft2", 100, 215278},    // 200 m2 = 2152.78 ft2 * 100
		{"m2", "m2", 100, 20000},       // 200 m2 * 100
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			mockProjRepo := new(mockProjectRepo)
			mockLotRepo := new(mockLotRepo)

			gdb, mockSQL := setupMockDB(t)
			mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

			auditSvc := NewAuditService(gdb)
			service := NewProjectService(mockProjRepo, mockLotRepo, auditSvc)

			project := &models.Project{
				Name:               "Proyecto " + tc.name,
				LotCount:           1,
				PricePerSquareUnit: tc.pricePerUnit,
				MeasurementUnit:    tc.unit,
			}

			mockProjRepo.On("Create", mock.Anything, mock.AnythingOfType("*models.Project")).Return(nil)

			err := service.Create(ctx, project, 1)

			assert.NoError(t, err)
			assert.Len(t, project.Lots, 1)
			assert.Equal(t, 20.0, project.Lots[0].Length)
			assert.Equal(t, 10.0, project.Lots[0].Width)
			assert.InDelta(t, tc.wantPrice, project.Lots[0].Price, 0.01)
			mockProjRepo.AssertExpectations(t)
		})
	}
}

func TestProjectService_SetProjectPublished(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))

	project := &models.Project{
		ID:          1,
		Name:        "Altos",
		IsPublished: false,
		IsActive:    true,
	}
	mockProjRepo.On("FindByID", mock.Anything, uint(1)).Return(project, nil)
	mockProjRepo.On("Update", mock.Anything, mock.AnythingOfType("*models.Project")).Return(nil)

	published, err := service.SetProjectPublished(ctx, 1, 9, true)

	assert.NoError(t, err)
	assert.True(t, published.IsPublished)
	assert.True(t, published.IsActive)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_SetProjectPublishedNoop(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	service := NewProjectService(mockProjRepo, mockLotRepo, nil)

	project := &models.Project{ID: 1, IsPublished: true, IsActive: true}
	mockProjRepo.On("FindByID", mock.Anything, uint(1)).Return(project, nil)

	result, err := service.SetProjectPublished(ctx, 1, 9, true)

	assert.NoError(t, err)
	assert.True(t, result.IsPublished)
	mockProjRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
}

func TestProjectService_Update(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	service := NewProjectService(mockProjRepo, mockLotRepo, auditSvc)

	existingProject := &models.Project{
		ID:                 1,
		GUID:               "existing-guid",
		MeasurementUnit:    "m2",
		PricePerSquareUnit: 100,
	}

	updatedProject := &models.Project{
		ID:                 1,
		MeasurementUnit:    "ft2",
		PricePerSquareUnit: 100, // unchanged: the service converts it
	}

	mu := "m2"
	overrideArea := 200.0
	overridePrice := 50000.0
	lots := []models.Lot{
		{
			ID:              1,
			Status:          models.LotStatusAvailable,
			Length:          20,
			Width:           10,
			Price:           20000,
			MeasurementUnit: &mu,
		},
		{
			ID:              2,
			Status:          models.LotStatusReserved,
			Length:          20,
			Width:           10,
			Price:           20000,
			MeasurementUnit: &mu,
		},
		{
			ID:              3,
			Status:          models.LotStatusAvailable,
			Length:          20,
			Width:           10,
			Price:           50000,
			OverridePrice:   &overridePrice,
			OverrideArea:    &overrideArea,
			MeasurementUnit: &mu,
		},
	}

	mockProjRepo.On("FindByID", ctx, uint(1)).Return(existingProject, nil)
	mockLotRepo.On("FindByProject", ctx, uint(1)).Return(lots, nil)
	mockProjRepo.On("UpdateProjectAndLots", ctx,
		mock.MatchedBy(func(p *models.Project) bool {
			return p.MeasurementUnit == "ft2" && math.Abs(p.PricePerSquareUnit-9.29) < 0.001
		}),
		mock.MatchedBy(func(updated []models.Lot) bool {
			if len(updated) != 3 {
				return false
			}
			// Dimensions stay in meters; the price per unit and the override
			// area are what get converted.
			first := updated[0]
			second := updated[1]
			third := updated[2]
			return *first.MeasurementUnit == "ft2" &&
				first.Length == 20 &&
				first.Width == 10 &&
				math.Abs(first.Price-19999.33) < 0.01 &&
				*second.MeasurementUnit == "ft2" &&
				second.Length == 20 &&
				second.Width == 10 &&
				second.Price == 20000 &&
				third.OverrideArea != nil &&
				math.Abs(*third.OverrideArea-2152.78) < 0.01 &&
				third.Price == 50000
		}),
	).Return(nil)

	err := service.Update(ctx, updatedProject, 1)

	assert.NoError(t, err)
	assert.Equal(t, "existing-guid", updatedProject.GUID)
	assert.Equal(t, "ft2", updatedProject.MeasurementUnit)

	mockProjRepo.AssertExpectations(t)
	mockLotRepo.AssertExpectations(t)
}

func TestProjectService_UpdateGeneratesGUIDForLegacyProject(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))

	existingProject := &models.Project{
		ID:                 1,
		GUID:               "",
		MeasurementUnit:    "m2",
		PricePerSquareUnit: 100,
	}
	updatedProject := &models.Project{
		ID:                 1,
		MeasurementUnit:    "m2",
		PricePerSquareUnit: 100,
	}

	mockProjRepo.On("FindByID", ctx, uint(1)).Return(existingProject, nil)
	mockProjRepo.On("Update", ctx, mock.AnythingOfType("*models.Project")).Return(nil)

	if err := service.Update(ctx, updatedProject, 1); err != nil {
		t.Fatalf("Update: %v", err)
	}
	assert.NotEmpty(t, updatedProject.GUID)

	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_UpdatePricePerUnit(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	service := NewProjectService(mockProjRepo, mockLotRepo, auditSvc)

	existingProject := &models.Project{
		ID:                 1,
		GUID:               "existing-guid",
		MeasurementUnit:    "m2",
		PricePerSquareUnit: 100,
	}
	updatedProject := &models.Project{
		ID:                 1,
		MeasurementUnit:    "m2",
		PricePerSquareUnit: 150,
	}
	mu := "m2"
	lots := []models.Lot{
		{ID: 1, Status: models.LotStatusAvailable, Length: 20, Width: 10, Price: 20000, MeasurementUnit: &mu},
		{ID: 2, Status: models.LotStatusReserved, Length: 20, Width: 10, Price: 20000, MeasurementUnit: &mu},
	}

	mockProjRepo.On("FindByID", ctx, uint(1)).Return(existingProject, nil)
	mockLotRepo.On("FindByProject", ctx, uint(1)).Return(lots, nil)
	mockLotRepo.On("Update", ctx, mock.MatchedBy(func(l *models.Lot) bool {
		return l.ID == 1 && l.Price == 30000
	})).Return(nil)
	mockProjRepo.On("Update", ctx, updatedProject).Return(nil)

	err := service.Update(ctx, updatedProject, 1)

	assert.NoError(t, err)
	mockProjRepo.AssertExpectations(t)
	mockLotRepo.AssertExpectations(t)
}

func TestLotService_Create(t *testing.T) {
	ctx := context.Background()
	mockLotRepo := new(mockLotRepo)
	mockProjRepo := new(mockProjectRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	service := NewLotService(mockLotRepo, mockProjRepo, auditSvc)

	lot := &models.Lot{
		Name:      "New Lot",
		ProjectID: 1,
	}

	project := &models.Project{
		ID:              1,
		LotCount:        5,
		Name:            "Project 1",
		MeasurementUnit: "ft2",
	}

	mockLotRepo.On("Create", ctx, lot).Return(nil)
	mockProjRepo.On("FindByID", ctx, uint(1)).Return(project, nil)
	// Expect lot count to be incremented
	mockProjRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Project) bool {
		return p.LotCount == 6
	})).Return(nil)

	err := service.Create(ctx, lot, 1)

	assert.NoError(t, err)
	assert.NotNil(t, lot.MeasurementUnit)
	assert.Equal(t, "ft2", *lot.MeasurementUnit)

	mockLotRepo.AssertExpectations(t)
	mockProjRepo.AssertExpectations(t)
}

func TestLotService_UpdatePreservesGUID(t *testing.T) {
	ctx := context.Background()
	mockLotRepo := new(mockLotRepo)
	mockProjRepo := new(mockProjectRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewLotService(mockLotRepo, mockProjRepo, NewAuditService(gdb))

	unit := "m2"
	existingLot := &models.Lot{
		ID:              1,
		GUID:            "existing-lot-guid",
		ProjectID:       2,
		Status:          models.LotStatusAvailable,
		MeasurementUnit: &unit,
		Project:         models.Project{ID: 2, MeasurementUnit: unit},
	}
	updatedLot := &models.Lot{
		ID:     1,
		Name:   "Updated Lot",
		Length: 10,
		Width:  20,
		Price:  2000,
	}

	mockLotRepo.On("FindByID", ctx, uint(1)).Return(existingLot, nil)
	mockLotRepo.On("Update", ctx, mock.MatchedBy(func(lot *models.Lot) bool {
		return lot.GUID == "existing-lot-guid"
	})).Return(nil)

	err := service.Update(ctx, updatedLot, 7)

	assert.NoError(t, err)
	assert.Equal(t, "existing-lot-guid", updatedLot.GUID)

	mockLotRepo.AssertExpectations(t)
}

func TestLotService_UpdateHealsEmptyGUID(t *testing.T) {
	ctx := context.Background()
	mockLotRepo := new(mockLotRepo)
	mockProjRepo := new(mockProjectRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewLotService(mockLotRepo, mockProjRepo, NewAuditService(gdb))

	unit := "m2"
	existingLot := &models.Lot{
		ID:              1,
		GUID:            "",
		ProjectID:       2,
		Status:          models.LotStatusAvailable,
		MeasurementUnit: &unit,
		Project:         models.Project{ID: 2, MeasurementUnit: unit},
	}
	updatedLot := &models.Lot{
		ID:     1,
		Name:   "Updated Lot",
		Length: 10,
		Width:  20,
		Price:  2000,
	}

	mockLotRepo.On("FindByID", ctx, uint(1)).Return(existingLot, nil)
	mockLotRepo.On("Update", ctx, mock.MatchedBy(func(lot *models.Lot) bool {
		return lot.GUID != ""
	})).Return(nil)

	err := service.Update(ctx, updatedLot, 7)

	assert.NoError(t, err)
	assert.NotEmpty(t, updatedLot.GUID)

	mockLotRepo.AssertExpectations(t)
}

func TestLotService_Delete(t *testing.T) {
	ctx := context.Background()
	mockLotRepo := new(mockLotRepo)
	mockProjRepo := new(mockProjectRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery("INSERT INTO \"audit_logs\"").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	auditSvc := NewAuditService(gdb)
	service := NewLotService(mockLotRepo, mockProjRepo, auditSvc)

	lot := &models.Lot{
		ID:        1,
		ProjectID: 1,
	}

	project := &models.Project{
		ID:       1,
		LotCount: 5,
	}

	mockLotRepo.On("FindByID", ctx, uint(1)).Return(lot, nil)
	mockLotRepo.On("Delete", ctx, uint(1)).Return(nil)
	mockProjRepo.On("FindByID", ctx, uint(1)).Return(project, nil)
	// Expect lot count to be decremented
	mockProjRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Project) bool {
		return p.LotCount == 4
	})).Return(nil)

	err := service.Delete(ctx, 1, 1)

	assert.NoError(t, err)

	mockLotRepo.AssertExpectations(t)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_CreateSnapshotsTheDeploymentMarkup(t *testing.T) {
	withSchedulePolicy(t, models.SettingsPolicy{DirectFinancingMarkupPercent: 25})

	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))
	project := &models.Project{Name: "Snapshot", MeasurementUnit: "m2"}
	mockProjRepo.On("Create", ctx, mock.MatchedBy(func(p *models.Project) bool {
		return p.DirectFinancingMarkupPercent == 25
	})).Return(nil)

	if err := service.Create(ctx, project, 1); err != nil {
		t.Fatalf("Create: %v", err)
	}
	assert.Equal(t, 25.0, project.DirectFinancingMarkupPercent)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_CreateHonorsAnExplicitZeroMarkup(t *testing.T) {
	withSchedulePolicy(t, models.SettingsPolicy{DirectFinancingMarkupPercent: 25})

	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))
	project := &models.Project{
		Name:                          "Explicit zero",
		MeasurementUnit:               "m2",
		DirectFinancingMarkupProvided: true,
	}
	mockProjRepo.On("Create", ctx, mock.AnythingOfType("*models.Project")).Return(nil)

	if err := service.Create(ctx, project, 1); err != nil {
		t.Fatalf("Create: %v", err)
	}
	assert.Equal(t, 0.0, project.DirectFinancingMarkupPercent)
}

func TestProjectService_RejectsAnOutOfRangeMarkup(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)
	service := NewProjectService(mockProjRepo, mockLotRepo, nil)

	for _, value := range []float64{-1, 101} {
		project := &models.Project{
			Name:                          "Invalid",
			DirectFinancingMarkupProvided: true,
			DirectFinancingMarkupPercent:  value,
		}
		if err := service.Create(ctx, project, 1); !errors.Is(err, ErrInvalidProjectMarkup) {
			t.Errorf("markup %v: error = %v, want %v", value, err, ErrInvalidProjectMarkup)
		}
	}
	mockProjRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestProjectService_UpdateKeepsTheStoredMarkupWhenOmitted(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))

	existing := &models.Project{
		ID:                           1,
		GUID:                         "guid",
		MeasurementUnit:              "m2",
		DirectFinancingMarkupPercent: 12,
	}
	updated := &models.Project{ID: 1, MeasurementUnit: "m2"}
	mockProjRepo.On("FindByID", ctx, uint(1)).Return(existing, nil)
	mockProjRepo.On("Update", ctx, mock.MatchedBy(func(p *models.Project) bool {
		return p.DirectFinancingMarkupPercent == 12
	})).Return(nil)

	if err := service.Update(ctx, updated, 1); err != nil {
		t.Fatalf("Update: %v", err)
	}
	assert.Equal(t, 12.0, updated.DirectFinancingMarkupPercent)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_ImportCSVCreateAndSkipDuplicates(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))
	existing := []models.Project{{ID: 4, GUID: "existing-guid", Name: "Existente", Code: stringPtr("DUP")}}
	mockProjRepo.On("FindAll", ctx).Return(existing, nil)
	mockProjRepo.On("Create", ctx, mock.MatchedBy(func(project *models.Project) bool {
		return project.Name == "Nuevo" && !project.IsPublished
	})).Return(nil)

	records, err := ParseProjectCSV(strings.NewReader(
		"name,code,address,price_per_square_unit\n" +
			"Nuevo,NEW,Calle 1,100\n" +
			"Duplicado,dup,Calle 2,200\n",
	))
	if err != nil {
		t.Fatalf("ParseProjectCSV: %v", err)
	}

	result, err := service.ImportCSV(ctx, records, ProjectCSVOptions{SkipDuplicates: true}, 1)
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	assert.Equal(t, 1, result.Imported)
	assert.Equal(t, 0, result.Updated)
	assert.Equal(t, 1, result.Skipped)
	assert.Empty(t, result.Errors)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_ImportCSVUpdatesExisting(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))
	existing := &models.Project{
		ID:                 4,
		GUID:               "existing-guid",
		Name:               "Viejo",
		Address:            "Calle vieja",
		Code:               stringPtr("DUP"),
		LotCount:           9,
		PricePerSquareUnit: 100,
		MeasurementUnit:    "m2",
		ProjectType:        "residential",
		IsPublished:        true,
		IsActive:           true,
	}
	mockProjRepo.On("FindAll", ctx).Return([]models.Project{*existing}, nil)
	mockProjRepo.On("FindByID", ctx, uint(4)).Return(existing, nil)
	mockProjRepo.On("Update", ctx, mock.MatchedBy(func(project *models.Project) bool {
		return project.ID == 4 &&
			project.Name == "Actualizado" &&
			project.InterestRate == 5 &&
			project.LotCount == 9 &&
			project.GUID == "existing-guid" &&
			project.IsPublished
	})).Return(nil)

	records, err := ParseProjectCSV(strings.NewReader(
		"name,code,address,price_per_square_unit,interest_rate\n" +
			"Actualizado,DUP,Calle nueva,100,5\n",
	))
	if err != nil {
		t.Fatalf("ParseProjectCSV: %v", err)
	}

	result, err := service.ImportCSV(ctx, records, ProjectCSVOptions{UpdateExisting: true}, 1)
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	assert.Equal(t, 0, result.Imported)
	assert.Equal(t, 1, result.Updated)
	assert.Empty(t, result.Errors)
	mockProjRepo.AssertExpectations(t)
}

func TestProjectService_ImportCSVSkipWinsOverUpdate(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)
	service := NewProjectService(mockProjRepo, mockLotRepo, nil)

	existing := []models.Project{{ID: 4, GUID: "existing-guid", Name: "Existente", Code: stringPtr("DUP")}}
	mockProjRepo.On("FindAll", ctx).Return(existing, nil)

	records, err := ParseProjectCSV(strings.NewReader(
		"name,code,address,price_per_square_unit\n" +
			"Duplicado,DUP,Calle 2,200\n",
	))
	if err != nil {
		t.Fatalf("ParseProjectCSV: %v", err)
	}

	result, err := service.ImportCSV(ctx, records, ProjectCSVOptions{UpdateExisting: true, SkipDuplicates: true}, 1)
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	assert.Equal(t, 1, result.Skipped)
	mockProjRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
	mockProjRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestProjectService_ImportCSVReportsRowErrors(t *testing.T) {
	ctx := context.Background()
	mockProjRepo := new(mockProjectRepo)
	mockLotRepo := new(mockLotRepo)

	gdb, mockSQL := setupMockDB(t)
	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	service := NewProjectService(mockProjRepo, mockLotRepo, NewAuditService(gdb))
	mockProjRepo.On("FindAll", ctx).Return([]models.Project{}, nil)
	mockProjRepo.On("Create", ctx, mock.AnythingOfType("*models.Project")).Return(nil)

	records, err := ParseProjectCSV(strings.NewReader(
		"name,address,price_per_square_unit\n" +
			"Válido,Calle 1,100\n" +
			",Calle 2,200\n",
	))
	if err != nil {
		t.Fatalf("ParseProjectCSV: %v", err)
	}

	result, err := service.ImportCSV(ctx, records, ProjectCSVOptions{}, 1)
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	assert.Equal(t, 1, result.Imported)
	if assert.Len(t, result.Errors, 1) {
		assert.Equal(t, 3, result.Errors[0].Row)
		assert.Contains(t, result.Errors[0].Message, "name es obligatorio")
	}
}
