package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/gzip"
	_ "github.com/joho/godotenv/autoload"
	"github.com/rollbar/rollbar-go"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/sjperalta/fintera-api/docs"
	"github.com/sjperalta/fintera-api/internal/backfills"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/database"
	"github.com/sjperalta/fintera-api/internal/handlers"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/sjperalta/fintera-api/internal/storage"
	"github.com/sjperalta/fintera-api/pkg/logger"

	"github.com/gin-gonic/gin"
)

// @title Fintera API
// @version 1.0
// @description REST API for Fintera Real Estate Management System
// @termsOfService http://swagger.io/terms/

// @contact.name API Support
// @contact.url http://www.swagger.io/support
// @contact.email support@swagger.io

// @license.name Apache 2.0
// @license.url http://www.apache.org/licenses/LICENSE-2.0.html

// @host localhost:8081
// @BasePath /api/v1
// @schemes http
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	// Initialize logger
	logger.Setup(cfg.Environment)
	defer logger.Close()

	// Initialize Rollbar when token is configured
	if cfg.RollbarToken != "" {
		rollbar.SetToken(cfg.RollbarToken)
		rollbar.SetEnvironment(cfg.RollbarEnvironment)
		rollbar.SetCodeVersion(cfg.RollbarCodeVersion)
		rollbar.SetServerRoot(cfg.RollbarServerRoot)
		// Scrub credentials and session data before sending items. The SDK
		// default only covers password|secret|token.
		rollbar.SetScrubFields(regexp.MustCompile(`(?i)password|passwd|secret|token|authorization|cookie|api[_-]?key|session|jwt`))
		logger.Info("Rollbar initialized", "environment", cfg.RollbarEnvironment)
	} else {
		// Reporting is a no-op without a token, so background jobs and tests
		// never attempt network calls to Rollbar.
		rollbar.SetEnabled(false)
	}

	// Warn if Resend email is not configured (API loads .env, not .production.env)
	if cfg.ResendAPIKey == "" || cfg.FromEmail == "" {
		logger.Warn("Resend email disabled: RESEND_API_KEY or FROM_EMAIL not set. Set them in .env and ensure the From domain is verified in Resend dashboard.")
	}

	// Set Gin mode
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	// Connect to database
	db, err := database.Connect(cfg.DatabaseURL, cfg.Environment)
	if err != nil {
		logger.Error("Failed to connect to database", "error", err)
		flushRollbar()
		os.Exit(1)
	}
	logger.Info("Connected to database")

	// Fail fast when the deployment skipped its migrations. The API queries
	// money tables (commission credits, applications) whose absence would
	// otherwise surface as a SQL error mid-cancellation.
	if err := database.VerifySchema(db); err != nil {
		logger.Error("Database schema verification failed", "error", err)
		flushRollbar()
		os.Exit(1)
	}
	logger.Info("Database schema verified")

	// Initialize storage
	store, err := storage.NewLocalStorage(cfg.StoragePath)
	if err != nil {
		logger.Error("Failed to initialize storage", "error", err)
		flushRollbar()
		os.Exit(1)
	}
	logger.Info("Initialized local storage")

	// Initialize repositories
	repos := repository.NewRepositories(db)

	// Initialize background worker
	worker := jobs.NewWorker(cfg.WorkerCount, jobs.WithAsyncQueueSize(cfg.AsyncQueueSize))
	worker.SetJobTimeout(cfg.JobTimeout)
	// Scheduled jobs take a Postgres advisory lock per job name so, with
	// multiple replicas, only one runs each tick.
	if sqlDB, err := db.DB(); err == nil {
		worker.SetJobLocker(jobs.NewAdvisoryLocker(sqlDB))
	} else {
		logger.Warn("Background job advisory locking unavailable; jobs may run on every replica", "error", err)
	}
	logger.Info("Started background worker", "goroutines", cfg.WorkerCount)

	// Initialize services
	svcs := services.NewServices(repos, worker, store, cfg, db)

	// Registered data backfills. Pending tasks run asynchronously at startup.
	backfillRegistry := backfills.DefaultRegistry(backfills.Dependencies{
		HistoricalSale:   svcs.HistoricalSale,
		IdentityDocument: svcs.IdentityDocument,
	})
	backfillRunner := backfills.NewRunner(repos.Backfill)

	// Schedule recurring jobs and the startup backfill run
	scheduleJobs(worker, svcs, backfillRunner, backfillRegistry)

	// Initialize handlers
	h := handlers.NewHandlers(svcs, store)

	// Setup router
	router := setupRouter(h, cfg)

	// Dynamic Swagger Info replacement for Development
	if cfg.Environment == "development" && cfg.DefaultEmail != "" {
		docs.SwaggerInfo.SwaggerTemplate = strings.ReplaceAll(docs.SwaggerInfo.SwaggerTemplate, "DEFAULT_EMAIL_PLACEHOLDER", cfg.DefaultEmail)
		docs.SwaggerInfo.SwaggerTemplate = strings.ReplaceAll(docs.SwaggerInfo.SwaggerTemplate, "DEFAULT_PASSWORD_PLACEHOLDER", cfg.DefaultPassword)
	}

	// Create HTTP server
	// All request deadlines are per route (see RequestDeadlines): the server
	// keeps a short header timeout, a read timeout tuned for JSON bodies
	// (multipart uploads extend it), and no global write timeout because
	// streamed report exports legitimately take minutes.
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      0,
		IdleTimeout:       60 * time.Second,
	}

	// Start server in a goroutine
	go func() {
		logger.Info("Server starting", "port", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Failed to start server", "error", err)
			flushRollbar()
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal for graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("Shutting down server...")

	// One budget covers draining HTTP, stopping jobs and closing the pool.
	const shutdownTimeout = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	clean := true

	// Stop accepting new connections and wait for in-flight requests.
	if err := server.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown", "error", err)
		clean = false
	}

	// Stop the scheduler and wait for queued and running jobs.
	if err := worker.Shutdown(ctx); err != nil {
		logger.Error("Background worker forced to stop", "error", err)
		clean = false
	} else {
		logger.Info("Background worker stopped")
	}

	// Close the pool so Postgres receives a clean disconnect for every connection.
	if sqlDB, err := db.DB(); err != nil {
		logger.Error("Failed to get database handle for shutdown", "error", err)
		clean = false
	} else if err := sqlDB.Close(); err != nil {
		logger.Error("Failed to close database connections", "error", err)
		clean = false
	} else {
		logger.Info("Database connections closed")
	}

	// Close Rollbar and flush events before exit
	flushRollbar()

	if clean {
		logger.Info("Server exited gracefully")
	} else {
		logger.Warn("Server exited after forced shutdown")
	}
}

