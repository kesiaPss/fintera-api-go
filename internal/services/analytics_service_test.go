package services

import (
	"context"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// fakeAnalyticsRepo implements only the methods used by the analytics
// services. The embedded interface satisfies the rest of
// repository.AnalyticsRepository.
type fakeAnalyticsRepo struct {
	repository.AnalyticsRepository
	calls          map[string]int
	revenue        float64
	mixRows        []models.IncomeMixRow
	reservations   int
	distProjects   []models.ProjectLotDistribution
	distProjectID  []*uint
	distProjectRun int
	entries        []repository.AnalyticsCacheEntry
	getCaches      []cacheLookup
	setCaches      []cacheLookup
}

type cacheLookup struct {
	key        string
	hasProject bool
	projectID  uint
}

func newFakeAnalyticsRepo() *fakeAnalyticsRepo {
	return &fakeAnalyticsRepo{calls: make(map[string]int)}
}

func (f *fakeAnalyticsRepo) count(name string) {
	if f.calls == nil {
		f.calls = make(map[string]int)
	}
	f.calls[name]++
}

func (f *fakeAnalyticsRepo) GetCache(_ context.Context, key string, projectID *uint) (*models.AnalyticsCache, error) {
	f.count("GetCache")
	lookup := cacheLookup{key: key}
	if projectID != nil {
		lookup.hasProject = true
		lookup.projectID = *projectID
	}
	f.getCaches = append(f.getCaches, lookup)
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeAnalyticsRepo) SetCache(_ context.Context, key string, projectID *uint, _ interface{}, _ time.Duration) error {
	f.count("SetCache")
	lookup := cacheLookup{key: key}
	if projectID != nil {
		lookup.hasProject = true
		lookup.projectID = *projectID
	}
	f.setCaches = append(f.setCaches, lookup)
	return nil
}

func (f *fakeAnalyticsRepo) SetCacheEntries(_ context.Context, entries []repository.AnalyticsCacheEntry) error {
	f.count("SetCacheEntries")
	f.entries = entries
	return nil
}

func (f *fakeAnalyticsRepo) CleanExpiredCache(context.Context) error {
	f.count("CleanExpiredCache")
	return nil
}

func (f *fakeAnalyticsRepo) GetTotalRevenue(context.Context, *uint, *time.Time, *time.Time) (float64, error) {
	f.count("GetTotalRevenue")
	return f.revenue, nil
}

func (f *fakeAnalyticsRepo) GetActiveContractsCount(context.Context, *uint, *time.Time, *time.Time) (int, error) {
	f.count("GetActiveContractsCount")
	return 0, nil
}

func (f *fakeAnalyticsRepo) GetAveragePayment(context.Context, *uint, *time.Time, *time.Time) (float64, error) {
	f.count("GetAveragePayment")
	return 0, nil
}

func (f *fakeAnalyticsRepo) GetOccupancyRate(context.Context, *uint, *time.Time) (float64, error) {
	f.count("GetOccupancyRate")
	return 0, nil
}

func (f *fakeAnalyticsRepo) GetRevenueTrend(context.Context, *uint, string, *int) ([]models.RevenueTrendPoint, error) {
	f.count("GetRevenueTrend")
	return nil, nil
}

func (f *fakeAnalyticsRepo) GetLotDistribution(context.Context, *uint) (*models.LotDistribution, error) {
	f.count("GetLotDistribution")
	return &models.LotDistribution{}, nil
}

func (f *fakeAnalyticsRepo) GetProjectPerformance(context.Context, models.AnalyticsFilters) ([]models.ProjectPerformance, error) {
	f.count("GetProjectPerformance")
	return nil, nil
}

func (f *fakeAnalyticsRepo) GetSellerPerformance(context.Context, models.AnalyticsFilters) ([]models.SellerPerformance, error) {
	f.count("GetSellerPerformance")
	return []models.SellerPerformance{{SellerID: 7, SellerName: "Ana Vendedor", TotalSales: 500000, ActiveContracts: 3}}, nil
}

func (f *fakeAnalyticsRepo) GetIncomeMixByType(context.Context, *uint, *time.Time, *time.Time) ([]models.IncomeMixRow, error) {
	f.count("GetIncomeMixByType")
	return f.mixRows, nil
}

func (f *fakeAnalyticsRepo) GetReservationsCount(context.Context, *uint, *time.Time, *time.Time) (int, error) {
	f.count("GetReservationsCount")
	return f.reservations, nil
}

func (f *fakeAnalyticsRepo) GetLotDistributionByProject(_ context.Context, projectID *uint) ([]models.ProjectLotDistribution, error) {
	f.count("GetLotDistributionByProject")
	f.distProjectRun++
	f.distProjectID = append(f.distProjectID, projectID)
	return f.distProjects, nil
}

type fakeProjectRepo struct {
	repository.ProjectRepository
}

func TestGetPreviousPeriod(t *testing.T) {
	octoberStart := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	octoberEnd := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)

	t.Run("explicit month", func(t *testing.T) {
		prevStart, prevEnd := getPreviousPeriod(&octoberStart, &octoberEnd)

		assert.Equal(t, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), *prevEnd)
		assert.Equal(t, time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC), *prevStart)
	})

	t.Run("only start", func(t *testing.T) {
		prevStart, prevEnd := getPreviousPeriod(&octoberStart, nil)

		assert.Equal(t, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), *prevEnd)
		assert.Equal(t, time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC), *prevStart)
	})

	t.Run("only end", func(t *testing.T) {
		prevStart, prevEnd := getPreviousPeriod(nil, &octoberEnd)

		assert.Equal(t, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), *prevEnd)
		assert.Equal(t, time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC), *prevStart)
	})

	t.Run("default 30 day windows", func(t *testing.T) {
		before := time.Now()
		prevStart, prevEnd := getPreviousPeriod(nil, nil)
		after := time.Now()

		require.NotNil(t, prevStart)
		require.NotNil(t, prevEnd)
		// The previous window ends about 31 days ago and covers the 30 days
		// before that.
		assert.WithinDuration(t, before.AddDate(0, 0, -31), *prevEnd, time.Minute)
		assert.WithinDuration(t, after.AddDate(0, 0, -31), *prevEnd, time.Minute)
		assert.Equal(t, 30*24*time.Hour, prevEnd.Sub(*prevStart))
	})
}

