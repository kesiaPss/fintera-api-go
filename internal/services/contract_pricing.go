package services

import (
	"fmt"
	"math"
	"strings"

	"github.com/sjperalta/fintera-api/internal/models"
)

// Pricing error codes returned to the API when a contract violates the
// reservation-pricing policy.
const (
	PricingErrDownPaymentBelowMinimum       = "DOWN_PAYMENT_BELOW_MINIMUM"
	PricingErrDownPaymentAboveMaximum       = "DOWN_PAYMENT_ABOVE_MAXIMUM"
	PricingErrReserveBelowMinPercent        = "RESERVE_BELOW_MINIMUM_PERCENT"
	PricingErrReserveAboveDownPayment       = "RESERVE_ABOVE_DOWN_PAYMENT"
	PricingErrPaymentTermOutOfRange         = "PAYMENT_TERM_OUT_OF_RANGE"
	PricingErrDownPaymentPercentFixedByBank = "DOWN_PAYMENT_PERCENT_FIXED_BY_BANK"
)

// moneyTolerance absorbs float noise when comparing currency amounts that are
// stored with two decimals.
const moneyTolerance = 0.005

// BankPrima is the fixed prima a registry bank requires: the price times its
// reference percentage, rounded to cents.
func BankPrima(amount, percent float64) float64 {
	return roundCents(amount * percent / 100)
}

// ApplyDirectMarkup prices direct financing: the list price plus the project
// markup, rounded to the nearest 1,000. A 0% markup keeps the exact list price
// so projects created before the policy never change price.
func ApplyDirectMarkup(listPrice, percent float64) float64 {
	if percent == 0 {
		return listPrice
	}
	return roundToNearest(listPrice*(1+percent/100), 1000)
}

