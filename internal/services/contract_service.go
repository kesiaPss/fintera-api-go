package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/statemachine"
	"gorm.io/gorm"
)

type ContractService struct {
	repo            repository.ContractRepository
	lotRepo         repository.LotRepository
	userRepo        repository.UserRepository
	paymentRepo     repository.PaymentRepository
	ledgerRepo      repository.LedgerRepository
	notificationSvc *NotificationService
	emailSvc        *EmailService
	auditSvc        *AuditService
	worker          *jobs.Worker
	paymentSchedule *PaymentScheduleService
	referralSvc     *ReferralService
	assignmentSvc   *AssignmentService
	commissionSvc   *CommissionService
	identityDocSvc  *IdentityDocumentService
	bankSvc         *BankService
	runInTx         repository.TransactionRunner
}

func NewContractService(
	repo repository.ContractRepository,
	lotRepo repository.LotRepository,
	userRepo repository.UserRepository,
	paymentRepo repository.PaymentRepository,
	ledgerRepo repository.LedgerRepository,
	notificationSvc *NotificationService,
	emailSvc *EmailService,
	auditSvc *AuditService,
	worker *jobs.Worker,
) *ContractService {
	return &ContractService{
		repo:            repo,
		lotRepo:         lotRepo,
		userRepo:        userRepo,
		paymentRepo:     paymentRepo,
		ledgerRepo:      ledgerRepo,
		notificationSvc: notificationSvc,
		emailSvc:        emailSvc,
		auditSvc:        auditSvc,
		worker:          worker,
		paymentSchedule: NewPaymentScheduleService(),
	}
}

// SetAssignmentServices wires the referral and assignment services after
// construction. Keeping it as a setter preserves the existing constructor
// used by focused unit tests.
func (s *ContractService) SetAssignmentServices(referral *ReferralService, assignment *AssignmentService) {
	s.referralSvc = referral
	s.assignmentSvc = assignment
}

// SetCommissionService wires the commission-rate resolver. Keeping it as a
// setter preserves the constructor used by focused unit tests.
func (s *ContractService) SetCommissionService(commission *CommissionService) {
	s.commissionSvc = commission
}

// SetTransactionRunner wires the database transaction runner used by
// reassignment. It is a setter to preserve the existing constructor.
func (s *ContractService) SetTransactionRunner(runner repository.TransactionRunner) {
	s.runInTx = runner
}

// WithRepositories returns a service clone backed entirely by one
// transaction-scoped repository bundle.
func (s *ContractService) WithRepositories(repos *repository.Repositories) *ContractService {
	if s == nil || repos == nil {
		return nil
	}
	clone := *s
	clone.repo = repos.Contract
	clone.lotRepo = repos.Lot
	clone.userRepo = repos.User
	clone.paymentRepo = repos.Payment
	clone.ledgerRepo = repos.Ledger
	clone.notificationSvc = s.notificationSvc.WithRepositories(repos)
	clone.auditSvc = s.auditSvc.WithTx(repos.DB())
	if s.commissionSvc != nil {
		clone.commissionSvc = s.commissionSvc.WithRepository(repos.Commission, clone.auditSvc)
	}
	if s.assignmentSvc != nil {
		clone.assignmentSvc = s.assignmentSvc.WithRepositories(repos)
	}
	clone.identityDocSvc = s.identityDocSvc
	return &clone
}

// SetIdentityDocumentService wires the identity document service. Keeping it
// as a setter preserves the constructor used by focused unit tests.
func (s *ContractService) SetIdentityDocumentService(identity *IdentityDocumentService) {
	s.identityDocSvc = identity

}

// SetBankService wires the financing bank registry. Keeping it as a setter
// preserves the constructor used by focused unit tests.
func (s *ContractService) SetBankService(bank *BankService) {
	s.bankSvc = bank
}

// ResolveActiveBank returns an active registry bank, or ErrBankNotFound /
// ErrBankInactive. The handler uses it so create and update share the same
// check as the service.
func (s *ContractService) ResolveActiveBank(ctx context.Context, id uint) (*models.Bank, error) {
	if s.bankSvc == nil {
		return nil, ErrBankNotFound
	}
	return s.bankSvc.ResolveActive(ctx, id)
}

// ContractAssignmentInput carries the assignment-related reservation fields
// parsed from the create request.
type ContractAssignmentInput struct {
	Origin            string
	SellerID          *uint
	ReferralGUID      string
	AttributionCookie string
	// AutoAccept assigns the requested seller immediately. It is used when a
	// seller creates the reservation in the back office, so they do not have to
	// accept their own assignment, and attribution cannot reassign it.
	AutoAccept bool
}

// CreateWithAssignment resolves the referral attribution and the requested
// seller, persists the contract and then materializes the assignment.
func (s *ContractService) CreateWithAssignment(ctx context.Context, contract *models.Contract, input ContractAssignmentInput, links ...models.ContractIdentityDocument) error {
	now := time.Now()
	origin := normalizeAssignmentOrigin(input.Origin)

	var attributedSeller *models.User
	var referralGUID string
	if !input.AutoAccept && s.referralSvc != nil {
		attributedSeller, referralGUID, _ = s.referralSvc.ResolveAttribution(ctx, input.ReferralGUID, input.AttributionCookie, now)
	}

	switch {
	case attributedSeller != nil:
		contract.SellerID = &attributedSeller.ID
		contract.ReferralGUID = &referralGUID
		contract.AssignmentOrigin = models.AssignmentOriginReferral
		contract.AssignmentStatus = models.AssignmentStatusAccepted
		contract.AssignedAt = &now
		contract.RespondedAt = &now
	case origin == models.AssignmentOriginReferral:
		if input.SellerID != nil {
			seller, err := s.ValidateAssignmentSeller(ctx, *input.SellerID)
			if err != nil {
				return err
			}
			contract.SellerID = &seller.ID
			contract.AssignmentOrigin = models.AssignmentOriginReferral
			contract.AssignmentStatus = models.AssignmentStatusAccepted
			contract.AssignedAt = &now
			contract.RespondedAt = &now
		} else {
			contract.AssignmentOrigin = models.AssignmentOriginAutomatic
			contract.AssignmentStatus = models.AssignmentStatusNone
		}
	case (origin == models.AssignmentOriginManual || origin == "") && input.SellerID != nil:
		seller, err := s.ValidateAssignmentSeller(ctx, *input.SellerID)
		if err != nil {
			return err
		}
		contract.SellerID = &seller.ID
		contract.AssignmentOrigin = models.AssignmentOriginManual
		contract.AssignedAt = &now
		if input.AutoAccept {
			contract.AssignmentStatus = models.AssignmentStatusAccepted
			contract.RespondedAt = &now
			contract.AcceptDeadlineAt = nil
		} else {
			deadline := s.assignmentDeadline(ctx, now)
			contract.AssignmentStatus = models.AssignmentStatusPending
			contract.AcceptDeadlineAt = &deadline
		}
	default:
		contract.AssignmentOrigin = models.AssignmentOriginAutomatic
		contract.AssignmentStatus = models.AssignmentStatusNone
	}

	// The schema requires a non-null seller_id, so the automatic path must
	// resolve its seller before the contract row is inserted. Without active
	// sellers the request is rejected here and nothing is persisted.
	var automaticFallbackUsed bool
	if s.assignmentSvc != nil && contract.SellerID == nil && contract.AssignmentStatus == models.AssignmentStatusNone {
		seller, usedFallback, err := s.assignmentSvc.chooseAutomaticSeller(ctx, contract.ID, nil)
		if err != nil {
			return err
		}
		if seller == nil {
			return ErrNoActiveSellers
		}
		automaticFallbackUsed = usedFallback
		contract.SellerID = &seller.ID
		contract.AssignmentOrigin = models.AssignmentOriginAutomatic
		contract.AssignmentStatus = models.AssignmentStatusPending
		contract.AssignedAt = &now
	}

	if err := s.Create(ctx, contract, links...); err != nil {
		return err
	}
	if s.assignmentSvc != nil {
		if err := s.assignmentSvc.ApplyOnCreate(ctx, contract, now); err != nil {
			return err
		}
		if automaticFallbackUsed {
			if err := s.assignmentSvc.auditContract(ctx, "ASSIGN_FALLBACK",
				fmt.Sprintf("Sin vendedores high/medium disponibles; se ofrece el contrato %d al vendedor con nivel bajo", contract.ID), contract.ID); err != nil {
				logIgnoredError("write assignment fallback audit log", err)
			}
		}
		// The automatic path picks the seller after the initial commission
		// preview. Recalculate and persist so the stored amount uses the
		// assigned seller's rate instead of the unassigned fallback.
		if contract.SellerID != nil && s.commissionSvc != nil {
			if err := s.commissionSvc.ApplyToContract(ctx, contract, time.Time{}); err != nil {
				logIgnoredError("recalculate commission after assignment", err)
			} else if err := s.repo.Update(ctx, contract); err != nil {
				logIgnoredError("persist commission after assignment", err)
			}
		}
	}
	return nil
}

// assignmentDeadline returns the acceptance deadline using the admin-configured
// window, falling back to the documented default.
func (s *ContractService) assignmentDeadline(ctx context.Context, now time.Time) time.Time {
	if s.commissionSvc != nil {
		return now.Add(s.commissionSvc.AcceptanceWindow(ctx))
	}
	return models.AssignmentDeadlineFrom(now)
}

// ValidateAssignmentSeller checks that a manually chosen seller is active.
func (s *ContractService) ValidateAssignmentSeller(ctx context.Context, sellerID uint) (*models.User, error) {
	if s.assignmentSvc == nil {
		return nil, ErrAssignmentSellerInactive
	}
	return s.assignmentSvc.ValidateSeller(ctx, sellerID)
}

// Reassign modes accepted by the admin reassignment flow.
const (
	ReassignModeSeller    = "seller"
	ReassignModeAutomatic = "automatic"
)

// ContractReassignInput carries the admin reassignment request. When Accept is
// true the seller is assigned immediately; otherwise the seller receives a
// normal offer with the configured acceptance window. Approved, closed and
// cancelled contracts are always assigned immediately so the commission stays
// stable.
type ContractReassignInput struct {
	Mode           string
	SellerID       *uint
	Accept         bool
	ExcludeCurrent bool
	ActorID        uint
}

