package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/storage"
	"github.com/sjperalta/fintera-api/pkg/logger"
)

// RevenuePoint represents a data point in the revenue chart
type RevenuePoint struct {
	Date   string  `json:"date"`
	Amount float64 `json:"amount"`
}

type UserFinancingSummary struct {
	Balance   float64 `json:"balance"`
	TotalDue  float64 `json:"totalDue"`
	TotalFees float64 `json:"totalFees"`
	Currency  string  `json:"currency"`
}

// Receipt bank validation errors.
var (
	ErrReceiptBankRequired = errors.New("el comprobante requiere el banco de origen")
	ErrReceiptBankInvalid  = errors.New("la referencia bancaria del comprobante no es válida")
)

type PaymentService struct {
	repo            repository.PaymentRepository
	contractRepo    repository.ContractRepository
	lotRepo         repository.LotRepository
	ledgerRepo      repository.LedgerRepository
	contractSvc     *ContractService
	notificationSvc *NotificationService
	emailSvc        *EmailService
	auditSvc        *AuditService
	storage         *storage.LocalStorage
	worker          *jobs.Worker
	bankSvc         *BankService
}

func NewPaymentService(
	repo repository.PaymentRepository,
	contractRepo repository.ContractRepository,
	lotRepo repository.LotRepository,
	ledgerRepo repository.LedgerRepository,
	contractSvc *ContractService,
	notificationSvc *NotificationService,
	emailSvc *EmailService,
	auditSvc *AuditService,
	storage *storage.LocalStorage,
	worker *jobs.Worker,
) *PaymentService {
	return &PaymentService{
		repo:            repo,
		contractRepo:    contractRepo,
		lotRepo:         lotRepo,
		ledgerRepo:      ledgerRepo,
		contractSvc:     contractSvc,
		notificationSvc: notificationSvc,
		emailSvc:        emailSvc,
		auditSvc:        auditSvc,
		storage:         storage,
		worker:          worker,
	}
}

// SetBankService wires the financing bank registry. Keeping it as a setter
// preserves the constructor used by focused unit tests.
func (s *PaymentService) SetBankService(bank *BankService) {
	s.bankSvc = bank
}

func (s *PaymentService) FindByID(ctx context.Context, id uint) (*models.Payment, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *PaymentService) FindByContract(ctx context.Context, contractID uint) ([]models.Payment, error) {
	return s.repo.FindByContract(ctx, contractID)
}

func (s *PaymentService) List(ctx context.Context, query *repository.ListQuery) ([]models.Payment, int64, error) {
	return s.repo.List(ctx, query)
}

// ensureReservationContractApproved enforces the review order: the contract
// must be approved before its reservation payment can be accepted.
func (s *PaymentService) ensureReservationContractApproved(ctx context.Context, payment *models.Payment) error {
	if payment.PaymentType != models.PaymentTypeReservation {
		return nil
	}

	contract, err := s.contractRepo.FindByID(ctx, payment.ContractID)
	if err != nil {
		return fmt.Errorf("failed to load contract: %w", err)
	}
	if contract == nil || contract.Status != models.ContractStatusApproved {
		return ErrContractNotApproved
	}

	return nil
}

