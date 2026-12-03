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

	// Bank/Cash: schedule = 1) reservation, 2) rest of amount due by max_payment_date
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
		// 2. Rest of amount due by max_payment_date
		remainingAmount := *contract.Amount - *contract.ReserveAmount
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

// stringPtr returns a pointer to a string
func stringPtr(s string) *string {
	return &s
}
