package services

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
)

// PaymentScheduleService handles payment schedule generation
type PaymentScheduleService struct{}

// NewPaymentScheduleService creates a new payment schedule service
func NewPaymentScheduleService() *PaymentScheduleService {
	return &PaymentScheduleService{}
}

// GenerateSchedule creates payment schedule for an approved contract
func (s *PaymentScheduleService) GenerateSchedule(ctx context.Context, contract *models.Contract) ([]models.Payment, error) {
	if contract.Amount == nil || *contract.Amount <= 0 {
		return nil, fmt.Errorf("contract amount is required")
	}
	if contract.DownPayment == nil || *contract.DownPayment < 0 {
		return nil, fmt.Errorf("down payment is required")
	}
	if contract.ReserveAmount == nil || *contract.ReserveAmount < 0 {
		return nil, fmt.Errorf("reserve amount is required")
	}

	var payments []models.Payment
	// The schedule is expressed in the deployment's business calendar, not in
	// the process zone: a reservation made at 8 p.m. Honduras time must fall
	// on the same business day even when the server already runs in UTC.
	now := models.BusinessNow()
	policy := models.SettingsPolicySnapshot()
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))

	// Bank/Cash: schedule = 1) reservation, 2) prima balance (bank only),
	// 3) rest of the amount due by max_payment_date
	if ft == models.FinancingTypeBank || ft == models.FinancingTypeCash {
		if contract.MaxPaymentDate == nil {
			return nil, fmt.Errorf("max_payment_date is required for bank or cash financing")
		}
		dueMax := time.Date(contract.MaxPaymentDate.Year(), contract.MaxPaymentDate.Month(), contract.MaxPaymentDate.Day(), 0, 0, 0, 0, time.UTC)
		// 1. Reservation payment
		if *contract.ReserveAmount > 0 {
			reservationPayment := models.Payment{
				ContractID:  contract.ID,
				Amount:      *contract.ReserveAmount,
				DueDate:     now.AddDate(0, 0, policy.ReservationDueDays),
				Status:      models.PaymentStatusPending,
				PaymentType: models.PaymentTypeReservation,
				Description: stringPtr("Pago de Reserva"),
			}
			payments = append(payments, reservationPayment)
		}
		// 2. Cash contracts with a prima follow the same structure as bank: the
		// reserve is an advance on it, so only the difference is due at
		// signing. Legacy cash contracts without a prima charge the whole
		// amount minus the reserve in the balance payment.
		remainingAmount := *contract.Amount - *contract.ReserveAmount
		if *contract.DownPayment > 0 {
			primaBalance := *contract.DownPayment - *contract.ReserveAmount
			if primaBalance > 0 {
				downPayment := models.Payment{
					ContractID:  contract.ID,
					Amount:      primaBalance,
					DueDate:     now.AddDate(0, 0, policy.DownPaymentDueDaysWithReservation),
					Status:      models.PaymentStatusPending,
					PaymentType: models.PaymentTypeDownPayment,
					Description: stringPtr("Pago Inicial"),
				}
				payments = append(payments, downPayment)
			}
			remainingAmount = *contract.Amount - *contract.DownPayment
		}
		// 3. Rest of the amount due by max_payment_date
		if remainingAmount > 0 {
			balancePayment := models.Payment{
				ContractID:  contract.ID,
				Amount:      remainingAmount,
				DueDate:     dueMax,
				Status:      models.PaymentStatusPending,
				PaymentType: models.PaymentTypeFull,
				Description: stringPtr("Saldo restante"),
			}
			payments = append(payments, balancePayment)
		}
		return payments, nil
	}

	// 1. Reservation payment (if reserve amount > 0)
	if *contract.ReserveAmount > 0 {
		reservationPayment := models.Payment{
			ContractID:  contract.ID,
			Amount:      *contract.ReserveAmount,
			DueDate:     now.AddDate(0, 0, policy.ReservationDueDays),
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeReservation,
			Description: stringPtr("Pago de Reserva"),
		}
		payments = append(payments, reservationPayment)
	}

	// 2. Down payment (if the prima has a balance left after the reserve)
	// The reservation is an advance applied to the prima, so only the
	// difference is due at signing.
	downPaymentAmount := *contract.DownPayment - *contract.ReserveAmount
	if downPaymentAmount > 0 {
		// A reservation usually means the customer already paid part of the
		// down payment, so the remaining balance gets a wider window.
		downPaymentDays := policy.DownPaymentDueDays
		if *contract.ReserveAmount > 0 {
			downPaymentDays = policy.DownPaymentDueDaysWithReservation
		}
		downPayment := models.Payment{
			ContractID:  contract.ID,
			Amount:      downPaymentAmount,
			DueDate:     now.AddDate(0, 0, downPaymentDays),
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeDownPayment,
			Description: stringPtr("Pago Inicial"),
		}
		payments = append(payments, downPayment)
	}

	// 3. Calculate installments. The reserve already counts inside the prima,
	// so the financed base subtracts the prima only.
	remainingAmount := *contract.Amount - *contract.DownPayment

	if remainingAmount > 0 && contract.PaymentTerm > 0 {
		// Avoid cents in installments: Use Floor to get a round number for base installments
		baseInstallment := math.Floor(remainingAmount / float64(contract.PaymentTerm))

		// The first payment picks up the remainder/difference
		firstInstallmentAmount := remainingAmount - (baseInstallment * float64(contract.PaymentTerm-1))

		// Start installments 1 month after approval
		firstInstallmentDate := now.AddDate(0, 1, 0)

		for i := 0; i < contract.PaymentTerm; i++ {
			dueDate := firstInstallmentDate.AddDate(0, i, 0)

			// First payment gets the remainder, others get the base rounded amount
			amount := baseInstallment
			if i == 0 {
				amount = firstInstallmentAmount
			}

			installment := models.Payment{
				ContractID:  contract.ID,
				Amount:      amount,
				DueDate:     dueDate,
				Status:      models.PaymentStatusPending,
				PaymentType: models.PaymentTypeInstallment,
				Description: stringPtr(fmt.Sprintf("Cuota %d de %d", i+1, contract.PaymentTerm)),
			}
			payments = append(payments, installment)
		}
	} else if remainingAmount > 0 {
		// Full payment if no payment term specified
		fullPaymentDue := now.AddDate(0, 1, 0)
		fullPayment := models.Payment{
			ContractID:  contract.ID,
			Amount:      remainingAmount,
			DueDate:     fullPaymentDue,
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeFull,
			Description: stringPtr("Pago Total"),
		}
		payments = append(payments, fullPayment)
	}

	return payments, nil
}

