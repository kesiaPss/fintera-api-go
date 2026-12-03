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

func TestBuildOverdueStats_BucketsReconcileWithTotal(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	due := func(days int) time.Time { return now.AddDate(0, 0, -days) }

	rows := []overdueAgingRow{
		{Amount: 100, DueDate: due(10), ApplicantUserID: 1},
		{Amount: 200, DueDate: due(45), ApplicantUserID: 2},
		{Amount: 300, DueDate: due(120), ApplicantUserID: 1},
	}

	stats := buildOverdueStats(rows, 600, 500, now)

	assert.Equal(t, 100.0, stats.Aging.Days30.Amount)
	assert.Equal(t, 200.0, stats.Aging.Days60.Amount)
	assert.Equal(t, 300.0, stats.Aging.Days90Plus.Amount)
	// The capital basis makes the three buckets sum to total_overdue.
	assert.InDelta(t, 600.0, stats.Aging.Days30.Amount+stats.Aging.Days60.Amount+stats.Aging.Days90Plus.Amount, 1e-9)
	assert.Equal(t, int64(1), stats.Aging.Days30.Installments)
	assert.Equal(t, int64(1), stats.Aging.Days30.Clients)
	assert.Equal(t, int64(1), stats.Aging.Days90Plus.Clients) // same client in two buckets
	assert.Equal(t, 500.0, stats.PreviousMonthTotal)
	assert.Equal(t, 600.0, stats.Aging.Days30.Amount+stats.Aging.Days60.Amount+stats.Aging.Days90Plus.Amount)
}

func TestBuildOverdueStats_BoundariesFoldSixtyOneIntoNinetyPlus(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	// The 31-60 boundary matches the overdue export's inclusive edges, and the
	// export's 61-90 and 90+ buckets both fold into days_90_plus.
	cases := []struct {
		days int
		want string
	}{
		{30, "days_30"},
		{31, "days_60"},
		{60, "days_60"},
		{61, "days_90_plus"},
		{90, "days_90_plus"},
		{91, "days_90_plus"},
	}
	for _, tc := range cases {
		stats := buildOverdueStats([]overdueAgingRow{{Amount: 1, DueDate: now.AddDate(0, 0, -tc.days)}}, 1, 0, now)
		var total float64
		for _, bucket := range []OverdueAgingBucket{stats.Aging.Days30, stats.Aging.Days60, stats.Aging.Days90Plus} {
			total += bucket.Amount
		}
		assert.InDelta(t, 1.0, total, 1e-9, "day %d lost from the buckets", tc.days)

		bucket := stats.Aging.Days30
		switch tc.want {
		case "days_60":
			bucket = stats.Aging.Days60
		case "days_90_plus":
			bucket = stats.Aging.Days90Plus
		}
		assert.InDelta(t, 1.0, bucket.Amount, 1e-9, "%d days belongs to %s", tc.days, tc.want)
	}
}

func TestBuildOverdueStats_NoOverdueKeepsThreeZeroBuckets(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	stats := buildOverdueStats(nil, 0, 0, now)

	assert.NotNil(t, stats)
	assert.Equal(t, OverdueAgingBucket{}, stats.Aging.Days30)
	assert.Equal(t, OverdueAgingBucket{}, stats.Aging.Days60)
	assert.Equal(t, OverdueAgingBucket{}, stats.Aging.Days90Plus)
	assert.Equal(t, OverdueTopClients{Count: 0, Share: 0}, stats.TopClients)
}

func TestBuildOverdueStats_TopClients(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	due := dueOffsetDays(now, 10)

	// Fewer clients than the top count: the real number and the full balance.
	stats := buildOverdueStats([]overdueAgingRow{
		{Amount: 600, DueDate: due, ApplicantUserID: 1},
		{Amount: 400, DueDate: due, ApplicantUserID: 2},
	}, 1000, 0, now)
	assert.Equal(t, 2, stats.TopClients.Count)
	assert.Equal(t, 100.0, stats.TopClients.Share)

	// More clients than the top count: the three largest balances only.
	stats = buildOverdueStats([]overdueAgingRow{
		{Amount: 400, DueDate: due, ApplicantUserID: 1},
		{Amount: 300, DueDate: due, ApplicantUserID: 2},
		{Amount: 200, DueDate: due, ApplicantUserID: 3},
		{Amount: 100, DueDate: due, ApplicantUserID: 4},
	}, 1000, 0, now)
	assert.Equal(t, 3, stats.TopClients.Count)
	assert.Equal(t, 90.0, stats.TopClients.Share)
}

func dueOffsetDays(now time.Time, days int) time.Time {
	return now.AddDate(0, 0, -days)
}