// roundToNearest rounds a value to the given step (for example 1,000 or 100).
func roundToNearest(value, step float64) float64 {
	if step <= 0 {
		return value
	}
	return math.Round(value/step) * step
}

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
// it, and the term inside the configured month range. Bank contracts that
// declare a prima follow the same rule; legacy bank contracts without a prima
// and cash contracts keep the checks the handlers already run, with the cash
// reserve bounded by the prima the policy derives from the price. The
// payment-term range is enforced for explicit direct contracts always and
// for any other modality that declares a term.
func ValidateContractPricing(contract *models.Contract) error {
	if contract == nil {
		return nil
	}
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft == models.FinancingTypeBank {
		if contract.BankID != nil && contract.BankReferencePercent != nil {
			prima := floatValue(contract.DownPayment)
			amount := floatValue(contract.Amount)
			if amount > 0 {
				expected := BankPrima(amount, *contract.BankReferencePercent)
				if math.Abs(prima-expected) > moneyTolerance {
					return pricingError(
						PricingErrDownPaymentPercentFixedByBank,
						fmt.Sprintf("la prima del banco está fijada en %.2f%% del precio", *contract.BankReferencePercent),
						map[string]any{
							"bank_reference_percent": *contract.BankReferencePercent,
							"down_payment":           expected,
						},
					)
				}
			}
			policy := models.SettingsPolicySnapshot()
			_, _, reservePercent, ok := pricingPolicy(policy)
			if !ok {
				return nil
			}
			if reserve := floatValue(contract.ReserveAmount); reserve > 0 {
				if err := checkReserveAgainstPrima(reserve, prima, reservePercent); err != nil {
					return err
				}
			}
			return nil
		}
		if contract.DownPayment == nil || *contract.DownPayment <= 0 {
			// Legacy bank contract: no prima to amortize, nothing to check here.
			return nil
		}
		policy := models.SettingsPolicySnapshot()
		minPercent, maxPercent, reservePercent, ok := pricingPolicy(policy)
		if !ok {
			return nil
		}
		prima := *contract.DownPayment
		if amount := floatValue(contract.Amount); amount > 0 {
			if err := checkPrimaWindow(prima, amount, minPercent, maxPercent); err != nil {
				return err
			}
		}
		if reserve := floatValue(contract.ReserveAmount); reserve > 0 {
			if err := checkReserveAgainstPrima(reserve, prima, reservePercent); err != nil {
				return err
			}
		}
		return nil
	}
	if ft == models.FinancingTypeCash {
		// Cash mirrors the bank plan once it declares a prima: the same prima
		// window and reserve share apply. Legacy cash contracts without a
		// prima keep the reserve bounded by the one the policy derives.
		if contract.DownPayment != nil && *contract.DownPayment > 0 {
			policy := models.SettingsPolicySnapshot()
			minPercent, maxPercent, reservePercent, ok := pricingPolicy(policy)
			if !ok {
				return nil
			}
			prima := *contract.DownPayment
			if amount := floatValue(contract.Amount); amount > 0 {
				if err := checkPrimaWindow(prima, amount, minPercent, maxPercent); err != nil {
					return err
				}
			}
			if reserve := floatValue(contract.ReserveAmount); reserve > 0 {
				if err := checkReserveAgainstPrima(reserve, prima, reservePercent); err != nil {
					return err
				}
			}
			return nil
		}
		// Without a declared prima, the reserve is derived from the one the
		// policy would charge: at least the configured share of it and never
		// above it.
		amount := floatValue(contract.Amount)
		if amount <= 0 {
			return nil
		}
		policy := models.SettingsPolicySnapshot()
		minPercent, _, reservePercent, ok := pricingPolicy(policy)
		if !ok {
			return nil
		}
		policyPrima := amount * minPercent / 100
		if policyPrima <= 0 {
			return nil
		}
		reserve := floatValue(contract.ReserveAmount)
		if reserve <= 0 {
			return nil
		}
		if err := checkReserveAgainstPrima(reserve, policyPrima, reservePercent); err != nil {
			return err
		}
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
	amount := floatValue(contract.Amount)

	if amount > 0 && contract.DownPayment != nil {
		prima := *contract.DownPayment
		if err := checkPrimaWindow(prima, amount, minPercent, maxPercent); err != nil {
			return err
		}
	}

	reserve := floatValue(contract.ReserveAmount)
	if reserve > 0 && contract.DownPayment != nil {
		if err := checkReserveAgainstPrima(reserve, *contract.DownPayment, reservePercent); err != nil {
			return err
		}
	}

	if ft == models.FinancingTypeDirect || contract.PaymentTerm > 0 {
		termMin, termMax := policy.PaymentTermMin, policy.PaymentTermMax
		if termMin < 1 {
			termMin = models.DefaultPaymentTermMin
		}
		if termMax < termMin {
			termMax = models.DefaultPaymentTermMax
		}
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

// pricingPolicy resolves the configured percentages, falling back to the
// defaults and reporting false when they cannot form a usable window.
func pricingPolicy(policy models.SettingsPolicy) (minPercent, maxPercent, reservePercent float64, ok bool) {
	minPercent = policy.DownPaymentMinPercent
	if minPercent <= 0 || minPercent > models.MaxSettingsPercent {
		minPercent = models.DefaultDownPaymentMinPercent
	}
	maxPercent = policy.DownPaymentMaxPercent
	if maxPercent <= 0 || maxPercent > models.MaxSettingsPercent || maxPercent <= minPercent {
		maxPercent = models.DefaultDownPaymentMaxPercent
	}
	reservePercent = policy.ReservationMinPercent
	if reservePercent <= 0 || reservePercent > models.MaxSettingsPercent {
		reservePercent = models.DefaultReservationMinPercent
	}
	return minPercent, maxPercent, reservePercent, true
}

// checkPrimaWindow keeps the prima inside its percent window of the price.
func checkPrimaWindow(prima, amount, minPercent, maxPercent float64) error {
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
	return nil
}

// checkReserveAgainstPrima keeps the reserve between the configured share of
// the prima and the prima itself, of which it is an advance.
func checkReserveAgainstPrima(reserve, prima, reservePercent float64) error {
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
	return nil
}