func (s *PaymentService) Approve(ctx context.Context, id uint, amount, interestAmount, paidAmount float64, actorID uint, ip, userAgent string) (*models.Payment, error) {
	payment, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !payment.MayApprove() {
		return nil, ErrInvalidState
	}

	if err := s.ensureReservationContractApproved(ctx, payment); err != nil {
		return nil, err
	}

	paidAmount = payment.EffectivePaidAmount(paidAmount)

	now := time.Now()
	paymentDate := payment.EffectivePaymentDate(now)
	payment.Status = models.PaymentStatusPaid
	payment.PaidAmount = &paidAmount
	payment.PaymentDate = &paymentDate
	payment.ApprovedAt = &now
	payment.ApprovedByUserID = &actorID

	if err := s.repo.Update(ctx, payment); err != nil {
		return nil, err
	}

	// Calculate and handle excess amount
	expectedTotal := payment.Amount
	if payment.InterestAmount != nil {
		expectedTotal += *payment.InterestAmount
	}
	extraAmount := paidAmount - expectedTotal

	// A capital repayment applies the whole approved amount to pending
	// installments. A regular payment only applies the amount that exceeds its
	// own obligation.
	isCapitalRepayment := payment.PaymentType == models.PaymentTypeCapitalRepayment
	capitalRepayment := 0.0
	switch {
	case isCapitalRepayment:
		capitalRepayment = paidAmount
		if err := s.applyToPendingInstallments(ctx, payment, paidAmount); err != nil {
			return nil, err
		}
	case extraAmount > 0:
		capitalRepayment = extraAmount
		if err := s.applyToPendingInstallments(ctx, payment, extraAmount); err != nil {
			return nil, err
		}
	}

	desc := "Pago Recibido"
	if payment.Description != nil {
		desc = fmt.Sprintf("Pago Recibido: %s", *payment.Description)
	}

	// Create ledger entry for payment (credit)
	// 1. Regular Payment (Installment)
	regularAmount := paidAmount - capitalRepayment
	if regularAmount > 0 {
		ledgerEntry := &models.ContractLedgerEntry{
			ContractID:  payment.ContractID,
			PaymentID:   &payment.ID,
			Amount:      regularAmount, // Positive for credit
			Description: desc,
			EntryType:   models.EntryTypePayment,
			EntryDate:   now,
		}

		if err := s.ledgerRepo.Create(ctx, ledgerEntry); err != nil {
			return nil, fmt.Errorf("failed to create ledger entry: %w", err)
		}
	}

	// 2. Prepayment (Capital Repayment)
	if capitalRepayment > 0 {
		capitalDesc := desc + " (Abono a Capital)"
		capitalEntry := &models.ContractLedgerEntry{
			ContractID:  payment.ContractID,
			PaymentID:   &payment.ID,
			Amount:      capitalRepayment,
			Description: capitalDesc,
			EntryType:   models.EntryTypePrepayment,
			EntryDate:   now,
		}

		if err := s.ledgerRepo.Create(ctx, capitalEntry); err != nil {
			return nil, fmt.Errorf("failed to create capital ledger entry: %w", err)
		}
	}

	// Update contract balance and Lot status
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		// Update lot status to financed if this is a reservation payment
		if payment.PaymentType == models.PaymentTypeReservation {
			contract, err := s.contractRepo.FindByID(ctx, payment.ContractID)
			if err == nil {
				lot, err := s.lotRepo.FindByID(ctx, contract.LotID)
				if err == nil {
					lot.Status = models.LotStatusFinanced
					logIgnoredError("mark lot financed after reservation payment", s.lotRepo.Update(ctx, lot))
				}
			}
		}
		return s.updateContractBalance(ctx, payment.ContractID)
	})

	// Notify user
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		contract, _ := s.contractRepo.FindByIDWithDetails(ctx, payment.ContractID)
		if contract != nil {
			// In-app notification
			if err := s.notificationSvc.NotifyUser(ctx, contract.ApplicantUserID,
				"Pago aprobado",
				"Tu pago ha sido aprobado",
				models.NotificationTypePaymentApproved); err != nil {
				return err
			}

			// Email notification
			// We need to ensure payment has contract loaded or passed correctly
			payment.Contract = *contract // Attach Loaded contract
			return s.emailSvc.SendPaymentApproved(ctx, payment)
		}
		return nil
	})

	// Audit log
	logIgnoredError("write payment approve audit log", s.auditSvc.Log(ctx, actorID, "APPROVE", "Payment", payment.ID,
		fmt.Sprintf("Pago de %.2f aprobado para contrato #%d", paidAmount, payment.ContractID), ip, userAgent))

	return payment, nil
}

