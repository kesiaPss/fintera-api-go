package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

type ProjectHandler struct {
	projectService *services.ProjectService
	mediaService   *services.MediaService
}

func NewProjectHandler(projectService *services.ProjectService, mediaService *services.MediaService) *ProjectHandler {
	return &ProjectHandler{projectService: projectService, mediaService: mediaService}
}

func (h *ProjectHandler) response(ctx context.Context, project *models.Project) models.ProjectResponse {
	response := project.ToResponse()
	// Prefer the real lots over the denormalized counter: lot_count can drift
	// when lots are added or removed outside the project form.
	if len(project.Lots) > 0 {
		response.LotCount = len(project.Lots)
	}
	response.Photos = []models.PhotoResponse{}
	if photos, err := h.mediaService.ProjectCardPhotos(ctx, project.ID); err == nil {
		response.Photos = photos
		if len(photos) > 0 {
			cover := photos[0].URL
			response.CoverPhotoURL = &cover
		}
	}
	return response
}

func (h *ProjectHandler) Index(c *gin.Context) {
	// @Summary List Projects
	// @Description Get a paginated list of projects
	// @Tags Projects
	// @Accept json
	// @Produce json
	// @Param page query int false "Page number" default(1)
	// @Param per_page query int false "Items per page" default(20)
	// @Param search_term query string false "Search term"
	// @Param is_published query string false "Filter by visibility (1 or 0)"
	// @Success 200 {object} map[string]interface{}
	// @Security BearerAuth
	// @Router /projects [get]
	query := ParseListQuery(c)
	if guid := c.Query("guid"); guid != "" {
		query.Filters["guid"] = guid
	}
	if published := c.Query("is_published"); published != "" {
		query.Filters["is_published"] = published
	}

	projects, total, err := h.projectService.List(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	responses := make([]models.ProjectResponse, 0, len(projects))
	for index := range projects {
		responses = append(responses, h.response(c.Request.Context(), &projects[index]))
	}

	c.JSON(http.StatusOK, gin.H{"projects": responses, "pagination": gin.H{"total": total}})
}

// @Summary Get Project
// @Description Get a project by ID
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Success 200 {object} models.ProjectResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id} [get]
func (h *ProjectHandler) Show(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	project, err := h.projectService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Proyecto no encontrado"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"project": h.response(c.Request.Context(), project)})
}

// @Summary Create Project
// @Description Create a new project
// @Tags Projects
// @Accept json
// @Produce json
// @Param request body models.Project true "Project Data"
// @Success 201 {object} models.ProjectResponse
// @Security BearerAuth
// @Router /projects [post]
func (h *ProjectHandler) Create(c *gin.Context) {
	var project models.Project

	raw, err := bufferJSONBody(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Error leyendo el cuerpo de la solicitud: " + err.Error()})
		return
	}
	if err := BindNestedOrFlat(c, "project", &project); err != nil {
		WriteBindError(c, err, "Invalid JSON format: ")
		return
	}
	project.DirectFinancingMarkupProvided = projectMarkupProvided(raw)

	actorID := middleware.GetUserID(c)
	if err := h.projectService.Create(c.Request.Context(), &project, actorID); err != nil {
		writeProjectError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"project": h.response(c.Request.Context(), &project)})
}

// @Summary Update Project
// @Description Update an existing project
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Param request body models.Project true "Project Data"
// @Success 200 {object} models.ProjectResponse
// @Security BearerAuth
// @Router /projects/{project_id} [put]
func (h *ProjectHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	var project models.Project

	raw, err := bufferJSONBody(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Error leyendo el cuerpo de la solicitud: " + err.Error()})
		return
	}
	if err := BindNestedOrFlat(c, "project", &project); err != nil {
		WriteBindError(c, err, "Invalid JSON format: ")
		return
	}
	project.DirectFinancingMarkupProvided = projectMarkupProvided(raw)

	project.ID = uint(id)

	actorID := middleware.GetUserID(c)
	if err := h.projectService.Update(c.Request.Context(), &project, actorID); err != nil {
		writeProjectError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"project": h.response(c.Request.Context(), &project)})
}