// FinancingPreview is the schedule a plan would generate, without writing
// anything: the customer portals show it while the buyer tunes the plan, so it
// must be produced by the same code that generates the real schedule.
type FinancingPreview struct {
	Payments []models.Payment
	Summary  FinancingPreviewSummary
}

// FinancingPreviewSummary carries the figures the portals print next to the
// schedule rows.
type FinancingPreviewSummary struct {
	PaymentCount  int
	Price         float64
	Reserve       float64
	DownPayment   float64
	PrimaBalance  float64
	Financed      float64
	Monthly       float64
	Term          int
	DueDay        int
	FinancingType string
}

// Preview builds the schedule for a hypothetical plan. It reuses
// GenerateSchedule, so a preview can never drift from the schedule the approval
// would create.
func (s *PaymentScheduleService) Preview(ctx context.Context, contract *models.Contract) (*FinancingPreview, error) {
	payments, err := s.GenerateSchedule(ctx, contract)
	if err != nil {
		return nil, err
	}

	price := *contract.Amount
	reserve := *contract.ReserveAmount
	downPayment := *contract.DownPayment
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))

	summary := FinancingPreviewSummary{
		PaymentCount:  len(payments),
		Price:         price,
		Reserve:       reserve,
		DownPayment:   downPayment,
		FinancingType: ft,
		Term:          contract.PaymentTerm,
	}
	switch ft {
	case models.FinancingTypeBank:
		// A bank contract with a prima amortizes the rest through the bank's
		// single disbursement; without one (legacy contracts) the reserve is
		// the only advance and the balance covers the rest.
		if downPayment > 0 {
			summary.Financed = price - downPayment
			summary.PrimaBalance = downPayment - reserve
			if summary.PrimaBalance < 0 {
				summary.PrimaBalance = 0
			}
		} else {
			summary.Financed = price - reserve
		}
	case models.FinancingTypeCash:
		// Cash mirrors the bank plan once it declares a prima; legacy cash
		// contracts keep the reserve-only breakdown.
		if downPayment > 0 {
			summary.Financed = price - downPayment
			summary.PrimaBalance = downPayment - reserve
			if summary.PrimaBalance < 0 {
				summary.PrimaBalance = 0
			}
		} else {
			summary.Financed = price - reserve
		}
	default:
		summary.Financed = price - downPayment
		summary.PrimaBalance = downPayment - reserve
		if summary.PrimaBalance < 0 {
			summary.PrimaBalance = 0
		}
	}

	// The base installment is the recurring one: the schedule puts the
	// remainder on the first row, so the last row carries the base amount.
	for i := len(payments) - 1; i >= 0; i-- {
		if payments[i].PaymentType == models.PaymentTypeInstallment {
			summary.Monthly = payments[i].Amount
			summary.DueDay = payments[i].DueDate.Day()
			break
		}
	}

	return &FinancingPreview{Payments: payments, Summary: summary}, nil
}

// stringPtr returns a pointer to a string
func stringPtr(s string) *string {
	return &s
}

// ProvisionalBankDate returns the date a bank contract without a confirmed
// bank payment date uses for its balance payment: the configured bank window
// in months (default 4), never earlier than the prima-balance window, so the
// schedule stays concrete while the bank confirms.
func ProvisionalBankDate(now time.Time) time.Time {
	policy := models.SettingsPolicySnapshot()
	months := policy.BankPaymentDueMonths
	if months <= 0 {
		// Legacy policy snapshots: the day-based window was 90/120 days.
		months = models.DefaultBankPaymentDueMonths
	}
	primaWindow := now.AddDate(0, 0, policy.DownPaymentDueDaysWithReservation)
	provisional := addMonthsClamped(now, months)
	if provisional.Before(primaWindow) {
		return primaWindow
	}
	return provisional
}

// addMonthsClamped adds calendar months while keeping the day inside the
// target month (Jan 31 + 1 month = Feb 28), matching the portals' date math.
func addMonthsClamped(t time.Time, months int) time.Time {
	year, month, day := t.Date()
	target := time.Date(year, month+time.Month(months), 1, 0, 0, 0, 0, t.Location())
	lastDay := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(target.Year(), target.Month(), day, 0, 0, 0, 0, t.Location())
}

// ResolveBankPaymentDate fills a bank contract's missing payment date with the
// provisional policy date and reports whether the contract changed, so the
// caller can persist it. It is a no-op for cash contracts (the date is
// required at creation) and for bank contracts that already carry a date.
func ResolveBankPaymentDate(contract *models.Contract, now time.Time) bool {
	if contract == nil || contract.MaxPaymentDate != nil {
		return false
	}
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft != models.FinancingTypeBank {
		return false
	}
	provisional := ProvisionalBankDate(now)
	contract.MaxPaymentDate = &provisional
	return true
}