// applyToPendingInstallments reduces future obligations from the end of the
// schedule so a capital repayment shortens the term instead of paying interest
// ahead of time. Fully covered installments are removed; the last one may be
// reduced. Terminal obligations (full balance, down payment, reservation) are
// marked as paid when covered instead of being deleted.
func (s *PaymentService) applyToPendingInstallments(ctx context.Context, payment *models.Payment, amount float64) error {
	if amount <= 0 {
		return nil
	}

	_, err := applyCapitalToSchedule(ctx, s.repo, payment.ContractID, payment.ID, amount)
	return err
}

func (s *PaymentService) Reject(ctx context.Context, id uint, actorID uint, reason string, ip, userAgent string) (*models.Payment, error) { // Updated signature verification
	payment, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !payment.MayReject() {
		return nil, ErrInvalidState
	}

	payment.Status = models.PaymentStatusRejected
	if reason != "" {
		payment.RejectionReason = &reason
	}

	if err := s.repo.Update(ctx, payment); err != nil {
		return nil, err
	}

	// Notify user (in-app + email with reason)
	paymentAmount := payment.Amount
	paymentDueDate := payment.DueDate.Format("02/01/2006")
	notifyMsg := "Tu pago ha sido rechazado."
	if reason != "" {
		notifyMsg = "Tu pago ha sido rechazado. Razón: " + reason
	}
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		contract, err := s.contractRepo.FindByIDWithDetails(ctx, payment.ContractID)
		if err != nil || contract == nil {
			return err
		}
		if err := s.notificationSvc.NotifyUser(ctx, contract.ApplicantUserID,
			"Pago rechazado",
			notifyMsg,
			models.NotificationTypePaymentRejected); err != nil {
			return err
		}
		return s.emailSvc.SendPaymentRejected(ctx, contract, paymentAmount, paymentDueDate, reason)
	})

	// Audit log
	logIgnoredError("write payment reject audit log", s.auditSvc.Log(ctx, actorID, "REJECT", "Payment", payment.ID,
		fmt.Sprintf("Pago de %.2f rechazado", payment.Amount), ip, userAgent))

	return payment, nil
}

// PaymentReceiptDetails carries the optional collection data a seller enters
// with the receipt. All values are declarations: they do not change the
// contract balance until an admin approves the payment.
type PaymentReceiptDetails struct {
	AuthorizationNumber string
	PayerAccountName    string
	DeclaredAmount      *float64
	PaymentMethod       string
	PaymentDate         *time.Time
	Note                string
	// BankID references the registry bank; BankName is the free-text "other"
	// bank. Exactly one of them is required.
	BankID   *uint
	BankName string
}

func (s *PaymentService) UpdateReceiptPath(ctx context.Context, id uint, path string) error {
	return s.updateReceipt(ctx, id, path, PaymentReceiptDetails{}, 0, false)
}

// ValidateReceiptUpload rejects receipts for payments that no longer accept
// them: already settled payments and contracts with no outstanding balance.
// The reservation of a contract that is still pending is allowed because its
// ledger does not exist yet.
func (s *PaymentService) ValidateReceiptUpload(ctx context.Context, payment *models.Payment) error {
	if payment == nil {
		return fmt.Errorf("pago no encontrado")
	}

	switch payment.Status {
	case models.PaymentStatusPaid, models.PaymentStatusReadjustment:
		return fmt.Errorf("este pago ya no admite comprobante")
	}

	if payment.Contract.ID == 0 {
		return nil
	}

	switch payment.Contract.Status {
	case models.ContractStatusClosed, models.ContractStatusSigned:
		return fmt.Errorf("el contrato está liquidado")
	case models.ContractStatusApproved:
		balance, err := s.ledgerRepo.CalculateBalance(ctx, payment.ContractID)
		if err != nil {
			return fmt.Errorf("no se pudo validar el saldo del contrato")
		}
		if balance >= -capitalRepaymentEpsilon {
			return fmt.Errorf("el contrato no tiene saldo pendiente")
		}
	}

	return nil
}