// bufferJSONBody reads the request body once and restores it, so a handler can
// inspect which optional keys the client sent before binding the payload.
func bufferJSONBody(c *gin.Context) ([]byte, error) {
	if c.Request.Body == nil {
		return nil, nil
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, err
	}
	c.Request.Body = io.NopCloser(bytes.NewBuffer(raw))
	return raw, nil
}

// projectMarkupProvided reports whether the payload carried the markup field,
// in either the nested {"project": {...}} or the flat shape. It lets the
// service tell an omitted value from an explicit 0.
func projectMarkupProvided(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var probe struct {
		DirectFinancingMarkupPercent *float64 `json:"direct_financing_markup_percent"`
		Project                      *struct {
			DirectFinancingMarkupPercent *float64 `json:"direct_financing_markup_percent"`
		} `json:"project"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	if probe.DirectFinancingMarkupPercent != nil {
		return true
	}
	return probe.Project != nil && probe.Project.DirectFinancingMarkupPercent != nil
}

// writeProjectError maps the typed project validation failures to a 400.
func writeProjectError(c *gin.Context, err error) {
	if errors.Is(err, services.ErrInvalidProjectMarkup) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
}

// @Summary Publish Project
// @Description Publish a project to the customer portal without changing is_active
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Success 200 {object} models.ProjectResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id}/publish [post]
func (h *ProjectHandler) Publish(c *gin.Context) {
	h.setPublished(c, true)
}

// @Summary Unpublish Project
// @Description Hide a project from the customer portal without changing is_active
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Success 200 {object} models.ProjectResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id}/unpublish [post]
func (h *ProjectHandler) Unpublish(c *gin.Context) {
	h.setPublished(c, false)
}

func (h *ProjectHandler) setPublished(c *gin.Context, published bool) {
	id, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	project, err := h.projectService.SetProjectPublished(c.Request.Context(), uint(id), middleware.GetUserID(c), published)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Proyecto no encontrado"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"project": h.response(c.Request.Context(), project)})
}

// @Summary Delete Project
// @Description Soft delete a project
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id} [delete]
func (h *ProjectHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	actorID := middleware.GetUserID(c)
	if err := h.projectService.Delete(c.Request.Context(), uint(id), actorID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Proyecto eliminado"})
}

// @Summary Approve Project
// @Description Approve a project (Admin)
// @Tags Projects
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id}/approve [post]
func (h *ProjectHandler) Approve(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	// For now, just a placeholder update status
	// Ideally service has Approve method
	_, err := h.projectService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Project not found"})
		return
	}
	// project.Status = "approved"
	// h.projectService.Update(c, project)

	c.JSON(http.StatusOK, gin.H{"message": "Proyecto aprobado (Placeholder)"})
}

// @Summary Import Projects
// @Description Bulk import projects from a CSV file (multipart/form-data field `file`). Duplicates are matched by code or GUID. `skip_duplicates` wins over `update_existing`. delivery_date accepts YYYY-MM-DD plus the common regional formats DD/MM/YYYY, M/D/YYYY, DD-MM-YYYY and YYYY/MM/DD (ambiguous values are read day-first) and is normalized to YYYY-MM-DD.
// @Tags Projects
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file"
// @Param update_existing formData bool false "Update existing projects instead of creating them"
// @Param skip_duplicates formData bool false "Skip projects whose code or GUID already exists"
// @Success 200 {object} services.ProjectImportResult
// @Success 207 {object} services.ProjectImportResult "Import finished with row errors"
// @Failure 400 {object} map[string]string
// @Security BearerAuth
// @Router /projects/import [post]
func (h *ProjectHandler) Import(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "El archivo CSV es obligatorio (campo file)"})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No se pudo leer el archivo CSV"})
		return
	}
	defer func() { _ = file.Close() }()

	records, err := services.ParseProjectCSV(file)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	options := services.ProjectCSVOptions{
		UpdateExisting: importBoolOption(c, "update_existing"),
		SkipDuplicates: importBoolOption(c, "skip_duplicates"),
	}
	result, err := h.projectService.ImportCSV(c.Request.Context(), records, options, middleware.GetUserID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	status := http.StatusOK
	if len(result.Errors) > 0 {
		status = http.StatusMultiStatus
	}
	c.JSON(status, result)
}

// @Summary Download project import template
// @Description Download the canonical CSV template accepted by the import endpoint
// @Tags Projects
// @Produce text/csv
// @Success 200 {file} file
// @Security BearerAuth
// @Router /projects/import/template [get]
func (h *ProjectHandler) ImportTemplate(c *gin.Context) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="projects-template.csv"`)
	c.String(http.StatusOK, services.ProjectCSVTemplate())
}