// Reassign changes the seller of a contract in any lifecycle status. A paid
// commission is recovered from the previous seller as a pending credit before
// the new seller's commission is calculated.
func (s *ContractService) Reassign(ctx context.Context, guid string, input ContractReassignInput) (*models.Contract, *models.Assignment, error) {
	if s.assignmentSvc == nil {
		return nil, nil, ErrAssignmentSellerInactive
	}
	if s.runInTx == nil {
		return nil, nil, ErrAssignmentTransactionUnavailable
	}
	var updated *models.Contract
	var previous string
	var sellerName string
	var origin string
	var creditNote string
	err := s.runInTx(ctx, func(repos *repository.Repositories) error {
		txService := s.WithRepositories(repos)
		var txErr error
		updated, previous, sellerName, origin, creditNote, txErr = txService.reassignLocked(ctx, guid, input)
		return txErr
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if s.auditSvc != nil {
		detail := fmt.Sprintf("Reasignación manual: %s → %s (%s)%s", previous, sellerName, origin, creditNote)
		logIgnoredError("write reassignment audit log", s.auditSvc.Log(ctx, input.ActorID, "REASSIGN", "Contract", updated.ID, detail, "", ""))
	}

	history, err := s.assignmentSvc.History(ctx, updated.ID)
	if err != nil || len(history) == 0 {
		return updated, nil, err
	}
	assignment := history[0]
	return updated, &assignment, nil
}

// reassignLocked applies every reassignment write through the tx-scoped service
// clone. Its contract state and seller selection come from the locked reread.
func (s *ContractService) reassignLocked(
	ctx context.Context,
	guid string,
	input ContractReassignInput,
) (*models.Contract, string, string, string, string, error) {
	contract, err := s.repo.FindByGUIDWithDetailsForUpdate(ctx, guid)
	if err != nil {
		return nil, "", "", "", "", err
	}
	now := time.Now()
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	origin := models.AssignmentOriginManual
	var seller *models.User

	switch mode {
	case "", ReassignModeAutomatic:
		origin = models.AssignmentOriginAutomatic
		var exclude []uint
		if input.ExcludeCurrent && contract.SellerID != nil {
			exclude = append(exclude, *contract.SellerID)
		}
		seller, _, err = s.assignmentSvc.chooseAutomaticSeller(ctx, contract.ID, exclude)
		if err != nil {
			return nil, "", "", "", "", err
		}
		if seller == nil && len(exclude) > 0 {
			seller, _, err = s.assignmentSvc.chooseAutomaticSeller(ctx, contract.ID, nil)
			if err != nil {
				return nil, "", "", "", "", err
			}
		}
		if seller == nil {
			return nil, "", "", "", "", ErrNoAssignableSeller
		}
	case ReassignModeSeller:
		if input.SellerID == nil || *input.SellerID == 0 {
			return nil, "", "", "", "", ErrAssignmentSellerInactive
		}
		seller, err = s.assignmentSvc.ValidateSeller(ctx, *input.SellerID)
		if err != nil {
			return nil, "", "", "", "", err
		}
	default:
		return nil, "", "", "", "", ErrAssignmentSellerInactive
	}

	previous := "sin vendedor"
	if contract.SellerID != nil {
		previous = fmt.Sprintf("vendedor #%d", *contract.SellerID)
		if contract.Seller != nil && contract.Seller.FullName != "" {
			previous = contract.Seller.FullName
		}
	}
	previousSellerID := contract.SellerID
	paidAmount := contract.CommissionAmount
	if paidAmount <= 0 {
		paidAmount = contract.CalculateCommission()
	}
	sameSeller := previousSellerID != nil && *previousSellerID == seller.ID
	skipCommission := contract.Status == models.ContractStatusCancelled ||
		contract.Status == models.ContractStatusRejected

	contract.SellerID = &seller.ID
	contract.AssignmentOrigin = origin
	if s.commissionSvc != nil && !skipCommission && (contract.CommissionPaidAt == nil || !sameSeller) {
		if err := s.commissionSvc.ApplyToContract(ctx, contract, time.Time{}); err != nil {
			return nil, "", "", "", "", err
		}
	}

	creditNote := ""
	if !skipCommission && contract.CommissionPaidAt != nil && !sameSeller && s.commissionSvc != nil {
		if previousSellerID != nil {
			compensation, creditErr := s.commissionSvc.RestoreAndCreateCredit(
				ctx, contract, *previousSellerID, paidAmount, models.CommissionCreditSourceReassignment, input.ActorID, true,
			)
			if creditErr != nil {
				return nil, "", "", "", "", creditErr
			}
			if compensation != nil {
				if compensation.Restored > models.MoneyEpsilon {
					creditNote += fmt.Sprintf(". Crédito aplicado restaurado: L%.2f", compensation.Restored)
				}
				if compensation.Credit != nil {
					creditNote += fmt.Sprintf(". Crédito de comisión al vendedor anterior: L%.2f", compensation.Credit.Amount)
				}
			}
		}
		contract.CommissionPaidAt = nil
		contract.CommissionPaidBy = nil
	}

	if err := s.assignmentSvc.SupersedePending(ctx, contract.ID, input.ActorID, now); err != nil {
		return nil, "", "", "", "", err
	}
	accept := input.Accept || (contract.Status != models.ContractStatusPending && contract.Status != models.ContractStatusSubmitted)
	if accept {
		if _, err := s.assignmentSvc.AssignNow(ctx, contract, seller.ID, origin, now); err != nil {
			return nil, "", "", "", "", err
		}
	} else if err := s.assignmentSvc.Offer(ctx, contract, seller, origin, now, nil); err != nil {
		return nil, "", "", "", "", err
	}
	contract.Seller = seller
	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, "", "", "", "", err
	}
	return contract, previous, seller.FullName, origin, creditNote, nil
}

// AssignmentHistory returns every seller offer attempted for a contract.
func (s *ContractService) AssignmentHistory(ctx context.Context, guid string) ([]models.Assignment, error) {
	contract, err := s.repo.FindByGUIDWithDetails(ctx, guid)
	if err != nil {
		return nil, ErrNotFound
	}
	if s.assignmentSvc == nil {
		return []models.Assignment{}, nil
	}
	return s.assignmentSvc.History(ctx, contract.ID)
}

func normalizeAssignmentOrigin(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case models.AssignmentOriginReferral:
		return models.AssignmentOriginReferral
	case models.AssignmentOriginManual:
		return models.AssignmentOriginManual
	case models.AssignmentOriginAutomatic:
		return models.AssignmentOriginAutomatic
	default:
		return ""
	}
}

// ClearReferralAttribution expires the attribution cookie after a reservation
// consumes it. It is a no-op when referrals are not wired.
func (s *ContractService) ClearReferralAttribution(w http.ResponseWriter) {
	if s.referralSvc == nil || w == nil {
		return
	}
	http.SetCookie(w, s.referralSvc.ClearedAttributionCookie())
}

// FindByID gets a contract by ID
func (s *ContractService) FindByID(ctx context.Context, id uint) (*models.Contract, error) {
	return s.repo.FindByID(ctx, id)
}

// GetLedgerEntries returns ledger entries for a contract (lightweight; used by Ledger endpoint).
func (s *ContractService) GetLedgerEntries(ctx context.Context, contractID uint) ([]models.ContractLedgerEntry, error) {
	return s.ledgerRepo.FindByContractID(ctx, contractID)
}

// FindByUser returns the contracts where the user is the applicant.
func (s *ContractService) FindByUser(ctx context.Context, userID uint) ([]models.Contract, error) {
	return s.repo.FindByUser(ctx, userID)
}

// FindByIDWithDetails gets a contract by ID with all nested associations preloaded
func (s *ContractService) FindByIDWithDetails(ctx context.Context, id uint) (*models.Contract, error) {
	return s.repo.FindByIDWithDetails(ctx, id)
}

// FindByGUIDWithDetails gets a contract by its public GUID.
func (s *ContractService) FindByGUIDWithDetails(ctx context.Context, guid string) (*models.Contract, error) {
	return s.repo.FindByGUIDWithDetails(ctx, guid)
}

// FindLotByProjectAndGUID resolves a public lot inside a published project.
func (s *ContractService) FindLotByProjectAndGUID(ctx context.Context, projectGUID, lotGUID string) (*models.Lot, error) {
	lot, err := s.lotRepo.FindByGUID(ctx, lotGUID)
	if err != nil {
		return nil, err
	}
	if lot.Project.GUID != projectGUID || !lot.Project.IsPublished || !lot.Project.IsActive {
		return nil, fmt.Errorf("lote no encontrado")
	}
	return lot, nil
}

func (s *ContractService) List(ctx context.Context, query *repository.ContractQuery) ([]models.Contract, int64, error) {
	return s.repo.List(ctx, query)
}

// GetStats returns the contract KPIs. sellerID scopes them to one seller's book
// for admin views; 0 keeps the whole portfolio. financingType, when set, keeps
// only the contracts of that modality.
func (s *ContractService) GetStats(ctx context.Context, sellerID uint, financingType string) (*repository.ContractStats, error) {
	return s.repo.GetStats(ctx, sellerID, financingType)
}

