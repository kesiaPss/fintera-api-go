package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/sjperalta/fintera-api/pkg/logger"
)

// documentPDFGenerator is the subset of ReportService used by the customer
// document endpoints. Keeping it as an interface lets handlers be tested
// without spinning up the full report service.
type documentPDFGenerator interface {
	GenerateContractPDF(ctx context.Context, contractID uint) (*bytes.Buffer, error)
	GenerateCustomerRecordPDF(ctx context.Context, contractID uint) (*bytes.Buffer, error)
	GenerateUserBalancePDF(ctx context.Context, userID uint) (*bytes.Buffer, error)
}

type UserHandler struct {
	userService     *services.UserService
	paymentService  *services.PaymentService
	contractService *services.ContractService
	reportService   documentPDFGenerator
}

func NewUserHandler(
	userService *services.UserService,
	paymentService *services.PaymentService,
	contractService *services.ContractService,
	reportService documentPDFGenerator,
) *UserHandler {
	return &UserHandler{
		userService:     userService,
		paymentService:  paymentService,
		contractService: contractService,
		reportService:   reportService,
	}
}

// userResponse decorates the shared user payload with the number of active
// clients created by that user. It is computed per listing instead of stored on
// the model so every endpoint that embeds models.UserResponse stays unchanged.
type userResponse struct {
	models.UserResponse
	ClientsCount *int64               `json:"clients_count"`
	ScoreMetrics *models.ScoreMetrics `json:"score_metrics,omitempty"`
	// Creator resolves users.created_by so the user detail drawer can show who
	// registered a client and link to that seller's portfolio.
	CreatorID   *uint  `json:"creator_id,omitempty"`
	CreatorName string `json:"creator_name,omitempty"`
	CreatorRole string `json:"creator_role,omitempty"`
}

func newUserResponse(user *models.User, clientsCount *int64, scoreMetrics *models.ScoreMetrics) userResponse {
	return userResponse{
		UserResponse: user.ToResponse(),
		ClientsCount: clientsCount,
		ScoreMetrics: scoreMetrics,
	}
}

// withCreator stamps the registration author onto the payload. A client created
// by an admin still reports the admin, so the audit column stays truthful.
func (r *userResponse) withCreator(creator *models.User) {
	if creator == nil {
		return
	}
	id := creator.ID
	r.CreatorID = &id
	r.CreatorName = creator.FullName
	r.CreatorRole = creator.Role
}

// creatorsOf resolves users.created_by for a set of rows in one query.
func (h *UserHandler) creatorsOf(ctx context.Context, users []models.User) map[uint]*models.User {
	ids := make([]uint, 0, len(users))
	seen := make(map[uint]struct{}, len(users))
	for i := range users {
		id := users[i].CreatedBy
		if id == nil || *id == 0 {
			continue
		}
		if _, ok := seen[*id]; ok {
			continue
		}
		seen[*id] = struct{}{}
		ids = append(ids, *id)
	}
	if len(ids) == 0 {
		return nil
	}
	creators, err := h.userService.FindByIDs(ctx, ids)
	if err != nil {
		logger.Warn("failed to resolve user creators", "error", err)
		return nil
	}
	byID := make(map[uint]*models.User, len(creators))
	for i := range creators {
		byID[creators[i].ID] = &creators[i]
	}
	return byID
}

func creatorFor(creators map[uint]*models.User, user *models.User) *models.User {
	if creators == nil || user.CreatedBy == nil {
		return nil
	}
	return creators[*user.CreatedBy]
}