func importBoolOption(c *gin.Context, name string) bool {
	value := c.PostForm(name)
	if value == "" {
		value = c.PostForm("options[" + name + "]")
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

type LotHandler struct {
	lotService *services.LotService
}

func NewLotHandler(lotService *services.LotService) *LotHandler {
	return &LotHandler{lotService: lotService}
}

// @Summary List Lots
// @Description Get a paginated list of lots for a project
// @Tags Lots
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Param page query int false "Page number" default(1)
// @Param per_page query int false "Items per page" default(20)
// @Param search_term query string false "Search term"
// @Param status query string false "Filter by status"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /projects/{project_id}/lots [get]
func (h *LotHandler) Index(c *gin.Context) {
	projectID, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	query := ParseListQuery(c)
	query.Filters["status"] = c.Query("status")

	lots, total, err := h.lotService.List(c.Request.Context(), uint(projectID), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var responses []interface{}
	for _, l := range lots {
		responses = append(responses, l.ToResponse())
	}

	totalPages := int64(1)
	if query.PerPage > 0 {
		totalPages = (total + int64(query.PerPage) - 1) / int64(query.PerPage)
		if totalPages < 1 {
			totalPages = 1
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"lots": responses,
		"pagination": gin.H{
			"page":        query.Page,
			"per_page":    query.PerPage,
			"total":       total,
			"total_pages": totalPages,
			"total_items": total,
		},
	})
}

// @Summary Get Lot
// @Description Get a lot by ID
// @Tags Lots
// @Accept json
// @Produce json
// @Param lot_id path int true "Lot ID"
// @Success 200 {object} models.LotResponse
// @Security BearerAuth
// @Router /projects/{project_id}/lots/{lot_id} [get]
func (h *LotHandler) Show(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("lot_id"), 10, 32)
	lot, err := h.lotService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Lote no encontrado"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"lot": lot.ToResponse()})
}

// @Summary Create Lot
// @Description Create a new lot in a project
// @Tags Lots
// @Accept json
// @Produce json
// @Param project_id path int true "Project ID"
// @Param request body models.Lot true "Lot Data"
// @Success 201 {object} models.LotResponse
// @Security BearerAuth
// @Router /projects/{project_id}/lots [post]
func (h *LotHandler) Create(c *gin.Context) {
	projectID, _ := strconv.ParseUint(c.Param("project_id"), 10, 32)
	var lot models.Lot

	if err := BindNestedOrFlat(c, "lot", &lot); err != nil {
		WriteBindError(c, err, "Invalid JSON format: ")
		return
	}

	lot.ProjectID = uint(projectID)

	actorID := middleware.GetUserID(c)
	if err := h.lotService.Create(c.Request.Context(), &lot, actorID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"lot": lot.ToResponse()})
}

// @Summary Update Lot
// @Description Update an existing lot
// @Tags Lots
// @Accept json
// @Produce json
// @Param lot_id path int true "Lot ID"
// @Param request body models.Lot true "Lot Data"
// @Success 200 {object} models.LotResponse
// @Security BearerAuth
// @Router /projects/{project_id}/lots/{lot_id} [put]
func (h *LotHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("lot_id"), 10, 32)
	var lot models.Lot

	if err := BindNestedOrFlat(c, "lot", &lot); err != nil {
		WriteBindError(c, err, "Invalid JSON format: ")
		return
	}

	lot.ID = uint(id)

	actorID := middleware.GetUserID(c)
	if err := h.lotService.Update(c.Request.Context(), &lot, actorID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"lot": lot.ToResponse()})
}