func (s *ContractService) Create(ctx context.Context, contract *models.Contract, links ...models.ContractIdentityDocument) error {
	// Verify lot is available
	lot, err := s.lotRepo.FindByID(ctx, contract.LotID)
	if err != nil {
		return err
	}

	// Auto-generate GUID if not provided
	if contract.GUID == "" {
		contract.GUID = uuid.New().String()
	}

	if !lot.IsAvailable() {
		return errors.New("el lote no está disponible")
	}

	// Create contract
	// Amount comes from the request or the lot's effective price; the initial
	// balance is the full debt, reduced as payments are approved.
	amountProvided := contract.Amount != nil && *contract.Amount != 0
	if !amountProvided {
		price := lot.EffectivePrice()
		contract.Amount = &price
	}

	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	// Direct financing carries the project markup; cash and bank keep the list
	// price. A negotiated amount (sent explicitly) is already net.
	if ft == models.FinancingTypeDirect && !amountProvided {
		markedUp := ApplyDirectMarkup(*contract.Amount, lot.Project.DirectFinancingMarkupPercent)
		contract.Amount = &markedUp
	}

	// A bank reservation references an active registry bank; the prima is fixed
	// at its reference percentage and the name is derived from the registry.
	if ft == models.FinancingTypeBank {
		if contract.BankID == nil || *contract.BankID == 0 {
			return ErrBankRequired
		}
		bank, err := s.ResolveActiveBank(ctx, *contract.BankID)
		if err != nil {
			return err
		}
		bankName := bank.Name
		reference := bank.ReferenceDownPaymentPercent
		prima := BankPrima(*contract.Amount, reference)
		contract.BankID = &bank.ID
		contract.BankName = &bankName
		contract.BankReferencePercent = &reference
		contract.DownPayment = &prima
	} else {
		contract.BankID = nil
		contract.BankReferencePercent = nil
		contract.BankName = nil
	}

	if err := ValidateContractPricing(contract); err != nil {
		return err
	}

	// Freeze the commission preview using the seller exception -> project
	// rate -> global default resolution. The definitive amount is recomputed
	// when the contract is approved.
	if contract.Lot.ID == 0 {
		contract.Lot = *lot
	}
	if s.commissionSvc != nil {
		if err := s.commissionSvc.ApplyToContract(ctx, contract, time.Time{}); err != nil {
			logIgnoredError("resolve commission on create", err)
			contract.CommissionAmount = contract.CalculateCommission()
		}
	} else if contract.CommissionAmount == 0 {
		contract.CommissionAmount = contract.CalculateCommission()
	}

	// Initial balance is the full amount (as debt)
	// It will be reduced as payments (including reserve and down payment) are approved
	balance := -(*contract.Amount)
	contract.Balance = &balance

	// Atomically claim the lot. This is the real guard against double-booking:
	// the earlier IsAvailable check is only a fast path.
	reserved, err := s.lotRepo.ReserveIfAvailable(ctx, lot.ID)
	if err != nil {
		return err
	}
	if !reserved {
		return errors.New("el lote no está disponible")
	}

	if len(links) > 0 {
		err = s.repo.CreateWithIdentityDocuments(ctx, contract, links)
	} else {
		err = s.repo.Create(ctx, contract)
	}
	if err != nil {
		lot.Status = models.LotStatusAvailable
		logIgnoredError("release lot after create failure", s.lotRepo.Update(ctx, lot))
		return err
	}

	// Create the reservation payment immediately so the portal can upload the
	// voucher while the contract is pending. Its due date follows the
	// configured reservation payment window; the hold expiry is tracked
	// separately by ContractResponse.
	if contract.ReserveAmount != nil && *contract.ReserveAmount > 0 {
		created := contract.CreatedAt
		if created.IsZero() {
			created = time.Now()
		}
		// Due dates are business calendar dates: converting to the deployment
		// zone keeps an evening reservation on the same business day whether
		// the process runs in UTC or in the deployment's own zone.
		due := created.In(models.DeploymentLocation()).AddDate(0, 0, models.SettingsPolicySnapshot().ReservationDueDays)
		description := "Pago de Reserva"
		reservation := &models.Payment{
			ContractID:  contract.ID,
			Amount:      *contract.ReserveAmount,
			DueDate:     due,
			Status:      models.PaymentStatusPending,
			PaymentType: models.PaymentTypeReservation,
			Description: &description,
		}
		if err := s.paymentRepo.Create(ctx, reservation); err != nil {
			return fmt.Errorf("failed to create reservation payment: %w", err)
		}
	}

	// Retrieve applicant for notification
	applicant, err := s.userRepo.FindByID(ctx, contract.ApplicantUserID)
	if err != nil {
		return fmt.Errorf("failed to retrieve applicant: %w", err)
	}
	contract.ApplicantUser = *applicant

	// Notify admins asynchronously
	notificationMsg := fmt.Sprintf("Se ha recibido una nueva solicitud de contrato\nProyecto: %s\nLote: %s\nSolicitante: %s",
		lot.Project.Name, lot.Name, applicant.FullName)

	s.worker.EnqueueAsync(func(ctx context.Context) error {
		return s.notificationSvc.NotifyAdmins(ctx,
			"Nueva solicitud de contrato",
			notificationMsg,
			models.NotificationTypeContractApproved)
	})

	// Notify applicant via email
	contractForEmail := contract
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		// Log error inside service if it fails
		if err := s.emailSvc.SendContractSubmitted(ctx, contractForEmail); err != nil {
			return err
		}
		return nil
	})

	// Audit log
	logIgnoredError("write contract create audit log", s.auditSvc.Log(ctx, contract.ApplicantUserID, "CREATE", "Contract", contract.ID,
		fmt.Sprintf("Solicitud de contrato creada para el lote %s del proyecto %s. Precio: %.2f", lot.Name, lot.Project.Name, *contract.Amount), "", ""))

	return nil
}

// ContractIdentityResult reports what happened with the identity documents of
// a contract creation.
type ContractIdentityResult struct {
	// Filled are the kinds that were stored by this request.
	Filled []string
	// AlreadyPresent are the kinds the applicant already had on file. The
	// uploaded file of those kinds was not written.
	AlreadyPresent []string
}

// CheckIdentityRequirement returns an error when the applicant is missing a
// document and the requirement is enforced. The caller uses it to answer
// before it writes anything.
func (s *ContractService) CheckIdentityRequirement(ctx context.Context, applicantUserID uint, uploads []IdentityDocumentUpload) error {
	if s.identityDocSvc == nil {
		return nil
	}
	return s.identityDocSvc.CheckRequirement(ctx, applicantUserID, uploads)
}

// CreateWithIdentityDocuments persists a contract together with the identity
// documents of its applicant.
//
// The requirement is checked before anything is written, so a rejected request
// leaves no half-uploaded document behind. The typed uploads only fill the
// empty slots: a document that is already on file is kept and reported as
// already present, because replacing it is a deliberate act of the staff.
func (s *ContractService) CreateWithIdentityDocuments(ctx context.Context, contract *models.Contract, input ContractAssignmentInput, uploads []IdentityDocumentUpload, attachmentPaths []string) (ContractIdentityResult, error) {
	var result ContractIdentityResult

	if s.identityDocSvc == nil {
		if err := s.CreateWithAssignment(ctx, contract, input); err != nil {
			return result, err
		}
		return result, nil
	}

	applicantID := contract.ApplicantUserID

	if err := s.identityDocSvc.CheckRequirement(ctx, applicantID, uploads); err != nil {
		return result, err
	}

	actorID := uint(0)
	if contract.CreatorID != nil {
		actorID = *contract.CreatorID
	}

	filled, alreadyPresent, err := s.identityDocSvc.FillMissing(ctx, applicantID, uploads, actorID)
	if err != nil {
		return result, err
	}
	result.Filled = filled
	result.AlreadyPresent = alreadyPresent

	links, err := s.identityLinks(ctx, applicantID)
	if err != nil {
		return result, err
	}

	if err := s.CreateWithAssignment(ctx, contract, input, links...); err != nil {
		return result, err
	}

	// The free-form attachments of the request become read-only entries of the
	// contract, so the staff sees what the customer attached without waiting
	// for the one-off migration task. A failure is not fatal: the paths stay in
	// document_paths and the migration task picks them up later.
	logIgnoredError("attach contract legacy files", s.identityDocSvc.AttachLegacyFiles(ctx, contract.ID, attachmentPaths))

	return result, nil
}

// identityLinks builds the links of a contract for the documents the
// applicant has on file after the fill.
func (s *ContractService) identityLinks(ctx context.Context, applicantID uint) ([]models.ContractIdentityDocument, error) {
	docs, err := s.identityDocSvc.DocumentsByUser(ctx, applicantID)
	if err != nil {
		return nil, err
	}
	links := make([]models.ContractIdentityDocument, 0, len(docs))
	for i := range docs {
		doc := docs[i]
		kind := doc.Kind
		docID := doc.ID
		links = append(links, models.ContractIdentityDocument{
			IdentityDocumentID: &docID,
			Kind:               &kind,
			Source:             models.IdentityDocumentSourceUpload,
		})
	}
	return links, nil
}

func (s *ContractService) Update(ctx context.Context, contract *models.Contract) error {
	return s.repo.Update(ctx, contract)
}

// UpdatePaymentDate sets a bank or cash contract's max_payment_date and moves
// only the pending full-balance payment to it. Payments already submitted,
// approved or paid keep their dates: the field records when the balance is
// due, and the bank's confirmation only reprograms what is still pending.
// It returns the reloaded contract.
func (s *ContractService) UpdatePaymentDate(ctx context.Context, id uint, date time.Time) (*models.Contract, error) {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft != models.FinancingTypeBank && ft != models.FinancingTypeCash {
		return nil, errors.New("la fecha de pago solo aplica a financiamiento bancario o de contado")
	}
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	today := models.BusinessNow().Truncate(24 * time.Hour)
	if day.Before(today) {
		return nil, errors.New("la fecha máxima de pago no puede ser anterior a hoy")
	}

	contract.MaxPaymentDate = &day
	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, err
	}

	payments, err := s.paymentRepo.FindByContract(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	for i := range payments {
		payment := payments[i]
		if payment.PaymentType != models.PaymentTypeFull || payment.Status != models.PaymentStatusPending {
			continue
		}
		payment.DueDate = day
		if err := s.paymentRepo.Update(ctx, &payment); err != nil {
			return nil, fmt.Errorf("failed to reschedule the balance payment: %w", err)
		}
	}

	return s.repo.FindByIDWithDetails(ctx, contract.ID)
}