// scoreMetrics returns the accepted/expired breakdown for the seller rows in
// the payload. Non-sellers never receive a score_metrics object.
func (h *UserHandler) scoreMetrics(ctx context.Context, users []models.User) map[uint]models.ScoreMetrics {
	ids := make([]uint, 0, len(users))
	for i := range users {
		if users[i].IsSeller() {
			ids = append(ids, users[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	metrics, err := h.userService.ScoreMetrics(ctx, ids)
	if err != nil {
		logger.Warn("failed to compute seller score metrics", "error", err)
		return nil
	}
	return metrics
}

func scoreMetricsFor(metrics map[uint]models.ScoreMetrics, user *models.User) *models.ScoreMetrics {
	if !user.IsSeller() {
		return nil
	}
	value, ok := metrics[user.ID]
	if !ok {
		return nil
	}
	return &value
}

// clientsCounts returns nil when the count could not be computed so the API
// sends clients_count: null (the UI renders "—") instead of inventing a zero.
// Only sellers own a client portfolio: admins and clients always receive null, so
// the users list renders "—" for them.
func (h *UserHandler) clientsCounts(ctx context.Context, users []models.User) map[uint]int64 {
	ids := make([]uint, 0, len(users))
	for i := range users {
		if users[i].IsSeller() {
			ids = append(ids, users[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	counts, err := h.userService.CountActiveClientsByCreator(ctx, ids)
	if err != nil {
		logger.Warn("failed to count active clients by creator", "error", err)
		return nil
	}
	return counts
}

// clientCountFor exposes a count only for sellers: they are the only role that
// owns a client portfolio. A seller without clients reports 0 (the repository
// omits empty groups), while admins and clients report null so the UI renders
// "—" instead of a misleading zero.
func clientCountFor(counts map[uint]int64, user *models.User) *int64 {
	if !user.IsSeller() || counts == nil {
		return nil
	}
	count := counts[user.ID]
	return &count
}

// @Summary User statistics
// @Description Count active users grouped by role, including collaborators.
// @Tags Users
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/stats [get]
func (h *UserHandler) Stats(c *gin.Context) {
	counts, err := h.userService.Stats(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var total int64
	for _, count := range counts {
		total += count
	}
	historical, err := h.userService.CountHistoricalClients(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"total":        total,
		"admin":        counts[models.RoleAdmin],
		"collaborator": counts[models.RoleCollaborator],
		"seller":       counts[models.RoleSeller],
		"user":         counts[models.RoleUser],
		"historical":   historical,
	})
}

// @Summary List Users
// @Description Get a paginated list of users. Seller rows include clients_count: the number of active clients (role=user) that seller registered. Admin and client rows report null: only sellers own a client portfolio.
// @Tags Users
// @Accept json
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param per_page query int false "Items per page" default(20)
// @Param search_term query string false "Search by name or email"
// @Param role query string false "Filter by role (admin, collaborator, seller, user)"
// @Param status query string false "Filter by status"
// @Param historical query string false "Set to 1 to list only historical clients"
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} map[string]string
// @Security BearerAuth
// @Router /users [get]
func (h *UserHandler) Index(c *gin.Context) {
	query := ParseListQuery(c)

	// Sellers only see users with role "user" (clients/leads)
	currentRole := strings.ToLower(middleware.GetUserRole(c))
	if currentRole == "seller" {
		query.Filters["role"] = "user"
	} else {
		query.Filters["role"] = c.Query("role")
	}

	// When my_clients=1 (e.g. from "Ver todos los clientes"), filter to users created by current user
	if c.Query("my_clients") == "1" {
		currentUserID := middleware.GetUserID(c)
		if currentUserID > 0 {
			query.Filters["created_by"] = strconv.FormatUint(uint64(currentUserID), 10)
		}
	}

	// Historical clients are customers created from migrated sales. The flag
	// lets the admin filter them inside the Clients list.
	if value := strings.ToLower(strings.TrimSpace(c.Query("historical"))); value == "1" || value == "true" {
		query.Filters["historical"] = "1"
	}

	status := c.Query("status")
	switch status {
	case "":
		status = models.StatusActive
	case "all":
		status = ""
	default:
		status = c.Query("status")
	}
	query.Filters["status"] = status

	users, total, err := h.userService.List(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	counts := h.clientsCounts(c.Request.Context(), users)
	metrics := h.scoreMetrics(c.Request.Context(), users)
	creators := h.creatorsOf(c.Request.Context(), users)
	responses := make([]userResponse, 0, len(users))
	for index := range users {
		response := newUserResponse(
			&users[index],
			clientCountFor(counts, &users[index]),
			scoreMetricsFor(metrics, &users[index]),
		)
		response.withCreator(creatorFor(creators, &users[index]))
		responses = append(responses, response)
	}

	c.JSON(http.StatusOK, gin.H{
		"users": responses,
		"pagination": gin.H{
			"page":        query.Page,
			"per_page":    query.PerPage,
			"total":       total,
			"total_pages": (total + int64(query.PerPage) - 1) / int64(query.PerPage),
		},
	})
}

// @Summary Get User
// @Description Get a user by ID, including clients_count for the seller's active clients (null for other roles) and the creator that registered the user.
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} models.UserResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id} [get]
func (h *UserHandler) Show(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("user_id"), 10, 32)
	user, err := h.userService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Usuario no encontrado"})
		return
	}
	counts := h.clientsCounts(c.Request.Context(), []models.User{*user})
	metrics := h.scoreMetrics(c.Request.Context(), []models.User{*user})
	response := newUserResponse(user, clientCountFor(counts, user), scoreMetricsFor(metrics, user))
	if user.CreatedBy != nil {
		if creators, err := h.userService.FindByIDs(c.Request.Context(), []uint{*user.CreatedBy}); err == nil && len(creators) > 0 {
			response.withCreator(&creators[0])
		}
	}
	c.JSON(http.StatusOK, gin.H{"user": response})
}

// @Summary List a seller's clients
// @Description Clients registered by one seller, each with its contract lines,
// @Description reserved lot, derived state and creator. Admin only.
// @Tags Users
// @Produce json
// @Param user_id path int true "Seller user ID"
// @Param search_term query string false "Search by client name, email or lot"
// @Param page query int false "Page number" default(1)
// @Param per_page query int false "Items per page" default(50)
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/clients [get]
func (h *UserHandler) Clients(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	h.writeClients(c, uint(id))
}

// @Summary List all clients
// @Description Clients of every seller (or of one seller with seller_id), with
// @Description contract lines, reserved lot, derived state and creator. Admin only.
// @Tags Users
// @Produce json
// @Param seller_id query int false "Restrict to one seller's portfolio"
// @Param search_term query string false "Search by client name, email or lot"
// @Param page query int false "Page number" default(1)
// @Param per_page query int false "Items per page" default(50)
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/clients [get]
func (h *UserHandler) AllClients(c *gin.Context) {
	var sellerID uint
	if value := c.Query("seller_id"); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ID de vendedor inválido"})
			return
		}
		sellerID = uint(parsed)
	}
	h.writeClients(c, sellerID)
}

// writeClients answers both portfolio routes. sellerID 0 means every seller, and
// then the payload omits the seller block so the UI hides per-seller affordances.
func (h *UserHandler) writeClients(c *gin.Context, sellerID uint) {
	query := ParseListQuery(c)
	result, err := h.userService.SellerClients(c.Request.Context(), sellerID, query.Search, query.Page, query.PerPage)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	payload := gin.H{
		"clients": result.Clients,
		"summary": result.Summary,
		"pagination": gin.H{
			"page":        query.Page,
			"per_page":    query.PerPage,
			"total":       result.Total,
			"total_pages": (result.Total + int64(query.PerPage) - 1) / int64(query.PerPage),
		},
	}
	if sellerID > 0 {
		payload["seller"] = gin.H{"id": sellerID, "full_name": result.SellerName}
	}
	c.JSON(http.StatusOK, payload)
}

// ReassignClientsRequest is the portfolio move payload.
type ReassignClientsRequest struct {
	TargetSellerID uint   `json:"target_seller_id"`
	ClientIDs      []uint `json:"client_ids"`
	Reason         string `json:"reason"`
}

// @Summary Reassign a seller's clients
// @Description Moves the selected clients to another active seller. Contracts,
// @Description payments and commissions keep their original seller. Admin only.
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "Origin seller user ID"
// @Param request body ReassignClientsRequest true "Reassignment"
// @Success 200 {object} map[string]interface{}
// @Failure 422 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/clients/reassign [post]
func (h *UserHandler) ReassignClients(c *gin.Context) {
	originID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	var input ReassignClientsRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": createUserValidationMessage(err)})
		return
	}
	moved, remaining, err := h.userService.ReassignClients(
		c.Request.Context(),
		uint(originID),
		input.TargetSellerID,
		input.ClientIDs,
		middleware.GetUserID(c),
		input.Reason,
	)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"reassigned": moved,
		"remaining":  remaining,
		"message":    "Clientes reasignados",
	})
}