func TestComputeOverviewIncomeMixAndReservations(t *testing.T) {
	repo := newFakeAnalyticsRepo()
	repo.revenue = 2500
	repo.mixRows = []models.IncomeMixRow{
		{PaymentType: models.PaymentTypeDownPayment, Amount: 500, Interest: 0},
		{PaymentType: models.PaymentTypeInstallment, Amount: 1500, Interest: 100},
		{PaymentType: models.PaymentTypeReservation, Amount: 300, Interest: 0},
		{PaymentType: models.PaymentTypeAdvance, Amount: 200, Interest: 20},
	}
	repo.reservations = 7
	service := NewAnalyticsService(repo, &fakeProjectRepo{}, nil, nil)

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	overview, err := service.GetOverview(context.Background(), models.AnalyticsFilters{StartDate: &start, EndDate: &end})

	require.NoError(t, err)
	assert.Equal(t, 7, overview.ReservationsCount)
	// Paid interest moves to its own bucket and is removed from the type that
	// carries it: installments 1500-100, other (300)+(200-20).
	assert.Equal(t, 500.0, overview.IncomeMix.DownPayment)
	assert.Equal(t, 1400.0, overview.IncomeMix.Installments)
	assert.Equal(t, 120.0, overview.IncomeMix.LateInterest)
	assert.Equal(t, 480.0, overview.IncomeMix.Other)
	// The mix reconciles with the headline total: same rows, same window.
	assert.InDelta(t, overview.TotalRevenue,
		overview.IncomeMix.DownPayment+overview.IncomeMix.Installments+overview.IncomeMix.LateInterest+overview.IncomeMix.Other,
		0.001)
	assert.Equal(t, 2500.0, overview.TotalRevenue)

	// The window and project scope reach the aggregate queries.
	assert.Equal(t, 1, repo.calls["GetIncomeMixByType"])
	assert.Equal(t, 1, repo.calls["GetReservationsCount"])
}

func TestComputeOverviewEmptyWindowYieldsZeros(t *testing.T) {
	repo := newFakeAnalyticsRepo()
	service := NewAnalyticsService(repo, &fakeProjectRepo{}, nil, nil)

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	overview, err := service.GetOverview(context.Background(), models.AnalyticsFilters{StartDate: &start, EndDate: &end})

	require.NoError(t, err)
	assert.Zero(t, overview.ReservationsCount)
	assert.Equal(t, models.IncomeMix{}, overview.IncomeMix)
}