// RepairSchedule regenerates the missing payments of an approved contract
// whose schedule was never generated (or was left incomplete by a failed
// approval). Existing payments are kept: the reservation payment created at
// reservation time and any pending or settled payment of the same type are
// never duplicated. It returns the reloaded contract.
func (s *ContractService) RepairSchedule(ctx context.Context, id uint, actorID uint) (*models.Contract, error) {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(contract.Status))
	if status != models.ContractStatusApproved && status != models.ContractStatusSigned {
		return nil, errors.New("solo se puede reparar el calendario de un contrato aprobado")
	}
	if contract.Amount == nil || contract.ReserveAmount == nil || contract.DownPayment == nil {
		return nil, errors.New("el contrato no tiene los montos necesarios para generar el calendario")
	}

	// A bank contract without a date still needs one to schedule its balance.
	if ResolveBankPaymentDate(contract, models.BusinessNow()) {
		if err := s.repo.Update(ctx, contract); err != nil {
			return nil, err
		}
	}

	payments, err := s.paymentSchedule.GenerateSchedule(ctx, contract)
	if err != nil {
		return nil, fmt.Errorf("failed to generate payment schedule: %w", err)
	}

	existing, err := s.paymentRepo.FindByContract(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	hasType := make(map[string]bool, len(existing))
	for i := range existing {
		hasType[existing[i].PaymentType] = true
	}

	for i := range payments {
		payment := payments[i]
		if payment.PaymentType == models.PaymentTypeReservation && hasType[models.PaymentTypeReservation] {
			continue
		}
		// Installments repeat: skip the type only for one-off rows.
		if payment.PaymentType != models.PaymentTypeInstallment && hasType[payment.PaymentType] {
			continue
		}
		if err := s.paymentRepo.Create(ctx, &payment); err != nil {
			return nil, fmt.Errorf("failed to create payment: %w", err)
		}
	}

	updated, err := s.repo.FindByIDWithDetails(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	logIgnoredError("write schedule repair audit log", s.auditSvc.Log(ctx, actorID, "REPAIR_SCHEDULE", "Contract", updated.ID, "Calendario de pagos reparado", "", ""))
	return updated, nil
}

func (s *ContractService) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	return s.userRepo.FindByEmail(ctx, email)
}

func (s *ContractService) GetUserByID(ctx context.Context, id uint) (*models.User, error) {
	return s.userRepo.FindByID(ctx, id)
}

func (s *ContractService) GetUserByIdentity(ctx context.Context, identity string) (*models.User, error) {
	return s.userRepo.FindByIdentity(ctx, identity)
}

func (s *ContractService) CreateUser(ctx context.Context, user *models.User, password string) error {
	hashedPassword, err := HashPassword(password)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	user.EncryptedPassword = hashedPassword
	user.MustChangePassword = true
	if err := s.userRepo.Create(ctx, user); err != nil {
		return err
	}
	// Send welcome email with temp password (best-effort)
	if err := s.emailSvc.SendAccountCreated(ctx, user, password); err != nil {
		_ = err // Logged inside SendAccountCreated
	}
	return nil
}

// ErrAccountAlreadyConfigured is returned when a customer already replaced the
// temporary password, so resending the setup email would reset it.
var ErrAccountAlreadyConfigured = errors.New("la cuenta ya está configurada")

// ResendAccountSetup regenerates the temporary password and resends the account
// setup email for a customer who has not completed onboarding yet.
func (s *ContractService) ResendAccountSetup(ctx context.Context, contractGUID string) error {
	contract, err := s.repo.FindByGUIDWithDetails(ctx, contractGUID)
	if err != nil {
		return ErrNotFound
	}
	user := contract.ApplicantUser
	if !user.MustChangePassword {
		return ErrAccountAlreadyConfigured
	}

	tempPassword, err := GenerateTempPassword()
	if err != nil {
		return err
	}
	hashed, err := HashPassword(tempPassword)
	if err != nil {
		return err
	}
	// Send first so a disabled/unconfigured mailer cannot silently reset the
	// stored password without the customer receiving the new one.
	if err := s.emailSvc.SendAccountCreated(ctx, &user, tempPassword); err != nil {
		return err
	}
	user.EncryptedPassword = hashed
	user.MustChangePassword = true
	if err := s.userRepo.Update(ctx, &user); err != nil {
		return err
	}
	return nil
}

// Approve approves a contract
// ApproveConditionsInput carries the negotiated values an admin can apply while
// approving a pending contract. Every field is optional.
type ApproveConditionsInput struct {
	LotPrice           *float64
	DownPaymentPercent *float64
	ReserveAmount      *float64
	PaymentTerm        *int
}

// ErrReservationLocked blocks changing the reservation once its payment was
// already paid or submitted for review.
var ErrReservationLocked = errors.New("la reserva ya fue pagada o está en revisión; no se puede cambiar")

// ApproveWithConditions applies negotiated values to a pending contract and
// approves it in the same operation, so the schedule is generated with them.
func (s *ContractService) ApproveWithConditions(ctx context.Context, id uint, actorID uint, input *ApproveConditionsInput) (*models.Contract, error) {
	return s.approve(ctx, id, actorID, input)
}

// Approve keeps the direct approval path for callers that send no conditions.
func (s *ContractService) Approve(ctx context.Context, id uint, actorID uint) (*models.Contract, error) {
	return s.approve(ctx, id, actorID, nil)
}

func (s *ContractService) approve(ctx context.Context, id uint, actorID uint, input *ApproveConditionsInput) (*models.Contract, error) {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, err
	}

	// Validate the transition without mutating the contract yet: a schedule
	// failure below must leave both the database and this snapshot pending.
	if !contract.MayApprove() {
		return nil, fmt.Errorf("cannot approve contract: contract cannot be approved in current state: %s", contract.Status)
	}

	if input != nil {
		if err := s.applyApproveConditions(ctx, contract, input); err != nil {
			return nil, err
		}
	}

	// Set approval timestamp
	now := time.Now()
	contract.ApprovedAt = &now
	contract.Active = true

	// A bank contract without a confirmed payment date gets a provisional one
	// so the schedule can be generated; it is persisted below and stays
	// editable once the bank confirms.
	ResolveBankPaymentDate(contract, models.BusinessNow())

	// Freeze the commission at approval: seller exception -> project rate ->
	// global default (or the unassigned rate). The accrual date is the approval
	// date for reservations.
	if s.commissionSvc != nil {
		if err := s.commissionSvc.ApplyToContract(ctx, contract, now); err != nil {
			return nil, fmt.Errorf("failed to resolve commission: %w", err)
		}
	} else if contract.CommissionAmount == 0 {
		contract.CommissionAmount = contract.CalculateCommission()
		contract.CommissionOrigin = models.CommissionOriginForAssignment(contract.AssignmentOrigin)
		date := dateOnly(now)
		contract.CommissionAccrualDate = &date
	}

	// Generate the payment schedule before anything is written: a failure here
	// must not leave an approved contract without payments, which the state
	// machine would refuse to approve again.
	payments, err := s.paymentSchedule.GenerateSchedule(ctx, contract)
	if err != nil {
		return nil, fmt.Errorf("failed to generate payment schedule: %w", err)
	}

	// Use FSM to validate and transition state
	fsm := statemachine.NewContractFSM(contract)
	if err := fsm.Approve(ctx); err != nil {
		return nil, fmt.Errorf("cannot approve contract: %w", err)
	}

	// Update contract
	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, err
	}

	// Create initial ledger entry (contract amount as debit)
	if contract.Amount != nil {
		initialEntry := &models.ContractLedgerEntry{
			ContractID:  contract.ID,
			Amount:      -(*contract.Amount), // Negative representing debt
			Description: "Monto Inicial del Contrato",
			EntryType:   models.EntryTypeInitial,
			EntryDate:   now,
		}
		if err := s.ledgerRepo.Create(ctx, initialEntry); err != nil {
			return nil, fmt.Errorf("failed to create initial ledger entry: %w", err)
		}
	}

	// Keep the reservation payment created at contract creation instead of
	// duplicating it when the schedule is generated.
	existingPayments, _ := s.paymentRepo.FindByContract(ctx, contract.ID)
	hasReservation := false
	for i := range existingPayments {
		if existingPayments[i].PaymentType == models.PaymentTypeReservation {
			hasReservation = true
			break
		}
	}
	// A negotiated reservation applies to the payment created at reservation
	// time; the generated schedule row is skipped below.
	if input != nil && input.ReserveAmount != nil {
		if err := s.rescheduleReservation(ctx, contract, existingPayments, *input.ReserveAmount); err != nil {
			return nil, err
		}
		if *input.ReserveAmount > 0 {
			hasReservation = true
		}
	}

	// Create payments
	for _, payment := range payments {
		if payment.PaymentType == models.PaymentTypeReservation && hasReservation {
			continue
		}
		if err := s.paymentRepo.Create(ctx, &payment); err != nil {
			return nil, fmt.Errorf("failed to create payment: %w", err)
		}
	}

	// Update lot status to reserved (it moves to financed when first payment is made)
	lot, _ := s.lotRepo.FindByID(ctx, contract.LotID)
	if lot != nil {
		lot.Status = models.LotStatusReserved
		logIgnoredError("update lot status on approval", s.lotRepo.Update(ctx, lot))
	}

	// Find the "main" payment for the email highlight (Installment or Full Balance)
	highlightAmount := 0.0
	firstPaymentDate := ""

	// Determine relevant payment generic logic
	var targetPayment *models.Payment
	for i := range payments {
		p := &payments[i]
		if contract.FinancingType == models.FinancingTypeDirect {
			if p.PaymentType == models.PaymentTypeInstallment {
				targetPayment = p
				break
			}
		} else {
			// Bank or Cash -> Look for the full balance payment
			if p.PaymentType == models.PaymentTypeFull {
				targetPayment = p
				break
			}
		}
	}

	// Fallback to first payment if specific type not found (e.g. only reserve exists?)
	if targetPayment == nil && len(payments) > 0 {
		targetPayment = &payments[0]
	}

	if targetPayment != nil {
		highlightAmount = targetPayment.Amount
		firstPaymentDate = targetPayment.DueDate.Format("02/01/2006")
	}

	contractForEmail := contract
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		if err := s.notificationSvc.NotifyUser(ctx, contractForEmail.ApplicantUserID,
			"Contrato aprobado",
			"Tu solicitud de contrato ha sido aprobada",
			models.NotificationTypeContractApproved); err != nil {
			logIgnoredError("notify approved contract", err)
		}
		return s.emailSvc.SendContractApproved(ctx, contractForEmail, highlightAmount, firstPaymentDate)
	})

	// Audit log: the authenticated actor (admin or collaborator) is the one
	// performing the approval, not the applicant or the creator.
	contractAmount := 0.0
	if contract.Amount != nil {
		contractAmount = *contract.Amount
	}
	approveDetail := fmt.Sprintf("Contrato aprobado. Lote: %s, Precio: %.2f", contract.Lot.Name, contractAmount)
	if input != nil {
		approveDetail += fmt.Sprintf(", Prima: %.2f, Reserva: %.2f, Plazo: %d",
			floatValue(contract.DownPayment), floatValue(contract.ReserveAmount), contract.PaymentTerm)
	}
	logIgnoredError("write contract approve audit log", s.auditSvc.Log(ctx, actorID, "APPROVE", "Contract", contract.ID,
		approveDetail, "", ""))

	return contract, nil
}

