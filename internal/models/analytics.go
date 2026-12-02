package models

import (
	"encoding/json"
	"time"
)

type AnalyticsFilters struct {
	ProjectID        *uint
	StartDate        *time.Time
	EndDate          *time.Time
	RevenueTimeframe string
	Year             *int
}

// HasDateFilter returns true when any date or year filter is set (e.g. from the analytics page).
// When true, cache is bypassed so filtered results are always fresh. Dashboard/seller calls
// without these params continue to use cache.
func (f AnalyticsFilters) HasDateFilter() bool {
	return f.StartDate != nil || f.EndDate != nil || f.Year != nil
}

// AnalyticsCache represents a cached analytics result
type AnalyticsCache struct {
	ID        uint            `gorm:"primaryKey" json:"id"`
	CacheKey  string          `gorm:"not null;index:idx_analytics_cache_key_project" json:"cache_key"`
	ProjectID *uint           `gorm:"index:idx_analytics_cache_key_project" json:"project_id"`
	Data      json.RawMessage `gorm:"type:jsonb;not null" json:"data"`
	ExpiresAt time.Time       `gorm:"not null;index" json:"expires_at"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// TableName specifies the table name for AnalyticsCache
func (AnalyticsCache) TableName() string {
	return "analytics_cache"
}

// AnalyticsOverview represents high-level statistics and trend data
type AnalyticsOverview struct {
	TotalRevenue              float64             `json:"total_revenue"`
	PreviousRevenue           float64             `json:"previous_revenue"`
	RevenueChangePercentage   float64             `json:"revenue_change_percentage"`
	ActiveContracts           int                 `json:"active_contracts"`
	PreviousContracts         int                 `json:"previous_contracts"`
	ContractsChangePercentage float64             `json:"contracts_change_percentage"`
	AveragePayment            float64             `json:"average_payment"`
	PreviousAveragePayment    float64             `json:"previous_average_payment"`
	PaymentChangePercentage   float64             `json:"payment_change_percentage"`
	OccupancyRate             float64             `json:"occupancy_rate"`
	PreviousOccupancyRate     float64             `json:"previous_occupancy_rate"`
	OccupancyChangePercentage float64             `json:"occupancy_change_percentage"`
	ReservationsCount         int                 `json:"reservations_count"`
	IncomeMix                 IncomeMix           `json:"income_mix"`
	CurrencySymbol            string              `json:"currency_symbol"`
	RevenueTrend              []RevenueTrendPoint `json:"revenue_trend"`
}

// IncomeMix splits the collected money of a window into four buckets whose
// total equals total_revenue. Late interest belongs to its own bucket and is
// removed from the payment type that carries it.
type IncomeMix struct {
	DownPayment  float64 `json:"down_payment"`
	Installments float64 `json:"installments"`
	LateInterest float64 `json:"late_interest"`
	Other        float64 `json:"other"`
}

// IncomeMixRow is one payment type aggregate of the collected money inside a
// window: the paid amount and the late interest included in it.
type IncomeMixRow struct {
	PaymentType string  `json:"payment_type"`
	Amount      float64 `json:"amount"`
	Interest    float64 `json:"interest"`
}

// RevenueTrendPoint represents a data point in the revenue chart
type RevenueTrendPoint struct {
	Label     string  `json:"label"`
	Real      float64 `json:"real"`
	Projected float64 `json:"projected"`
}

// LotDistribution represents availability statistics for lots
type LotDistribution struct {
	TotalLots           int                      `json:"total_lots"`
	Financed            int                      `json:"financed"`
	FullyPaid           int                      `json:"fully_paid"`
	Reserved            int                      `json:"reserved"`
	Available           int                      `json:"available"`
	FinancedPercentage  float64                  `json:"financed_percentage"`
	FullyPaidPercentage float64                  `json:"fully_paid_percentage"`
	ReservedPercentage  float64                  `json:"reserved_percentage"`
	AvailablePercentage float64                  `json:"available_percentage"`
	Projects            []ProjectLotDistribution `json:"projects"`
}

// ProjectLotDistribution is the per-project breakdown of a LotDistribution.
// Summing every entry of an unscoped distribution reconciles with the global
// counts because both read the same lots table without further filters.
type ProjectLotDistribution struct {
	ProjectID   uint   `json:"project_id"`
	ProjectName string `json:"project_name"`
	Available   int    `json:"available"`
	Reserved    int    `json:"reserved"`
	Financed    int    `json:"financed"`
	FullyPaid   int    `json:"fully_paid"`
	Total       int    `json:"total"`
}

// ProjectPerformance represents performance metrics for a project.
// GrowthPercentage compares the amount contracted by contracts approved inside
// the requested window (CurrentAmount) with the same window one year back
// (PreviousAmount). HasPreviousPeriod is false when the previous window has no
// contracted amount, so clients show a neutral state instead of a fabricated
// increase. The amounts let clients aggregate several projects with a true
// weighted average instead of averaging percentages.
type ProjectPerformance struct {
	ProjectID         string  `json:"project_id"`
	ProjectName       string  `json:"project_name"`
	GrowthPercentage  float64 `json:"growth_percentage"`
	CurrentAmount     float64 `json:"current_amount"`
	PreviousAmount    float64 `json:"previous_amount"`
	HasPreviousPeriod bool    `json:"has_previous_period"`
}

// SellerPerformance represents performance metrics for a seller
type SellerPerformance struct {
	SellerID        uint    `json:"seller_id"`
	SellerName      string  `json:"seller_name"`
	TotalSales      float64 `json:"total_sales"`
	ActiveContracts int     `json:"active_contracts"`
}