type CreateUserRequest struct {
	Email          string `json:"email" binding:"required,email"`
	Password       string `json:"password"` // Optional: if empty, backend generates 5-char temp password and emails it
	FullName       string `json:"full_name"`
	FullNamePascal string `json:"FullName"` // Support PascalCase from some frontends/tools
	Phone          string `json:"phone"`
	Role           string `json:"role"`
	Identity       string `json:"identity"`
	RTN            string `json:"rtn"`
	Address        string `json:"address"`
	// SellerID registers the client in that seller's portfolio instead of the
	// caller's. Admins and collaborators use it on "Nuevo cliente".
	SellerID uint `json:"seller_id"`
}

// @Summary Create User
// @Description Create a new user. Admins may create any role; collaborators may create user, seller and collaborator accounts; sellers may create only users.
// @Tags Users
// @Accept json
// @Produce json
// @Param request body CreateUserRequest true "User Data"
// @Success 201 {object} models.UserResponse
// @Failure 400 {object} map[string]string
// @Security BearerAuth
// @Router /users [post]
// createUserValidationMessage maps validator errors to user-friendly Spanish messages.
func createUserValidationMessage(err error) string {
	var valErr validator.ValidationErrors
	if ok := AsValidationErrors(err, &valErr); ok && len(valErr) > 0 {
		e := valErr[0]
		field := e.Field()
		tag := e.Tag()
		switch field {
		case "Email":
			if tag == "required" {
				return "El correo electrónico es requerido"
			}
			if tag == "email" {
				return "El correo electrónico no tiene un formato válido"
			}
		case "Password":
			if tag == "min" {
				return "La contraseña debe tener al menos 6 caracteres"
			}
		case "FullName":
			return "El nombre completo es requerido"
		}
		return "Datos inválidos: " + e.Field() + " (" + tag + ")"
	}
	return "Datos inválidos. Verifique el formulario."
}