func (s *ContractService) Reject(ctx context.Context, id uint, reason string, actorID uint) (*models.Contract, error) {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, err
	}

	// Use FSM to validate and transition state
	fsm := statemachine.NewContractFSM(contract)
	if err := fsm.Reject(ctx); err != nil {
		return nil, fmt.Errorf("cannot reject contract: %w", err)
	}

	contract.RejectionReason = &reason
	now := time.Now()
	contract.RejectedAt = &now

	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, err
	}

	// Release lot
	lot, _ := s.lotRepo.FindByID(ctx, contract.LotID)
	if lot != nil {
		lot.Status = models.LotStatusAvailable
		logIgnoredError("release lot on rejection", s.lotRepo.Update(ctx, lot))
	}

	// Notify contract owner (in-app + email) with rejection reason
	notifyTitle := "Contrato rechazado"
	notifyMsg := "Tu solicitud de contrato ha sido rechazada."
	if reason != "" {
		notifyMsg = "Tu solicitud de contrato ha sido rechazada. Razón: " + reason
	}
	contractCopy := contract // capture for async
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		if err := s.notificationSvc.NotifyUser(ctx, contractCopy.ApplicantUserID, notifyTitle, notifyMsg, models.NotificationTypeContractRejected); err != nil {
			return err
		}
		_ = s.emailSvc.SendContractRejected(ctx, contractCopy, reason) // best-effort; owner already got in-app message
		return nil
	})

	// Audit log
	logIgnoredError("write contract reject audit log", s.auditSvc.Log(ctx, actorID, "REJECT", "Contract", contract.ID,
		fmt.Sprintf("Contrato rechazado. Razón: %s", reason), "", ""))

	return contract, nil
}

// DeleteRejected deletes a rejected contract and releases the lot so it can be reserved again. Only allowed when status is rejected.
func (s *ContractService) DeleteRejected(ctx context.Context, id uint, actorID uint) error {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return err
	}
	if contract.Status != models.ContractStatusRejected {
		return fmt.Errorf("solo se pueden eliminar contratos en estado rechazado")
	}

	// Delete all payments for this contract (rejected contracts typically have none)
	_ = s.paymentRepo.DeleteByContract(ctx, contract.ID)
	// Delete ledger entries (rejected contracts typically have none)
	_ = s.ledgerRepo.DeleteByContractID(ctx, contract.ID)
	// Delete the contract
	if err := s.repo.Delete(ctx, contract.ID); err != nil {
		return fmt.Errorf("failed to delete contract: %w", err)
	}

	// Release lot so it can be reserved again
	lot, _ := s.lotRepo.FindByID(ctx, contract.LotID)
	if lot != nil {
		lot.Status = models.LotStatusAvailable
		logIgnoredError("release lot after deleting rejected contract", s.lotRepo.Update(ctx, lot))
	}

	logIgnoredError("write contract delete audit log", s.auditSvc.Log(ctx, actorID, "DELETE", "Contract", contract.ID,
		fmt.Sprintf("Contrato rechazado eliminado. Lote %d liberado para nueva reserva", contract.LotID), "", ""))
	return nil
}

// SystemActorID identifies cancellations triggered by background jobs rather
// than a signed-in admin.
const SystemActorID uint = 0