// @Summary Delete Lot
// @Description Soft delete a lot
// @Tags Lots
// @Accept json
// @Produce json
// @Param lot_id path int true "Lot ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /projects/{project_id}/lots/{lot_id} [delete]
func (h *LotHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("lot_id"), 10, 32)
	actorID := middleware.GetUserID(c)
	if err := h.lotService.Delete(c.Request.Context(), uint(id), actorID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Lote eliminado"})
}

type NotificationHandler struct {
	notificationService *services.NotificationService
}

func NewNotificationHandler(notificationService *services.NotificationService) *NotificationHandler {
	return &NotificationHandler{notificationService: notificationService}
}

// @Summary List Notifications
// @Description Get a cursor-paginated list of notifications for the current user. Filter by status=unread or status=read.
// @Tags Notifications
// @Accept json
// @Produce json
// @Param cursor query int false "Return notifications older than this notification ID"
// @Param limit query int false "Items per page" default(20)
// @Param status query string false "Filter by status: unread, read"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /notifications [get]
func (h *NotificationHandler) Index(c *gin.Context) {
	userID := middleware.GetUserID(c)
	h.respondWithNotifications(c, userID)
}

// IndexByUser lists notifications for the user in the URL. Access is already
// restricted to the owner (or admin/seller) by the route middleware; this
// keeps the portal contract `/users/:id/notifications`.
func (h *NotificationHandler) IndexByUser(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	h.respondWithNotifications(c, uint(userID))
}

func (h *NotificationHandler) respondWithNotifications(c *gin.Context, userID uint) {
	cursorID, ok := parseNotificationCursor(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cursor inválido"})
		return
	}

	page, err := h.notificationService.FindByUserPage(
		c.Request.Context(),
		userID,
		c.Query("status"),
		cursorID,
		parseNotificationLimit(c),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	responses := make([]models.NotificationResponse, 0, len(page.Notifications))
	for _, n := range page.Notifications {
		responses = append(responses, n.ToResponse())
	}

	c.JSON(http.StatusOK, gin.H{
		"notifications": responses,
		"next_cursor":   page.NextCursor,
		"has_more":      page.HasMore,
		"unread_count":  page.UnreadCount,
		"pagination":    gin.H{"total": page.Total},
	})
}

// @Summary Get Notification
// @Description Get a notification by ID
// @Tags Notifications
// @Accept json
// @Produce json
// @Param notification_id path int true "Notification ID"
// @Success 200 {object} models.NotificationResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /notifications/{notification_id} [get]
func (h *NotificationHandler) Show(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("notification_id"), 10, 32)
	notification, err := h.notificationService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Notificación no encontrada"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"notification": notification.ToResponse()})
}

// @Summary Mark Notification Read (POST)
// @Description Mark a notification as read (POST /notifications/:id/mark_as_read)
// @Tags Notifications
// @Accept json
// @Produce json
// @Param notification_id path int true "Notification ID"
// @Success 200 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /notifications/{notification_id}/mark_as_read [post]
func (h *NotificationHandler) MarkAsRead(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("notification_id"), 10, 32)
	if err := h.notificationService.MarkAsRead(c.Request.Context(), uint(id)); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Notificación no encontrada"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Notificación marcada como leída"})
}

// @Summary Delete Notification
// @Description Delete a notification
// @Tags Notifications
// @Accept json
// @Produce json
// @Param notification_id path int true "Notification ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /notifications/{notification_id} [delete]
func (h *NotificationHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("notification_id"), 10, 32)
	if err := h.notificationService.Delete(c.Request.Context(), uint(id)); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Notificación eliminada"})
}