func TestGetDistributionCarriesProjectRowsAndRespectsFilter(t *testing.T) {
	repo := newFakeAnalyticsRepo()
	repo.distProjects = []models.ProjectLotDistribution{
		{ProjectID: 4, ProjectName: "Altos", Available: 2, Reserved: 1, Financed: 3, FullyPaid: 1, Total: 7},
	}
	service := NewAnalyticsService(repo, &fakeProjectRepo{}, nil, nil)

	projectID := uint(4)
	dist, err := service.GetDistribution(context.Background(), &projectID)

	require.NoError(t, err)
	require.Len(t, dist.Projects, 1)
	assert.Equal(t, uint(4), dist.Projects[0].ProjectID)
	assert.Equal(t, "Altos", dist.Projects[0].ProjectName)
	assert.Equal(t, 7, dist.Projects[0].Total)

	// The project filter is forwarded, so a scoped request yields exactly that
	// project's entry.
	require.Len(t, repo.distProjectID, 1)
	require.NotNil(t, repo.distProjectID[0])
	assert.Equal(t, projectID, *repo.distProjectID[0])
}

func TestIncomeMixFromRowsSumsExactlyToTotal(t *testing.T) {
	rows := []models.IncomeMixRow{
		{PaymentType: models.PaymentTypeDownPayment, Amount: 1000.55, Interest: 0.05},
		{PaymentType: models.PaymentTypeInstallment, Amount: 2000.10, Interest: 100.10},
		{PaymentType: models.PaymentTypeFull, Amount: 3000.00, Interest: 0},
		{PaymentType: "unknown_type", Amount: 40.00, Interest: 5.00},
	}

	mix := incomeMixFromRows(rows)

	assert.InDelta(t, 1000.50, mix.DownPayment, 1e-9)
	assert.InDelta(t, 1900.00, mix.Installments, 1e-9)
	assert.InDelta(t, 105.15, mix.LateInterest, 1e-9)
	assert.InDelta(t, 3035.00, mix.Other, 1e-9)
	// Every collected cent lands in exactly one bucket, so the four values sum
	// to the collected total (1000.55+2000.10+3000+40).
	assert.InDelta(t, 6040.65, mix.DownPayment+mix.Installments+mix.LateInterest+mix.Other, 1e-9)

	assert.Equal(t, models.IncomeMix{}, incomeMixFromRows(nil))
}

func TestGetSellerPerformanceCacheKeyedPerProject(t *testing.T) {
	repo := newFakeAnalyticsRepo()
	service := NewAnalyticsService(repo, &fakeProjectRepo{}, nil, nil)

	projectID := uint(5)
	sellers, err := service.GetSellerPerformance(context.Background(), models.AnalyticsFilters{ProjectID: &projectID})

	require.NoError(t, err)
	require.Len(t, sellers, 1)

	// Reads and writes use the project dimension: a project-scoped request
	// never hits another project's cache entry.
	require.Len(t, repo.getCaches, 1)
	assert.Equal(t, "analytics_sellers_project_5", repo.getCaches[0].key)
	assert.True(t, repo.getCaches[0].hasProject)
	assert.Equal(t, uint(5), repo.getCaches[0].projectID)

	require.Len(t, repo.setCaches, 1)
	assert.Equal(t, "analytics_sellers_project_5", repo.setCaches[0].key)
	assert.True(t, repo.setCaches[0].hasProject)
	assert.Equal(t, uint(5), repo.setCaches[0].projectID)
}

func TestGetSellerPerformanceBypassesCacheWithDateFilter(t *testing.T) {
	repo := newFakeAnalyticsRepo()
	service := NewAnalyticsService(repo, &fakeProjectRepo{}, nil, nil)

	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	_, err := service.GetSellerPerformance(context.Background(), models.AnalyticsFilters{StartDate: &start})

	require.NoError(t, err)
	assert.Zero(t, repo.calls["GetCache"], "date filters must bypass the cache")
	assert.Zero(t, repo.calls["SetCache"], "date filters must not write the cache")
	assert.Equal(t, 1, repo.calls["GetSellerPerformance"])
}