// Cancel cancels a contract, preserves its financial history and settles the
// ledger to zero. Pending/submitted payments are marked cancelled so collection
// jobs stop picking them up; paid payments stay untouched and are refunded in
// the ledger.
//
// The whole operation runs in one transaction with the contract row locked
// before the FSM check, so a concurrent payment approval either waits for the
// cancellation or is rejected against the cancelled state, and a failure in any
// step rolls the cancellation back.
func (s *ContractService) Cancel(ctx context.Context, id uint, note string, actorID uint) (*models.Contract, error) {
	if s.runInTx == nil {
		// Focused unit tests build the service without a runner; run the same
		// logic directly against the wired repositories.
		return s.cancelCore(ctx, id, note, actorID, false)
	}
	var updated *models.Contract
	err := s.runInTx(ctx, func(repos *repository.Repositories) error {
		txService := s.WithRepositories(repos)
		var err error
		updated, err = txService.cancelCore(ctx, id, note, actorID, true)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// cancelCore performs the cancellation writes. When locking is set, the
// contract row is loaded FOR UPDATE so the FSM check observes committed state.
func (s *ContractService) cancelCore(ctx context.Context, id uint, note string, actorID uint, locking bool) (*models.Contract, error) {
	var contract *models.Contract
	var err error
	if locking {
		contract, err = s.repo.FindByIDWithDetailsForUpdate(ctx, id)
	} else {
		contract, err = s.repo.FindByIDWithDetails(ctx, id)
	}
	if err != nil {
		return nil, err
	}

	// Use FSM to validate and transition state
	fsm := statemachine.NewContractFSM(contract)
	if err := fsm.Cancel(ctx); err != nil {
		return nil, fmt.Errorf("cannot cancel contract: %w", err)
	}

	contract.Note = &note
	contract.Active = false
	// The cancellation settles the ledger, so the cached balance is zero.
	zero := 0.0
	contract.Balance = &zero
	if err := s.repo.UpdateCancellation(ctx, contract); err != nil {
		return nil, err
	}

	// Keep the schedule rows for the history, but move the unpaid ones to
	// cancelled. Paid payments must survive so the refund can be calculated.
	if err := s.paymentRepo.UpdateStatusByContract(ctx, contract.ID,
		[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted},
		models.PaymentStatusCancelled); err != nil {
		return nil, fmt.Errorf("failed to cancel pending payments: %w", err)
	}
	// Mirror the batch update in the loaded contract so the response already
	// reflects the cancelled schedule.
	for i := range contract.Payments {
		payment := &contract.Payments[i]
		if payment.Status == models.PaymentStatusPending || payment.Status == models.PaymentStatusSubmitted {
			payment.Status = models.PaymentStatusCancelled
		}
	}

	paidTotal := 0.0
	for i := range contract.Payments {
		payment := &contract.Payments[i]
		if payment.Status == models.PaymentStatusPaid && payment.PaidAmount != nil {
			paidTotal += *payment.PaidAmount
		}
	}

	now := time.Now()
	if paidTotal > 0 {
		refund := &models.ContractLedgerEntry{
			ContractID:  contract.ID,
			Amount:      -paidTotal,
			Description: fmt.Sprintf("Reembolso por cancelación: L%.2f", paidTotal),
			EntryType:   models.EntryTypeRefund,
			EntryDate:   now,
		}
		if err := s.ledgerRepo.Create(ctx, refund); err != nil {
			return nil, fmt.Errorf("failed to create refund ledger entry: %w", err)
		}
	}

	// Write off the contract amount so the balance ends at zero: the initial
	// entry is -amount and the refund reversed every payment credit.
	if contract.Amount != nil && *contract.Amount > 0 {
		writeOff := &models.ContractLedgerEntry{
			ContractID:  contract.ID,
			Amount:      *contract.Amount,
			Description: fmt.Sprintf("Castigo por cancelación: L%.2f", *contract.Amount),
			EntryType:   models.EntryTypeAdjustment,
			EntryDate:   now,
		}
		if err := s.ledgerRepo.Create(ctx, writeOff); err != nil {
			return nil, fmt.Errorf("failed to create write-off ledger entry: %w", err)
		}
	}

	// Release the lot only when no other active contract is using it.
	other, err := s.repo.FindActiveByLot(ctx, contract.LotID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		logIgnoredError("find active contract on cancellation", err)
	} else if other == nil || other.ID == contract.ID {
		lot, _ := s.lotRepo.FindByID(ctx, contract.LotID)
		if lot != nil {
			lot.Status = models.LotStatusAvailable
			logIgnoredError("release lot on cancellation", s.lotRepo.Update(ctx, lot))
		}
	}

	// Commission credit: a commission already paid to the seller becomes a
	// recoverable pending credit. If the payout consumed earlier credits, those
	// are restored first and the new credit only covers the cash that was paid.
	// The hook is optional so focused tests can build the service without a
	// commission dependency.
	creditNote := ""
	if s.commissionSvc != nil && contract.CommissionPaidAt != nil && contract.SellerID != nil {
		gross := contract.CommissionAmount
		if gross <= 0 {
			gross = contract.CalculateCommission()
		}
		compensation, creditErr := s.commissionSvc.RestoreAndCreateCredit(
			ctx, contract, *contract.SellerID, gross, models.CommissionCreditSourceCancellation, actorID, false,
		)
		if creditErr != nil {
			return nil, fmt.Errorf("failed to create commission credit: %w", creditErr)
		}
		if compensation != nil {
			if compensation.Restored > models.MoneyEpsilon {
				creditNote += fmt.Sprintf(". Crédito aplicado restaurado: L%.2f", compensation.Restored)
			}
			if compensation.Credit != nil {
				creditNote += fmt.Sprintf(". Crédito de comisión: L%.2f", compensation.Credit.Amount)
			}
		}
	}

	// Background jobs have no human actor; attribute their audit entry to the
	// contract owner so the audit_logs foreign key stays valid.
	auditActorID := actorID
	if auditActorID == SystemActorID {
		auditActorID = contract.ApplicantUserID
	}
	logIgnoredError("write contract cancel audit log", s.auditSvc.Log(ctx, auditActorID, "CANCEL", "Contract", contract.ID,
		fmt.Sprintf("Contrato cancelado. Nota: %s. Reembolso: L%.2f%s", note, paidTotal, creditNote), "", ""))

	return contract, nil
}

// Close closes a contract when balance is paid off.
//
// The close runs in one transaction with the contract row locked before the
// balance check and the FSM transition, so a cancellation that committed first
// is observed (and the close is rejected) instead of being overwritten. The
// write is column-targeted (status, closed_at, active) and never saves the
// whole row.
func (s *ContractService) Close(ctx context.Context, id uint) (*models.Contract, error) {
	var closed *models.Contract
	if s.runInTx == nil {
		// Focused unit tests build the service without a runner.
		var err error
		closed, err = s.closeCore(ctx, id, false)
		if err != nil {
			return nil, err
		}
	} else {
		if err := s.runInTx(ctx, func(repos *repository.Repositories) error {
			txService := s.WithRepositories(repos)
			var err error
			closed, err = txService.closeCore(ctx, id, true)
			return err
		}); err != nil {
			return nil, err
		}
	}

	// Notify user after commit, so async readers never observe a half-closed
	// contract.
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		return s.notificationSvc.NotifyUser(ctx, closed.ApplicantUserID,
			"Contrato completado",
			"¡Felicidades! Tu contrato ha sido completado",
			models.NotificationTypeContractApproved)
	})

	return closed, nil
}

// closeCore performs the close transition on the given (possibly
// transaction-scoped) service. When locking is set, the row is loaded FOR
// UPDATE so the balance check and the FSM transition observe committed state.
func (s *ContractService) closeCore(ctx context.Context, id uint, locking bool) (*models.Contract, error) {
	var contract *models.Contract
	var err error
	if locking {
		contract, err = s.repo.FindByIDWithDetailsForUpdate(ctx, id)
	} else {
		contract, err = s.repo.FindByIDWithDetails(ctx, id)
	}
	if err != nil {
		return nil, err
	}

	// Calculate current balance
	balance, err := s.ledgerRepo.CalculateBalance(ctx, contract.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to calculate balance: %w", err)
	}

	if balance < 0 {
		return nil, fmt.Errorf("cannot close contract with outstanding balance: %.2f", balance)
	}

	// Use FSM to validate and transition
	fsm := statemachine.NewContractFSM(contract)
	if err := fsm.Close(ctx); err != nil {
		return nil, fmt.Errorf("cannot close contract: %w", err)
	}

	// Set closed timestamp
	now := time.Now()
	contract.ClosedAt = &now
	contract.Active = false

	if err := s.repo.UpdateClose(ctx, contract.ID, now); err != nil {
		return nil, err
	}

	// Update lot status to fully paid
	lot, _ := s.lotRepo.FindByID(ctx, contract.LotID)
	if lot != nil {
		lot.Status = models.LotStatusFullyPaid
		logIgnoredError("mark lot fully paid", s.lotRepo.Update(ctx, lot))
	}

	// Audit log
	logIgnoredError("write contract close audit log", s.auditSvc.Log(ctx, contract.ApplicantUserID, "CLOSE", "Contract", contract.ID,
		"Contrato completado y cerrado exitosamente", "", ""))

	return contract, nil
}

// MarkCommissionPaid records that the seller commission for an approved or
// closed contract has been paid out. When credit netting is enabled the pending
// seller credits are consumed first and the breakdown is returned.
func (s *ContractService) MarkCommissionPaid(ctx context.Context, id uint, actorID uint) (*models.Contract, *models.CommissionPayout, error) {
	contract, err := s.repo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	if contract.Status != models.ContractStatusApproved && contract.Status != models.ContractStatusClosed {
		return nil, nil, fmt.Errorf("solo se puede pagar la comisión de contratos aprobados o cerrados")
	}
	// Older contracts may not have the commission persisted; freeze the
	// resolved amount at payout time so the report and the payout agree.
	commission := contract.CommissionAmount
	if commission <= 0 {
		if s.commissionSvc != nil {
			if err := s.commissionSvc.EnsureContractCommission(ctx, contract); err != nil {
				return nil, nil, err
			}
			commission = contract.CommissionAmount
		}
	}
	if commission <= 0 {
		commission = contract.CalculateCommission()
	}
	commission = models.RoundMoney(commission)
	if commission <= 0 {
		return nil, nil, fmt.Errorf("el contrato no tiene comisión calculada")
	}
	if contract.CommissionPaidAt != nil {
		return nil, nil, fmt.Errorf("la comisión ya fue marcada como pagada")
	}

	var payout *models.CommissionPayout
	var paidSellerID *uint
	if s.commissionSvc != nil {
		payout, err = s.commissionSvc.PayCommission(ctx, contract, actorID, commission)
		if payout != nil {
			paidSellerID = payout.SellerID
			commission = payout.Commission
		}
	} else {
		commission, paidSellerID, err = s.repo.MarkCommissionPaid(ctx, contract.ID, actorID, commission)
	}
	if err != nil {
		return nil, nil, err
	}
	if payout != nil {
		commission = payout.Commission
	}
	contract.SellerID = paidSellerID
	if paidSellerID == nil {
		contract.Seller = nil
	} else if contract.Seller == nil || contract.Seller.ID != *paidSellerID {
		contract.Seller = nil
		if s.userRepo != nil {
			contract.Seller, _ = s.userRepo.FindByID(ctx, *paidSellerID)
		}
	}

	now := time.Now()
	contract.CommissionAmount = commission
	contract.CommissionPaidAt = &now
	contract.CommissionPaidBy = &actorID

	detail := fmt.Sprintf("Comisión pagada: %.2f", contract.CommissionAmount)
	if payout != nil {
		detail = fmt.Sprintf("Comisión pagada: bruto L%.2f, crédito aplicado L%.2f, efectivo L%.2f",
			payout.Commission, payout.AppliedTotal, payout.NetCash)
	}
	logIgnoredError("write commission paid audit log", s.auditSvc.Log(ctx, actorID, "COMMISSION_PAID", "Contract", contract.ID,
		detail, "", ""))

	return contract, payout, nil
}

// PreviewCommissionPayout returns the gross/applied/cash breakdown that paying
// this contract's commission would produce, without changing anything.
func (s *ContractService) PreviewCommissionPayout(ctx context.Context, contract *models.Contract) (*models.CommissionPayoutPreview, error) {
	if contract == nil {
		return nil, ErrNotFound
	}
	if contract.Status != models.ContractStatusApproved && contract.Status != models.ContractStatusClosed {
		return nil, fmt.Errorf("solo se puede pagar la comisión de contratos aprobados o cerrados")
	}
	if contract.CommissionPaidAt != nil {
		return nil, fmt.Errorf("la comisión ya fue marcada como pagada")
	}

	commission := contract.CommissionAmount
	if commission <= 0 && s.commissionSvc != nil {
		if err := s.commissionSvc.EnsureContractCommission(ctx, contract); err != nil {
			return nil, err
		}
		commission = contract.CommissionAmount
	}
	if commission <= 0 {
		commission = contract.CalculateCommission()
	}
	commission = models.RoundMoney(commission)
	if commission <= 0 {
		return nil, fmt.Errorf("el contrato no tiene comisión calculada")
	}
	if s.commissionSvc == nil {
		return &models.CommissionPayoutPreview{
			Commission: models.RoundMoney(commission),
			NetCash:    models.RoundMoney(commission),
		}, nil
	}
	return s.commissionSvc.PreviewCommissionPayout(ctx, contract, commission)
}

// CreatePrepaymentRequest records a customer request to pay part (or all) of
// the outstanding balance ahead of schedule. The payment stays submitted until
// staff validates the uploaded receipt; approving it applies the amount as a
// capital repayment and shortens the schedule.
func (s *ContractService) CreatePrepaymentRequest(ctx context.Context, contractGUID string, amount float64) (*models.Payment, error) {
	if amount <= 0 {
		return nil, fmt.Errorf("el monto debe ser mayor a cero")
	}

	contract, err := s.repo.FindByGUIDWithDetails(ctx, contractGUID)
	if err != nil {
		return nil, fmt.Errorf("contrato no encontrado")
	}
	if contract.Status != models.ContractStatusApproved {
		return nil, fmt.Errorf("solo puedes solicitar un pago anticipado de un contrato aprobado")
	}

	balance, err := s.ledgerRepo.CalculateBalance(ctx, contract.ID)
	if err != nil {
		return nil, fmt.Errorf("no se pudo calcular el saldo del contrato")
	}
	outstanding := -balance
	if outstanding <= 0.005 {
		return nil, fmt.Errorf("el contrato no tiene saldo pendiente")
	}
	if amount > outstanding+0.005 {
		return nil, fmt.Errorf("el monto no puede superar el saldo pendiente de L%.2f", outstanding)
	}

	payments, err := s.paymentRepo.FindByContract(ctx, contract.ID)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron revisar los pagos del contrato")
	}
	for _, payment := range payments {
		if payment.PaymentType == models.PaymentTypeCapitalRepayment && payment.Status == models.PaymentStatusSubmitted {
			return nil, fmt.Errorf("ya tienes una solicitud de pago anticipado en revisión")
		}
	}

	now := time.Now()
	description := fmt.Sprintf("Pago anticipado: L%.2f", amount)
	prepayment := &models.Payment{
		ContractID:  contract.ID,
		Amount:      amount,
		DueDate:     now,
		Status:      models.PaymentStatusSubmitted,
		PaymentType: models.PaymentTypeCapitalRepayment,
		Description: &description,
	}
	if err := s.paymentRepo.Create(ctx, prepayment); err != nil {
		return nil, fmt.Errorf("no se pudo registrar la solicitud de pago anticipado")
	}

	return prepayment, nil
}

// CapitalRepayment applies a capital repayment to the contract, reducing the
// pending obligations from the end of the schedule and settling the terminal
// balance when the repayment covers it.
//
// The outstanding-debt guard is a check-then-act, so the whole flow runs in one
// transaction with the contract row locked: two concurrent repayments can never
// both see the same outstanding balance and over-credit the ledger.
func (s *ContractService) CapitalRepayment(ctx context.Context, id uint, amount float64, actorID uint, ip, userAgent string) error {
	if amount <= 0 {
		return fmt.Errorf("repayment amount must be greater than 0")
	}

	var contract *models.Contract
	if s.runInTx == nil {
		// Focused unit tests: same logic, without the enclosing transaction.
		loaded, err := s.repo.FindByIDWithDetails(ctx, id)
		if err != nil {
			return fmt.Errorf("failed to load contract: %w", err)
		}
		if err := s.capitalRepaymentCore(ctx, loaded, amount); err != nil {
			return err
		}
		contract = loaded
	} else {
		if err := s.runInTx(ctx, func(repos *repository.Repositories) error {
			txService := s.WithRepositories(repos)
			loaded, err := txService.repo.FindByIDWithDetailsForUpdate(ctx, id)
			if err != nil {
				return fmt.Errorf("failed to load contract: %w", err)
			}
			if err := txService.capitalRepaymentCore(ctx, loaded, amount); err != nil {
				return err
			}
			contract = loaded
			return nil
		}); err != nil {
			return err
		}
	}

	// 5. Update contract balance and lot status if needed (post-commit async,
	// so async readers never observe a half-applied repayment).
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		// Calculate current balance
		balance, err := s.ledgerRepo.CalculateBalance(ctx, contract.ID)
		if err == nil {
			contract.Balance = &balance

			// Clear associations to prevent GORM from re-saving/resurrecting deleted payments
			// The contract object still has the stale 'Payments' slice from the original fetch,
			// which includes the payments we just deleted. Saving the contract with these
			// associations would re-insert them.
			contract.Payments = nil
			contract.LedgerEntries = nil

			logIgnoredError("update contract balance after capital repayment", s.repo.Update(ctx, contract))

			// Auto-close if balance >= 0
			if balance >= 0 {
				_, closeErr := s.Close(ctx, contract.ID)
				logIgnoredError("auto-close contract after capital repayment", closeErr)
			}
		}
		return nil
	})

	// 6. Audit log
	logIgnoredError("write capital repayment audit log", s.auditSvc.Log(ctx, actorID, "CAPITAL_REPAYMENT", "Contract", contract.ID,
		fmt.Sprintf("Abono a capital de L%.2f aplicado al contrato #%d", amount, contract.ID), ip, userAgent))

	return nil
}

