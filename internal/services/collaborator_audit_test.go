package services

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type stubSettingsRepo struct {
	settings *models.GeneralSettings
}

func (r *stubSettingsRepo) Get(context.Context) (*models.GeneralSettings, error) {
	if r.settings == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return r.settings, nil
}

func (r *stubSettingsRepo) Upsert(_ context.Context, settings *models.GeneralSettings) error {
	settings.ID = 1
	r.settings = settings
	return nil
}

func TestGeneralSettingsUpdateAuditsCollaboratorActor(t *testing.T) {
	db, mockDB, err := sqlmock.New()
	require.NoError(t, err)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db, DriverName: "postgres"}), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)

	mockDB.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs(uint(42), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	repo := &stubSettingsRepo{}
	service := NewGeneralSettingsService(repo, NewAuditService(gdb))

	updated, err := service.Update(context.Background(), 42, &models.GeneralSettingsPatch{})

	require.NoError(t, err)
	require.NotNil(t, updated)
	require.NotNil(t, repo.settings)
	assert.NoError(t, mockDB.ExpectationsWereMet())
}

func TestContractApproveAuditsCollaboratorActor(t *testing.T) {
	ctx := context.Background()
	service, contractRepo, lotRepo, _, paymentRepo, ledgerRepo, mockSQL := newContractServiceForActions(t)

	mockSQL.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs(uint(42), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	amount, down, reserve := 10000.0, 1000.0, 500.0
	contract := &models.Contract{
		ID:              1,
		LotID:           1,
		Status:          models.ContractStatusPending,
		Amount:          &amount,
		DownPayment:     &down,
		ReserveAmount:   &reserve,
		PaymentTerm:     2,
		FinancingType:   models.FinancingTypeDirect,
		ApplicantUserID: 2,
		Lot:             models.Lot{ID: 1, Name: "Lote 1", Project: models.Project{Name: "Proyecto"}},
		ApplicantUser:   models.User{ID: 2, FullName: "Cliente"},
	}

	contractRepo.On("FindByIDWithDetails", ctx, uint(1)).Return(contract, nil)
	contractRepo.On("Update", ctx, mock.AnythingOfType("*models.Contract")).Return(nil)
	ledgerRepo.On("Create", ctx, mock.AnythingOfType("*models.ContractLedgerEntry")).Return(nil)
	paymentRepo.On("FindByContract", ctx, uint(1)).Return([]models.Payment{}, nil)
	paymentRepo.On("Create", ctx, mock.AnythingOfType("*models.Payment")).Return(nil)
	lotRepo.On("FindByID", ctx, uint(1)).Return(&models.Lot{ID: 1}, nil)
	lotRepo.On("Update", ctx, mock.AnythingOfType("*models.Lot")).Return(nil)

	_, err := service.Approve(ctx, 1, 42)

	require.NoError(t, err)
	assert.NoError(t, mockSQL.ExpectationsWereMet())
}