func setupRouter(h *handlers.Handlers, cfg *config.Config) *gin.Engine {
	router := gin.New()

	// ClientIP() may consult X-Forwarded-For only for peers listed in
	// TRUSTED_PROXIES. With the list empty, the TCP peer is authoritative and
	// forged headers cannot spoof the rate-limit key. Deployments behind a
	// proxy must configure the platform range, otherwise all clients share one
	// bucket.
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		logger.Error("Invalid TRUSTED_PROXIES value; falling back to no trusted proxies", "error", err)
		_ = router.SetTrustedProxies(nil)
	}

	// rateLimit keeps the limiter's client-identity trust list in sync with the
	// engine's. Behind a trusted proxy the limiter prefers X-Real-IP (the
	// header Railway's edge overwrites); otherwise the TCP peer is the key.
	rateLimit := func(limit int, window time.Duration) gin.HandlerFunc {
		return middleware.RateLimit(limit, window, cfg.TrustedProxies...)
	}

	// Cap multipart buffering at 8 MiB in memory; larger file parts spill to
	// temporary files on disk. This applies to handlers that read uploads
	// through Gin's c.FormFile/c.MultipartForm; handlers that call
	// ParseMultipartForm explicitly pass their own (equally small) bounds.
	router.MaxMultipartMemory = 8 << 20

	// Global middleware
	if cfg.RollbarToken != "" {
		router.Use(rollbarRecoveryMiddleware())
	}
	router.Use(gin.Recovery())
	router.Use(middleware.RequestLogger())
	// Deadlines must be set before the gzip middleware wraps the writer: the
	// raw writer is the one that supports SetWriteDeadline.
	router.Use(middleware.RequestDeadlines())
	router.Use(middleware.CORS(cfg.AllowedOrigins))
	router.Use(gzip.Gzip(gzip.DefaultCompression))

	// Serve uploaded files
	// Verify that StoragePath is correct; it's usually an absolute path or relative to CWD
	// We want to serve /uploads from {StoragePath}/uploads
	router.Static("/uploads", cfg.StoragePath+"/uploads")
	// Payment receipts are stored directly under {StoragePath}/receipts and
	// reported as /receipts/<document path> by the payment response DTO.
	router.Static("/receipts", cfg.StoragePath+"/receipts")

	// Public seller referral links: resolve, record the visit and redirect with
	// the signed 30-day attribution. 60 requests per minute per IP.
	router.GET("/r/:guid", rateLimit(60, time.Minute), h.Referral.Redirect)

	// API v1 routes
	v1 := router.Group("/api/v1")

	// Bound the bytes read from JSON request bodies (zip-bomb-free, memory
	// predictable). Multipart uploads are exempt: each upload endpoint already
	// applies its own MaxBytesReader and per-file limits.
	v1.Use(middleware.BodyLimit(cfg.MaxJSONBodyBytes))
	{
		// Redirect root to swagger
		router.GET("/", func(c *gin.Context) {
			c.Redirect(http.StatusMovedPermanently, "/swagger/index.html")
		})

		// Swagger documentation
		router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

		// Health check (public)
		v1.GET("/health", h.Health.Index)

		// Branding (public read; writes are admin-only below)
		v1.GET("/branding", h.Branding.Show)

		// General settings (public read; writes are admin-only below)
		v1.GET("/settings", h.Settings.Show)

		// Active financing banks (public read; the admin catalog is below).
		v1.GET("/public/banks", h.Bank.PublicIndex)

		// Authentication (public)
		auth := v1.Group("/auth")
		{
			auth.POST("/login", h.Auth.Login)
			auth.POST("/refresh", h.Auth.Refresh)
			auth.POST("/logout", h.Auth.Logout)
		}

		// Password recovery (public)
		v1.POST("/users/send_recovery_code", h.User.SendRecoveryCode)
		v1.POST("/users/verify_recovery_code", h.User.VerifyRecoveryCode)
		v1.POST("/users/update_password_with_code", h.User.UpdatePasswordWithCode)

		// Public customer portal catalog (no auth; 60 req/min per IP)
		public := v1.Group("/public")
		public.Use(rateLimit(60, time.Minute))
		{
			public.GET("/projects", h.Public.ListProjects)
			// The plan preview the portals show while the buyer tunes the plan.
			public.GET("/financing/preview", h.Financing.Show)
			public.GET("/projects/:guid", h.Public.ShowProject)
			public.GET("/projects/:guid/lots", h.Public.ListLots)
			public.GET("/projects/:guid/lots/:lot_guid", h.Public.ShowLot)
			public.GET("/projects/:guid/payment-instructions", h.Public.PaymentInstructions)
			public.GET("/projects/:guid/drawings", h.Public.ListDrawings)
			public.GET("/projects/:guid/photos", h.Public.ListProjectPhotos)
			public.GET("/projects/:guid/lots/:lot_guid/photos", h.Public.ListLotPhotos)
			public.GET("/sellers", h.Seller.PublicIndex)

			// Guest reservation creation is tighter: 5 per IP per hour.
			public.POST("/projects/:guid/lots/:lot_guid/contracts",
				middleware.OptionalAuth(cfg.JWTSecret),
				rateLimit(5, time.Hour),
				h.Contract.CreateGuest,
			)

			// Record a referral visit without redirecting (60 req/min via the
			// group rate limit).
			public.POST("/referrals/:guid/visit", h.Referral.Visit)

			// The wizard uploads the reservation voucher before the guest has
			// a session; only pending reservation payments are accepted.
			public.POST("/payments/:payment_id/upload_receipt",
				rateLimit(10, time.Minute),
				h.Payment.UploadPublicReservationReceipt,
			)

			// Resend the account setup email for a guest reservation.
			public.POST("/reservations/:guid/resend-access",
				rateLimit(5, time.Hour),
				h.Contract.ResendGuestAccess,
			)
		}

		// Protected routes (requires authentication)
		protected := v1.Group("")
		protected.Use(middleware.Auth(cfg.JWTSecret))
		{
			// Contract tracking by public GUID (owner/admin/seller checked in the handler).
			protected.GET("/contracts/:guid", h.Contract.ShowByGUID)
			// Customer-requested early payment (partial or full capital payment).
			protected.POST("/contracts/:guid/prepayments", h.Contract.RequestPrepayment)
			// Identity document files. They are private: no static route serves
			// them, and the handler checks the admin/seller scope of the
			// document before streaming it.
			protected.GET("/identity_documents/:id/content", h.IdentityDocument.Content)
			protected.GET("/identity_documents/:id/preview", h.IdentityDocument.Preview)

			// Admin-only routes (strict boundary). Audits, analytics and the
			// commission read endpoints stay in the sellerAdmin group below so
			// sellers keep their existing access; collaborators are excluded
			// from both groups.
			admin := protected.Group("")
			admin.Use(middleware.RequireAdmin())
			{
				// User restore and score override remain administrator-only.
				admin.POST("/users/:user_id/restore", h.User.Restore)
				admin.PATCH("/users/:user_id/score", h.Score.Override)

				// Job status (admin only)
				admin.GET("/jobs/status", h.Job.Status)

				// Recover reservations left without a seller when the automatic
				// pool was empty (admin only).
				admin.POST("/assignments/backfill", h.Assignment.BackfillUnassigned)

				// Commission rules and per-seller exceptions (admin only; the
				// read-only rules endpoint is also available to sellers below).
				admin.PUT("/commissions/rules", h.Commission.UpdateRules)
				admin.GET("/commissions/exceptions", h.Commission.ListExceptions)
				admin.POST("/commissions/exceptions", h.Commission.UpsertException)
				admin.DELETE("/commissions/exceptions/:id", h.Commission.DeleteException)
				// Apply a commission credit generated by a cancelled contract.
				admin.POST("/commissions/credits/:id/apply", h.Commission.ApplyCredit)

				// Commission payout is part of the excluded Comisiones module.
				admin.PATCH("/contracts/:guid/commission/pay", h.Contract.PayCommission)
				admin.GET("/contracts/:guid/commission/payout-preview", h.Contract.PreviewCommissionPayout)

				// Historical-sale validation (admin only). Validation never
				// creates a reservation.
				admin.POST("/historical_sales/:id/validate", h.HistoricalSale.Validate)
				admin.POST("/historical_sales/:id/reject", h.HistoricalSale.Reject)
			}

			// Operational routes for administrators and collaborators.
			adminCollaborator := protected.Group("")
			adminCollaborator.Use(middleware.RequireAdminOrCollaborator())
			{
				// User management (PUT /users/:user_id is below for admin,
				// collaborator or owner).
				adminCollaborator.DELETE("/users/:user_id", h.User.Delete)
				adminCollaborator.PUT("/users/:user_id/toggle_status", h.User.ToggleStatus)

				// Seller client portfolio: listing and reassignment.
				// /users/clients is the unfiltered book (all sellers).
				adminCollaborator.GET("/users/clients", h.User.AllClients)
				adminCollaborator.GET("/users/:user_id/clients", h.User.Clients)
				adminCollaborator.POST("/users/:user_id/clients/reassign", h.User.ReassignClients)

				// Identity documents of a person. The upload replaces the
				// document; the listing is registered in the staff read group.
				adminCollaborator.POST("/users/:user_id/identity_documents", h.IdentityDocument.UploadForUser)

				// Contract lifecycle (admin and collaborator)
				adminCollaborator.DELETE("/projects/:project_id/lots/:lot_id/contracts/:contract_id", h.Contract.Delete)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/approve", h.Contract.Approve)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/reject", h.Contract.Reject)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/cancel", h.Contract.Cancel)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/schedule/repair", h.Contract.RepairSchedule)
				adminCollaborator.GET("/contracts/:guid/assignments", h.Contract.Assignments)
				adminCollaborator.POST("/contracts/:guid/assignments", h.Contract.Reassign)
				adminCollaborator.POST("/contracts/:guid/reminder", h.Contract.SendReminder)
				adminCollaborator.PATCH("/contracts/:guid/conditions", h.Contract.AdjustConditions)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/capital_repayment", h.Contract.CapitalRepayment)

				// Payment approval/rejection/undo (admin and collaborator)
				adminCollaborator.POST("/payments/:payment_id/approve", h.Payment.Approve)
				adminCollaborator.POST("/payments/:payment_id/reject", h.Payment.Reject)
				adminCollaborator.POST("/payments/:payment_id/undo", h.Payment.Undo)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/approve", h.Payment.ApproveByContract)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/reject", h.Payment.RejectByContract)

				// Project management (admin and collaborator)
				adminCollaborator.POST("/projects", h.Project.Create)
				adminCollaborator.PUT("/projects/:project_id", h.Project.Update)
				adminCollaborator.DELETE("/projects/:project_id", h.Project.Delete)
				adminCollaborator.POST("/projects/:project_id/approve", h.Project.Approve)
				adminCollaborator.POST("/projects/:project_id/publish", h.Project.Publish)
				adminCollaborator.POST("/projects/:project_id/unpublish", h.Project.Unpublish)
				adminCollaborator.POST("/projects/import", h.Project.Import)
				adminCollaborator.GET("/projects/import/template", h.Project.ImportTemplate)

				// Lot management (admin and collaborator)
				adminCollaborator.POST("/projects/:project_id/lots", h.Lot.Create)
				adminCollaborator.PUT("/projects/:project_id/lots/:lot_id", h.Lot.Update)
				adminCollaborator.DELETE("/projects/:project_id/lots/:lot_id", h.Lot.Delete)

				// Branding (admin and collaborator)
				adminCollaborator.PUT("/branding", h.Branding.Update)
				adminCollaborator.POST("/branding/logo", h.Branding.UploadLogo)
				adminCollaborator.DELETE("/branding/logo", h.Branding.DeleteLogo)

				// General settings (admin and collaborator)
				adminCollaborator.PUT("/settings", h.Settings.Update)

				// Financing bank registry (admin and collaborator)
				adminCollaborator.GET("/banks", h.Bank.Index)
				adminCollaborator.POST("/banks", h.Bank.Create)
				adminCollaborator.PATCH("/banks/:id", h.Bank.Update)
				adminCollaborator.DELETE("/banks/:id", h.Bank.Delete)

				// Project media (admin and collaborator)
				adminCollaborator.GET("/projects/:project_id/drawings", h.Media.ListDrawings)
				adminCollaborator.POST("/projects/:project_id/drawings", h.Media.UploadDrawings)
				adminCollaborator.PATCH("/drawings/:drawing_id", h.Media.UpdateDrawing)
				adminCollaborator.DELETE("/drawings/:drawing_id", h.Media.DeleteDrawing)
				adminCollaborator.POST("/projects/:project_id/photos", h.Media.UploadProjectPhotos)
				adminCollaborator.GET("/projects/:project_id/photos", h.Media.ListProjectPhotos)
				adminCollaborator.PATCH("/project-photos/:photo_id", h.Media.UpdateProjectPhoto)
				adminCollaborator.DELETE("/project-photos/:photo_id", h.Media.DeleteProjectPhoto)
				adminCollaborator.POST("/projects/:project_id/lots/:lot_id/photos", h.Media.UploadLotPhotos)
				adminCollaborator.GET("/projects/:project_id/lots/:lot_id/photos", h.Media.ListLotPhotos)
				adminCollaborator.PATCH("/photos/:photo_id", h.Media.UpdateLotPhoto)
				adminCollaborator.DELETE("/photos/:photo_id", h.Media.DeleteLotPhoto)

				// Project payment instructions (admin and collaborator)
				adminCollaborator.GET("/projects/:project_id/payment-instructions", h.Instructions.Index)
				adminCollaborator.POST("/projects/:project_id/payment-instructions", h.Instructions.Create)
				adminCollaborator.PATCH("/projects/:project_id/payment-instructions/:instruction_id", h.Instructions.Update)
				adminCollaborator.DELETE("/projects/:project_id/payment-instructions/:instruction_id", h.Instructions.Delete)

				// Identity-document upload for a contract (admin and
				// collaborator); listing stays in the staff read group.
				adminCollaborator.POST("/contracts/:guid/identity_documents", h.IdentityDocument.UploadForContract)
			}

			// User data access (Admin, Collaborator, Seller, or Owner)
			userData := protected.Group("/users/:user_id")
			userData.Use(middleware.RequireAdminSellerOrOwner())
			{
				userData.GET("", h.User.Show)
				userData.GET("/contracts", h.User.Contracts)
				userData.GET("/payments", h.User.Payments)
				userData.GET("/payment_history", h.User.PaymentHistory)
				userData.GET("/summary", h.User.Summary)
				userData.GET("/notifications", h.Notification.IndexByUser)
				// Customer document downloads (owner-scoped by RequireAdminSellerOrOwner
				// and a contract ownership check inside the handlers).
				userData.GET("/promise_contract_pdf", h.User.PromiseContractPDF)
				userData.GET("/customer_record_pdf", h.User.CustomerRecordPDF)
				userData.GET("/balance_pdf", h.User.BalancePDF)
			}

			// Staff read routes (admin, collaborator, seller). Sellers keep their
			// list/create restrictions: the users handler forces role=user on
			// the list and only allows creating customers.
			staff := protected.Group("")
			staff.Use(middleware.RequireRole(models.RoleAdmin, models.RoleCollaborator, models.RoleSeller))
			{
				// Users list, statistics and creation.
				staff.GET("/users", h.User.Index)
				staff.GET("/users/stats", h.User.Stats)
				staff.POST("/users", h.User.Create)

				// Active sellers for reservation assignment and seller pickers.
				staff.GET("/sellers", h.Seller.Index)

				// Contract viewing.
				staff.GET("/contracts", h.Contract.Index)
				staff.GET("/contracts/stats", h.Contract.GetStats)
				staff.GET("/projects/:project_id/lots/:lot_id/contracts/:contract_id", h.Contract.Show)
				staff.GET("/projects/:project_id/lots/:lot_id/contracts/:contract_id/ledger", h.Contract.Ledger)

				// Identity documents of the applicant. Sellers reach them only
				// for the contracts in their scope; admins and collaborators
				// read every record. The check lives in the handler.
				staff.GET("/users/:user_id/identity_documents", h.IdentityDocument.ListByUser)
				staff.GET("/contracts/:guid/identity_documents", h.IdentityDocument.ListByContract)
				staff.GET("/contracts/:guid/legacy_documents/:document_id/content", h.IdentityDocument.LegacyContent)

				// Payment viewing.
				staff.GET("/payments", h.Payment.Index)
				staff.GET("/payments/statistics", h.Payment.Statistics)
				staff.GET("/payments/stats", h.Payment.Stats)
				staff.GET("/payments/:payment_id", h.Payment.Show)
				staff.GET("/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments", h.Payment.IndexByContract)
				staff.GET("/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id", h.Payment.ShowByContract)

				// Project/Lot viewing.
				staff.GET("/projects", h.Project.Index)
				staff.GET("/projects/:project_id", h.Project.Show)
				staff.GET("/projects/:project_id/lots", h.Lot.Index)
				staff.GET("/projects/:project_id/lots/:lot_id", h.Lot.Show)

				// Non-commission reports (the commissions reports stay in the
				// sellerAdmin group below).
				staff.GET("/reports/operations_export", h.ReportExport.Operations)
				staff.GET("/reports/overdue_export", h.ReportExport.Overdue)
				staff.GET("/reports/income_flow_export", h.ReportExport.IncomeFlow)
				staff.GET("/reports/user_balance_pdf", h.Report.UserBalancePDF)
				staff.GET("/reports/user_promise_contract_pdf", h.Report.UserPromiseContractPDF)
				staff.GET("/reports/user_rescission_contract_pdf", h.Report.UserRescissionContractPDF)
				staff.GET("/reports/user_information_pdf", h.Report.UserInformationPDF)
				staff.GET("/reports/customer_record_pdf", h.Report.CustomerRecordPDF)
			}

			// Seller + Admin routes (seller workspace). Audits, analytics and
			// commission reads keep their existing admin/seller access, which
			// also keeps collaborators out.
			sellerAdmin := protected.Group("")
			sellerAdmin.Use(middleware.RequireRole("admin", "seller"))
			{
				// Seller assignment inbox.
				sellerAdmin.GET("/assignments/pending", h.Assignment.Pending)
				sellerAdmin.POST("/assignments/:id/accept", h.Assignment.Accept)
				sellerAdmin.POST("/assignments/:id/reject", h.Assignment.Reject)

				// Seller referral metrics.
				sellerAdmin.GET("/vendedor/referrals", h.Referral.Metrics)
				sellerAdmin.GET("/vendedor/referrals/reservations", h.Referral.Reservations)

				// Commission rules are readable by sellers (the historical-sale
				// form shows the default rate); writes are admin-only.
				sellerAdmin.GET("/commissions/rules", h.Commission.ShowRules)
				// Sellers only receive their own credits; admins receive all.
				sellerAdmin.GET("/commissions/credits", h.Commission.ListCredits)

				// Historical sales: sellers manage their own records, admins can
				// list every record. Validation is admin-only (above).
				sellerAdmin.GET("/historical_sales", h.HistoricalSale.Index)
				sellerAdmin.GET("/historical_sales/:id", h.HistoricalSale.Show)
				sellerAdmin.POST("/historical_sales", h.HistoricalSale.Create)
				sellerAdmin.PUT("/historical_sales/:id", h.HistoricalSale.Update)
				sellerAdmin.POST("/historical_sales/import", h.HistoricalSale.Import)
				sellerAdmin.GET("/historical_sales/import/template", h.HistoricalSale.ImportTemplate)
				sellerAdmin.POST("/historical_sales/:id/evidence", h.HistoricalSale.UploadEvidence)
				sellerAdmin.GET("/historical_sales/:id/evidence", h.HistoricalSale.DownloadEvidence)

				// Analytics (seller can view analytics)
				analytics := sellerAdmin.Group("/analytics")
				{
					analytics.GET("/overview", h.Analytics.Overview)
					analytics.GET("/distribution", h.Analytics.Distribution)
					analytics.GET("/performance", h.Analytics.Performance)
					analytics.GET("/sellers", h.Analytics.Sellers)
				}

				// Commission reports and the seller dashboard.
				sellerAdmin.GET("/reports/commissions_export", h.ReportExport.Commissions)
				sellerAdmin.GET("/reports/commissions", h.Report.Commissions)
				sellerAdmin.GET("/dashboard/seller", h.Report.SellerDashboard)

				// Audits (seller can view audit logs)
				sellerAdmin.GET("/audits", h.Audit.Index)
			}

			// All authenticated users (personal data access)
			// Profile update: admin, collaborator or profile owner (the handler
			// enforces the administrator/self target policy for collaborators).
			protected.PUT("/users/:user_id", middleware.RequireAdminOrOwner(), h.User.Update)
			// User can change their own password
			protected.PATCH("/users/:user_id/change_password", h.User.ChangePassword)
			// Customer portal first login: password change for the authenticated user.
			protected.POST("/auth/change_password", h.User.ChangeOwnPassword)
			protected.POST("/users/:user_id/resend_confirmation", h.User.ResendConfirmation)
			protected.PATCH("/users/:user_id/update_locale", h.User.UpdateLocale)
			protected.POST("/users/:user_id/picture", h.User.UploadProfilePicture)

			// Contract creation (users can create their own contracts)
			protected.POST("/projects/:project_id/lots/:lot_id/contracts", h.Contract.Create)
			protected.PATCH("/projects/:project_id/lots/:lot_id/contracts/:contract_id", h.Contract.Update)

			// Payment receipt upload (users can upload their own receipts)
			protected.POST("/payments/:payment_id/upload_receipt", h.Payment.UploadReceipt)
			protected.POST("/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/upload_receipt", h.Payment.UploadReceiptByContract)
			protected.GET("/payments/:payment_id/download_receipt", h.Payment.DownloadReceipt)

			// Notifications (users can manage their own notifications)
			// Static route first so "mark_all_as_read" is not matched as :notification_id
			notifications := protected.Group("/notifications")
			{
				notifications.GET("", h.Notification.Index)
				notifications.POST("/mark_all_as_read", h.Notification.MarkAllAsRead)
				notifications.POST("/:notification_id/mark_as_read", h.Notification.MarkAsRead)
				notifications.GET("/:notification_id", h.Notification.Show)
				notifications.DELETE("/:notification_id", h.Notification.Delete)
			}
		}
	}

	return router
}