// capitalRepaymentCore performs the guards and writes of a capital repayment
// on the given (possibly transaction-scoped) service.
func (s *ContractService) capitalRepaymentCore(ctx context.Context, contract *models.Contract, amount float64) error {
	// Check contract is approved
	if contract.Status != models.ContractStatusApproved {
		return fmt.Errorf("can only apply capital repayment to approved contracts")
	}

	// The ledger is authoritative: never credit more than the outstanding debt
	// or the schedule and the balance would disagree.
	balance, err := s.ledgerRepo.CalculateBalance(ctx, contract.ID)
	if err != nil {
		return fmt.Errorf("failed to calculate balance: %w", err)
	}
	outstanding := -balance
	if outstanding <= capitalRepaymentEpsilon {
		return fmt.Errorf("el contrato no tiene saldo pendiente")
	}
	if amount > outstanding+capitalRepaymentEpsilon {
		return fmt.Errorf("el abono no puede superar el saldo pendiente de L%.2f", outstanding)
	}

	// Create Payment record for the repayment (to show in schedule/history)
	now := time.Now()
	repaymentDescription := fmt.Sprintf("Abono a Capital: L%.2f", amount)
	repaymentPayment := &models.Payment{
		ContractID:  contract.ID,
		Amount:      amount,
		PaidAmount:  &amount,
		PaymentDate: &now,
		Status:      models.PaymentStatusPaid,
		PaymentType: models.PaymentTypeCapitalRepayment,
		Description: &repaymentDescription,
		ApprovedAt:  &now,
		DueDate:     now, // Using now as due date for recording purposes
	}
	if err := s.paymentRepo.Create(ctx, repaymentPayment); err != nil {
		return fmt.Errorf("failed to create repayment payment record: %w", err)
	}

	// Create prepayment ledger entry (credit) and link to payment
	prepaymentEntry := &models.ContractLedgerEntry{
		ContractID:  contract.ID,
		PaymentID:   &repaymentPayment.ID,
		Amount:      amount, // Positive (payment/credit)
		Description: repaymentDescription,
		EntryType:   models.EntryTypePrepayment,
		EntryDate:   now,
	}
	if err := s.ledgerRepo.Create(ctx, prepaymentEntry); err != nil {
		return fmt.Errorf("failed to create ledger entry: %w", err)
	}

	// Distribute the repayment over the pending obligations. Future
	// installments are removed or reduced, while the full balance (cash/bank
	// contracts) is marked as paid once covered.
	if _, err := applyCapitalToSchedule(ctx, s.paymentRepo, contract.ID, repaymentPayment.ID, amount); err != nil {
		return err
	}

	return nil
}

// SendReminder sends a manual payment/reservation reminder for one contract.
func (s *ContractService) SendReminder(ctx context.Context, guid string, actorID uint) error {
	contract, err := s.repo.FindByGUIDWithDetails(ctx, guid)
	if err != nil {
		return ErrNotFound
	}
	if err := s.emailSvc.SendReservationVoucherReminder(ctx, contract); err != nil {
		return err
	}
	logIgnoredError("audit contract reminder", s.auditSvc.Log(ctx, actorID, "REMINDER", "Contract", contract.ID,
		"Recordatorio de pago enviado al cliente", "", ""))
	return nil
}

// voucherReminderLeadHours is how long before the hold expires the customer is
// asked for the voucher, so a reminder is still actionable.
const voucherReminderLeadHours = 8

// SendReservationVoucherReminders emails customers whose reservation is about
// to expire without an uploaded voucher. It only contacts each reservation once.
func (s *ContractService) SendReservationVoucherReminders(ctx context.Context) error {
	lead := models.SettingsPolicySnapshot().HoldHours - voucherReminderLeadHours
	if lead < 1 {
		lead = 1
	}
	contracts, err := s.repo.FindReservationsAwaitingVoucher(ctx, lead)
	if err != nil {
		return err
	}

	for i := range contracts {
		contract := &contracts[i]
		if err := s.emailSvc.SendReservationVoucherReminder(ctx, contract); err != nil {
			logIgnoredError("send reservation voucher reminder", err)
			continue
		}
		if err := s.repo.MarkReservationReminderSent(ctx, contract.ID); err != nil {
			logIgnoredError("mark reservation reminder sent", err)
		}
	}

	return nil
}

func (s *ContractService) ReleaseUnpaidReservations(ctx context.Context) error {
	// Find reservations older than the configured hold without payment
	contracts, err := s.repo.FindPendingReservations(ctx, models.ReservationHoldHours())
	if err != nil {
		return err
	}

	for _, contract := range contracts {
		_, cancelErr := s.Cancel(ctx, contract.ID, "Reservación no pagada a tiempo", SystemActorID)
		logIgnoredError("cancel unpaid reservation", cancelErr)
	}

	return nil
}

// ContractConditionsInput carries the negotiated lot price and prima percentage
// an admin agreed with the client after approval.
type ContractConditionsInput struct {
	LotPrice           float64
	DownPaymentPercent float64
	ReserveAmount      *float64
	PaymentTerm        *int
	ActorID            uint
}

// Adjustment guards. The review guard keeps a receipt awaiting approval from
// being discarded by a regeneration; the state guard mirrors the UI sheet.
var (
	ErrConditionsState        = errors.New("solo se pueden ajustar las condiciones de un contrato aprobado o firmado")
	ErrPaymentsInReview       = errors.New("el contrato tiene pagos pendientes de revisión; resuélvelos antes de ajustar las condiciones")
	ErrInvalidConditionsPrice = errors.New("el precio del lote debe ser mayor que cero")
)