// @Summary Mark All Notifications Read
// @Description Mark all notifications as read for current user
// @Tags Notifications
// @Accept json
// @Produce json
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /notifications/mark_all_as_read [post]
func (h *NotificationHandler) MarkAllAsRead(c *gin.Context) {
	userID := middleware.GetUserID(c)
	if userID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	if err := h.notificationService.MarkAllAsRead(c.Request.Context(), userID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Todas las notificaciones marcadas como leídas"})
}

type ReportHandler struct {
	reportService *services.ReportService
}

func NewReportHandler(reportService *services.ReportService) *ReportHandler {
	return &ReportHandler{reportService: reportService}
}

// @Summary Commissions List
// @Description Get a page of commissions for a period. Totals, the seller list and pagination cover the full filtered period. Pages hold at most 20 rows.
// @Tags Reports
// @Accept json
// @Produce json
// @Param start_date query string false "Start Date (YYYY-MM-DD)"
// @Param end_date query string false "End Date (YYYY-MM-DD)"
// @Param seller_id query int false "Admin only: commissions of this seller id. Ignored for other roles, which always see their own."
// @Param search query string false "Case-insensitive search on client, project, lot, seller or contract id (#43 or 43). Blank does not filter."
// @Param page query int false "Commission page (1-based)" default(1)
// @Param per_page query int false "Commissions per page (max 20)" default(20)
// @Param credits_page query int false "Credits page (1-based)" default(1)
// @Param credits_per_page query int false "Credits per page (max 20)" default(20)
// @Success 200 {object} map[string]interface{} "commissions, pagination (with period_total), totals, sellers, credits, credits_pagination, pending_credits, seller_balance, net_pending"
// @Failure 400 {object} map[string]string
// @Security BearerAuth
// @Router /reports/commissions [get]
func (h *ReportHandler) Commissions(c *gin.Context) {
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")
	userID := middleware.GetUserID(c)
	role := middleware.GetUserRole(c)
	filterByCreator := role != "admin"

	sellerFilter := userID
	if !filterByCreator {
		sellerFilter = 0
		if raw := c.Query("seller_id"); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "seller_id inválido"})
				return
			}
			sellerFilter = uint(id)
		}
	}
	page, perPage := parseCommissionPage(c, "page", "per_page")
	creditsPage, creditsPerPage := parseCommissionPage(c, "credits_page", "credits_per_page")

	items, err := h.reportService.GenerateCommissions(c.Request.Context(), startDate, endDate, userID, filterByCreator)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	sellers := services.CommissionSellersFor(items)
	if sellerFilter > 0 {
		items = services.FilterCommissionsBySeller(items, sellerFilter)
	}

	credits, pendingCredits, err := h.reportService.CommissionCredits(c.Request.Context(), sellerFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	totals := services.CommissionTotalsFor(items, pendingCredits)
	periodTotal := len(items)
	items = services.FilterCommissionsBySearch(items, c.Query("search"))
	pageItems, pagination := paginateRows(items, page, perPage)
	pagination["period_total"] = periodTotal
	pageCredits, creditsPagination := paginateRows(credits, creditsPage, creditsPerPage)

	c.JSON(http.StatusOK, gin.H{
		"commissions":        pageItems,
		"pagination":         pagination,
		"totals":             totals,
		"sellers":            sellers,
		"credits":            pageCredits,
		"credits_pagination": creditsPagination,
		"pending_credits":    pendingCredits,
		"seller_balance":     pendingCredits,
		"net_pending":        totals.NetPending,
	})
}

