package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

// previewProjectLookup resolves the project whose direct markup applies.
type previewProjectLookup interface {
	FindByID(ctx context.Context, id uint) (*models.Project, error)
	FindByGUID(ctx context.Context, guid string) (*models.Project, error)
}

// previewBankLookup resolves the active registry bank of a bank plan.
type previewBankLookup interface {
	ResolveActive(ctx context.Context, id uint) (*models.Bank, error)
}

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
	projects previewProjectLookup
	banks    previewBankLookup
}

// NewFinancingPreviewHandler creates the handler.
func NewFinancingPreviewHandler(schedule *services.PaymentScheduleService) *FinancingPreviewHandler {
	return &FinancingPreviewHandler{schedule: schedule}
}

// SetServices wires the project and bank lookups used to apply the project
// markup and the bank's fixed prima. Kept as a setter to preserve the
// constructor used by focused tests.
func (h *FinancingPreviewHandler) SetServices(projects previewProjectLookup, banks previewBankLookup) {
	h.projects = projects
	h.banks = banks
}

// previewContract turns the query into the hypothetical contract the schedule
// generator needs. It is deliberately not persisted and never touches a lot.
// `price` is the list price: the project markup and the bank prima are applied
// server-side, so a client that computes its own markup must not send
// project_id.
func (h *FinancingPreviewHandler) previewContract(c *gin.Context) (*models.Contract, error) {
	listPrice, err := parsePreviewFloat(c, "price")
	if err != nil {
		return nil, err
	}
	if listPrice <= 0 {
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

	amount := listPrice
	if financingType == models.FinancingTypeDirect {
		project, err := h.resolvePreviewProject(c)
		if err != nil {
			return nil, err
		}
		if project != nil {
			amount = services.ApplyDirectMarkup(listPrice, project.DirectFinancingMarkupPercent)
		}
	}

	contract := &models.Contract{
		Amount:         &amount,
		DownPayment:    &downPayment,
		ReserveAmount:  &reserve,
		PaymentTerm:    term,
		FinancingType:  financingType,
		MaxPaymentDate: previewDate(c),
	}

	if financingType == models.FinancingTypeBank {
		bankID, err := parsePreviewID(c, "bank_id")
		if err != nil {
			return nil, err
		}
		if bankID != 0 {
			if h.banks == nil {
				return nil, errors.New("bank_id no está disponible")
			}
			bank, err := h.banks.ResolveActive(c.Request.Context(), bankID)
			if err != nil {
				return nil, err
			}
			reference := bank.ReferenceDownPaymentPercent
			prima := services.BankPrima(amount, reference)
			contract.BankID = &bank.ID
			contract.BankReferencePercent = &reference
			contract.BankName = &bank.Name
			contract.DownPayment = &prima
		}
	}

	if contract.MaxPaymentDate == nil &&
		(financingType == models.FinancingTypeBank || financingType == models.FinancingTypeCash) {
		return nil, errors.New("max_payment_date es obligatorio para bancario o contado")
	}
	return contract, nil
}

// resolvePreviewProject resolves the optional project_id, which may be either
// the numeric project id or the project GUID used by the public payload.
func (h *FinancingPreviewHandler) resolvePreviewProject(c *gin.Context) (*models.Project, error) {
	raw := strings.TrimSpace(c.Query("project_id"))
	if raw == "" {
		return nil, nil
	}
	if h.projects == nil {
		return nil, errors.New("project_id no está disponible")
	}
	if id, err := strconv.ParseUint(raw, 10, 32); err == nil {
		if project, findErr := h.projects.FindByID(c.Request.Context(), uint(id)); findErr == nil {
			return project, nil
		}
	}
	project, err := h.projects.FindByGUID(c.Request.Context(), raw)
	if err != nil {
		return nil, errors.New("proyecto no encontrado")
	}
	return project, nil
}

// parsePreviewID reads a positive integer query parameter (0 when absent).
func parsePreviewID(c *gin.Context, key string) (uint, error) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, errors.New(key + " debe ser un identificador válido")
	}
	return uint(parsed), nil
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
// @Param price query number true "Lot list price (the server applies the project markup)"
// @Param reserve query number false "Reservation amount credited to the down payment"
// @Param down_payment query number false "Total down payment, reservation included (bank_id overrides it)"
// @Param payment_term query int true "Number of monthly installments"
// @Param financing_type query string false "direct (default), bank or cash"
// @Param project_id query string false "Project numeric id or GUID whose direct markup is applied (direct plans only)"
// @Param bank_id query int false "Registry bank whose reference percentage fixes the prima (bank plans only)"
// @Param max_payment_date query string false "Balance due date for bank/cash plans (YYYY-MM-DD)"
// @Success 200 {object} financingPreviewResponse
// @Failure 400 {object} map[string]interface{}
// @Router /public/financing/preview [get]
func (h *FinancingPreviewHandler) Show(c *gin.Context) {
	contract, err := h.previewContract(c)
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
	if listPrice, listErr := parsePreviewFloat(c, "price"); listErr == nil {
		preview.Summary.ListPrice = listPrice
	}

	payments := make([]financingPreviewPayment, 0, len(preview.Payments))
	for _, payment := range preview.Payments {
		payments = append(payments, financingPreviewPayment{
			PaymentType: payment.PaymentType,
			Amount:      payment.Amount,
			DueDate:     payment.DueDate.Format(models.DateOnlyLayout),
			Description: previewDescription(payment.Description),
		})
	}

	c.Header("Cache-Control", "public, max-age=60")
	c.JSON(http.StatusOK, financingPreviewResponse{
		Payments: payments,
		Summary: financingPreviewSummary{
			PaymentCount:  preview.Summary.PaymentCount,
			ListPrice:     preview.Summary.ListPrice,
			Price:         preview.Summary.Price,
			Reserve:       preview.Summary.Reserve,
			DownPayment:   preview.Summary.DownPayment,
			PrimaBalance:  preview.Summary.PrimaBalance,
			Financed:      preview.Summary.Financed,
			Monthly:       preview.Summary.Monthly,
			Term:          preview.Summary.Term,
			DueDay:        preview.Summary.DueDay,
			FinancingType: preview.Summary.FinancingType,
		},
	})
}

type financingPreviewPayment struct {
	PaymentType string  `json:"payment_type"`
	Amount      float64 `json:"amount"`
	DueDate     string  `json:"due_date"`
	Description string  `json:"description"`
}

type financingPreviewSummary struct {
	PaymentCount  int     `json:"payment_count"`
	ListPrice     float64 `json:"list_price"`
	Price         float64 `json:"price"`
	Reserve       float64 `json:"reserve"`
	DownPayment   float64 `json:"down_payment"`
	PrimaBalance  float64 `json:"prima_balance"`
	Financed      float64 `json:"financed"`
	Monthly       float64 `json:"monthly"`
	Term          int     `json:"term"`
	DueDay        int     `json:"due_day"`
	FinancingType string  `json:"financing_type"`
}

type financingPreviewResponse struct {
	Payments []financingPreviewPayment `json:"payments"`
	Summary  financingPreviewSummary   `json:"summary"`
}