// AsValidationErrors returns true if err is (or wraps) validator.ValidationErrors and assigns to out.
func AsValidationErrors(err error, out *validator.ValidationErrors) bool {
	if err == nil {
		return false
	}
	return errors.As(err, out)
}

func (h *UserHandler) Create(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		msg := createUserValidationMessage(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Support both full_name and FullName
	if req.FullName == "" && req.FullNamePascal != "" {
		req.FullName = req.FullNamePascal
	}

	// Manual validation for FullName since we removed binding:"required" to support the alias
	if req.FullName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Key: 'CreateUserRequest.FullName' Error:Field validation for 'FullName' failed on the 'required' tag"})
		return
	}

	creatorRole := strings.ToLower(middleware.GetUserRole(c))
	requestedRole := strings.ToLower(strings.TrimSpace(req.Role))
	if requestedRole != "" && !models.IsValidRole(requestedRole) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Rol inválido"})
		return
	}
	switch creatorRole {
	case models.RoleSeller:
		if requestedRole != "" && requestedRole != models.RoleUser {
			c.JSON(http.StatusForbidden, gin.H{"error": "Los vendedores solo pueden crear usuarios con rol 'user'"})
			return
		}
	case models.RoleCollaborator:
		if requestedRole == models.RoleAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "Los colaboradores no pueden crear administradores"})
			return
		}
	}
	req.Role = requestedRole

	creatorID := middleware.GetUserID(c)
	ownerID := creatorID
	// An admin or collaborator registering a client on behalf of a seller puts
	// it in that seller's portfolio, because only sellers own clients.
	if req.SellerID > 0 {
		if creatorRole != models.RoleAdmin && creatorRole != models.RoleCollaborator {
			c.JSON(http.StatusForbidden, gin.H{"error": "Solo un administrador o colaborador puede asignar el vendedor de un cliente"})
			return
		}
		seller, err := h.userService.FindByID(c.Request.Context(), req.SellerID)
		if err != nil || !seller.IsSeller() || !seller.IsActive() {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "El vendedor indicado no está disponible"})
			return
		}
		ownerID = seller.ID
	}
	user := &models.User{
		Email:     req.Email,
		FullName:  req.FullName,
		Phone:     req.Phone,
		Role:      req.Role,
		Identity:  req.Identity,
		RTN:       req.RTN,
		CreatedBy: &ownerID,
	}
	if req.Address != "" {
		user.Address = &req.Address
	}

	if err := h.userService.Create(c.Request.Context(), user, req.Password, creatorID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"user": user.ToResponse(), "message": "Usuario creado exitosamente"})
}