// @Summary User Balance PDF
// @Description Download user balance statement as PDF
// @Tags Reports
// @Produce application/pdf
// @Param user_id query int true "User ID"
// @Success 200 {file} file "balance.pdf"
// @Security BearerAuth
// @Router /reports/user_balance_pdf [get]
func (h *ReportHandler) UserBalancePDF(c *gin.Context) {
	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 32)
	if userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id is required"})
		return
	}

	buf, err := h.reportService.GenerateUserBalancePDF(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=balance_%d.pdf", userID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Contract Promise PDF
// @Description Download contract promise PDF
// @Tags Reports
// @Produce application/pdf
// @Param contract_id query int true "Contract ID"
// @Success 200 {file} file "contract.pdf"
// @Security BearerAuth
// @Router /reports/user_promise_contract_pdf [get]
func (h *ReportHandler) UserPromiseContractPDF(c *gin.Context) {
	contractID, _ := strconv.ParseUint(c.Query("contract_id"), 10, 32)
	if contractID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contract_id is required"})
		return
	}

	buf, err := h.reportService.GenerateContractPDF(c.Request.Context(), uint(contractID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=contract_%d.pdf", contractID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Contract Rescission PDF
// @Description Download contract rescission PDF
// @Tags Reports
// @Produce application/pdf
// @Param contract_id query int true "Contract ID"
// @Success 200 {file} file "rescission.pdf"
// @Security BearerAuth
// @Router /reports/user_rescission_contract_pdf [get]
func (h *ReportHandler) UserRescissionContractPDF(c *gin.Context) {
	contractID, _ := strconv.ParseUint(c.Query("contract_id"), 10, 32)
	if contractID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contract_id is required"})
		return
	}

	refundAmount, _ := strconv.ParseFloat(c.Query("refund_amount"), 64)
	penaltyAmount, _ := strconv.ParseFloat(c.Query("penalty_amount"), 64)

	buf, err := h.reportService.GenerateRescissionContractPDF(c.Request.Context(), uint(contractID), refundAmount, penaltyAmount)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=rescission_%d.pdf", contractID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary User Information PDF
// @Description Download user information sheet as PDF
// @Tags Reports
// @Produce application/pdf
// @Param user_id query int true "User ID"
// @Success 200 {file} file "info.pdf"
// @Security BearerAuth
// @Router /reports/user_information_pdf [get]
func (h *ReportHandler) UserInformationPDF(c *gin.Context) {
	// Reusing User Balance PDF for MVP
	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 32)
	if userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id is required"})
		return
	}

	buf, err := h.reportService.GenerateUserBalancePDF(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=info_%d.pdf", userID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Customer Record PDF
// @Description Download customer record PDF (Hoja de Cliente)
// @Tags Reports
// @Produce application/pdf
// @Param contract_id query int true "Contract ID"
// @Success 200 {file} file "customer_record.pdf"
// @Security BearerAuth
// @Router /reports/customer_record_pdf [get]
func (h *ReportHandler) CustomerRecordPDF(c *gin.Context) {
	contractID, _ := strconv.ParseUint(c.Query("contract_id"), 10, 32)
	if contractID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contract_id is required"})
		return
	}

	buf, err := h.reportService.GenerateCustomerRecordPDF(c.Request.Context(), uint(contractID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=customer_record_%d.pdf", contractID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Seller Dashboard Stats
// @Description Get statistics for the seller dashboard
// @Tags Reports
// @Accept json
// @Produce json
// @Param month query int false "Month (1-12)"
// @Param year query int false "Year"
// @Success 200 {object} services.SellerDashboardStats
// @Security BearerAuth
// @Router /dashboard/seller [get]
func (h *ReportHandler) SellerDashboard(c *gin.Context) {
	usrID := middleware.GetUserID(c)
	if usrID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	month, _ := strconv.Atoi(c.DefaultQuery("month", strconv.Itoa(int(time.Now().Month()))))
	year, _ := strconv.Atoi(c.DefaultQuery("year", strconv.Itoa(time.Now().Year())))

	stats, err := h.reportService.GetSellerDashboardStats(c.Request.Context(), usrID, month, year)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, stats)
}

type AuditHandler struct {
	auditService *services.AuditService
}

func NewAuditHandler(auditService *services.AuditService) *AuditHandler {
	return &AuditHandler{auditService: auditService}
}

// @Summary List Audit Logs
// @Description Get a paginated list of system audit logs
// @Tags Audit
// @Accept json
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param per_page query int false "Items per page" default(50)
// @Param model query string false "Filter by entity (Contract, User, Payment, etc.)"
// @Param search_term query string false "Search by user name, email, action, entity, or details"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /audits [get]
func (h *AuditHandler) Index(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	perPage, _ := strconv.Atoi(c.DefaultQuery("per_page", "50"))
	offset := (page - 1) * perPage
	entity := c.Query("model")
	entityID := c.Query("entity_id")
	searchTerm := strings.TrimSpace(c.Query("search_term"))

	logs, total, err := h.auditService.List(c.Request.Context(), perPage, offset, entity, entityID, searchTerm)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"audits": logs, "pagination": gin.H{"total": total, "page": page, "per_page": perPage}})
}