// UpdateReceipt stores the uploaded receipt plus the seller's optional
// collection details (received amount, method, payment date, reference and
// note). The payment still waits for admin approval.
func (s *PaymentService) UpdateReceipt(ctx context.Context, id uint, path string, details PaymentReceiptDetails, actorID uint) error {
	return s.updateReceipt(ctx, id, path, details, actorID, true)
}

func (s *PaymentService) updateReceipt(ctx context.Context, id uint, path string, details PaymentReceiptDetails, actorID uint, requireBank bool) error {
	payment, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}

	if err := s.ValidateReceiptUpload(ctx, payment); err != nil {
		return err
	}
	if requireBank {
		if err := s.applyReceiptBank(ctx, payment, details); err != nil {
			return err
		}
	}

	payment.DocumentPath = &path
	payment.Status = models.PaymentStatusSubmitted
	// A new receipt starts a fresh review; the previous rejection no longer applies.
	payment.RejectionReason = nil
	if details.AuthorizationNumber != "" {
		payment.AuthorizationNumber = &details.AuthorizationNumber
	}
	if details.PayerAccountName != "" {
		payment.PayerAccountName = &details.PayerAccountName
	}
	if details.DeclaredAmount != nil && *details.DeclaredAmount > 0 {
		payment.DeclaredAmount = details.DeclaredAmount
	}
	if details.PaymentMethod != "" {
		payment.PaymentMethod = &details.PaymentMethod
	}
	if details.PaymentDate != nil {
		payment.PaymentDate = details.PaymentDate
	}
	if details.Note != "" {
		payment.CollectionNote = &details.Note
	}

	if err := s.repo.Update(ctx, payment); err != nil {
		return err
	}

	// Uploading the reservation voucher moves the reservation from "pending"
	// (awaiting payment) to "submitted" (awaiting admin review).
	if payment.PaymentType == models.PaymentTypeReservation {
		contract, err := s.contractRepo.FindByID(ctx, payment.ContractID)
		if err == nil && contract.Status == models.ContractStatusPending {
			contract.Status = models.ContractStatusSubmitted
			now := time.Now()
			contract.SubmittedAt = &now
			logIgnoredError("advance submitted contract", s.contractRepo.Update(ctx, contract))
		}
	}

	if actorID > 0 {
		logIgnoredError("write upload receipt audit log", s.auditSvc.Log(ctx, actorID, "UPLOAD_RECEIPT", "Payment", payment.ID,
			"Comprobante de pago cargado, pendiente de revisión", "", ""))
	}

	return nil
}

// applyReceiptBank validates the receipt's bank reference and stores both the
// id and the readable name. The registry name is frozen at upload time so a
// later rename does not rewrite the receipt history.
func (s *PaymentService) applyReceiptBank(ctx context.Context, payment *models.Payment, details PaymentReceiptDetails) error {
	name := strings.TrimSpace(details.BankName)
	hasName := name != ""
	hasID := details.BankID != nil && *details.BankID != 0
	switch {
	case hasID && hasName:
		return ErrReceiptBankInvalid
	case !hasID && !hasName:
		return ErrReceiptBankRequired
	}
	if hasID {
		if s.bankSvc == nil {
			return ErrReceiptBankInvalid
		}
		bank, err := s.bankSvc.Resolve(ctx, *details.BankID)
		if err != nil {
			return ErrReceiptBankInvalid
		}
		payment.BankID = &bank.ID
		payment.BankName = &bank.Name
		return nil
	}
	if len([]rune(name)) > MaxBankNameLength {
		return ErrReceiptBankInvalid
	}
	payment.BankID = nil
	payment.BankName = &name
	return nil
}