func TestFillPreviousAging_ClassifiesAtPreviousMonthEnd(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	ref := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	stats := buildOverdueStats(nil, 0, 900, now)
	fillPreviousAging(stats, []overdueAgingRow{
		{Amount: 100, DueDate: now.AddDate(0, 0, -10)},
		{Amount: 200, DueDate: now.AddDate(0, 0, -45)},
		{Amount: 600, DueDate: now.AddDate(0, 0, -120)},
	}, ref)

	assert.InDelta(t, 100.0, stats.Aging.Days30.PreviousAmount, 1e-9)
	assert.InDelta(t, 200.0, stats.Aging.Days60.PreviousAmount, 1e-9)
	assert.InDelta(t, 600.0, stats.Aging.Days90Plus.PreviousAmount, 1e-9)
	// The buckets reconcile with previous_month_total.
	assert.InDelta(t, 900.0,
		stats.Aging.Days30.PreviousAmount+stats.Aging.Days60.PreviousAmount+stats.Aging.Days90Plus.PreviousAmount, 1e-9)
}

func TestGetMonthlyStats_OverdueAging(t *testing.T) {
	db, mock := setupMockDB(t)
	repo := NewPaymentRepository(db)

	// The three money aggregates.
	mock.ExpectQuery(`SELECT COALESCE\(SUM\(amount\), 0\) FROM "payments"`).
		WithArgs(models.PaymentStatusPending, models.PaymentStatusSubmitted).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(900))
	mock.ExpectQuery(`SELECT COALESCE\(SUM\(paid_amount\), 0\) FROM "payments"`).
		WithArgs(models.PaymentStatusPaid).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(1200))
	mock.ExpectQuery(`SELECT COALESCE\(SUM\(amount\), 0\) FROM "payments" WHERE payments\.status = \$1 AND due_date < CURRENT_DATE`).
		WithArgs(models.PaymentStatusPending).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(600))

	// Status counters for the tabs.
	mock.ExpectQuery(`^SELECT count\(\*\) FROM "payments"$`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(50))
	mock.ExpectQuery(`^SELECT count\(\*\) FROM "payments"`).
		WithArgs(models.PaymentStatusSubmitted).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "payments" WHERE status = \$1 AND due_date < CURRENT_DATE`).
		WithArgs(models.PaymentStatusPending).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectQuery(`^SELECT count\(\*\) FROM "payments"`).
		WithArgs(models.PaymentStatusPaid).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(30))
	mock.ExpectQuery(`COUNT\(DISTINCT\("contracts"\."applicant_user_id"\)\) FROM "payments" JOIN contracts`).
		WithArgs(models.PaymentStatusPending).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))

	// Aging rows: the same dataset as the overdue total, one payment per
	// bucket. Due dates are relative to the function's own time.Now().
	now := time.Now()
	mock.ExpectQuery(`SELECT payments\.amount, payments\.due_date, contracts\.applicant_user_id FROM "payments" JOIN contracts`).
		WithArgs(models.PaymentStatusPending).
		WillReturnRows(sqlmock.NewRows([]string{"amount", "due_date", "applicant_user_id"}).
			AddRow(100, now.AddDate(0, 0, -10), 1).
			AddRow(200, now.AddDate(0, 0, -45), 2).
			AddRow(300, now.AddDate(0, 0, -120), 1))

	// Previous-month overdue capital.
	mock.ExpectQuery(`SELECT COALESCE\(SUM\(payments\.amount\), 0\) FROM "payments" WHERE`).
		WithArgs(models.PaymentStatusPending, models.PaymentStatusPaid).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(500))

	// Previous-month aging rows, the source of each bucket's PreviousAmount.
	mock.ExpectQuery(`SELECT payments\.amount, payments\.due_date FROM "payments" WHERE`).
		WithArgs(models.PaymentStatusPending, models.PaymentStatusPaid).
		WillReturnRows(sqlmock.NewRows([]string{"amount", "due_date"}).
			AddRow(50, now.AddDate(0, 0, -10)).
			AddRow(450, now.AddDate(0, 0, -120)))

	stats, err := repo.GetMonthlyStats(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 600.0, stats.TotalOverdue)
	require.NotNil(t, stats.Overdue)
	assert.InDelta(t, 100.0, stats.Overdue.Aging.Days30.Amount, 1e-9)
	assert.InDelta(t, 200.0, stats.Overdue.Aging.Days60.Amount, 1e-9)
	assert.InDelta(t, 300.0, stats.Overdue.Aging.Days90Plus.Amount, 1e-9)
	assert.InDelta(t, stats.TotalOverdue,
		stats.Overdue.Aging.Days30.Amount+stats.Overdue.Aging.Days60.Amount+stats.Overdue.Aging.Days90Plus.Amount, 1e-9)
	assert.Equal(t, 500.0, stats.Overdue.PreviousMonthTotal)
	assert.InDelta(t, 50.0, stats.Overdue.Aging.Days30.PreviousAmount, 1e-9)
	assert.InDelta(t, 450.0, stats.Overdue.Aging.Days90Plus.PreviousAmount, 1e-9)
	// Two clients hold the whole balance: count is the real number, share 100.
	assert.Equal(t, 2, stats.Overdue.TopClients.Count)
	assert.InDelta(t, 100.0, stats.Overdue.TopClients.Share, 0.1)
	require.NoError(t, mock.ExpectationsWereMet())
}