// @Summary Update User
// @Description Update user details. Admins may change any field. Collaborators may edit non-administrator profiles but cannot change roles, reset passwords or target administrators. Owners may edit their own profile fields.
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Param request body map[string]string true "User Fields"
// @Success 200 {object} models.UserResponse
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id} [put]
func (h *UserHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("user_id"), 10, 32)
	user, err := h.userService.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Usuario no encontrado"})
		return
	}

	actorRole := strings.ToLower(middleware.GetUserRole(c))
	isAdmin := actorRole == models.RoleAdmin
	isCollaborator := actorRole == models.RoleCollaborator

	// A collaborator never edits an administrator account.
	if isCollaborator && user.IsAdmin() {
		c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para modificar a un administrador"})
		return
	}

	var req map[string]interface{}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Admins can reset another user's password from the edit form. The password
	// arrives in the same PUT payload as the profile fields, so validate it
	// before applying any change to keep the update atomic from the caller's
	// point of view.
	var newPassword string
	if isAdmin {
		if v, ok := req["password"].(string); ok && strings.TrimSpace(v) != "" {
			newPassword = v
			if len([]rune(newPassword)) < 8 {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "La contraseña debe tener al menos 8 caracteres"})
				return
			}
			if confirm, ok := req["password_confirmation"].(string); ok && confirm != "" && confirm != newPassword {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Las contraseñas no coinciden"})
				return
			}
		}
	}

	if v, ok := req["full_name"].(string); ok {
		user.FullName = v
	}
	if v, ok := req["phone"].(string); ok {
		user.Phone = v
	}
	if v, ok := req["address"].(string); ok {
		user.Address = &v
	}
	if v, ok := req["locale"].(string); ok {
		user.Locale = v
	}
	if v, ok := req["identity"].(string); ok {
		user.Identity = v
	}
	if v, ok := req["rtn"].(string); ok {
		user.RTN = v
	}
	if v, ok := req["email_notifications"].(bool); ok {
		user.EmailNotifications = v
	}

	// Only admin may change role or status. Admins and collaborators may edit
	// the email of a non-administrator profile.
	if isAdmin {
		if v, ok := req["role"].(string); ok {
			normalized := strings.ToLower(strings.TrimSpace(v))
			if !models.IsValidRole(normalized) {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Rol inválido"})
				return
			}
			user.Role = normalized
		}
		if v, ok := req["status"].(string); ok {
			user.Status = v
		}
	}
	if isAdmin || isCollaborator {
		if v, ok := req["email"].(string); ok {
			user.Email = v
		}
	}

	actorID := middleware.GetUserID(c)
	if err := h.userService.Update(c.Request.Context(), user, actorID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	if newPassword != "" {
		if err := h.userService.ForceChangePassword(c.Request.Context(), uint(id), newPassword, actorID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"user": user.ToResponse(), "message": "Usuario actualizado exitosamente"})
}

// collaboratorTargetForbidden reports whether a collaborator must be blocked
// from acting on a user. Collaborators may not act on administrators or on
// their own account.
func collaboratorTargetForbidden(actorRole string, actorID uint, target *models.User) bool {
	if strings.ToLower(actorRole) != models.RoleCollaborator || target == nil {
		return false
	}
	return target.IsAdmin() || target.ID == actorID
}

// @Summary Delete User
// @Description Soft delete a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id} [delete]
func (h *UserHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("user_id"), 10, 32)
	actorID := middleware.GetUserID(c)
	actorRole := middleware.GetUserRole(c)
	if strings.ToLower(actorRole) == models.RoleCollaborator {
		if target, err := h.userService.FindByID(c.Request.Context(), uint(id)); err == nil &&
			collaboratorTargetForbidden(actorRole, actorID, target) {
			c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para eliminar a este usuario"})
			return
		}
	}
	if err := h.userService.Delete(c.Request.Context(), uint(id), actorID); err != nil {
		status := http.StatusUnprocessableEntity
		if err.Error() == "cannot delete user with active contracts" {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Usuario eliminado exitosamente"})
}

// @Summary Toggle User Status
// @Description Enable or disable a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} models.UserResponse
// @Security BearerAuth
// @Router /users/{user_id}/toggle_status [put]
func (h *UserHandler) ToggleStatus(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("user_id"), 10, 32)
	actorID := middleware.GetUserID(c)
	actorRole := middleware.GetUserRole(c)
	if strings.ToLower(actorRole) == models.RoleCollaborator {
		if target, err := h.userService.FindByID(c.Request.Context(), uint(id)); err == nil &&
			collaboratorTargetForbidden(actorRole, actorID, target) {
			c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para cambiar el estado de este usuario"})
			return
		}
	}
	user, err := h.userService.ToggleStatus(c.Request.Context(), uint(id), actorID)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user.ToResponse(), "message": "Estado actualizado"})
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password" binding:"required,min=6"`
}

