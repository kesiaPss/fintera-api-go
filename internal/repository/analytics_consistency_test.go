package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetIncomeMixByType_WindowAndProjectScope(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	projectID := uint(4)

	// Same paid-status and payment_date predicates as GetTotalRevenue, so the
	// buckets always reconcile with total_revenue.
	mock.ExpectQuery(`SELECT payments\.payment_type AS payment_type, COALESCE\(SUM\(payments\.paid_amount\), 0\) AS amount, COALESCE\(SUM\(payments\.interest_amount\), 0\) AS interest FROM "payments" JOIN contracts ON contracts\.id = payments\.contract_id JOIN lots ON lots\.id = contracts\.lot_id WHERE payments\.status = \$1 AND lots\.project_id = \$2 AND payments\.payment_date >= \$3 AND payments\.payment_date <= \$4 GROUP BY "payments"\."payment_type"`).
		WithArgs(models.PaymentStatusPaid, projectID, start, end).
		WillReturnRows(sqlmock.NewRows([]string{"payment_type", "amount", "interest"}).
			AddRow(models.PaymentTypeDownPayment, 500, 0).
			AddRow(models.PaymentTypeInstallment, 1500, 100))

	rows, err := repo.GetIncomeMixByType(context.Background(), &projectID, &start, &end)

	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, models.PaymentTypeInstallment, rows[1].PaymentType)
	assert.Equal(t, 1500.0, rows[1].Amount)
	assert.Equal(t, 100.0, rows[1].Interest)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetReservationsCount_UsesCreatedAtWindow(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`SELECT COUNT\(DISTINCT payments\.contract_id\) FROM "payments" WHERE payments\.payment_type = \$1 AND payments\.created_at >= \$2 AND payments\.created_at <= \$3`).
		WithArgs(models.PaymentTypeReservation, start, end).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))

	count, err := repo.GetReservationsCount(context.Background(), nil, &start, &end)

	require.NoError(t, err)
	assert.Equal(t, 7, count)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLotDistributionByProject_ReconcilesWithGlobalCounts(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	// One fixture dataset feeds both queries, as the database would: two
	// projects whose per-status rows must sum to the global counts.
	mock.ExpectQuery(`SELECT status, COUNT\(\*\) as count FROM "lots" GROUP BY`).
		WillReturnRows(sqlmock.NewRows([]string{"status", "count"}).
			AddRow(models.LotStatusAvailable, 7).
			AddRow(models.LotStatusReserved, 1).
			AddRow(models.LotStatusFinanced, 5).
			AddRow(models.LotStatusFullyPaid, 1))
	dist, err := repo.GetLotDistribution(context.Background(), nil)
	require.NoError(t, err)

	mock.ExpectQuery(`SELECT projects\.id AS project_id, projects\.name AS project_name, COUNT\(lots\.id\) AS total, COALESCE.*FROM "projects" LEFT JOIN lots ON lots\.project_id = projects\.id GROUP BY projects\.id, projects\.name`).
		WithArgs(models.LotStatusAvailable, models.LotStatusReserved, models.LotStatusFinanced, models.LotStatusFullyPaid).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "project_name", "total", "available", "reserved", "financed", "fully_paid"}).
			AddRow(1, "Altos", 7, 2, 1, 3, 1).
			AddRow(2, "Bajos", 7, 5, 0, 2, 0))

	rows, err := repo.GetLotDistributionByProject(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)

	var available, reserved, financed, fullyPaid, total int
	for _, row := range rows {
		available += row.Available
		reserved += row.Reserved
		financed += row.Financed
		fullyPaid += row.FullyPaid
		total += row.Total
	}
	assert.Equal(t, dist.Available, available)
	assert.Equal(t, dist.Reserved, reserved)
	assert.Equal(t, dist.Financed, financed)
	assert.Equal(t, dist.FullyPaid, fullyPaid)
	assert.Equal(t, dist.TotalLots, total)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLotDistributionByProject_FilterKeepsSingleRow(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	projectID := uint(4)

	mock.ExpectQuery(`FROM "projects" LEFT JOIN lots ON lots\.project_id = projects\.id WHERE projects\.id = \$5 GROUP BY projects\.id, projects\.name`).
		WithArgs(models.LotStatusAvailable, models.LotStatusReserved, models.LotStatusFinanced, models.LotStatusFullyPaid, projectID).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "project_name", "total", "available", "reserved", "financed", "fully_paid"}).
			AddRow(4, "Selva", 10, 4, 2, 3, 1))

	rows, err := repo.GetLotDistributionByProject(context.Background(), &projectID)

	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, uint(4), rows[0].ProjectID)
	assert.Equal(t, 10, rows[0].Total)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetProjectPerformance_GrowthAgainstPreviousYearWindow(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	// Contracted amount by approved_at: the end bound is exclusive (+1 day) so
	// the whole last day counts, and the previous window is the same window
	// shifted exactly one year back.
	mock.ExpectQuery(`SELECT projects\.id AS project_id, projects\.name AS project_name, COALESCE\(SUM\(CASE WHEN contracts\.approved_at IS NOT NULL AND contracts\.approved_at >= \$1 AND contracts\.approved_at < \$2 THEN COALESCE\(contracts\.amount, 0\) ELSE 0 END\), 0\) AS current_amount, COALESCE\(SUM\(CASE WHEN contracts\.approved_at IS NOT NULL AND contracts\.approved_at >= \$3 AND contracts\.approved_at < \$4 THEN COALESCE\(contracts\.amount, 0\) ELSE 0 END\), 0\) AS previous_amount FROM "projects" LEFT JOIN lots ON lots\.project_id = projects\.id LEFT JOIN contracts ON contracts\.lot_id = lots\.id AND contracts\.status IN \(\$5,\$6\) GROUP BY projects\.id, projects\.name`).
		WithArgs(start, end.AddDate(0, 0, 1), start.AddDate(-1, 0, 0), end.AddDate(0, 0, 1).AddDate(-1, 0, 0),
			models.ContractStatusApproved, models.ContractStatusClosed).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "project_name", "current_amount", "previous_amount"}).
			AddRow(1, "Altos", 1200000, 1000000).
			AddRow(2, "Bajos", 500000, 0))

	performance, err := repo.GetProjectPerformance(context.Background(), models.AnalyticsFilters{StartDate: &start, EndDate: &end})

	require.NoError(t, err)
	require.Len(t, performance, 2)

	assert.InDelta(t, 20.0, performance[0].GrowthPercentage, 0.001)
	assert.True(t, performance[0].HasPreviousPeriod)
	// The window totals are exposed so clients can aggregate several projects
	// with a true weighted average instead of averaging percentages.
	assert.Equal(t, 1200000.0, performance[0].CurrentAmount)
	assert.Equal(t, 1000000.0, performance[0].PreviousAmount)

	// Missing previous window: neutral 0 with the flag, never 100%.
	assert.Zero(t, performance[1].GrowthPercentage)
	assert.False(t, performance[1].HasPreviousPeriod)
	assert.Equal(t, 500000.0, performance[1].CurrentAmount)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetProjectPerformance_NegativeGrowth(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`SELECT projects\.id AS project_id`).
		WithArgs(start, end.AddDate(0, 0, 1), start.AddDate(-1, 0, 0), end.AddDate(0, 0, 1).AddDate(-1, 0, 0),
			models.ContractStatusApproved, models.ContractStatusClosed).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "project_name", "current_amount", "previous_amount"}).
			AddRow(1, "Altos", 800000, 1000000))

	performance, err := repo.GetProjectPerformance(context.Background(), models.AnalyticsFilters{StartDate: &start, EndDate: &end})

	require.NoError(t, err)
	require.Len(t, performance, 1)
	assert.InDelta(t, -20.0, performance[0].GrowthPercentage, 0.001)
	assert.True(t, performance[0].HasPreviousPeriod)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetProjectPerformance_ProjectFilterWithoutDates(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewAnalyticsRepository(db)

	projectID := uint(4)

	// Without dates both windows coincide, so the CASE selects the same rows
	// for current and previous; the filter still narrows the projects.
	mock.ExpectQuery(`contracts\.status IN \(\$1,\$2\) WHERE projects\.id = \$3 GROUP BY projects\.id, projects\.name`).
		WithArgs(models.ContractStatusApproved, models.ContractStatusClosed, projectID).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "project_name", "current_amount", "previous_amount"}).
			AddRow(4, "Selva", 1000, 1000))

	performance, err := repo.GetProjectPerformance(context.Background(), models.AnalyticsFilters{ProjectID: &projectID})

	require.NoError(t, err)
	require.Len(t, performance, 1)
	assert.Equal(t, "4", performance[0].ProjectID)
	assert.Zero(t, performance[0].GrowthPercentage)
	require.NoError(t, mock.ExpectationsWereMet())
}
