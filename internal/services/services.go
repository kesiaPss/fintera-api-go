package services

import (
	"context"

	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/storage"
	"gorm.io/gorm"
)

// Services holds all service instances
type Services struct {
	Auth           *AuthService
	User           *UserService
	Project        *ProjectService
	Lot            *LotService
	Contract       *ContractService
	Payment        *PaymentService
	Notification   *NotificationService
	Report         *ReportService
	Audit          *AuditService
	CreditScore    *CreditScoreService
	Email          *EmailService
	Analytics      *AnalyticsService
	ReportExport   *ReportExportService
	Job            *JobService
	Branding       *BrandingService
	Settings       *GeneralSettingsService
	Public         *PublicCatalogService
	Media          *MediaService
	Instructions   *ProjectPaymentInstructionService
	Referral       *ReferralService
	Assignment     *AssignmentService
	Score          *ScoreService
	Seller         *SellerService
	Commission     *CommissionService
	HistoricalSale *HistoricalSaleService
	// IdentityDocument serves the DNI and the RTN of a person.
	IdentityDocument *IdentityDocumentService
	// Bank is the financing bank registry.
	Bank *BankService
}

// NewServices creates all service instances
func NewServices(repos *repository.Repositories, worker *jobs.Worker, storage *storage.LocalStorage, cfg *config.Config, db *gorm.DB) *Services {
	notificationSvc := NewNotificationService(repos.Notification, repos.User)
	emailSvc := NewEmailService(cfg)
	// Emails render the admin-configured application name; without this the
	// service falls back to models.DefaultAppName.
	emailSvc.SetBrandingRepository(repos.Branding)
	auditSvc := NewAuditService(db) // Create AuditService instance

	// Create ImageService
	imageSvc := NewImageService(cfg.StoragePath + "/uploads")

	analyticsSvc := NewAnalyticsService(repos.Analytics, repos.Project, notificationSvc, repos.User)
	jobSvc := NewJobService(worker)

	contractSvc := NewContractService(repos.Contract, repos.Lot, repos.User, repos.Payment, repos.Ledger, notificationSvc, emailSvc, auditSvc, worker)
	sellerSvc := NewSellerService(repos.Seller, repos.Assignment)
	referralSvc := NewReferralService(repos.Referral, repos.Seller, cfg)
	assignmentSvc := NewAssignmentService(repos.Assignment, repos.Contract, repos.User, notificationSvc, auditSvc)
	assignmentSvc.SetCommissionRepo(repos.Commission)
	assignmentSvc.SetTransactionRunner(repos.RunInTx)
	scoreSvc := NewScoreService(repos.Seller, repos.Assignment, auditSvc)
	contractSvc.SetAssignmentServices(referralSvc, assignmentSvc)

	commissionSvc := NewCommissionService(repos.Commission, repos.User, auditSvc)
	referralSvc.SetCommissionService(commissionSvc)
	contractSvc.SetCommissionService(commissionSvc)
	contractSvc.SetTransactionRunner(repos.RunInTx)
	historicalClientSvc := NewHistoricalClientService(repos.User, repos.HistoricalSale)
	historicalSvc := NewHistoricalSaleService(repos.HistoricalSale, commissionSvc, auditSvc, historicalClientSvc)

	userSvc := NewUserService(repos.User, repos.Contract, worker, emailSvc, auditSvc, imageSvc)
	userSvc.SetSellerService(sellerSvc)
	userSvc.SetScoreService(scoreSvc)

	reportSvc := NewReportService(repos.Payment, repos.Contract, repos.User, repos.Instructions)
	reportSvc.SetHistoricalSaleRepository(repos.HistoricalSale)
	reportSvc.SetCommissionRepository(repos.Commission)
	reportSvc.SetScoreService(scoreSvc)
	// PDFs render the admin-configured application name; without this they
	// fall back to models.DefaultAppName.
	reportSvc.SetBrandingRepository(repos.Branding)

	reportExportSvc := NewReportExportService(repos.Analytics, repos.Overdue, repos.Payment, reportSvc, repos.Commission)
	reportExportSvc.SetBrandingRepository(repos.Branding)

	settingsSvc := NewGeneralSettingsService(repos.Settings, auditSvc)
	// Load the configured policy into the process-wide default. Every policy
	// consumer (schedule generator, reminder jobs, email service, release job)
	// reads the snapshot, so it must be populated before the first request.
	_, _ = settingsSvc.Get(context.Background())

	// Identity documents: the DNI and the RTN of a person. Each requirement is
	// configured in the deployment settings; IDENTITY_DOCUMENTS_REQUIRED, when
	// explicitly set, still overrides the pair during the rollout.
	identityDocumentSvc := NewIdentityDocumentService(
		repos.IdentityDocument, repos.Contract, storage, auditSvc,
		cfg.IdentityDocumentsRequired, cfg.IdentityDocumentsRequiredSet,
	)
	contractSvc.SetIdentityDocumentService(identityDocumentSvc)

	bankSvc := NewBankService(repos.Bank, auditSvc)
	contractSvc.SetBankService(bankSvc)
	paymentSvc := NewPaymentService(repos.Payment, repos.Contract, repos.Lot, repos.Ledger, contractSvc, notificationSvc, emailSvc, auditSvc, storage, worker)
	paymentSvc.SetBankService(bankSvc)
	// Payment state changes (approve/reject/undo) run inside one transaction
	// with the contract and payment rows locked, so concurrent requests cannot
	// double-apply a ledger credit.
	paymentSvc.SetTransactionRunner(repos.RunInTx)

	return &Services{
		Auth:             NewAuthService(repos.User, repos.RefreshToken, cfg),
		User:             userSvc,
		Project:          NewProjectService(repos.Project, repos.Lot, auditSvc),
		Lot:              NewLotService(repos.Lot, repos.Project, auditSvc),
		Contract:         contractSvc,
		Payment:          paymentSvc,
		Notification:     notificationSvc,
		Report:           reportSvc,
		Audit:            auditSvc, // Assign AuditService
		CreditScore:      NewCreditScoreService(repos.User, repos.Contract, repos.Payment),
		Email:            emailSvc,
		Analytics:        analyticsSvc,
		ReportExport:     reportExportSvc,
		Job:              jobSvc,
		Branding:         NewBrandingService(repos.Branding, storage, auditSvc),
		Settings:         settingsSvc,
		Public:           NewPublicCatalogService(repos.Project, repos.Lot, repos.Instructions),
		Media:            NewMediaService(repos.Drawings, repos.ProjectPhoto, repos.LotPhoto, repos.Project, repos.Lot, storage, auditSvc),
		Instructions:     NewProjectPaymentInstructionService(repos.Instructions, repos.Project, auditSvc),
		Referral:         referralSvc,
		Assignment:       assignmentSvc,
		Score:            scoreSvc,
		Seller:           sellerSvc,
		Commission:       commissionSvc,
		HistoricalSale:   historicalSvc,
		IdentityDocument: identityDocumentSvc,
		Bank:             bankSvc,
	}
}