// @Summary Change Password
// @Description Change current user's password
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Param request body ChangePasswordRequest true "Password Data"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/change_password [patch]
func (h *UserHandler) ChangePassword(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("user_id"), 10, 32)
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Get current user ID and Role from context (assuming middleware sets these)
	currentUserID := middleware.GetUserID(c)
	currentUserRole := middleware.GetUserRole(c)

	// Password resets for another account stay administrator-only.
	if currentUserRole == models.RoleCollaborator && uint(id) != currentUserID {
		c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para restablecer la contraseña de otro usuario"})
		return
	}

	// If admin is changing another user's password, force change without old password
	if currentUserRole == models.RoleAdmin && uint(id) != currentUserID {
		if err := h.userService.ForceChangePassword(c.Request.Context(), uint(id), req.NewPassword, currentUserID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
	} else {
		// Standard password change requires current password
		if req.CurrentPassword == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Current password is required"})
			return
		}
		if err := h.userService.ChangePassword(c.Request.Context(), uint(id), req.CurrentPassword, req.NewPassword, currentUserID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"message": "Contraseña actualizada exitosamente"})
}

// @Summary Change Own Password
// @Description Change the authenticated user's password (used by the customer portal first login).
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body ChangePasswordRequest true "Password Data"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 422 {object} map[string]string
// @Security BearerAuth
// @Router /auth/change_password [post]
func (h *UserHandler) ChangeOwnPassword(c *gin.Context) {
	userID := middleware.GetUserID(c)
	if userID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sesión inválida"})
		return
	}

	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.CurrentPassword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "La contraseña actual es requerida"})
		return
	}
	if err := h.userService.ChangePassword(c.Request.Context(), userID, req.CurrentPassword, req.NewPassword, userID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Contraseña actualizada exitosamente"})
}

// @Summary Resend Confirmation
// @Description Resend email confirmation
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/resend_confirmation [post]
func (h *UserHandler) ResendConfirmation(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}

	currentUserID := middleware.GetUserID(c)
	currentUserRole := middleware.GetUserRole(c)
	// The user themselves, an admin, or a seller can resend confirmation
	if uint(userID) != currentUserID && currentUserRole != "admin" && currentUserRole != "seller" {
		c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para reenviar la confirmación de este usuario"})
		return
	}

	if err := h.userService.ResendConfirmation(c.Request.Context(), uint(userID)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al reenviar el email de confirmación"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Email de confirmación reenviado"})
}

// @Summary Get User Contracts
// @Description List contracts for a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/{user_id}/contracts [get]
func (h *UserHandler) Contracts(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	if h.contractService == nil {
		c.JSON(http.StatusOK, gin.H{"contracts": []interface{}{}})
		return
	}

	contracts, err := h.contractService.FindByUser(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener reservas"})
		return
	}
	responses := make([]models.ContractResponse, 0, len(contracts))
	for i := range contracts {
		resp := contracts[i].ToResponse()
		if middleware.GetUserRole(c) == "user" {
			resp = resp.RedactForCustomer()
		}
		responses = append(responses, resp)
	}
	c.JSON(http.StatusOK, gin.H{"contracts": responses})
}

// @Summary Get User Payments
// @Description List payments for a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/{user_id}/payments [get]
func (h *UserHandler) Payments(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}

	payments, err := h.paymentService.GetUserPayments(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener pagos"})
		return
	}

	// Use same response shape as admin payment list so paid_amount (including overpayments) is always a number
	responses := make([]models.PaymentResponse, 0, len(payments))
	for _, p := range payments {
		responses = append(responses, p.ToResponse())
	}
	c.JSON(http.StatusOK, gin.H{"payments": responses})
}

// @Summary Get Payment History
// @Description Get payment history for a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/{user_id}/payment_history [get]
func (h *UserHandler) PaymentHistory(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	payments, err := h.paymentService.GetUserPayments(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener historial de pagos"})
		return
	}
	responses := make([]models.PaymentResponse, 0, len(payments))
	for i := range payments {
		responses = append(responses, payments[i].ToResponse())
	}
	c.JSON(http.StatusOK, gin.H{"payment_history": responses})
}