func (s *PaymentService) CheckOverduePayments(ctx context.Context) error {
	notified := make(map[uint]struct{})

	// Stream the overdue dataset in batches; the dedupe map persists across
	// batches so each user is notified at most once per run.
	return s.repo.FindOverdueInBatches(ctx, repository.PaymentScanBatchSize, func(payments []models.Payment) error {
		for _, payment := range payments {
			userID := payment.Contract.ApplicantUserID
			if userID == 0 {
				continue
			}
			if _, ok := notified[userID]; ok {
				continue
			}
			notified[userID] = struct{}{}

			logIgnoredError("notify overdue payment", s.notificationSvc.NotifyUser(ctx, userID,
				"Pago vencido",
				"Tienes un pago vencido pendiente",
				models.NotificationTypePaymentOverdue))
		}
		return nil
	})
}

// SendDailyPaymentReminderEmails sends overdue payment reminder emails to active users with active contracts.
// Intended to run once per day. Groups overdue payments by applicant user and sends one email per user.
func (s *PaymentService) SendDailyPaymentReminderEmails(ctx context.Context) error {
	if !models.SettingsPolicySnapshot().OverdueRemindersEnabled {
		logger.Info("[Daily reminder] Overdue reminders are disabled by the deployment policy, skipping")
		return nil
	}
	payments, err := s.repo.FindOverdueReminders(ctx)
	if err != nil {
		return fmt.Errorf("find overdue for active contracts: %w", err)
	}

	// Group by applicant user ID
	byUser := make(map[uint][]models.Payment)
	for i := range payments {
		p := &payments[i]
		if p.Contract.ApplicantUserID == 0 {
			continue
		}
		byUser[p.Contract.ApplicantUserID] = append(byUser[p.Contract.ApplicantUserID], *p)
	}

	sent := 0
	for userID, userPayments := range byUser {
		if len(userPayments) == 0 {
			continue
		}
		user := &userPayments[0].Contract.ApplicantUser
		if user.ID == 0 {
			// Preload may not have filled it in some edge case
			continue
		}
		err := s.emailSvc.SendOverduePayments(ctx, user, userPayments)
		if err != nil {
			logger.Warn(fmt.Sprintf("[Daily reminder] Failed to send overdue email to user %d: %v", userID, err))
			continue
		}
		paymentIDs := make([]uint, 0, len(userPayments))
		for _, p := range userPayments {
			paymentIDs = append(paymentIDs, p.ID)
		}
		if err := s.repo.MarkOverdueReminderSent(ctx, paymentIDs); err != nil {
			logger.Warn(fmt.Sprintf("[Daily reminder] Failed to mark reminder sent for user %d: %v", userID, err))
		}
		sent++
	}

	logger.Info(fmt.Sprintf("[Daily reminder] Sent %d payment reminder email(s) to active users with overdue payments", sent))
	return nil
}

// SendDailyUpcomingPaymentReminderEmails sends "payment due tomorrow" reminders to active users with active contracts.
// Runs once per day. Only includes payments that have not yet had an upcoming reminder sent.
func (s *PaymentService) SendDailyUpcomingPaymentReminderEmails(ctx context.Context) error {
	payments, err := s.repo.FindUpcomingReminders(ctx, models.SettingsPolicySnapshot().UpcomingReminderDays)
	if err != nil {
		return fmt.Errorf("find payments due tomorrow: %w", err)
	}

	byUser := make(map[uint][]models.Payment)
	for i := range payments {
		p := &payments[i]
		if p.Contract.ApplicantUserID == 0 {
			continue
		}
		byUser[p.Contract.ApplicantUserID] = append(byUser[p.Contract.ApplicantUserID], *p)
	}

	sent := 0
	for userID, userPayments := range byUser {
		if len(userPayments) == 0 {
			continue
		}
		user := &userPayments[0].Contract.ApplicantUser
		if user.ID == 0 {
			continue
		}
		err := s.emailSvc.SendUpcomingPayments(ctx, user, userPayments)
		if err != nil {
			logger.Warn(fmt.Sprintf("[Daily reminder] Failed to send upcoming payment email to user %d: %v", userID, err))
			continue
		}
		paymentIDs := make([]uint, 0, len(userPayments))
		for _, p := range userPayments {
			paymentIDs = append(paymentIDs, p.ID)
		}
		if err := s.repo.MarkUpcomingReminderSent(ctx, paymentIDs); err != nil {
			logger.Warn(fmt.Sprintf("[Daily reminder] Failed to mark upcoming reminder sent for user %d: %v", userID, err))
		}
		sent++
	}

	logger.Info(fmt.Sprintf("[Daily reminder] Sent %d upcoming payment reminder email(s) (due tomorrow)", sent))
	return nil
}

