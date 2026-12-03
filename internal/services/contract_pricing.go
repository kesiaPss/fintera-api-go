package services

import (
	"fmt"
	"strings"

	"github.com/sjperalta/fintera-api/internal/models"
)

// Pricing error codes returned to the API when a contract violates the
// reservation-pricing policy.
const (
	PricingErrDownPaymentBelowMinimum = "DOWN_PAYMENT_BELOW_MINIMUM"
	PricingErrDownPaymentAboveMaximum = "DOWN_PAYMENT_ABOVE_MAXIMUM"
	PricingErrReserveBelowMinPercent  = "RESERVE_BELOW_MINIMUM_PERCENT"
	PricingErrReserveAboveDownPayment = "RESERVE_ABOVE_DOWN_PAYMENT"
	PricingErrPaymentTermOutOfRange   = "PAYMENT_TERM_OUT_OF_RANGE"
)

// moneyTolerance absorbs float noise when comparing currency amounts that are
// stored with two decimals.
const moneyTolerance = 0.005

// PricingError is a typed validation failure with the stable API code and the
// extra JSON fields the client needs to explain it.
type PricingError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *PricingError) Error() string { return e.Message }

func pricingError(code, message string, details map[string]any) *PricingError {
	return &PricingError{Code: code, Message: message, Details: details}
}

// ValidateContractPricing enforces the configured reservation-pricing policy
// on a contract. A reservation is an advance applied to the down payment, so
// for direct financing the prima must sit inside its percent window of the
// price, the reserve inside its percent window of the prima and never above
// it, and the term inside the configured month range. Bank and cash contracts
// carry no prima, so they keep only the checks the handlers already run.
// The payment-term range is enforced for explicit direct contracts always and
// for any other modality that declares a term.
func ValidateContractPricing(contract *models.Contract) error {
	if contract == nil {
		return nil
	}
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft == models.FinancingTypeBank || ft == models.FinancingTypeCash {
		return nil
	}

	policy := models.SettingsPolicySnapshot()
	minPercent := policy.DownPaymentMinPercent
	if minPercent <= 0 || minPercent > models.MaxSettingsPercent {
		minPercent = models.DefaultDownPaymentMinPercent
	}
	maxPercent := policy.DownPaymentMaxPercent
	if maxPercent <= 0 || maxPercent > models.MaxSettingsPercent || maxPercent <= minPercent {
		maxPercent = models.DefaultDownPaymentMaxPercent
	}
	reservePercent := policy.ReservationMinPercent
	if reservePercent <= 0 || reservePercent > models.MaxSettingsPercent {
		reservePercent = models.DefaultReservationMinPercent
	}
	termMin, termMax := policy.PaymentTermMin, policy.PaymentTermMax
	if termMin < 1 {
		termMin = models.DefaultPaymentTermMin
	}
	if termMax < termMin {
		termMax = models.DefaultPaymentTermMax
	}
	amount := floatValue(contract.Amount)

	if amount > 0 && contract.DownPayment != nil {
		prima := *contract.DownPayment
		minPrima := amount * minPercent / 100
		maxPrima := amount * maxPercent / 100
		if prima < minPrima-moneyTolerance {
			return pricingError(
				PricingErrDownPaymentBelowMinimum,
				fmt.Sprintf("la prima mínima es %.0f%% del precio del lote (%s)", minPercent, FormatPolicyAmount(minPrima)),
				map[string]any{"min_percent": minPercent, "min_amount": minPrima},
			)
		}
		if prima > maxPrima+moneyTolerance {
			return pricingError(
				PricingErrDownPaymentAboveMaximum,
				fmt.Sprintf("la prima máxima es %.0f%% del precio del lote (%s)", maxPercent, FormatPolicyAmount(maxPrima)),
				map[string]any{"max_percent": maxPercent, "max_amount": maxPrima},
			)
		}
	}

	reserve := floatValue(contract.ReserveAmount)
	if reserve > 0 && contract.DownPayment != nil {
		prima := *contract.DownPayment
		if reserve > prima+moneyTolerance {
			return pricingError(
				PricingErrReserveAboveDownPayment,
				"la reserva no puede superar la prima, de la que es un abono",
				map[string]any{"down_payment": prima},
			)
		}
		if prima > 0 {
			minReserve := prima * reservePercent / 100
			if reserve < minReserve-moneyTolerance {
				return pricingError(
					PricingErrReserveBelowMinPercent,
					fmt.Sprintf("la reserva debe ser al menos %.0f%% de la prima (%s)", reservePercent, FormatPolicyAmount(minReserve)),
					map[string]any{"min_percent": reservePercent, "min_amount": minReserve},
				)
			}
		}
	}

	if ft == models.FinancingTypeDirect || contract.PaymentTerm > 0 {
		if contract.PaymentTerm < termMin || contract.PaymentTerm > termMax {
			return pricingError(
				PricingErrPaymentTermOutOfRange,
				fmt.Sprintf("el plazo debe estar entre %d y %d meses", termMin, termMax),
				map[string]any{"payment_term_min": termMin, "payment_term_max": termMax},
			)
		}
	}

	return nil
}