// @Summary Get User Summary
// @Description Get summary stats for a user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]interface{}
// @Security BearerAuth
// @Router /users/{user_id}/summary [get]
func (h *UserHandler) Summary(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}

	summary, err := h.paymentService.GetUserFinancingSummary(c.Request.Context(), uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener resumen"})
		return
	}

	c.JSON(http.StatusOK, summary)
}

// authorizedContract resolves the contract referenced by `contract_id` and
// verifies that the current user may access its documents. It writes the error
// response and returns ok=false when access must be denied.
func (h *UserHandler) authorizedContract(c *gin.Context) (*models.Contract, bool) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return nil, false
	}

	contractID, err := strconv.ParseUint(c.Query("contract_id"), 10, 32)
	if err != nil || contractID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contract_id es requerido"})
		return nil, false
	}

	if h.contractService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Servicio de contratos no disponible"})
		return nil, false
	}

	contract, err := h.contractService.FindByID(c.Request.Context(), uint(contractID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Contrato no encontrado"})
		return nil, false
	}

	role := strings.ToLower(middleware.GetUserRole(c))
	if role == models.RoleAdmin || role == models.RoleCollaborator || role == models.RoleSeller {
		return contract, true
	}
	if contract.ApplicantUserID != uint(userID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para ver este documento"})
		return nil, false
	}

	return contract, true
}

// @Summary Download Promise of Sale Contract PDF
// @Description Download the promise of sale contract PDF for a customer contract
// @Tags Users
// @Produce application/pdf
// @Param user_id path int true "User ID"
// @Param contract_id query int true "Contract ID"
// @Success 200 {file} file "promise_contract.pdf"
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/promise_contract_pdf [get]
func (h *UserHandler) PromiseContractPDF(c *gin.Context) {
	contract, ok := h.authorizedContract(c)
	if !ok {
		return
	}
	if h.reportService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Servicio de reportes no disponible"})
		return
	}

	buf, err := h.reportService.GenerateContractPDF(c.Request.Context(), contract.ID)
	if err != nil {
		logger.Error("failed to generate promise contract PDF",
			"user_id", middleware.GetUserID(c),
			"contract_id", contract.ID,
			"error", err,
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "No se pudo generar el documento"})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=promise_contract_%d.pdf", contract.ID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Download Customer Record PDF
// @Description Download the customer record PDF for a customer contract
// @Tags Users
// @Produce application/pdf
// @Param user_id path int true "User ID"
// @Param contract_id query int true "Contract ID"
// @Success 200 {file} file "customer_record.pdf"
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/customer_record_pdf [get]
func (h *UserHandler) CustomerRecordPDF(c *gin.Context) {
	contract, ok := h.authorizedContract(c)
	if !ok {
		return
	}
	if h.reportService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Servicio de reportes no disponible"})
		return
	}

	buf, err := h.reportService.GenerateCustomerRecordPDF(c.Request.Context(), contract.ID)
	if err != nil {
		logger.Error("failed to generate customer record PDF",
			"user_id", middleware.GetUserID(c),
			"contract_id", contract.ID,
			"error", err,
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "No se pudo generar el documento"})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=customer_record_%d.pdf", contract.ID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Download Account Balance PDF
// @Description Download the account balance PDF for a customer
// @Tags Users
// @Produce application/pdf
// @Param user_id path int true "User ID"
// @Success 200 {file} file "balance.pdf"
// @Failure 400 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/balance_pdf [get]
func (h *UserHandler) BalancePDF(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}
	if h.reportService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Servicio de reportes no disponible"})
		return
	}

	buf, err := h.reportService.GenerateUserBalancePDF(c.Request.Context(), uint(userID))
	if err != nil {
		logger.Error("failed to generate balance PDF",
			"user_id", middleware.GetUserID(c),
			"target_user_id", userID,
			"error", err,
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "No se pudo generar el documento"})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=balance_%d.pdf", userID))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// @Summary Restore User
// @Description Restore a soft-deleted user
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/restore [post]
func (h *UserHandler) Restore(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	actorID := middleware.GetUserID(c)
	if err := h.userService.Restore(c.Request.Context(), uint(id), actorID); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Usuario restaurado exitosamente"})
}

type UpdateLocaleRequest struct {
	Locale string `json:"locale" binding:"required"`
}