func (s *PaymentService) updateContractBalance(ctx context.Context, contractID uint) error {
	// Recalculate and update contract balance
	balance, err := s.ledgerRepo.CalculateBalance(ctx, contractID)
	if err != nil {
		return err
	}

	// Get contract details
	contract, err := s.contractRepo.FindByID(ctx, contractID)
	if err != nil {
		return err
	}

	// Update balance field
	contract.Balance = &balance
	if err := s.contractRepo.Update(ctx, contract); err != nil {
		return err
	}

	// Auto-close contract if balance is >= 0 (fully paid) and status is approved
	if balance >= 0 && contract.Status == models.ContractStatusApproved {
		if _, err := s.contractSvc.Close(ctx, contractID); err != nil {
			return fmt.Errorf("failed to auto-close contract: %w", err)
		}
	}

	return nil
}

// CalculateOverdueInterest calculates and applies interest for overdue payments.
// The dataset is streamed in keyset batches so memory stays bounded no matter
// how many installments are overdue: ledger entries and payment updates are
// flushed per batch instead of accumulated for the whole run.
func (s *PaymentService) CalculateOverdueInterest(ctx context.Context) error {
	overdueCount := 0
	totalInterestCalculated := 0.0

	err := s.repo.FindOverdueInBatches(ctx, repository.PaymentScanBatchSize, func(payments []models.Payment) error {
		var ledgerEntries []models.ContractLedgerEntry
		paymentUpdates := make(map[uint]float64)

		for _, payment := range payments {
			// Filter: Only Installments
			if payment.PaymentType != models.PaymentTypeInstallment {
				continue
			}

			// Filter: Only Approved active contracts
			if payment.Contract.Status != models.ContractStatusApproved || !payment.Contract.Active {
				continue
			}

			// Calculate days overdue, counted in business calendar days
			if !models.IsBeforeBusinessDay(payment.DueDate, time.Now()) {
				continue
			}
			daysOverdue := models.BusinessDayDiff(payment.DueDate, time.Now())
			if daysOverdue <= 0 {
				continue
			}

			// Get Interest Rate from Project (preloaded by FindOverdueInBatches).
			// Requirement: when no interest_rate exists at project level the default is 0.
			interestRate := 0.0
			if payment.Contract.LotID != 0 && payment.Contract.Lot.ProjectID != 0 {
				interestRate = payment.Contract.Lot.Project.InterestRate / 100.0 // Convert percentage to decimal
			}
			if interestRate <= 0 {
				continue
			}

			// Formula: amount * (days / 365) * rate
			// Logic: "amount of debt" = payment.Amount (the installment amount)
			interestAmount := (payment.Amount * float64(daysOverdue) / 365.0) * interestRate

			// Rule: "balance and ledger has debt form, everything start in negative then down to zero"
			// Logic: Interest increases debt. Debt is negative. So Interest Entry must be NEGATIVE.
			description := fmt.Sprintf("Interés acumulado por mora (%d días) - Pago #%d", daysOverdue, payment.ID)

			entry := models.ContractLedgerEntry{
				ContractID:  payment.ContractID,
				PaymentID:   &payment.ID,
				Amount:      -interestAmount, // NEGATIVE to increase debt
				Description: description,
				EntryType:   models.EntryTypeInterest,
				EntryDate:   time.Now(),
			}

			ledgerEntries = append(ledgerEntries, entry)
			paymentUpdates[payment.ID] = interestAmount

			overdueCount++
			totalInterestCalculated += interestAmount
		}

		// Flush this batch. Batch update ledger entries
		if len(ledgerEntries) > 0 {
			if err := s.ledgerRepo.BatchUpsertInterest(ctx, ledgerEntries); err != nil {
				logger.Error("Failed to batch update interest ledger entries", "error", err)
				return err
			}
		}

		// Batch update payments
		if len(paymentUpdates) > 0 {
			if err := s.repo.BatchUpdateInterest(ctx, paymentUpdates); err != nil {
				logger.Error("Failed to batch update payment interest amounts", "error", err)
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	// Notify Admins
	if overdueCount > 0 {
		msg := fmt.Sprintf("Proceso de Interés Diario completado.\n\nPagos Vencidos Procesados: %d\nTotal Interés Acumulado Calculado: L %.2f", overdueCount, totalInterestCalculated)
		s.worker.EnqueueAsync(func(ctx context.Context) error {
			return s.notificationSvc.NotifyAdmins(ctx, "Reporte Diario de Intereses", msg, models.NotificationTypeSystem)
		})
	}

	return nil
}

func (s *PaymentService) GetMonthlyStatistics(ctx context.Context, month, year int) ([]RevenuePoint, error) {
	payments, err := s.repo.FindPaidByMonth(ctx, month, year)
	if err != nil {
		return nil, err
	}

	// Aggregate by day
	dailyMap := make(map[string]float64)
	for _, p := range payments {
		if p.PaymentDate != nil {
			dateStr := p.PaymentDate.Format("2006-01-02")
			amount := 0.0
			if p.PaidAmount != nil {
				amount = *p.PaidAmount
			} else {
				amount = p.Amount
			}
			dailyMap[dateStr] += amount
		}
	}

	// Create result slice
	var results []RevenuePoint

	// Determine days in month
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)

	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		dateStr := d.Format("2006-01-02")
		results = append(results, RevenuePoint{
			Date:   dateStr,
			Amount: dailyMap[dateStr],
		})
	}

	return results, nil
}

func (s *PaymentService) GetStats(ctx context.Context) (*repository.PaymentStats, error) {
	return s.repo.GetMonthlyStats(ctx)
}

func (s *PaymentService) GetUserFinancingSummary(ctx context.Context, userID uint) (*UserFinancingSummary, error) {
	// Get all payments for this user across all contracts efficiently
	payments, err := s.repo.FindByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	summary := &UserFinancingSummary{
		Currency:  "HNL", // Default
		Balance:   0,
		TotalDue:  0,
		TotalFees: 0,
	}

	now := time.Now()

	// Track seen contracts to sum balances correctly
	seenContracts := make(map[uint]bool)

	for _, p := range payments {
		// Sum contract balances (once per contract)
		if !seenContracts[p.ContractID] {
			if p.Contract.Balance != nil {
				summary.Balance += *p.Contract.Balance
			}
			seenContracts[p.ContractID] = true
		}

		// Calculate overdue totals
		// Logic from original: if pending and before now (overdue or due today)
		if p.Status == models.PaymentStatusPending && models.IsBeforeBusinessDay(p.DueDate, now) {
			summary.TotalDue += p.Amount
			if p.InterestAmount != nil {
				summary.TotalDue += *p.InterestAmount
				summary.TotalFees += *p.InterestAmount
			}
		}
	}

	return summary, nil
}

func (s *PaymentService) GetUserPayments(ctx context.Context, userID uint) ([]models.Payment, error) {
	// 1. Get all payments for user efficiently
	return s.repo.FindByUserID(ctx, userID)
}