func scheduleJobs(worker *jobs.Worker, svcs *services.Services, backfillRunner *backfills.Runner, backfillRegistry *backfills.Registry) {
	// Run pending data backfills asynchronously so they never delay the HTTP
	// server. Each task is recorded in backfill_runs and skipped after a
	// successful run. The advisory lock keeps a second replica from running the
	// same pending tasks while the first one is still working.
	worker.EnqueueAsync(func(ctx context.Context) error {
		return worker.WithJobLock("startup_backfill", func() error {
			for _, result := range backfillRunner.RunPending(ctx, backfillRegistry) {
				if result.Err != nil {
					logger.Error("Backfill failed", "task", result.Task.Name, "version", result.Task.Version, "error", result.Err)
					continue
				}
				if result.Skipped {
					logger.Debug("Backfill already completed", "task", result.Task.Name, "version", result.Task.Version)
					continue
				}
				logger.Info("Backfill completed", "task", result.Task.Name, "version", result.Task.Version, "rows", result.Run.RowsAffected)
			}
			return nil
		})
	})

	// Use ScheduleEveryImmediate(Jitter) so jobs run once soon after startup
	// (e.g. after Railway deploy/restart), then at the given interval. Plain
	// ScheduleEvery would wait for the first interval before running, so with
	// restarts or long intervals (8h, 12h) jobs might never run.
	//
	// Heavy jobs get a randomized first-run delay (up to 90s) instead of all
	// firing in the same second: on a 1 GB container the simultaneous startup
	// scans were themselves a memory spike, and the jitter also desynchronizes
	// replicas. First runs may therefore land up to 90s late - deliberate, do
	// not "fix" it back to immediate.

	// Check overdue payments every 12 hours
	worker.ScheduleEveryImmediateJitter("overdue_payments", 12*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Checking overdue payments...")
		// 1. Calculate and apply overdue interest
		if err := svcs.Payment.CalculateOverdueInterest(ctx); err != nil {
			logger.Error("Error calculating overdue interest", "error", err)
		}

		// 2. Send notifications
		return svcs.Payment.CheckOverduePayments(ctx)
	})

	// Update credit scores every 8 hours
	worker.ScheduleEveryImmediateJitter("credit_scores", 8*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Updating credit scores...")
		return svcs.CreditScore.UpdateAllScores(ctx)
	})

	// Release unpaid reservations every 8 hours
	worker.ScheduleEveryImmediateJitter("release_unpaid_reservations", 8*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Releasing unpaid reservations...")
		return svcs.Contract.ReleaseUnpaidReservations(ctx)
	})

	// Nudge customers whose 48h hold is about to expire without a voucher.
	worker.ScheduleEveryImmediateJitter("reservation_voucher_reminders", 8*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Sending reservation voucher reminders...")
		return svcs.Contract.SendReservationVoucherReminders(ctx)
	})

	// Daily payment reminder emails for active users with active contracts
	worker.ScheduleEveryImmediateJitter("payment_reminder_emails", 24*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Sending daily payment reminder emails...")
		if err := svcs.Payment.SendDailyPaymentReminderEmails(ctx); err != nil {
			return err
		}
		return svcs.Payment.SendDailyUpcomingPaymentReminderEmails(ctx)
	})

	// Expire overdue pending assignments and reassign the reservation every 5
	// minutes. Runs once on startup to catch downtime.
	worker.ScheduleEveryImmediateJitter("expire_overdue_seller_assignments", 5*time.Minute, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Expiring overdue seller assignments...")
		return svcs.Assignment.ExpireOverdue(ctx)
	})

	// Nightly seller score recomputation from the 90-day assignment window.
	worker.ScheduleEveryImmediateJitter("seller_score_recompute", 24*time.Hour, 90*time.Second, func(ctx context.Context) error {
		logger.Debug("[Job] Recomputing seller scores...")
		return svcs.Score.RecomputeAll(ctx)
	})

	logger.Info("Scheduled recurring jobs")
}

