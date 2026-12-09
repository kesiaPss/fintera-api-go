package handlers

import (
	"github.com/sjperalta/fintera-api/internal/services"
	"github.com/sjperalta/fintera-api/internal/storage"
)

// Handlers holds all handler instances
type Handlers struct {
	Health           *HealthHandler
	Auth             *AuthHandler
	User             *UserHandler
	Project          *ProjectHandler
	Lot              *LotHandler
	Contract         *ContractHandler
	Payment          *PaymentHandler
	Notification     *NotificationHandler
	Report           *ReportHandler
	ReportExport     *ReportExportHandler
	Audit            *AuditHandler
	Analytics        *AnalyticsHandler
	Job              *JobHandler
	Branding         *BrandingHandler
	Settings         *GeneralSettingsHandler
	Public           *PublicHandler
	Media            *MediaHandler
	Instructions     *PaymentInstructionHandler
	Referral         *ReferralHandler
	Assignment       *AssignmentHandler
	Score            *ScoreHandler
	Seller           *SellerHandler
	Commission       *CommissionHandler
	HistoricalSale   *HistoricalSaleHandler
	IdentityDocument *IdentityDocumentHandler
	Financing        *FinancingPreviewHandler
	Bank             *BankHandler
}

// NewHandlers creates all handler instances
func NewHandlers(svcs *services.Services, storage *storage.LocalStorage) *Handlers {
	financing := NewFinancingPreviewHandler(services.NewPaymentScheduleService())
	financing.SetServices(svcs.Project, svcs.Bank)

	return &Handlers{
		Health:           NewHealthHandler(),
		Auth:             NewAuthHandler(svcs.Auth),
		User:             NewUserHandler(svcs.User, svcs.Payment, svcs.Contract, svcs.Report),
		Project:          NewProjectHandler(svcs.Project, svcs.Media),
		Lot:              NewLotHandler(svcs.Lot),
		Contract:         NewContractHandler(svcs.Contract, storage),
		Payment:          NewPaymentHandler(svcs.Payment, storage),
		Notification:     NewNotificationHandler(svcs.Notification),
		Report:           NewReportHandler(svcs.Report),
		ReportExport:     NewReportExportHandler(svcs.ReportExport),
		Audit:            NewAuditHandler(svcs.Audit), // Pass AuditService
		Analytics:        NewAnalyticsHandler(svcs.Analytics),
		Job:              NewJobHandler(svcs.Job),
		Branding:         NewBrandingHandler(svcs.Branding),
		Settings:         NewGeneralSettingsHandler(svcs.Settings),
		Public:           NewPublicHandler(svcs.Public, svcs.Media),
		Financing:        financing,
		Media:            NewMediaHandler(svcs.Media),
		Instructions:     NewPaymentInstructionHandler(svcs.Instructions),
		Referral:         NewReferralHandler(svcs.Referral),
		Assignment:       NewAssignmentHandler(svcs.Assignment),
		Score:            NewScoreHandler(svcs.Score),
		Seller:           NewSellerHandler(svcs.Seller),
		Commission:       NewCommissionHandler(svcs.Commission),
		HistoricalSale:   NewHistoricalSaleHandler(svcs.HistoricalSale, storage),
		IdentityDocument: NewIdentityDocumentHandler(svcs.IdentityDocument),
		Bank:             NewBankHandler(svcs.Bank),
	}
}