// @Summary Update Locale
// @Description Update user's locale preference
// @Tags Users
// @Accept json
// @Produce json
// @Param user_id path int true "User ID"
// @Param request body UpdateLocaleRequest true "Locale Data"
// @Success 200 {object} map[string]string
// @Security BearerAuth
// @Router /users/{user_id}/update_locale [patch]
func (h *UserHandler) UpdateLocale(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	var req UpdateLocaleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.userService.UpdateLocale(c.Request.Context(), uint(id), req.Locale); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Idioma actualizado"})
}

type SendRecoveryCodeRequest struct {
	Email string `json:"email" binding:"required,email"`
}

// @Summary Send Recovery Code
// @Description Send password recovery code to email
// @Tags Users
// @Accept json
// @Produce json
// @Param request body SendRecoveryCodeRequest true "Email"
// @Success 200 {object} map[string]string
// @Router /users/send_recovery_code [post]
func (h *UserHandler) SendRecoveryCode(c *gin.Context) {
	var req SendRecoveryCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Email = strings.TrimSpace(req.Email)

	if err := h.userService.SendRecoveryCode(c.Request.Context(), req.Email); err != nil {
		// Log the error for debugging
		// assuming "github.com/sjperalta/fintera-api/pkg/logger" is imported or available via h.
		// Since logger isn't imported in this file, we might need to add it or just rely on the service logging I added.
		// Wait, I added logging to EmailService, but UserService might wrap it.
		// check UserService.SendRecoveryCode.
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al enviar código"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Código de recuperación enviado"})
}

type VerifyRecoveryCodeRequest struct {
	Email string `json:"email" binding:"required,email"`
	Code  string `json:"code" binding:"required"`
}

// @Summary Verify Recovery Code
// @Description Verify if recovery code is valid
// @Tags Users
// @Accept json
// @Produce json
// @Param request body VerifyRecoveryCodeRequest true "Verification Data"
// @Success 200 {object} map[string]bool
// @Router /users/verify_recovery_code [post]
func (h *UserHandler) VerifyRecoveryCode(c *gin.Context) {
	var req VerifyRecoveryCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	req.Code = strings.TrimSpace(req.Code)
	if len(req.Code) != 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "El código debe tener 6 dígitos"})
		return
	}

	valid, err := h.userService.VerifyRecoveryCode(c.Request.Context(), req.Email, req.Code)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al verificar código"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"valid": valid})
}

type UpdatePasswordWithCodeRequest struct {
	Email       string `json:"email" binding:"required,email"`
	Code        string `json:"code" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

// @Summary Update Password with Code
// @Description Reset password using recovery code
// @Tags Users
// @Accept json
// @Produce json
// @Param request body UpdatePasswordWithCodeRequest true "Reset Data"
// @Success 200 {object} map[string]string
// @Router /users/update_password_with_code [post]
func (h *UserHandler) UpdatePasswordWithCode(c *gin.Context) {
	var req UpdatePasswordWithCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	req.Code = strings.TrimSpace(req.Code)
	if len(req.Code) != 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "El código debe tener 6 dígitos"})
		return
	}

	if err := h.userService.UpdatePasswordWithCode(c.Request.Context(), req.Email, req.Code, req.NewPassword); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Código inválido o expirado"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Contraseña actualizada"})
}

// @Summary Upload Profile Picture
// @Description Upload user profile picture
// @Tags Users
// @Accept multipart/form-data
// @Produce json
// @Param user_id path int true "User ID"
// @Param image formData file true "Image file"
// @Success 200 {object} models.UserResponse
// @Router /users/{user_id}/picture [post]
func (h *UserHandler) UploadProfilePicture(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de usuario inválido"})
		return
	}

	// Limit upload size (e.g., 5MB)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20)

	header, err := c.FormFile("image")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No se ha subido ninguna imagen o el archivo es demasiado grande"})
		return
	}
	file, err := header.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No se pudo leer la imagen"})
		return
	}
	defer func() { _ = file.Close() }()

	actorID := middleware.GetUserID(c)
	// Check permissions: Admin or Owner
	if middleware.GetUserRole(c) != "admin" && actorID != uint(userID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "No tienes permiso para actualizar este usuario"})
		return
	}

	user, err := h.userService.UpdateProfilePicture(c.Request.Context(), uint(userID), file, header, actorID)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"user": user.ToResponse(), "message": "Foto de perfil actualizada"})
}