// flushRollbar blocks until queued Rollbar items are sent. It is safe to call
// when reporting is disabled.
func flushRollbar() {
	rollbar.Wait()
}

// rollbarRecoveryMiddleware catches panics and reports them to Rollbar before
// re-panicking so gin.Recovery() writes the 500 response.
//
// The SDK only captures a stack trace when the reported value implements error,
// and treats a bare string as a message without one. Panic values are therefore
// normalized to errors so panic("boom") is still reported with useful context
// (plain string or non-error panics would otherwise lose the stack trace).
func rollbarRecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			r := recover()
			if r == nil {
				return
			}

			err, ok := r.(error)
			if !ok {
				err = fmt.Errorf("panic: %v", r)
			}

			extras := map[string]interface{}{
				"method":     c.Request.Method,
				"path":       c.Request.URL.Path,
				"route":      c.FullPath(),
				"ip":         c.ClientIP(),
				"user_agent": c.Request.UserAgent(),
			}
			if userID, exists := c.Get("userID"); exists {
				extras["user_id"] = userID
			}
			if userRole, exists := c.Get("userRole"); exists {
				extras["user_role"] = userRole
			}

			rollbar.ErrorWithExtras(rollbar.ERR, err, extras)

			// Re-panic so Gin's recovery handles the response.
			panic(r)
		}()
		c.Next()
	}
}
