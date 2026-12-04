package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

func previewDescription(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// FinancingPreviewHandler answers the unauthenticated plan preview used by the
// customer portals while the buyer tunes prima, reserve and term.
type FinancingPreviewHandler struct {
	schedule *services.PaymentScheduleService
}

// NewFinancingPreviewHandler creates the handler.
func NewFinancingPreviewHandler(schedule *services.PaymentScheduleService) *FinancingPreviewHandler {
	return &FinancingPreviewHandler{schedule: schedule}
}

// previewContract turns the query into the hypothetical contract the schedule
// generator needs. It is deliberately not persisted and never touches a lot.
func previewContract(c *gin.Context) (*models.Contract, error) {
	price, err := parsePreviewFloat(c, "price")
	if err != nil {
		return nil, err
	}
	if price <= 0 {
		return nil, errors.New("price debe ser mayor que 0")
	}
	reserve, err := parsePreviewFloat(c, "reserve")
	if err != nil {
		return nil, err
	}
	downPayment, err := parsePreviewFloat(c, "down_payment")
	if err != nil {
		return nil, err
	}
	term, err := strconv.Atoi(strings.TrimSpace(c.Query("payment_term")))
	if err != nil {
		return nil, errors.New("payment_term debe ser un número entero")
	}

	financingType := strings.ToLower(strings.TrimSpace(c.Query("financing_type")))
	if financingType == "" {
		financingType = models.FinancingTypeDirect
	}

	contract := &models.Contract{
		Amount:         &price,
		DownPayment:    &downPayment,
		ReserveAmount:  &reserve,
		PaymentTerm:    term,
		FinancingType:  financingType,
		MaxPaymentDate: previewDate(c),
	}
	if contract.MaxPaymentDate == nil &&
		(financingType == models.FinancingTypeBank || financingType == models.FinancingTypeCash) {
		return nil, errors.New("max_payment_date es obligatorio para bancario o contado")
	}
	return contract, nil
}

func parsePreviewFloat(c *gin.Context, key string) (float64, error) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, errors.New(key + " debe ser un número")
	}
	if value < 0 {
		return 0, errors.New(key + " no puede ser negativo")
	}
	return value, nil
}

func previewDate(c *gin.Context) *time.Time {
	raw := strings.TrimSpace(c.Query("max_payment_date"))
	if raw == "" {
		return nil
	}
	parsed, err := time.Parse(models.DateOnlyLayout, raw)
	if err != nil {
		return nil
	}
	return &parsed
}

// @Summary Preview a financing plan
// @Description Payment schedule a plan would generate, computed by the same code that builds the real schedule (no auth). Rejects plans the pricing policy would refuse, with the same error codes as contract creation.
// @Tags Public Catalog
// @Produce json
// @Param price query number true "Lot price"
// @Param reserve query number false "Reservation amount credited to the down payment"
// @Param down_payment query number false "Total down payment, reservation included"
// @Param payment_term query int true "Number of monthly installments"
// @Param financing_type query string false "direct (default), bank or cash"
// @Param max_payment_date query string false "Balance due date for bank/cash plans (YYYY-MM-DD)"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Router /public/financing/preview [get]
func (h *FinancingPreviewHandler) Show(c *gin.Context) {
	contract, err := previewContract(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// The same rule the create endpoint applies, so a preview the portal shows
	// is always a plan the API would actually accept.
	if err := services.ValidateContractPricing(contract); err != nil {
		if writePricingError(c, err) {
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	preview, err := h.schedule.Preview(c.Request.Context(), contract)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	payments := make([]gin.H, 0, len(preview.Payments))
	for _, payment := range preview.Payments {
		payments = append(payments, gin.H{
			"payment_type": payment.PaymentType,
			"amount":       payment.Amount,
			"due_date":     payment.DueDate.Format(models.DateOnlyLayout),
			"description":  previewDescription(payment.Description),
		})
	}

	c.Header("Cache-Control", "public, max-age=60")
	c.JSON(http.StatusOK, gin.H{
		"payments": payments,
		"summary": gin.H{
			"payment_count":  preview.Summary.PaymentCount,
			"price":          preview.Summary.Price,
			"reserve":        preview.Summary.Reserve,
			"down_payment":   preview.Summary.DownPayment,
			"prima_balance":  preview.Summary.PrimaBalance,
			"financed":       preview.Summary.Financed,
			"monthly":        preview.Summary.Monthly,
			"term":           preview.Summary.Term,
			"due_day":        preview.Summary.DueDay,
			"financing_type": preview.Summary.FinancingType,
		},
	})
}
