package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

// BankHandler manages the financing bank registry.
type BankHandler struct {
	service *services.BankService
}

// NewBankHandler creates the handler.
func NewBankHandler(service *services.BankService) *BankHandler {
	return &BankHandler{service: service}
}

type bankRequest struct {
	Name                        *string  `json:"name" example:"BAC Credomatic"`
	ReferenceDownPaymentPercent *float64 `json:"reference_down_payment_percent" example:"10"`
	Active                      *bool    `json:"active" example:"true"`
}

func (r bankRequest) input() services.BankInput {
	return services.BankInput{
		Name:                        r.Name,
		ReferenceDownPaymentPercent: r.ReferenceDownPaymentPercent,
		Active:                      r.Active,
	}
}

// @Summary List banks
// @Description Admin catalog of every financing bank, active or deactivated (admin and collaborator).
// @Tags Banks
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /banks [get]
func (h *BankHandler) Index(c *gin.Context) {
	banks, err := h.service.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	responses := make([]models.BankResponse, 0, len(banks))
	for i := range banks {
		responses = append(responses, banks[i].ToResponse())
	}
	c.JSON(http.StatusOK, gin.H{"banks": responses})
}

// @Summary List active banks
// @Description Public catalog of the active financing banks ordered by name.
// @Tags Public Catalog
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Router /public/banks [get]
func (h *BankHandler) PublicIndex(c *gin.Context) {
	banks, err := h.service.PublicList(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	responses := make([]models.PublicBankResponse, 0, len(banks))
	for i := range banks {
		responses = append(responses, banks[i].ToPublicResponse())
	}
	c.Header("Cache-Control", "public, max-age=60")
	c.JSON(http.StatusOK, gin.H{"banks": responses})
}

// @Summary Create bank
// @Description Add a financing bank with its reference down-payment percentage (admin and collaborator).
// @Tags Banks
// @Accept json
// @Produce json
// @Param request body bankRequest true "Bank data"
// @Success 201 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Security BearerAuth
// @Router /banks [post]
func (h *BankHandler) Create(c *gin.Context) {
	var req bankRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cuerpo de la solicitud inválido"})
		return
	}
	bank, err := h.service.Create(c.Request.Context(), middleware.GetUserID(c), req.input())
	if err != nil {
		writeBankError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"bank": bank.ToResponse()})
}

// @Summary Update bank
// @Description Edit a financing bank; omitted fields keep their stored value (admin and collaborator).
// @Tags Banks
// @Accept json
// @Produce json
// @Param id path int true "Bank ID"
// @Param request body bankRequest true "Bank data"
// @Success 200 {object} map[string]interface{}
// @Failure 400,404 {object} map[string]string
// @Security BearerAuth
// @Router /banks/{id} [patch]
func (h *BankHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	var req bankRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cuerpo de la solicitud inválido"})
		return
	}
	bank, err := h.service.Update(c.Request.Context(), uint(id), middleware.GetUserID(c), req.input())
	if err != nil {
		writeBankError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bank": bank.ToResponse()})
}

// @Summary Delete bank
// @Description Deactivate a financing bank. Banks referenced by contracts are kept and the request is rejected (admin and collaborator).
// @Tags Banks
// @Produce json
// @Param id path int true "Bank ID"
// @Success 200 {object} map[string]string
// @Failure 404,409 {object} map[string]string
// @Security BearerAuth
// @Router /banks/{id} [delete]
func (h *BankHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	if err := h.service.Delete(c.Request.Context(), uint(id), middleware.GetUserID(c)); err != nil {
		writeBankError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Banco desactivado"})
}

func writeBankError(c *gin.Context, err error) {
	switch {
	case services.IsBankValidationError(err):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrBankNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrBankInUse):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