// AdjustConditions recalculates the negotiated price and prima of an approved
// or signed contract and regenerates only its unpaid schedule rows. Paid rows
// and the reservation row survive, the ledger records the price difference and
// one audit entry names the negotiation. Everything commits in one transaction.
func (s *ContractService) AdjustConditions(ctx context.Context, guid string, input ContractConditionsInput) (*models.Contract, error) {
	if s.runInTx == nil {
		return nil, ErrAssignmentTransactionUnavailable
	}
	var updated *models.Contract
	err := s.runInTx(ctx, func(repos *repository.Repositories) error {
		txService := s.WithRepositories(repos)
		var txErr error
		updated, txErr = txService.adjustConditionsLocked(ctx, guid, input)
		return txErr
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return updated, nil
}

// adjustConditionsLocked runs every write through the tx-scoped clone, so the
// audit service it inherits already shares the transaction.
func (s *ContractService) adjustConditionsLocked(ctx context.Context, guid string, input ContractConditionsInput) (*models.Contract, error) {
	contract, err := s.repo.FindByGUIDWithDetailsForUpdate(ctx, guid)
	if err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(contract.Status))
	if status != models.ContractStatusApproved && status != models.ContractStatusSigned {
		return nil, ErrConditionsState
	}
	if input.LotPrice <= 0 {
		return nil, ErrInvalidConditionsPrice
	}
	if err := s.ensureBankReference(ctx, contract); err != nil {
		return nil, err
	}

	payments, err := s.paymentRepo.FindByContract(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	for i := range payments {
		if payments[i].Status == models.PaymentStatusSubmitted {
			return nil, ErrPaymentsInReview
		}
	}

	oldAmount := floatValue(contract.Amount)
	oldPrima := floatValue(contract.DownPayment)
	oldReserve := floatValue(contract.ReserveAmount)
	oldTerm := contract.PaymentTerm

	reserve := oldReserve
	if input.ReserveAmount != nil {
		reserve = roundCents(*input.ReserveAmount)
	}
	term := oldTerm
	if input.PaymentTerm != nil {
		term = *input.PaymentTerm
	}
	if input.ReserveAmount != nil && math.Abs(reserve-oldReserve) > moneyTolerance {
		for i := range payments {
			if payments[i].PaymentType != models.PaymentTypeReservation {
				continue
			}
			if payments[i].Status == models.PaymentStatusPaid ||
				payments[i].Status == models.PaymentStatusSubmitted {
				return nil, ErrReservationLocked
			}
		}
	}

	bankFixed := strings.EqualFold(contract.FinancingType, models.FinancingTypeBank) &&
		contract.BankID != nil && contract.BankReferencePercent != nil
	prima := roundCents(input.LotPrice * input.DownPaymentPercent / 100)
	if bankFixed {
		reference := *contract.BankReferencePercent
		if math.Abs(input.DownPaymentPercent-reference) > moneyTolerance {
			return nil, pricingError(
				PricingErrDownPaymentPercentFixedByBank,
				fmt.Sprintf("la prima del banco está fijada en %.2f%% del precio", reference),
				map[string]any{"bank_reference_percent": reference},
			)
		}
		prima = BankPrima(input.LotPrice, reference)
	}
	candidate := *contract
	candidate.Amount = &input.LotPrice
	candidate.DownPayment = &prima
	if input.ReserveAmount != nil {
		candidate.ReserveAmount = &reserve
	}
	if input.PaymentTerm != nil {
		candidate.PaymentTerm = term
	}
	if err := ValidateContractPricing(&candidate); err != nil {
		return nil, err
	}

	changed := math.Abs(oldAmount-input.LotPrice) > moneyTolerance ||
		math.Abs(oldPrima-prima) > moneyTolerance ||
		(input.ReserveAmount != nil && math.Abs(reserve-oldReserve) > moneyTolerance) ||
		(input.PaymentTerm != nil && term != oldTerm)
	if !changed {
		return s.repo.FindByGUIDWithDetails(ctx, guid)
	}

	contract.Amount = &input.LotPrice
	contract.DownPayment = &prima
	contract.ReserveAmount = &reserve
	contract.PaymentTerm = term
	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, err
	}

	// The reservation row is kept; only an unpaid one changes its amount.
	if input.ReserveAmount != nil && math.Abs(reserve-oldReserve) > moneyTolerance {
		if err := s.rescheduleReservation(ctx, contract, payments, reserve); err != nil {
			return nil, err
		}
	}

	// The ledger is authoritative: a higher price adds debt (negative entry),
	// a lower one releases it. The balance cache is recomputed from the ledger.
	if delta := oldAmount - input.LotPrice; math.Abs(delta) > moneyTolerance {
		entry := &models.ContractLedgerEntry{
			ContractID:  contract.ID,
			Amount:      delta,
			Description: "Ajuste de condiciones negociadas",
			EntryType:   models.EntryTypeAdjustment,
			EntryDate:   models.BusinessNow(),
		}
		if err := s.ledgerRepo.Create(ctx, entry); err != nil {
			return nil, fmt.Errorf("failed to write the conditions adjustment: %w", err)
		}
	}
	balance, err := s.ledgerRepo.CalculateBalance(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	contract.Balance = &balance
	if err := s.repo.Update(ctx, contract); err != nil {
		return nil, err
	}

	regenerated, err := s.regenerateUnpaidSchedule(ctx, contract, payments)
	if err != nil {
		return nil, err
	}

	if s.auditSvc != nil {
		detail := fmt.Sprintf(
			"Condiciones ajustadas: precio %.2f → %.2f, prima %.2f → %.2f (%.0f%%), reserva %.2f → %.2f, plazo %d → %d, %d pagos regenerados",
			oldAmount, input.LotPrice, oldPrima, prima, input.DownPaymentPercent,
			oldReserve, reserve, oldTerm, term, regenerated,
		)
		if err := s.auditSvc.Log(ctx, input.ActorID, "ADJUST_CONDITIONS", "Contract", contract.ID, detail, "", ""); err != nil {
			return nil, err
		}
	}

	return s.repo.FindByGUIDWithDetails(ctx, guid)
}

// rescheduleReservation keeps the reservation due date and updates its amount,
// or removes the row when the negotiated reservation becomes zero.
func (s *ContractService) rescheduleReservation(ctx context.Context, contract *models.Contract, payments []models.Payment, reserve float64) error {
	for i := range payments {
		payment := payments[i]
		if payment.PaymentType != models.PaymentTypeReservation {
			continue
		}
		if payment.Status == models.PaymentStatusPaid || payment.Status == models.PaymentStatusSubmitted {
			return ErrReservationLocked
		}
		if reserve <= 0 {
			return s.paymentRepo.Delete(ctx, payment.ID)
		}
		payment.Amount = reserve
		return s.paymentRepo.Update(ctx, &payment)
	}
	if reserve <= 0 {
		return nil
	}
	policy := models.SettingsPolicySnapshot()
	row := &models.Payment{
		ContractID:  contract.ID,
		Amount:      reserve,
		DueDate:     models.BusinessNow().AddDate(0, 0, policy.ReservationDueDays),
		Status:      models.PaymentStatusPending,
		PaymentType: models.PaymentTypeReservation,
		Description: stringPtr("Pago de Reserva"),
	}
	return s.paymentRepo.Create(ctx, row)
}

// regenerateUnpaidSchedule deletes the unpaid non-reservation rows and reissues
// them from the first unpaid due date the old plan had, amortizing what is still
// owed after the paid rows. Paid rows and the reservation row are never touched.
func (s *ContractService) regenerateUnpaidSchedule(ctx context.Context, contract *models.Contract, existing []models.Payment) (int, error) {
	var anchor time.Time
	var unpaid []models.Payment
	paidInstallments := 0
	paidInstallmentsAmount := 0.0
	paidPrincipal := 0.0
	paidDownPayment := false
	for i := range existing {
		payment := existing[i]
		if payment.Status == models.PaymentStatusPaid {
			switch payment.PaymentType {
			case models.PaymentTypeInstallment:
				paidInstallments++
				paidInstallmentsAmount += payment.Amount
			case models.PaymentTypeDownPayment, models.PaymentTypeFull:
				paidPrincipal += payment.Amount
				if payment.PaymentType == models.PaymentTypeDownPayment {
					paidDownPayment = true
				}
			}
			continue
		}
		if payment.Status == models.PaymentStatusCancelled ||
			payment.PaymentType == models.PaymentTypeReservation {
			continue
		}
		unpaid = append(unpaid, payment)
		if anchor.IsZero() || payment.DueDate.Before(anchor) {
			anchor = payment.DueDate
		}
	}
	for i := range unpaid {
		if err := s.paymentRepo.Delete(ctx, unpaid[i].ID); err != nil {
			return 0, fmt.Errorf("failed to remove the unpaid schedule row: %w", err)
		}
	}

	opts := RebuildUnpaidOptions{
		PaidInstallments:       paidInstallments,
		PaidInstallmentsAmount: paidInstallmentsAmount,
		SkipPrimaBalance:       paidDownPayment,
	}
	ft := strings.ToLower(strings.TrimSpace(contract.FinancingType))
	if ft == models.FinancingTypeBank || ft == models.FinancingTypeCash {
		pendingPrima := 0.0
		if !paidDownPayment {
			pendingPrima = floatValue(contract.DownPayment) - floatValue(contract.ReserveAmount)
			if pendingPrima < 0 {
				pendingPrima = 0
			}
		}
		remaining := floatValue(contract.Amount) - floatValue(contract.ReserveAmount) - paidPrincipal - pendingPrima
		if remaining < 0 {
			remaining = 0
		}
		opts.BankRemaining = &remaining
	} else if contract.PaymentTerm <= paidInstallments {
		financed := floatValue(contract.Amount) - floatValue(contract.DownPayment) - paidInstallmentsAmount
		if financed > moneyTolerance {
			return 0, fmt.Errorf("el plazo debe ser mayor que las cuotas ya pagadas")
		}
	}

	rows, err := s.paymentSchedule.RebuildUnpaid(contract, anchor, opts)
	if err != nil {
		return 0, fmt.Errorf("failed to regenerate the schedule: %w", err)
	}
	for i := range rows {
		if err := s.paymentRepo.Create(ctx, &rows[i]); err != nil {
			return 0, fmt.Errorf("failed to create the regenerated payment: %w", err)
		}
	}
	return len(rows), nil
}

// ensureBankReference loads the registry percentage of a bank contract that
// was created before pricing needed it. It accepts any existing bank, because
// a contract keeps its fixed prima even if the bank was later deactivated.
func (s *ContractService) ensureBankReference(ctx context.Context, contract *models.Contract) error {
	if contract == nil || contract.BankID == nil || contract.BankReferencePercent != nil {
		return nil
	}
	if s.bankSvc == nil {
		return ErrBankNotFound
	}
	bank, err := s.bankSvc.Resolve(ctx, *contract.BankID)
	if err != nil {
		return err
	}
	reference := bank.ReferenceDownPaymentPercent
	name := bank.Name
	contract.BankReferencePercent = &reference
	contract.BankName = &name
	return nil
}

// applyApproveConditions overlays the negotiated values on a pending contract
// and validates the result with the same pricing policy used everywhere else.
func (s *ContractService) applyApproveConditions(ctx context.Context, contract *models.Contract, input *ApproveConditionsInput) error {
	if input == nil {
		return nil
	}
	if err := s.ensureBankReference(ctx, contract); err != nil {
		return err
	}
	if input.ReserveAmount != nil && contract.ReserveAmount != nil &&
		roundCents(*input.ReserveAmount) != roundCents(*contract.ReserveAmount) {
		payments, err := s.paymentRepo.FindByContract(ctx, contract.ID)
		if err != nil {
			return err
		}
		for i := range payments {
			if payments[i].PaymentType != models.PaymentTypeReservation {
				continue
			}
			if payments[i].Status == models.PaymentStatusPaid ||
				payments[i].Status == models.PaymentStatusSubmitted {
				return ErrReservationLocked
			}
		}
	}
	if input.LotPrice != nil {
		if *input.LotPrice <= 0 {
			return ErrInvalidConditionsPrice
		}
		contract.Amount = input.LotPrice
	}
	bankFixed := strings.EqualFold(contract.FinancingType, models.FinancingTypeBank) &&
		contract.BankID != nil && contract.BankReferencePercent != nil
	if input.DownPaymentPercent != nil {
		price := floatValue(contract.Amount)
		if price <= 0 {
			return ErrInvalidConditionsPrice
		}
		if bankFixed {
			reference := *contract.BankReferencePercent
			if math.Abs(*input.DownPaymentPercent-reference) > moneyTolerance {
				return pricingError(
					PricingErrDownPaymentPercentFixedByBank,
					fmt.Sprintf("la prima del banco está fijada en %.2f%% del precio", reference),
					map[string]any{"bank_reference_percent": reference},
				)
			}
			prima := BankPrima(price, reference)
			contract.DownPayment = &prima
		} else {
			prima := roundCents(price * (*input.DownPaymentPercent) / 100)
			contract.DownPayment = &prima
		}
	} else if bankFixed && input.LotPrice != nil {
		// A negotiated price re-derives the bank's fixed prima.
		prima := BankPrima(floatValue(contract.Amount), *contract.BankReferencePercent)
		contract.DownPayment = &prima
	}
	if input.ReserveAmount != nil {
		if *input.ReserveAmount < 0 {
			return errors.New("la reserva no puede ser negativa")
		}
		contract.ReserveAmount = input.ReserveAmount
	}
	if input.PaymentTerm != nil {
		if *input.PaymentTerm < 1 {
			return errors.New("el plazo debe ser al menos 1")
		}
		contract.PaymentTerm = *input.PaymentTerm
	}
	return ValidateContractPricing(contract)
}
