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
		// Regular installments are rounded to the nearest 100; the last row
		// absorbs the remainder. Tiny plans whose rounded base would erase the
		// plan fall back to the exact division.
		baseInstallment := installmentBase(remainingAmount, contract.PaymentTerm)
		lastInstallmentAmount := roundCents(remainingAmount - baseInstallment*float64(contract.PaymentTerm-1))

		// Start installments 1 month after approval
		firstInstallmentDate := now.AddDate(0, 1, 0)

		for i := 0; i < contract.PaymentTerm; i++ {
			dueDate := firstInstallmentDate.AddDate(0, i, 0)

			amount := baseInstallment
			if i == contract.PaymentTerm-1 {
				amount = lastInstallmentAmount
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
	PaymentCount int
	// ListPrice is the lot price before a direct markup; Price is the priced
	// amount the plan amortizes.
	ListPrice     float64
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
		ListPrice:     price,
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

	// The base installment is the recurring one: the last row absorbs the
	// remainder, so the first installment carries the regular amount.
	for i := 0; i < len(payments); i++ {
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

// roundCents keeps money at two decimals so a regenerated plan sums exactly to
// the financed amount instead of drifting by float noise.
func roundCents(value float64) float64 {
	return math.Round(value*100) / 100
}

// installmentBase is the recurring installment: the financed amount over the
// term rounded to the nearest 100. When that base would be zero or would leave
// a negative last row, the exact division is used so tiny plans still generate.
func installmentBase(financed float64, term int) float64 {
	if term <= 0 {
		return 0
	}
	base := roundToNearest(financed/float64(term), 100)
	if base <= 0 || base*float64(term-1) >= financed {
		return roundCents(financed / float64(term))
	}
	return base
}

// RebuildUnpaidOptions carries how much of the plan is already settled.
type RebuildUnpaidOptions struct {
	// PaidInstallments / PaidInstallmentsAmount describe the installments that
	// are already paid; the regenerated ones amortize the remainder.
	PaidInstallments       int
	PaidInstallmentsAmount float64
	// SkipPrimaBalance avoids reissuing a prima row that was already paid.
	SkipPrimaBalance bool
	// BankRemaining overrides the balance payment for bank/cash contracts after
	// subtracting what was already paid.
	BankRemaining *float64
}

// RebuildUnpaid reissues the unpaid part of a plan after a negotiated change.
// The caller keeps the paid rows and the reservation row; they never appear
// here. anchor is the first unpaid due date the old plan had; a zero anchor
// falls back to the policy window from the business calendar. Direct
// installments amortize the remaining financed amount over the remaining term
// and start one month after the anchor, with the last one absorbing the cents
// remainder; bank and cash keep their single balance payment.
func (s *PaymentScheduleService) RebuildUnpaid(contract *models.Contract, anchor time.Time, opts RebuildUnpaidOptions) ([]models.Payment, error) {
	if contract == nil || contract.Amount == nil || contract.DownPayment == nil || contract.ReserveAmount == nil {
		return nil, fmt.Errorf("contract amounts are required")
	}
	policy := models.SettingsPolicySnapshot()
	now := models.BusinessNow()
	if anchor.IsZero() {
		days := policy.DownPaymentDueDays
		if *contract.ReserveAmount > 0 {
			days = policy.DownPaymentDueDaysWithReservation
		}
		anchor = now.AddDate(0, 0, days)
	}

	var payments []models.Payment
	primaBalance := *contract.DownPayment - *contract.ReserveAmount
	if !opts.SkipPrimaBalance && primaBalance > 0 {
		payments = append(payments, models.Payment{
			ContractID:  contract.ID,
			Amount:      primaBalance,
			DueDate:     anchor,
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeDownPayment,
			Description: stringPtr("Pago Inicial"),
		})
	}

	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft == models.FinancingTypeBank || ft == models.FinancingTypeCash {
		remaining := *contract.Amount - *contract.ReserveAmount
		if *contract.DownPayment > 0 {
			remaining = *contract.Amount - *contract.DownPayment
		}
		if opts.BankRemaining != nil {
			remaining = *opts.BankRemaining
		}
		dueMax := now.AddDate(0, policy.CashPaymentDueMonths, 0)
		if ft == models.FinancingTypeBank {
			dueMax = ProvisionalBankDate(now)
		}
		if contract.MaxPaymentDate != nil {
			dueMax = time.Date(contract.MaxPaymentDate.Year(), contract.MaxPaymentDate.Month(), contract.MaxPaymentDate.Day(), 0, 0, 0, 0, time.UTC)
		}
		if remaining > 0 {
			payments = append(payments, models.Payment{
				ContractID:  contract.ID,
				Amount:      roundCents(remaining),
				DueDate:     dueMax,
				Status:      models.PaymentStatusPending,
				PaymentType: models.PaymentTypeFull,
				Description: stringPtr("Saldo restante"),
			})
		}
		return payments, nil
	}

	financed := *contract.Amount - *contract.DownPayment - opts.PaidInstallmentsAmount
	term := contract.PaymentTerm - opts.PaidInstallments
	if financed > 0 && term > 0 {
		base := installmentBase(financed, term)
		for i := 0; i < term; i++ {
			amount := base
			if i == term-1 {
				amount = roundCents(financed - base*float64(term-1))
			}
			payments = append(payments, models.Payment{
				ContractID:  contract.ID,
				Amount:      amount,
				DueDate:     anchor.AddDate(0, i+1, 0),
				Status:      models.PaymentStatusPending,
				PaymentType: models.PaymentTypeInstallment,
				Description: stringPtr(fmt.Sprintf("Cuota %d de %d", opts.PaidInstallments+i+1, contract.PaymentTerm)),
			})
		}
	} else if financed > 0 {
		return nil, fmt.Errorf("el plazo debe ser mayor que las cuotas ya pagadas")
	}
	return payments, nil
}
