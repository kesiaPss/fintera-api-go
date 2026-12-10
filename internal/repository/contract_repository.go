package repository

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ContractRepository defines the interface for contract data access
type ContractRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Contract, error)
	FindByIDWithDetails(ctx context.Context, id uint) (*models.Contract, error)
	FindByGUIDWithDetails(ctx context.Context, guid string) (*models.Contract, error)
	FindByIDWithDetailsForUpdate(ctx context.Context, id uint) (*models.Contract, error)
	FindByGUIDWithDetailsForUpdate(ctx context.Context, guid string) (*models.Contract, error)
	// LockByID takes a row-level FOR UPDATE lock on the contract without
	// loading it. Payment state changes call it first so all flows lock in
	// the same order (contract, then payment) and cannot deadlock. It is
	// meaningful only inside a RunInTx transaction.
	LockByID(ctx context.Context, id uint) error
	FindByLot(ctx context.Context, lotID uint) ([]models.Contract, error)
	FindByUser(ctx context.Context, userID uint) ([]models.Contract, error)
	// FindByUserIDs returns the contracts of the given applicants with their
	// payments preloaded, in one query per association. The credit-score job
	// uses it to avoid one contract query per user plus one payment query per
	// contract.
	FindByUserIDs(ctx context.Context, userIDs []uint) ([]models.Contract, error)
	// PortfolioContractsByApplicants returns the contract lines of a seller's
	// clients in one query: approved/signed/closed contracts plus the pending or
	// submitted reservation that holds a lot.
	PortfolioContractsByApplicants(ctx context.Context, userIDs []uint) ([]models.PortfolioContractRow, error)
	// ClientIDsWithOverdueInstallments marks the clients whose approved contract
	// has an installment past due. The portfolio renders those rows as Mora.
	ClientIDsWithOverdueInstallments(ctx context.Context, userIDs []uint) (map[uint]bool, error)
	Create(ctx context.Context, contract *models.Contract) error
	// CreateWithIdentityDocuments persists the contract and its identity
	// document links in a single transaction, so a contract never exists
	// without the links of its applicant.
	CreateWithIdentityDocuments(ctx context.Context, contract *models.Contract, links []models.ContractIdentityDocument) error
	Update(ctx context.Context, contract *models.Contract) error
	// UpdateBalance writes only the cached balance column. Balance refreshes
	// must use it instead of Update: the contract row may have changed after it
	// was read (status, notes, commission fields), and a full-row save would
	// overwrite those columns with stale values.
	UpdateBalance(ctx context.Context, id uint, balance float64) error
	// UpdateClose writes only the columns a close transition owns. Like the
	// balance refresh, it must not save the whole row.
	UpdateClose(ctx context.Context, id uint, closedAt time.Time) error
	// UpdateCancellation locks the contract and writes only cancellation-owned
	// fields, preserving a commission payout that may complete concurrently.
	UpdateCancellation(ctx context.Context, contract *models.Contract) error
	Delete(ctx context.Context, id uint) error
	List(ctx context.Context, query *ContractQuery) ([]models.Contract, int64, error)
	// StreamForCommissions reads contracts for the commissions report in
	// keyset batches (created_at, id) descending, applying only the filters
	// the report uses (seller scope, status_in, commission date range) and the
	// associations the report reads. It skips the TotalPaid aggregate and the
	// next-payment attachment that List performs, so peak memory is one batch
	// regardless of how many contracts match.
	StreamForCommissions(ctx context.Context, query *ContractQuery, batchSize int, fn func(batch []models.Contract) error) error
	FindActiveByLot(ctx context.Context, lotID uint) (*models.Contract, error)
	FindPendingReservations(ctx context.Context, olderThan int) ([]models.Contract, error)
	FindReservationsAwaitingVoucher(ctx context.Context, olderThanHours int) ([]models.Contract, error)
	MarkReservationReminderSent(ctx context.Context, id uint) error
	MarkCommissionPaid(ctx context.Context, id uint, paidBy uint, amount float64) (float64, *uint, error)
	GetStats(ctx context.Context, sellerID uint, financingType string) (*ContractStats, error)
	HasActiveContracts(ctx context.Context, userID uint) (bool, error)
}

// ContractQuery extends ListQuery with contract-specific filters
type ContractQuery struct {
	*ListQuery
	UserID    uint
	IsAdmin   bool
	Status    string
	LotID     uint
	ProjectID uint
	// FilterBySeller includes contracts where the user is the assigned seller,
	// not only where the user created the contract. Sellers use it for their
	// commission report.
	FilterBySeller bool
	// SellerID restricts an admin listing to one seller's book: contracts they
	// created plus the ones assigned to them and accepted. The portfolio page
	// links "Ver contratos del vendedor" here.
	SellerID uint
}

type contractRepository struct {
	db *gorm.DB
}

// NewContractRepository creates a new contract repository
func NewContractRepository(db *gorm.DB) ContractRepository {
	return &contractRepository{db: db}
}

func (r *contractRepository) FindByID(ctx context.Context, id uint) (*models.Contract, error) {
	var contract models.Contract
	err := r.db.WithContext(ctx).First(&contract, id).Error
	if err != nil {
		return nil, err
	}
	return &contract, nil
}

func (r *contractRepository) FindByIDWithDetails(ctx context.Context, id uint) (*models.Contract, error) {
	var contract models.Contract
	// Load contract + Lot, Project, ApplicantUser, Creator in one query via Joins (avoids 4 separate Preload round-trips).
	// Payments and LedgerEntries are one-to-many so we keep 2 Preloads (3 queries total instead of 6).
	err := r.db.WithContext(ctx).
		Joins("Lot").
		Joins("Lot.Project").
		Joins("ApplicantUser").
		Joins("Creator").
		Preload("Seller").
		Preload("Payments", func(db *gorm.DB) *gorm.DB {
			return db.Order("due_date ASC")
		}).
		Preload("LedgerEntries", func(db *gorm.DB) *gorm.DB {
			return db.Order("entry_date ASC")
		}).
		First(&contract, id).Error
	if err != nil {
		return nil, err
	}
	return &contract, nil
}

func (r *contractRepository) FindByGUIDWithDetails(ctx context.Context, guid string) (*models.Contract, error) {
	var contract models.Contract
	err := r.db.WithContext(ctx).
		Joins("Lot").
		Joins("Lot.Project").
		Joins("ApplicantUser").
		Joins("Creator").
		Preload("Seller").
		Preload("Payments", func(db *gorm.DB) *gorm.DB {
			return db.Order("due_date ASC")
		}).
		Preload("LedgerEntries", func(db *gorm.DB) *gorm.DB {
			return db.Order("entry_date ASC")
		}).
		Where("contracts.guid = ?", guid).
		First(&contract).Error
	if err != nil {
		return nil, err
	}
	return &contract, nil
}

func (r *contractRepository) LockByID(ctx context.Context, id uint) error {
	var locked models.Contract
	return r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		First(&locked, id).Error
}

// FindByIDWithDetailsForUpdate locks the contract row before loading its
// associated detail. The second read uses the same transaction-scoped handle.
func (r *contractRepository) FindByIDWithDetailsForUpdate(ctx context.Context, id uint) (*models.Contract, error) {
	var locked models.Contract
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		First(&locked, id).Error; err != nil {
		return nil, err
	}
	return r.FindByIDWithDetails(ctx, locked.ID)
}

// FindByGUIDWithDetailsForUpdate locks the contract row before loading its
// associated detail. The lock remains held until the caller's transaction ends.
func (r *contractRepository) FindByGUIDWithDetailsForUpdate(ctx context.Context, guid string) (*models.Contract, error) {
	var locked models.Contract
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		Where("guid = ?", guid).
		First(&locked).Error; err != nil {
		return nil, err
	}
	return r.FindByIDWithDetails(ctx, locked.ID)
}

func (r *contractRepository) FindByLot(ctx context.Context, lotID uint) ([]models.Contract, error) {
	var contracts []models.Contract
	err := r.db.WithContext(ctx).
		Where("lot_id = ?", lotID).
		Preload("ApplicantUser").
		Find(&contracts).Error
	return contracts, err
}

func (r *contractRepository) FindByUser(ctx context.Context, userID uint) ([]models.Contract, error) {
	var contracts []models.Contract
	err := r.db.WithContext(ctx).
		Where("applicant_user_id = ?", userID).
		Preload("Lot.Project").
		Preload("Seller").
		Preload("Payments").
		Find(&contracts).Error
	return contracts, err
}

func (r *contractRepository) FindByUserIDs(ctx context.Context, userIDs []uint) ([]models.Contract, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	var contracts []models.Contract
	err := r.db.WithContext(ctx).
		Where("applicant_user_id IN ?", userIDs).
		Preload("Payments").
		Find(&contracts).Error
	return contracts, err
}

// PortfolioContractsByApplicants reads every contract line a portfolio page needs
// in one query. Cancelled, rejected and deleted contracts are excluded: a
// cancelled contract must not hold a client at Reservation, and a rejected one
// never reserved its lot.
func (r *contractRepository) PortfolioContractsByApplicants(ctx context.Context, userIDs []uint) ([]models.PortfolioContractRow, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	var rows []models.PortfolioContractRow
	err := r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Select("contracts.id AS contract_id, contracts.applicant_user_id, lots.name AS lot_name, projects.name AS project_name, contracts.status, contracts.created_at").
		Joins("JOIN lots ON lots.id = contracts.lot_id").
		Joins("JOIN projects ON projects.id = lots.project_id").
		Where("contracts.applicant_user_id IN ?", userIDs).
		Where("contracts.status IN ?", []string{
			models.ContractStatusPending,
			models.ContractStatusSubmitted,
			models.ContractStatusApproved,
			models.ContractStatusSigned,
			models.ContractStatusClosed,
		}).
		Order("contracts.created_at ASC").
		Scan(&rows).Error
	return rows, err
}

// ClientIDsWithOverdueInstallments reports which clients have at least one
// overdue installment on an approved contract.
func (r *contractRepository) ClientIDsWithOverdueInstallments(ctx context.Context, userIDs []uint) (map[uint]bool, error) {
	overdue := make(map[uint]bool)
	if len(userIDs) == 0 {
		return overdue, nil
	}
	var ids []uint
	err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Distinct("contracts.applicant_user_id").
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("contracts.applicant_user_id IN ?", userIDs).
		Where("contracts.status IN ?", []string{models.ContractStatusApproved, models.ContractStatusSigned}).
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Pluck("contracts.applicant_user_id", &ids).Error
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		overdue[id] = true
	}
	return overdue, nil
}

func (r *contractRepository) Create(ctx context.Context, contract *models.Contract) error {
	return r.db.WithContext(ctx).Create(contract).Error
}

// CreateWithIdentityDocuments writes the contract and its identity document
// links in one transaction. The contract id is stamped on the links after the
// contract is inserted: GORM does not fill a plain foreign key from a detached
// slice.
func (r *contractRepository) CreateWithIdentityDocuments(ctx context.Context, contract *models.Contract, links []models.ContractIdentityDocument) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(contract).Error; err != nil {
			return err
		}
		if len(links) == 0 {
			return nil
		}
		for i := range links {
			links[i].ContractID = contract.ID
		}
		return tx.Create(&links).Error
	})
}

func (r *contractRepository) Update(ctx context.Context, contract *models.Contract) error {
	return r.db.WithContext(ctx).Save(contract).Error
}

// UpdateBalance writes only the balance column, leaving every other column
// untouched so a refresh cannot resurrect stale values read before another
// request updated the same row.
func (r *contractRepository) UpdateBalance(ctx context.Context, id uint, balance float64) error {
	result := r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("id = ?", id).
		Update("balance", balance)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateClose writes only the columns the close transition owns (status,
// closed_at, active), never the whole row.
func (r *contractRepository) UpdateClose(ctx context.Context, id uint, closedAt time.Time) error {
	result := r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"status":    models.ContractStatusClosed,
			"closed_at": closedAt,
			"active":    false,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateCancellation serializes cancellation against commission payout and
// preserves the latest commission fields on the row. Without the row lock a
// stale cancellation snapshot could overwrite a payout committed concurrently.
func (r *contractRepository) UpdateCancellation(ctx context.Context, contract *models.Contract) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current models.Contract
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "commission_amount", "commission_paid_at", "commission_paid_by", "status").
			First(&current, contract.ID).Error; err != nil {
			return err
		}
		if !current.MayCancel() {
			return fmt.Errorf("contract cannot be cancelled in current state: %s", current.Status)
		}
		if err := tx.Model(&models.Contract{}).
			Where("id = ?", contract.ID).
			Updates(map[string]interface{}{
				"status":  contract.Status,
				"active":  contract.Active,
				"note":    contract.Note,
				"balance": contract.Balance,
			}).Error; err != nil {
			return err
		}

		contract.CommissionAmount = current.CommissionAmount
		contract.CommissionPaidAt = current.CommissionPaidAt
		contract.CommissionPaidBy = current.CommissionPaidBy
		return nil
	})
}

func (r *contractRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Contract{}, id).Error
}

func (r *contractRepository) List(ctx context.Context, query *ContractQuery) ([]models.Contract, int64, error) {
	var contracts []models.Contract
	var total int64

	db := r.db.WithContext(ctx).Model(&models.Contract{})

	// Admin listing of one seller's book. It mirrors the seller's own scope so
	// the admin lands on the same set the seller sees.
	if query.IsAdmin && query.SellerID > 0 {
		db = db.Where("(contracts.creator_id = ? OR (contracts.seller_id = ? AND contracts.assignment_status = ?))",
			query.SellerID, query.SellerID, models.AssignmentStatusAccepted)
	}

	// Filter by creator if not admin. Seller-scoped reports also include the
	// contracts where the user is the assigned seller.
	if !query.IsAdmin && query.UserID > 0 {
		if query.FilterBySeller {
			db = db.Where("(contracts.creator_id = ? OR (contracts.seller_id = ? AND contracts.assignment_status = ?))", query.UserID, query.UserID, models.AssignmentStatusAccepted)
		} else {
			db = db.Where("creator_id = ?", query.UserID)
		}
	}

	// Apply status filter (single or multiple via status_in)
	if query.Filters != nil {
		if val, ok := query.Filters["status_in"]; ok && val != "" {
			statuses := strings.Split(val, ",")
			for i, s := range statuses {
				statuses[i] = strings.TrimSpace(s)
			}
			if len(statuses) > 0 {
				db = db.Where("contracts.status IN ?", statuses)
			}
		}
	}
	if query.Filters == nil || query.Filters["status_in"] == "" {
		if query.Status != "" {
			db = db.Where("contracts.status = ?", query.Status)
		}
	}

	// Apply lot filter
	if query.LotID > 0 {
		db = db.Where("contracts.lot_id = ?", query.LotID)
	}

	// Apply approved_at date filters
	if query.Filters != nil {
		if val, ok := query.Filters["approved_from"]; ok && val != "" {
			db = db.Where("contracts.approved_at >= ?", val)
		}
		if val, ok := query.Filters["approved_to"]; ok && val != "" {
			// Ensure we include the full day if only date is provided
			if len(val) == 10 { // YYYY-MM-DD
				val += " 23:59:59"
			}
			db = db.Where("contracts.approved_at <= ?", val)
		}
		// Commission reports use the accrual date. Older contracts without an
		// accrual date fall back to the approval timestamp.
		if val, ok := query.Filters["commission_from"]; ok && val != "" {
			db = db.Where("(contracts.commission_accrual_date >= ? OR (contracts.commission_accrual_date IS NULL AND contracts.approved_at >= ?))", val, val)
		}
		if val, ok := query.Filters["commission_to"]; ok && val != "" {
			// commission_accrual_date is DATE: comparing it with the ISO date
			// includes the full day without a timestamp cast.
			db = db.Where("(contracts.commission_accrual_date <= ? OR (contracts.commission_accrual_date IS NULL AND contracts.approved_at < (?::date + INTERVAL '1 day')))", val, val)
		}
		// Apply created_at date filters (General date filter)
		if val, ok := query.Filters["start_date"]; ok && val != "" {
			db = db.Where("contracts.created_at >= ?", val)
		}
		if val, ok := query.Filters["end_date"]; ok && val != "" {
			// Ensure we include the full day if only date is provided
			if len(val) == 10 { // YYYY-MM-DD
				val += " 23:59:59"
			}
			db = db.Where("contracts.created_at <= ?", val)
		}
		// Financing filters: the modality and, for bank contracts, the bank or
		// financier name the customer reported (free text, partial match).
		if val, ok := query.Filters["financing_type"]; ok && val != "" {
			db = db.Where("contracts.financing_type = ?", val)
		}
		if val, ok := query.Filters["bank_name"]; ok && val != "" {
			db = db.Where("contracts.bank_name ILIKE ?", "%"+val+"%")
		}
	}

	if val, ok := query.Filters["guid"]; ok && val != "" {
		db = db.Where("contracts.guid = ?", val)
	}

	// Apply search (JOINs only for filtering; associations loaded via Preload below)
	if query.Search != "" {
		if id, err := strconv.Atoi(strings.TrimSpace(query.Search)); err == nil {
			// A numeric search_term targets the contract number exactly, so
			// "5" never pulls lots like "Lote 005" or contract #56.
			db = db.Where("contracts.id = ?", id)
		} else {
			search := "%" + query.Search + "%"
			db = db.Joins("LEFT JOIN users ON users.id = contracts.applicant_user_id").
				Joins("LEFT JOIN lots ON lots.id = contracts.lot_id").
				Joins("LEFT JOIN projects ON projects.id = lots.project_id").
				Where("users.full_name ILIKE ? OR users.email ILIKE ? OR lots.name ILIKE ? OR projects.name ILIKE ? OR contracts.id::text ILIKE ? OR contracts.guid ILIKE ?",
					search, search, search, search, search, search)
		}
	}

	// Count total using a separate session so the main query is not altered by Count()
	countDB := db.Session(&gorm.Session{})
	if err := countDB.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Apply sorting with allowlist to prevent SQL injection
	allowedSortColumns := map[string]bool{
		"id":                true,
		"lot_id":            true,
		"applicant_user_id": true,
		"payment_term":      true,
		"guid":              true,
		"financing_type":    true,
		"status":            true,
		"amount":            true,
		"balance":           true,
		"approved_at":       true,
		"active":            true,
		"created_at":        true,
		"updated_at":        true,
	}

	if query.SortBy != "" && allowedSortColumns[query.SortBy] {
		sortDir := "ASC"
		if query.SortDir == "desc" {
			sortDir = "DESC"
		}
		db = db.Order(fmt.Sprintf("contracts.%s %s", query.SortBy, sortDir))
	} else {
		db = db.Order("contracts.created_at DESC")
	}

	// Apply pagination
	if query.PerPage > 0 {
		db = db.Offset((query.Page - 1) * query.PerPage).Limit(query.PerPage)
	}

	// Load associations (Lot.Project, ApplicantUser, Creator, Seller). The user
	// associations are narrowed to the columns the list DTO reads: users rows
	// are wide (password hash, settings, ...) and the full row is wasted I/O.
	err := db.
		Preload("Lot.Project").
		Preload("ApplicantUser", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name", "phone", "identity", "credit_score")
		}).
		Preload("Creator", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name")
		}).
		Preload("Seller", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name", "phone", "email")
		}).
		Find(&contracts).Error

	if err != nil {
		return nil, 0, err
	}

	// Calculate TotalPaid for each contract using aggregation
	if len(contracts) > 0 {
		var contractIDs []uint
		for _, c := range contracts {
			contractIDs = append(contractIDs, c.ID)
		}

		type Result struct {
			ContractID uint
			Total      float64
		}
		var results []Result

		// Sum paid_amount for payments with status 'paid'
		// Note: We use paid_amount as it's the actual transaction amount
		if err := r.db.Model(&models.Payment{}).
			Select("contract_id, COALESCE(SUM(paid_amount), 0) as total").
			Where("contract_id IN ? AND status = ?", contractIDs, models.PaymentStatusPaid).
			Group("contract_id").
			Scan(&results).Error; err == nil {

			// Map results to contracts
			resultMap := make(map[uint]float64)
			for _, res := range results {
				resultMap[res.ContractID] = res.Total
			}

			for i := range contracts {
				if val, ok := resultMap[contracts[i].ID]; ok {
					contracts[i].TotalPaid = val
				}
			}
		}
	}

	// Attach the next collectable payment in one extra query instead of
	// preloading every installment for every contract in the page.
	if len(contracts) > 0 {
		if err := r.loadNextPayments(ctx, contracts); err != nil {
			return nil, 0, err
		}
		if err := r.loadPaymentsInReview(ctx, contracts); err != nil {
			return nil, 0, err
		}
	}

	return contracts, total, err
}

// StreamForCommissions reads contracts for the commissions report in keyset
// batches ordered (created_at, id) DESC to match List's default order, using a
// Postgres row-value cursor. It applies only the filters GenerateCommissions
// sets and preloads only the associations it reads, skipping the TotalPaid
// aggregate and next-payment attachment. See the interface doc for rationale.
func (r *contractRepository) StreamForCommissions(ctx context.Context, query *ContractQuery, batchSize int, fn func(batch []models.Contract) error) error {
	if batchSize <= 0 {
		batchSize = PaymentScanBatchSize
	}

	var (
		cursorTime time.Time
		cursorID   uint
		hasCursor  bool
	)
	for {
		db := r.db.WithContext(ctx).Model(&models.Contract{})

		if !query.IsAdmin && query.UserID > 0 {
			if query.FilterBySeller {
				db = db.Where("(contracts.creator_id = ? OR (contracts.seller_id = ? AND contracts.assignment_status = ?))",
					query.UserID, query.UserID, models.AssignmentStatusAccepted)
			} else {
				db = db.Where("creator_id = ?", query.UserID)
			}
		}

		if query.Filters != nil {
			if val := query.Filters["status_in"]; val != "" {
				statuses := strings.Split(val, ",")
				for i, s := range statuses {
					statuses[i] = strings.TrimSpace(s)
				}
				db = db.Where("contracts.status IN ?", statuses)
			}
			if val, ok := query.Filters["commission_from"]; ok && val != "" {
				db = db.Where("(contracts.commission_accrual_date >= ? OR (contracts.commission_accrual_date IS NULL AND contracts.approved_at >= ?))", val, val)
			}
			if val, ok := query.Filters["commission_to"]; ok && val != "" {
				db = db.Where("(contracts.commission_accrual_date <= ? OR (contracts.commission_accrual_date IS NULL AND contracts.approved_at < (?::date + INTERVAL '1 day')))", val, val)
			}
		}

		if hasCursor {
			db = db.Where("(contracts.created_at, contracts.id) < (?, ?)", cursorTime, cursorID)
		}

		var batch []models.Contract
		err := db.
			Preload("ApplicantUser").
			Preload("Lot.Project").
			Preload("Seller").
			Preload("Creator").
			Order("contracts.created_at DESC, contracts.id DESC").
			Limit(batchSize).
			Find(&batch).Error
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		if err := fn(batch); err != nil {
			return err
		}
		if len(batch) < batchSize {
			return nil
		}
		last := batch[len(batch)-1]
		cursorTime, cursorID = last.CreatedAt, last.ID
		hasCursor = true
	}
}

// loadNextPayments fills Contract.NextPayment for each contract using one
// batched query. Payments with a receipt are skipped because they are already
// in review, matching models.FindCollectablePayment. DISTINCT ON reads at most
// one row per contract (the earliest due date, then lowest id) instead of
// scanning every collectable installment of every contract on the page.
func (r *contractRepository) loadNextPayments(ctx context.Context, contracts []models.Contract) error {
	ids := make([]uint, 0, len(contracts))
	indexByID := make(map[uint]int, len(contracts))
	for i := range contracts {
		ids = append(ids, contracts[i].ID)
		indexByID[contracts[i].ID] = i
	}

	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Select("DISTINCT ON (contract_id) payments.*").
		Where("contract_id IN ?", ids).
		Where("status IN ?", []string{models.PaymentStatusPending, models.PaymentStatusSubmitted}).
		Where("(document_path IS NULL OR document_path = '')").
		Order("contract_id ASC, due_date ASC, id ASC").
		Find(&payments).Error
	if err != nil {
		return err
	}

	for i := range payments {
		index, ok := indexByID[payments[i].ContractID]
		if !ok {
			continue
		}
		payment := payments[i]
		contracts[index].NextPayment = &payment
	}
	return nil
}

// loadPaymentsInReview fills Contract.PaymentsInReview for each contract using
// one batched query grouped by contract id. A payment is in review when it is
// submitted and carries an uploaded receipt.
func (r *contractRepository) loadPaymentsInReview(ctx context.Context, contracts []models.Contract) error {
	if len(contracts) == 0 {
		return nil
	}

	ids := make([]uint, 0, len(contracts))
	indexByID := make(map[uint]int, len(contracts))
	for i := range contracts {
		ids = append(ids, contracts[i].ID)
		indexByID[contracts[i].ID] = i
	}

	var results []struct {
		ContractID uint
		Count      int
	}
	err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("contract_id, COUNT(*) AS count").
		Where("contract_id IN ?", ids).
		Where("status = ?", models.PaymentStatusSubmitted).
		Where("document_path IS NOT NULL AND document_path <> ''").
		Group("contract_id").
		Scan(&results).Error
	if err != nil {
		return err
	}

	for i := range results {
		index, ok := indexByID[results[i].ContractID]
		if !ok {
			continue
		}
		contracts[index].PaymentsInReview = results[i].Count
	}
	return nil
}

// ContractStats holds the count of contracts by status plus the money still
// outstanding on active contracts.
type ContractStats struct {
	Total                       int64   `json:"total"`
	Pending                     int64   `json:"pending"`
	Approved                    int64   `json:"approved"`
	Rejected                    int64   `json:"rejected"`
	Cancelled                   int64   `json:"cancelled"`
	Active                      int64   `json:"active"`
	PendingBalance              float64 `json:"pending_balance"`
	Overdue                     float64 `json:"overdue"`
	OverdueCount                int64   `json:"overdue_count"`
	ReservationsWithoutContract int64   `json:"reservations_without_contract"`
}

// scopeSeller restricts a query over contracts to one seller's book, using the
// same predicate as the list: contracts they created plus the assignments they
// accepted. sellerID 0 leaves the query untouched.
func scopeSeller(db *gorm.DB, sellerID uint) *gorm.DB {
	if sellerID == 0 {
		return db
	}
	return db.Where(
		"(contracts.creator_id = ? OR (contracts.seller_id = ? AND contracts.assignment_status = ?))",
		sellerID, sellerID, models.AssignmentStatusAccepted,
	)
}

// scopeFinancingType restricts a contract-derived query to one financing
// modality so the KPI row agrees with a financing-filtered list. An empty
// value leaves the query untouched.
func scopeFinancingType(db *gorm.DB, financingType string) *gorm.DB {
	if financingType == "" {
		return db
	}
	return db.Where("contracts.financing_type = ?", financingType)
}

// GetStats aggregates the contract KPIs. sellerID scopes every contract-derived
// number to one seller's book and financingType to one modality; the
// reservations-without-contract count stays global because a lot that never
// produced a contract has no seller or modality.
func (r *contractRepository) GetStats(ctx context.Context, sellerID uint, financingType string) (*ContractStats, error) {
	stats := &ContractStats{}

	// Execute a single query to get counts by status
	rows, err := scopeFinancingType(scopeSeller(r.db.WithContext(ctx).
		Model(&models.Contract{}), sellerID), financingType).
		Select("status, count(*) as count").
		Group("status").
		Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var total int64
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		total += count
		switch status {
		case models.ContractStatusPending:
			stats.Pending = count
		case models.ContractStatusApproved:
			stats.Approved = count
		case models.ContractStatusRejected:
			stats.Rejected = count
		case models.ContractStatusCancelled:
			stats.Cancelled = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	stats.Total = total

	// Active contracts (approved and not closed/cancelled). This mirrors the
	// contracts.active flag maintained by the state machine.
	if err := scopeFinancingType(scopeSeller(r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("active = ?", true), sellerID), financingType).
		Count(&stats.Active).Error; err != nil {
		return nil, err
	}

	// Outstanding balance of active contracts: pending and submitted
	// installments that have not been collected yet.
	if err := scopeFinancingType(scopeSeller(r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("contracts.active = ?", true).
		Where("payments.status IN ?", []string{models.PaymentStatusPending, models.PaymentStatusSubmitted}), sellerID), financingType).
		Select("COALESCE(SUM(payments.amount), 0)").
		Scan(&stats.PendingBalance).Error; err != nil {
		return nil, err
	}

	// Overdue money and installments for active contracts.
	var overdue struct {
		Total float64
		Count int64
	}
	if err := scopeFinancingType(scopeSeller(r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("contracts.active = ?", true).
		Where("payments.status = ?", models.PaymentStatusPending).
		Where("payments.due_date < CURRENT_DATE"), sellerID), financingType).
		Select("COALESCE(SUM(payments.amount), 0) as total, COUNT(*) as count").
		Scan(&overdue).Error; err != nil {
		return nil, err
	}
	stats.Overdue = overdue.Total
	stats.OverdueCount = overdue.Count

	// Lots marked as reserved that never produced a contract.
	if err := r.db.WithContext(ctx).
		Model(&models.Lot{}).
		Where("status = ?", models.LotStatusReserved).
		Where("NOT EXISTS (SELECT 1 FROM contracts WHERE contracts.lot_id = lots.id)").
		Count(&stats.ReservationsWithoutContract).Error; err != nil {
		return nil, err
	}

	return stats, nil
}

func (r *contractRepository) FindActiveByLot(ctx context.Context, lotID uint) (*models.Contract, error) {
	var contract models.Contract
	err := r.db.WithContext(ctx).
		Where("lot_id = ? AND active = ?", lotID, true).
		First(&contract).Error
	if err != nil {
		return nil, err
	}
	return &contract, nil
}

func (r *contractRepository) FindPendingReservations(ctx context.Context, olderThanHours int) ([]models.Contract, error) {
	var contracts []models.Contract
	interval := fmt.Sprintf("%d hours", olderThanHours)
	err := r.db.WithContext(ctx).
		Where("contracts.status = ? AND contracts.created_at < NOW() - INTERVAL '"+interval+"'", models.ContractStatusSubmitted).
		Preload("Lot").
		Preload("ApplicantUser").
		Find(&contracts).Error
	return contracts, err
}

// FindReservationsAwaitingVoucher returns pending reservations older than the
// given window whose reservation payment still has no receipt uploaded.
func (r *contractRepository) FindReservationsAwaitingVoucher(ctx context.Context, olderThanHours int) ([]models.Contract, error) {
	var contracts []models.Contract
	interval := fmt.Sprintf("%d hours", olderThanHours)
	err := r.db.WithContext(ctx).
		Joins("JOIN payments ON payments.contract_id = contracts.id AND payments.payment_type = ? AND payments.status = ?",
			models.PaymentTypeReservation, models.PaymentStatusPending).
		Where("contracts.status = ?", models.ContractStatusPending).
		Where("contracts.reservation_reminder_sent_at IS NULL").
		Where("contracts.created_at < NOW() - INTERVAL '" + interval + "'").
		Preload("Lot.Project").
		Preload("ApplicantUser").
		Find(&contracts).Error
	return contracts, err
}

func (r *contractRepository) MarkReservationReminderSent(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("id = ?", id).
		Update("reservation_reminder_sent_at", time.Now()).Error
}

func (r *contractRepository) MarkCommissionPaid(ctx context.Context, id uint, paidBy uint, amount float64) (float64, *uint, error) {
	now := time.Now()
	var paidAmount float64
	var sellerID *uint
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var contract models.Contract
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "seller_id", "status", "commission_amount", "commission_paid_at").
			First(&contract, id).Error; err != nil {
			return err
		}
		if contract.CommissionPaidAt != nil {
			return ErrCommissionAlreadyPaid
		}
		if contract.Status != models.ContractStatusApproved && contract.Status != models.ContractStatusClosed {
			return ErrCommissionNotPayable
		}
		paidAmount = models.RoundMoney(amount)
		if contract.CommissionAmount > models.MoneyEpsilon {
			paidAmount = models.RoundMoney(contract.CommissionAmount)
		}
		if paidAmount <= models.MoneyEpsilon {
			return ErrCommissionNotPayable
		}
		if contract.SellerID != nil {
			value := *contract.SellerID
			sellerID = &value
		}
		return tx.Model(&models.Contract{}).
			Where("id = ? AND commission_paid_at IS NULL", id).
			Updates(map[string]interface{}{
				"commission_paid_at": now,
				"commission_paid_by": paidBy,
				"commission_amount":  paidAmount,
			}).Error
	})
	if err != nil {
		return 0, nil, err
	}
	return paidAmount, sellerID, nil
}

func (r *contractRepository) HasActiveContracts(ctx context.Context, userID uint) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.Contract{}).
		Where("applicant_user_id = ?", userID).
		Where("active = ? OR status IN ?", true, []string{models.ContractStatusApproved, models.ContractStatusSigned}).
		Count(&count).Error
	return count > 0, err
}

// PaymentStats holds monthly payment statistics
type PaymentStats struct {
	PendingThisMonth   float64       `json:"pending_this_month"`
	CollectedThisMonth float64       `json:"collected_this_month"`
	TotalOverdue       float64       `json:"total_overdue"`
	TotalCount         int64         `json:"total_count"`
	PendingCount       int64         `json:"pending_count"`
	OverdueCount       int64         `json:"overdue_count"`
	PaidCount          int64         `json:"paid_count"`
	OverdueClients     int64         `json:"overdue_clients"`
	Overdue            *OverdueStats `json:"overdue"`
}

// OverdueStats breaks the overdue balance into the aging, trend and
// concentration data of the analytics mora panel.
type OverdueStats struct {
	Aging OverdueAging `json:"aging"`
	// PreviousMonthTotal is the overdue capital as of the end of the previous
	// calendar month, the source of the month-over-month delta.
	PreviousMonthTotal float64           `json:"previous_month_total"`
	TopClients         OverdueTopClients `json:"top_clients"`
}

// OverdueAging holds the three aging buckets. Days60 counts payments 31-60
// days past due and Days90Plus folds the 61-90 and 90+ export buckets
// together, per the panel's three-bucket layout.
type OverdueAging struct {
	Days30     OverdueAgingBucket `json:"days_30"`
	Days60     OverdueAgingBucket `json:"days_60"`
	Days90Plus OverdueAgingBucket `json:"days_90_plus"`
}

// OverdueAgingBucket is one aging bucket on the capital basis, so the three
// amounts sum to total_overdue. PreviousAmount is the same bucket measured at
// the end of the previous calendar month, the source of each bucket's delta.
type OverdueAgingBucket struct {
	Amount         float64 `json:"amount"`
	PreviousAmount float64 `json:"previous_amount"`
	Installments   int64   `json:"installments"`
	Clients        int64   `json:"clients"`
}

// OverdueTopClients reports how concentrated the overdue balance is: Count is
// min(3, clients with overdue debt) and Share the percentage of the total held
// by those clients.
type OverdueTopClients struct {
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

// overdueAgingRow is one pending overdue payment with the client it belongs
// to. The aging panel is aggregated from these rows in Go so the day maths
// matches the overdue export's business calendar.
type overdueAgingRow struct {
	Amount          float64
	DueDate         time.Time
	ApplicantUserID uint
}

// PaymentRepository defines the interface for payment data access
type PaymentRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Payment, error)
	// FindByIDForUpdate locks the payment row (SELECT ... FOR UPDATE) and
	// returns it without associations, for the state-change flows. It is
	// meaningful only inside a RunInTx transaction.
	FindByIDForUpdate(ctx context.Context, id uint) (*models.Payment, error)
	// LockPendingIDs locks the given payments and returns the subset that is
	// still pending. The overdue interest job calls it inside its batch
	// transaction so interest is never posted to a payment that was settled
	// after the batch was scanned.
	LockPendingIDs(ctx context.Context, ids []uint) ([]uint, error)
	FindByContract(ctx context.Context, contractID uint) ([]models.Payment, error)
	Create(ctx context.Context, payment *models.Payment) error
	Update(ctx context.Context, payment *models.Payment) error
	Delete(ctx context.Context, id uint) error
	DeleteByContract(ctx context.Context, contractID uint) error
	// UpdateStatusByContract updates every payment of a contract whose status
	// is in fromStatuses. It keeps the rows (history) while moving a whole
	// schedule to a terminal status such as cancelled.
	UpdateStatusByContract(ctx context.Context, contractID uint, fromStatuses []string, toStatus string) error
	List(ctx context.Context, query *ListQuery) ([]models.Payment, int64, error)
	FindOverdue(ctx context.Context) ([]models.Payment, error)
	// FindOverdueInBatches streams the FindOverdue dataset in keyset-paged
	// batches of batchSize rows (payments.id > cursor), invoking fn once per
	// batch. Memory stays bounded regardless of how many payments match, which
	// matters for the scheduled interest and notification jobs.
	FindOverdueInBatches(ctx context.Context, batchSize int, fn func(batch []models.Payment) error) error
	// StreamPaidForReport reads paid payments for the income-flow export in
	// keyset batches, with optional date bounds and the project/seller scope
	// applied in SQL so out-of-scope rows never reach Go.
	StreamPaidForReport(ctx context.Context, startDate, endDate *time.Time, projectID *uint, sellerID uint, filterBySeller bool, batchSize int, fn func(batch []models.Payment) error) error
	// FindOverdueReminders returns overdue payments with their contract,
	// applicant user, lot, and project in a single joined query.
	FindOverdueReminders(ctx context.Context) ([]models.Payment, error)
	// FindUpcomingReminders returns payments due within the configured reminder
	// lead time with their contract, applicant user, lot, and project in a
	// single joined query.
	FindUpcomingReminders(ctx context.Context, leadDays int) ([]models.Payment, error)
	MarkOverdueReminderSent(ctx context.Context, paymentIDs []uint) error
	MarkUpcomingReminderSent(ctx context.Context, paymentIDs []uint) error
	FindPendingByUser(ctx context.Context, userID uint) ([]models.Payment, error)
	FindPaidByMonth(ctx context.Context, month, year int) ([]models.Payment, error)
	GetMonthlyStats(ctx context.Context) (*PaymentStats, error)
	FindByUserID(ctx context.Context, userID uint) ([]models.Payment, error)
	BatchUpdateInterest(ctx context.Context, updates map[uint]float64) error
}

// OverdueReportRepository exposes the overdue detail required by the overdue
// payments export. It stays separate from PaymentRepository so the report-only
// query does not force every payment fake to implement it.
type OverdueReportRepository interface {
	FindOverdueForActiveContractsDetailed(ctx context.Context) ([]models.Payment, error)
	// StreamOverdueForActiveContractsDetailed reads the same dataset as
	// FindOverdueForActiveContractsDetailed in keyset batches, applying the
	// seller/project scope in SQL. The overdue export uses it so peak memory
	// is one batch of payments instead of the whole overdue portfolio.
	StreamOverdueForActiveContractsDetailed(ctx context.Context, projectID *uint, sellerID uint, filterBySeller bool, batchSize int, fn func(batch []models.Payment) error) error
}

type paymentRepository struct {
	db *gorm.DB
}

// NewPaymentRepository creates a new payment repository
func NewPaymentRepository(db *gorm.DB) PaymentRepository {
	return &paymentRepository{db: db}
}

// NewOverdueReportRepository creates the repository that feeds the overdue
// payments export. It shares the payment repository implementation.
func NewOverdueReportRepository(db *gorm.DB) OverdueReportRepository {
	return &paymentRepository{db: db}
}

func (r *paymentRepository) FindByID(ctx context.Context, id uint) (*models.Payment, error) {
	var payment models.Payment
	err := r.db.WithContext(ctx).
		Preload("Contract.Lot.Project").
		Preload("Contract.ApplicantUser").
		Preload("ApprovedByUser").
		First(&payment, id).Error
	if err != nil {
		return nil, err
	}
	return &payment, nil
}

func (r *paymentRepository) FindByIDForUpdate(ctx context.Context, id uint) (*models.Payment, error) {
	var payment models.Payment
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&payment, id).Error
	if err != nil {
		return nil, err
	}
	return &payment, nil
}

func (r *paymentRepository) LockPendingIDs(ctx context.Context, ids []uint) ([]uint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var locked []uint
	err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ? AND status = ?", ids, models.PaymentStatusPending).
		Order("id ASC").
		Pluck("payments.id", &locked).Error
	return locked, err
}

func (r *paymentRepository) FindByContract(ctx context.Context, contractID uint) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Preload("Contract.Lot.Project").
		Preload("Contract.ApplicantUser").
		Preload("ApprovedByUser").
		Where("contract_id = ?", contractID).
		Order("due_date ASC").
		Find(&payments).Error
	return payments, err
}

func (r *paymentRepository) Create(ctx context.Context, payment *models.Payment) error {
	return r.db.WithContext(ctx).Create(payment).Error
}

func (r *paymentRepository) Update(ctx context.Context, payment *models.Payment) error {
	return r.db.WithContext(ctx).Save(payment).Error
}

func (r *paymentRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Payment{}, id).Error
}

func (r *paymentRepository) DeleteByContract(ctx context.Context, contractID uint) error {
	return r.db.WithContext(ctx).Where("contract_id = ?", contractID).Delete(&models.Payment{}).Error
}

func (r *paymentRepository) UpdateStatusByContract(ctx context.Context, contractID uint, fromStatuses []string, toStatus string) error {
	if len(fromStatuses) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Where("contract_id = ? AND status IN ?", contractID, fromStatuses).
		Update("status", toStatus).Error
}

func (r *paymentRepository) List(ctx context.Context, query *ListQuery) ([]models.Payment, int64, error) {
	var payments []models.Payment
	var total int64

	db := r.db.WithContext(ctx).Model(&models.Payment{})

	// Apply status filter
	// Apply status filter
	statusFilter := query.Filters["status"]
	if statusFilter != "" {
		if strings.HasPrefix(statusFilter, "[") && strings.HasSuffix(statusFilter, "]") {
			// Handle format [paid|submitted]
			inner := statusFilter[1 : len(statusFilter)-1]
			statuses := strings.Split(inner, "|")
			db = db.Where("payments.status IN ?", statuses)
		} else if strings.Contains(statusFilter, ",") {
			// Handle comma-separated list
			statuses := strings.Split(statusFilter, ",")
			db = db.Where("payments.status IN ?", statuses)
		} else if statusFilter == "overdue" {
			// Handle virtual "overdue" status
			db = db.Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending)
		} else {
			db = db.Where("payments.status = ?", statusFilter)
		}
	}

	// Aging buckets match models.AgingBucketIndex as exposed by the payments
	// stats aging panel: 30 covers 1-30 days past due, 60 covers 31-60 and 90
	// covers 61+ (the panel folds 61-90 into its 90+ bucket). Only pending
	// payments past their due date carry an age, mirroring the virtual
	// "overdue" status.
	switch bucket := strings.TrimSpace(query.Filters["overdue_bucket"]); bucket {
	case "30":
		db = db.Where("payments.status = ? AND payments.due_date < CURRENT_DATE AND payments.due_date >= CURRENT_DATE - 30", models.PaymentStatusPending)
	case "60":
		db = db.Where("payments.status = ? AND payments.due_date < CURRENT_DATE - 30 AND payments.due_date >= CURRENT_DATE - 60", models.PaymentStatusPending)
	case "90":
		db = db.Where("payments.status = ? AND payments.due_date < CURRENT_DATE - 60", models.PaymentStatusPending)
	}

	// Receipt bank filter: the registry bank that originated the payment.
	if val, ok := query.Filters["bank_id"]; ok && val != "" {
		db = db.Where("payments.bank_id = ?", val)
	}

	// Apply date filters
	if val, ok := query.Filters["start_date"]; ok && val != "" {
		db = db.Where("payments.payment_date >= ? OR (payments.payment_date IS NULL AND payments.due_date >= ?)", val, val)
	}
	if val, ok := query.Filters["end_date"]; ok && val != "" {
		endDate := val
		if len(endDate) == 10 {
			endDate += " 23:59:59"
		}
		db = db.Where("payments.payment_date <= ? OR (payments.payment_date IS NULL AND payments.due_date <= ?)", endDate, endDate)
	}

	// Report scoping filters. These mirror the semantics previously applied
	// in Go by incomeFlowPaymentMatches, so out-of-scope rows never leave the
	// database: project_id matches the project owning the contract's lot;
	// seller_id matches either the assigned seller or the seller who created
	// the contract.
	projectID := strings.TrimSpace(query.Filters["project_id"])
	sellerID := strings.TrimSpace(query.Filters["seller_id"])
	if projectID != "" || sellerID != "" {
		db = db.Joins("JOIN contracts AS rep_c ON rep_c.id = payments.contract_id")
		if sellerID != "" {
			db = db.Where("(rep_c.seller_id = ? OR rep_c.creator_id = ?)", sellerID, sellerID)
		}
		if projectID != "" {
			db = db.Joins("JOIN lots AS rep_l ON rep_l.id = rep_c.lot_id").
				Where("rep_l.project_id = ?", projectID)
		}
	}

	// Apply search filter if provided (case-insensitive across multiple fields).
	// A numeric term also matches the payment ID exactly, so "#42" finds payment
	// 42 without also returning 420 or 142.
	if rawSearch := query.Filters["search_term"]; rawSearch != "" {
		search := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawSearch), "#"))
		if search == "" {
			return nil, 0, nil
		}
		term := "%" + search + "%"
		where := "(users.full_name ILIKE ? OR users.email ILIKE ? OR users.phone ILIKE ? OR users.identity ILIKE ? OR " +
			"COALESCE(payments.description, '') ILIKE ? OR lots.name ILIKE ? OR COALESCE(lots.address, '') ILIKE ? OR " +
			"projects.name ILIKE ? OR projects.address ILIKE ? OR contracts.id::text ILIKE ? OR contracts.guid ILIKE ?)"
		args := []interface{}{term, term, term, term, term, term, term, term, term, term, term}
		if paymentID, err := strconv.ParseUint(search, 10, 64); err == nil {
			where = where[:len(where)-1] + " OR payments.id = ?)"
			args = append(args, uint(paymentID))
		}
		db = db.Joins("JOIN contracts ON contracts.id = payments.contract_id").
			Joins("JOIN users ON users.id = contracts.applicant_user_id").
			Joins("JOIN lots ON lots.id = contracts.lot_id").
			Joins("JOIN projects ON projects.id = lots.project_id").
			Where(where, args...)
	}

	// Clone the database session for count to avoid affecting the main query
	countDb := db.Session(&gorm.Session{})
	if err := countDb.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Apply sorting: always show "submitted" (enviados) first, then the rest
	submittedFirst := "(CASE WHEN payments.status = '" + models.PaymentStatusSubmitted + "' THEN 0 ELSE 1 END) ASC"
	db = db.Order(submittedFirst)
	// Apply sorting with allowlist to prevent SQL injection
	allowedSortColumns := map[string]bool{
		"id":              true,
		"contract_id":     true,
		"amount":          true,
		"paid_amount":     true,
		"due_date":        true,
		"payment_date":    true,
		"status":          true,
		"payment_type":    true,
		"interest_amount": true,
		"approved_at":     true,
		"created_at":      true,
		"updated_at":      true,
		"applicant":       true, // Special case
	}

	if query.SortBy != "" && allowedSortColumns[query.SortBy] {
		field := query.SortBy
		sortDir := "ASC"
		if strings.ToLower(query.SortDir) == "desc" {
			sortDir = "DESC"
		}

		// Map frontend fields to database columns if necessary
		switch field {
		case "id", "contract_id", "amount", "paid_amount", "due_date", "payment_date", "status", "payment_type", "interest_amount", "approved_at", "created_at", "updated_at":
			field = fmt.Sprintf("payments.%s", field)
		case "applicant":
			// Sort by the applicant's full name via contract → user join
			db = db.Joins("LEFT JOIN contracts AS sort_c ON sort_c.id = payments.contract_id").
				Joins("LEFT JOIN users AS sort_u ON sort_u.id = sort_c.applicant_user_id")
			field = "sort_u.full_name"
		}

		db = db.Order(fmt.Sprintf("%s %s", field, sortDir))
	} else {
		db = db.Order("payments.due_date ASC")
	}

	// Apply pagination
	if query.PerPage > 0 {
		db = db.Offset((query.Page - 1) * query.PerPage).Limit(query.PerPage)
	}

	err := db.
		Select("payments.*"). // Ensure we select only payment fields, especially when joining
		Preload("Contract.Lot.Project").
		// PaymentResponse only reads these user columns; skip the wide user row.
		Preload("Contract.ApplicantUser", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name", "phone", "identity")
		}).
		Preload("ApprovedByUser", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name")
		}).
		Find(&payments).Error

	return payments, total, err
}

func (r *paymentRepository) FindOverdue(ctx context.Context) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Preload("Contract.Lot.Project").
		Preload("Contract.ApplicantUser").
		Order("due_date ASC").
		Find(&payments).Error
	return payments, err
}

// StreamPaidForReport reads paid payments in keyset batches (payments.id >
// cursor) with the project/seller scope and date bounds applied in SQL, so the
// income-flow detail never loads out-of-scope rows into Go. Preloads mirror the
// associations the report reads (contract, lot, project, applicant).
func (r *paymentRepository) StreamPaidForReport(ctx context.Context, startDate, endDate *time.Time, projectID *uint, sellerID uint, filterBySeller bool, batchSize int, fn func(batch []models.Payment) error) error {
	if batchSize <= 0 {
		batchSize = PaymentScanBatchSize
	}
	var lastID uint
	for {
		db := r.db.WithContext(ctx).Model(&models.Payment{}).
			Where("payments.status = ?", models.PaymentStatusPaid).
			Where("payments.id > ?", lastID)
		if startDate != nil {
			db = db.Where("payments.payment_date >= ? OR (payments.payment_date IS NULL AND payments.due_date >= ?)", startDate, startDate)
		}
		if endDate != nil {
			// Date-only bounds arrive at midnight; include the full day like
			// the List string filter did ("YYYY-MM-DD 23:59:59").
			bound := *endDate
			if midnight := time.Date(bound.Year(), bound.Month(), bound.Day(), 0, 0, 0, 0, bound.Location()); bound.Equal(midnight) {
				bound = midnight.AddDate(0, 0, 1).Add(-time.Second)
			}
			db = db.Where("payments.payment_date <= ? OR (payments.payment_date IS NULL AND payments.due_date <= ?)", bound, bound)
		}
		db = applyReportScope(db, projectID, sellerID, filterBySeller)

		var batch []models.Payment
		err := db.Select("payments.*").
			Preload("Contract.Lot.Project").
			Preload("Contract.ApplicantUser").
			Order("payments.id ASC").
			Limit(batchSize).
			Find(&batch).Error
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		if err := fn(batch); err != nil {
			return err
		}
		if len(batch) < batchSize {
			return nil
		}
		lastID = batch[len(batch)-1].ID
	}
}

// applyReportScope adds the shared project and seller scoping joins/predicates
// to a payments query. Seller scope matches the assigned seller or the original
// creator; project scope matches the project owning the contract's lot.
func applyReportScope(db *gorm.DB, projectID *uint, sellerID uint, filterBySeller bool) *gorm.DB {
	sellerScoped := filterBySeller && sellerID > 0
	if projectID == nil && !sellerScoped {
		return db
	}
	db = db.Joins("JOIN contracts AS rep_c ON rep_c.id = payments.contract_id")
	if sellerScoped {
		db = db.Where("(rep_c.seller_id = ? OR rep_c.creator_id = ?)", sellerID, sellerID)
	}
	if projectID != nil {
		db = db.Joins("JOIN lots AS rep_l ON rep_l.id = rep_c.lot_id").
			Where("rep_l.project_id = ?", *projectID)
	}
	return db
}

// PaymentScanBatchSize is the default row count per batch for the streaming
// payment scans used by the scheduled jobs and report exports.
const PaymentScanBatchSize = 500

func (r *paymentRepository) FindOverdueInBatches(ctx context.Context, batchSize int, fn func(batch []models.Payment) error) error {
	if batchSize <= 0 {
		batchSize = PaymentScanBatchSize
	}
	var lastID uint
	for {
		var batch []models.Payment
		err := r.db.WithContext(ctx).
			Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
			Where("payments.id > ?", lastID).
			Order("payments.id ASC").
			Limit(batchSize).
			Preload("Contract.Lot.Project").
			Preload("Contract.ApplicantUser").
			Find(&batch).Error
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		if err := fn(batch); err != nil {
			return err
		}
		if len(batch) < batchSize {
			return nil
		}
		lastID = batch[len(batch)-1].ID
	}
}

// reminderRow is the flat projection shared by the daily reminder queries. It
// lets one joined query hydrate the payment plus its contract, applicant user,
// lot, and project without GORM preload round trips.
type reminderRow struct {
	PaymentID              uint       `gorm:"column:payment_id"`
	ContractID             uint       `gorm:"column:contract_id"`
	Amount                 float64    `gorm:"column:amount"`
	DueDate                time.Time  `gorm:"column:due_date"`
	PaymentStatus          string     `gorm:"column:payment_status"`
	OverdueReminderSentAt  *time.Time `gorm:"column:overdue_reminder_sent_at"`
	UpcomingReminderSentAt *time.Time `gorm:"column:upcoming_reminder_sent_at"`

	ApplicantUserID uint   `gorm:"column:applicant_user_id"`
	LotID           uint   `gorm:"column:lot_id"`
	UserID          uint   `gorm:"column:user_id"`
	UserFullName    string `gorm:"column:user_full_name"`
	UserEmail       string `gorm:"column:user_email"`
	LotName         string `gorm:"column:lot_name"`
	ProjectID       uint   `gorm:"column:project_id"`
	ProjectName     string `gorm:"column:project_name"`
}

func (row reminderRow) payment() models.Payment {
	return models.Payment{
		ID:                     row.PaymentID,
		ContractID:             row.ContractID,
		Amount:                 row.Amount,
		DueDate:                row.DueDate,
		Status:                 row.PaymentStatus,
		OverdueReminderSentAt:  row.OverdueReminderSentAt,
		UpcomingReminderSentAt: row.UpcomingReminderSentAt,
		Contract: models.Contract{
			ID:              row.ContractID,
			ApplicantUserID: row.ApplicantUserID,
			LotID:           row.LotID,
			Lot: models.Lot{
				ID:        row.LotID,
				Name:      row.LotName,
				ProjectID: row.ProjectID,
				Project: models.Project{
					ID:   row.ProjectID,
					Name: row.ProjectName,
				},
			},
			ApplicantUser: models.User{
				ID:       row.UserID,
				FullName: row.UserFullName,
				Email:    row.UserEmail,
			},
		},
	}
}

func reminderRowsToPayments(rows []reminderRow) []models.Payment {
	payments := make([]models.Payment, 0, len(rows))
	for _, row := range rows {
		payments = append(payments, row.payment())
	}
	return payments
}

// reminderQuery joins every table the reminder emails need so the jobs stay at
// one round trip regardless of how many payments are overdue or due tomorrow.
func (r *paymentRepository) reminderQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Table("payments").
		Select("payments.id AS payment_id, payments.contract_id AS contract_id, payments.amount AS amount, payments.due_date AS due_date, payments.status AS payment_status, payments.overdue_reminder_sent_at AS overdue_reminder_sent_at, payments.upcoming_reminder_sent_at AS upcoming_reminder_sent_at, contracts.applicant_user_id AS applicant_user_id, contracts.lot_id AS lot_id, users.id AS user_id, users.full_name AS user_full_name, users.email AS user_email, lots.name AS lot_name, lots.project_id AS project_id, projects.name AS project_name").
		Joins("JOIN contracts ON contracts.id = payments.contract_id AND contracts.status = ? AND contracts.active = ?",
			models.ContractStatusApproved, true).
		Joins("JOIN users ON users.id = contracts.applicant_user_id AND users.status = ? AND users.discarded_at IS NULL",
			models.StatusActive).
		Joins("JOIN lots ON lots.id = contracts.lot_id").
		Joins("JOIN projects ON projects.id = lots.project_id")
}

// FindOverdueReminders returns overdue payments only for active contracts
// (approved, active=true) and active users (status=active, not discarded).
// Payments that already received a reminder in the last 7 days are excluded to
// avoid spamming.
func (r *paymentRepository) FindOverdueReminders(ctx context.Context) ([]models.Payment, error) {
	var rows []reminderRow
	err := r.reminderQuery(ctx).
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Where("(payments.overdue_reminder_sent_at IS NULL OR payments.overdue_reminder_sent_at < CURRENT_TIMESTAMP - INTERVAL '7 days')").
		Order("payments.due_date ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return reminderRowsToPayments(rows), nil
}

// FindOverdueForActiveContractsDetailed returns every overdue payment of an
// active (approved or signed, not cancelled) contract. Unlike
// FindOverdueReminders it does not skip payments that already received a
// reminder, because the report must list every overdue row. Contract is
// preloaded with its cached Balance, the applicant user and the lot's project,
// which the overdue export needs for fiscal and grouping columns.
// Payment.PaymentType is a column of the payment row itself.
func (r *paymentRepository) FindOverdueForActiveContractsDetailed(ctx context.Context) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Joins("JOIN contracts ON contracts.id = payments.contract_id AND contracts.status IN ? AND contracts.active = ?",
			[]string{models.ContractStatusApproved, models.ContractStatusSigned}, true).
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Preload("Contract").
		Preload("Contract.ApplicantUser").
		Preload("Contract.Lot.Project").
		Order("payments.due_date ASC").
		Find(&payments).Error
	return payments, err
}

// StreamOverdueForActiveContractsDetailed reads the overdue export dataset in
// keyset batches (payments.id > cursor) with the seller/project scope applied
// in SQL. Rows arrive in id order; the builder re-sorts by due date, so the
// rendered report is unchanged while peak memory is one batch.
func (r *paymentRepository) StreamOverdueForActiveContractsDetailed(ctx context.Context, projectID *uint, sellerID uint, filterBySeller bool, batchSize int, fn func(batch []models.Payment) error) error {
	if batchSize <= 0 {
		batchSize = PaymentScanBatchSize
	}
	var lastID uint
	for {
		db := r.db.WithContext(ctx).
			Joins("JOIN contracts ON contracts.id = payments.contract_id AND contracts.status IN ? AND contracts.active = ?",
				[]string{models.ContractStatusApproved, models.ContractStatusSigned}, true).
			Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
			Where("payments.id > ?", lastID)
		if filterBySeller && sellerID > 0 {
			db = db.Where("(contracts.seller_id = ? OR contracts.creator_id = ?)", sellerID, sellerID)
		}
		if projectID != nil {
			db = db.Where("contracts.lot_id IN (SELECT id FROM lots WHERE project_id = ?)", *projectID)
		}

		var batch []models.Payment
		err := db.
			Preload("Contract").
			Preload("Contract.ApplicantUser").
			Preload("Contract.Lot.Project").
			Order("payments.id ASC").
			Limit(batchSize).
			Find(&batch).Error
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		if err := fn(batch); err != nil {
			return err
		}
		if len(batch) < batchSize {
			return nil
		}
		lastID = batch[len(batch)-1].ID
	}
}

// FindUpcomingReminders returns pending payments due within the given lead time
// for active contracts and users that have not received an upcoming reminder
// yet. A lead time of one day keeps the previous "due tomorrow" behaviour.
func (r *paymentRepository) FindUpcomingReminders(ctx context.Context, leadDays int) ([]models.Payment, error) {
	if leadDays < 1 {
		leadDays = 1
	}
	var rows []reminderRow
	err := r.reminderQuery(ctx).
		Where(fmt.Sprintf("payments.status = ? AND payments.due_date <= CURRENT_DATE + INTERVAL '%d days'", leadDays), models.PaymentStatusPending).
		Where("payments.upcoming_reminder_sent_at IS NULL").
		Order("payments.due_date ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return reminderRowsToPayments(rows), nil
}

// MarkOverdueReminderSent sets overdue_reminder_sent_at to now for the given payment IDs.
func (r *paymentRepository) MarkOverdueReminderSent(ctx context.Context, paymentIDs []uint) error {
	if len(paymentIDs) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&models.Payment{}).
		Where("id IN ?", paymentIDs).
		Update("overdue_reminder_sent_at", gorm.Expr("CURRENT_TIMESTAMP")).Error
}

// MarkUpcomingReminderSent sets upcoming_reminder_sent_at to now for the given payment IDs.
func (r *paymentRepository) MarkUpcomingReminderSent(ctx context.Context, paymentIDs []uint) error {
	if len(paymentIDs) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&models.Payment{}).
		Where("id IN ?", paymentIDs).
		Update("upcoming_reminder_sent_at", gorm.Expr("CURRENT_TIMESTAMP")).Error
}

func (r *paymentRepository) FindPendingByUser(ctx context.Context, userID uint) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("contracts.applicant_user_id = ? AND payments.status IN ?", userID,
			[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted}).
		Preload("Contract.Lot.Project").
		Preload("Contract.ApplicantUser").
		Preload("ApprovedByUser").
		Order("payments.due_date ASC").
		Find(&payments).Error
	return payments, err
}

func (r *paymentRepository) FindPaidByMonth(ctx context.Context, month, year int) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Preload("Contract.Lot.Project").
		Preload("Contract.ApplicantUser").
		Preload("ApprovedByUser").
		Where("payments.status = ? AND EXTRACT(MONTH FROM payments.payment_date) = ? AND EXTRACT(YEAR FROM payments.payment_date) = ?",
			models.PaymentStatusPaid, month, year).
		Order("payment_date ASC").
		Find(&payments).Error
	return payments, err
}

func (r *paymentRepository) GetMonthlyStats(ctx context.Context) (*PaymentStats, error) {
	stats := &PaymentStats{}

	// Get current month start and end
	var pendingThisMonth, collectedThisMonth, totalOverdue float64

	// 1. Pending payments for current month
	err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("COALESCE(SUM(amount), 0)").
		Where("payments.status IN ? AND EXTRACT(MONTH FROM due_date) = EXTRACT(MONTH FROM CURRENT_DATE) AND EXTRACT(YEAR FROM due_date) = EXTRACT(YEAR FROM CURRENT_DATE)",
			[]string{models.PaymentStatusPending, models.PaymentStatusSubmitted}).
		Scan(&pendingThisMonth).Error
	if err != nil {
		return nil, err
	}

	// 2. Collected payments for current month
	err = r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("COALESCE(SUM(paid_amount), 0)").
		Where("payments.status = ? AND EXTRACT(MONTH FROM payment_date) = EXTRACT(MONTH FROM CURRENT_DATE) AND EXTRACT(YEAR FROM payment_date) = EXTRACT(YEAR FROM CURRENT_DATE)",
			models.PaymentStatusPaid).
		Scan(&collectedThisMonth).Error
	if err != nil {
		return nil, err
	}

	// 3. Total overdue payments
	err = r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("COALESCE(SUM(amount), 0)").
		Where("payments.status = ? AND due_date < CURRENT_DATE", models.PaymentStatusPending).
		Scan(&totalOverdue).Error
	if err != nil {
		return nil, err
	}

	stats.PendingThisMonth = pendingThisMonth
	stats.CollectedThisMonth = collectedThisMonth
	stats.TotalOverdue = totalOverdue

	// 4. Counts by status for tabs and dashboards
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Count(&stats.TotalCount).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Where("status = ?", models.PaymentStatusSubmitted).
		Count(&stats.PendingCount).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Where("status = ? AND due_date < CURRENT_DATE", models.PaymentStatusPending).
		Count(&stats.OverdueCount).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Where("status = ?", models.PaymentStatusPaid).
		Count(&stats.PaidCount).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Distinct("contracts.applicant_user_id").
		Count(&stats.OverdueClients).Error; err != nil {
		return nil, err
	}

	// 7. Aging rows: the same pending-overdue predicate as TotalOverdue, so
	// the bucket amounts reconcile with the headline total by construction.
	var agingRows []overdueAgingRow
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("payments.amount, payments.due_date, contracts.applicant_user_id").
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("payments.status = ? AND payments.due_date < CURRENT_DATE", models.PaymentStatusPending).
		Scan(&agingRows).Error; err != nil {
		return nil, err
	}

	// 8. Overdue capital as of the end of the previous calendar month
	// (cutoff = start of the current month). Chosen definition: a payment was
	// overdue back then when its due date predates the cutoff and it was not
	// settled by then, i.e. it is still pending today or was only paid on or
	// after the cutoff. Cancelled and rejected rows never count, matching the
	// pending-only basis of TotalOverdue.
	var previousMonthTotal float64
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("COALESCE(SUM(payments.amount), 0)").
		Where("payments.due_date < date_trunc('month', CURRENT_DATE)").
		Where("payments.status = ? OR (payments.status = ? AND (payments.payment_date IS NULL OR payments.payment_date >= date_trunc('month', CURRENT_DATE)))",
			models.PaymentStatusPending, models.PaymentStatusPaid).
		Scan(&previousMonthTotal).Error; err != nil {
		return nil, err
	}

	now := time.Now()
	stats.Overdue = buildOverdueStats(agingRows, stats.TotalOverdue, previousMonthTotal, now)

	// 9. Previous-month aging rows: the same predicate as previousMonthTotal,
	// so each bucket's PreviousAmount reconciles with that headline.
	var previousAgingRows []overdueAgingRow
	if err := r.db.WithContext(ctx).
		Model(&models.Payment{}).
		Select("payments.amount, payments.due_date").
		Where("payments.due_date < date_trunc('month', CURRENT_DATE)").
		Where("payments.status = ? OR (payments.status = ? AND (payments.payment_date IS NULL OR payments.payment_date >= date_trunc('month', CURRENT_DATE)))",
			models.PaymentStatusPending, models.PaymentStatusPaid).
		Scan(&previousAgingRows).Error; err != nil {
		return nil, err
	}
	cutoff := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	fillPreviousAging(stats.Overdue, previousAgingRows, cutoff.AddDate(0, 0, -1))

	return stats, nil
}

// buildOverdueStats aggregates the aging buckets, the previous-month total and
// the top-client concentration from the overdue rows. Day classification uses
// models.AgingBucketIndex, shared with the overdue export, whose 61-90 and 90+
// buckets are folded here into days_90_plus.
func buildOverdueStats(rows []overdueAgingRow, totalOverdue, previousMonthTotal float64, now time.Time) *OverdueStats {
	stats := &OverdueStats{PreviousMonthTotal: previousMonthTotal}

	buckets := [3]struct {
		out     *OverdueAgingBucket
		clients map[uint]struct{}
	}{
		{out: &stats.Aging.Days30, clients: map[uint]struct{}{}},
		{out: &stats.Aging.Days60, clients: map[uint]struct{}{}},
		{out: &stats.Aging.Days90Plus, clients: map[uint]struct{}{}},
	}
	clientTotals := make(map[uint]float64)

	for _, row := range rows {
		days := models.BusinessDayDiff(row.DueDate, now)
		if days < 1 {
			days = 1
		}
		index := 2
		switch models.AgingBucketIndex(days) {
		case models.AgingBucketOneToThirty:
			index = 0
		case models.AgingBucketThirtyOneToSixty:
			index = 1
		}
		bucket := buckets[index].out
		bucket.Amount += row.Amount
		bucket.Installments++
		buckets[index].clients[row.ApplicantUserID] = struct{}{}
		clientTotals[row.ApplicantUserID] += row.Amount
	}
	for i := range buckets {
		buckets[i].out.Clients = int64(len(buckets[i].clients))
	}

	type clientBalance struct {
		id     uint
		amount float64
	}
	balances := make([]clientBalance, 0, len(clientTotals))
	for id, amount := range clientTotals {
		balances = append(balances, clientBalance{id: id, amount: amount})
	}
	sort.Slice(balances, func(i, j int) bool {
		if balances[i].amount != balances[j].amount {
			return balances[i].amount > balances[j].amount
		}
		return balances[i].id < balances[j].id
	})

	count := min(3, len(balances))
	var top float64
	for _, balance := range balances[:count] {
		top += balance.amount
	}
	stats.TopClients = OverdueTopClients{Count: count}
	if totalOverdue > 0 {
		stats.TopClients.Share = math.Round(top/totalOverdue*1000) / 10
	}

	return stats
}

// fillPreviousAging classifies the previous-month overdue rows into the same
// three buckets at ref (the last day of the previous month) and stores their
// capital as PreviousAmount, so clients can describe how each bucket moved.
func fillPreviousAging(stats *OverdueStats, rows []overdueAgingRow, ref time.Time) {
	targets := [3]*OverdueAgingBucket{
		&stats.Aging.Days30,
		&stats.Aging.Days60,
		&stats.Aging.Days90Plus,
	}
	for _, row := range rows {
		days := models.BusinessDayDiff(row.DueDate, ref)
		if days < 1 {
			days = 1
		}
		index := 2
		switch models.AgingBucketIndex(days) {
		case models.AgingBucketOneToThirty:
			index = 0
		case models.AgingBucketThirtyOneToSixty:
			index = 1
		}
		targets[index].PreviousAmount += row.Amount
	}
}

func (r *paymentRepository) FindByUserID(ctx context.Context, userID uint) ([]models.Payment, error) {
	var payments []models.Payment
	err := r.db.WithContext(ctx).
		Joins("JOIN contracts ON contracts.id = payments.contract_id").
		Where("contracts.applicant_user_id = ?", userID).
		Preload("Contract.Lot.Project").
		// Same narrow projection as List: the response reads only these columns.
		Preload("Contract.ApplicantUser", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name", "phone", "identity")
		}).
		Preload("ApprovedByUser", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "full_name")
		}).
		Order("payments.due_date ASC").
		Find(&payments).Error
	return payments, err
}

func (r *paymentRepository) BatchUpdateInterest(ctx context.Context, updates map[uint]float64) error {
	if len(updates) == 0 {
		return nil
	}

	// Use a transaction to perform updates
	// While not a single SQL statement, this is much better than separate transactions
	// as it amortizes transaction overhead. Given typical batch sizes (hundreds),
	// this is performant enough for Postgres.
	// A CASE statement would be faster but more complex to construct safely.
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for id, amount := range updates {
			if err := tx.Model(&models.Payment{}).Where("id = ?", id).Update("interest_amount", amount).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ProjectRepository defines the interface for project data access
type ProjectRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Project, error)
	FindByGUID(ctx context.Context, guid string) (*models.Project, error)
	FindPublishedByGUID(ctx context.Context, guid string) (*models.Project, error)
	ListPublished(ctx context.Context) ([]models.Project, error)
	Create(ctx context.Context, project *models.Project) error
	Update(ctx context.Context, project *models.Project) error
	UpdateProjectAndLots(ctx context.Context, project *models.Project, lots []models.Lot) error
	Delete(ctx context.Context, id uint) error
	List(ctx context.Context, query *ListQuery) ([]models.Project, int64, error)
	FindAll(ctx context.Context) ([]models.Project, error)
}

type projectRepository struct {
	db *gorm.DB
}

func NewProjectRepository(db *gorm.DB) ProjectRepository {
	return &projectRepository{db: db}
}

func (r *projectRepository) FindByID(ctx context.Context, id uint) (*models.Project, error) {
	var project models.Project
	err := r.db.WithContext(ctx).Preload("Lots").First(&project, id).Error
	if err != nil {
		return nil, err
	}
	return &project, nil
}

func (r *projectRepository) FindPublished(ctx context.Context) ([]models.Project, error) {
	var projects []models.Project
	err := r.db.WithContext(ctx).
		Preload("Lots").
		Where("is_published = ? AND is_active = ?", true, true).
		Order("name ASC").
		Find(&projects).Error
	return projects, err
}

func (r *projectRepository) FindByGUID(ctx context.Context, guid string) (*models.Project, error) {
	var project models.Project
	err := r.db.WithContext(ctx).
		Preload("Lots").
		Preload("Photos", func(db *gorm.DB) *gorm.DB {
			return db.Order("project_photos.position ASC")
		}).
		Where("guid = ?", guid).
		First(&project).Error
	if err != nil {
		return nil, err
	}
	return &project, nil
}

func (r *projectRepository) FindPublishedByGUID(ctx context.Context, guid string) (*models.Project, error) {
	var project models.Project
	err := r.db.WithContext(ctx).
		Preload("Lots", func(db *gorm.DB) *gorm.DB {
			return db.Order("lots.name ASC")
		}).
		Preload("Photos", func(db *gorm.DB) *gorm.DB {
			return db.Order("project_photos.position ASC")
		}).
		Preload("Drawings", func(db *gorm.DB) *gorm.DB {
			return db.Order("project_drawings.created_at ASC")
		}).
		Where("guid = ? AND is_published = ? AND is_active = ?", guid, true, true).
		First(&project).Error
	if err != nil {
		return nil, err
	}
	return &project, nil
}

func (r *projectRepository) ListPublished(ctx context.Context) ([]models.Project, error) {
	var projects []models.Project
	err := r.db.WithContext(ctx).
		Preload("Lots", func(db *gorm.DB) *gorm.DB {
			return db.Order("lots.name ASC")
		}).
		Preload("Photos", func(db *gorm.DB) *gorm.DB {
			return db.Order("project_photos.position ASC")
		}).
		Preload("Drawings", func(db *gorm.DB) *gorm.DB {
			return db.Order("project_drawings.created_at ASC")
		}).
		Where("is_published = ? AND is_active = ?", true, true).
		Order("created_at DESC").
		Find(&projects).Error
	return projects, err
}

func (r *projectRepository) Create(ctx context.Context, project *models.Project) error {
	return r.db.WithContext(ctx).Create(project).Error
}

func (r *projectRepository) Update(ctx context.Context, project *models.Project) error {
	return r.db.WithContext(ctx).Save(project).Error
}

// UpdateProjectAndLots persists a project and all of its lots in one
// transaction so a measurement-unit conversion cannot leave partial data.
func (r *projectRepository) UpdateProjectAndLots(ctx context.Context, project *models.Project, lots []models.Lot) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(project).Error; err != nil {
			return err
		}
		for i := range lots {
			if err := tx.Save(&lots[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *projectRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Project{}, id).Error
}

func (r *projectRepository) List(ctx context.Context, query *ListQuery) ([]models.Project, int64, error) {
	var projects []models.Project
	var total int64

	db := r.db.WithContext(ctx).Model(&models.Project{})

	if query.Search != "" {
		search := "%" + query.Search + "%"
		db = db.Where("name ILIKE ? OR address ILIKE ? OR guid ILIKE ?", search, search, search)
	}

	if val, ok := query.Filters["guid"]; ok && val != "" {
		db = db.Where("guid = ?", val)
	}

	if val, ok := query.Filters["is_published"]; ok && val != "" {
		db = db.Where("is_published = ?", val == "1" || val == "true")
	}

	db.Count(&total)

	// Apply sorting with allowlist to prevent SQL injection
	allowedSortColumns := map[string]bool{
		"id":                    true,
		"name":                  true,
		"project_type":          true,
		"address":               true,
		"lot_count":             true,
		"price_per_square_unit": true,
		"interest_rate":         true,
		"guid":                  true,
		"created_at":            true,
		"updated_at":            true,
	}

	if query.SortBy != "" && allowedSortColumns[query.SortBy] {
		sortDir := "ASC"
		if query.SortDir == "desc" {
			sortDir = "DESC"
		}
		db = db.Order(fmt.Sprintf("projects.%s %s", query.SortBy, sortDir))
	} else {
		db = db.Order("projects.created_at DESC")
	}

	if query.PerPage > 0 {
		db = db.Offset((query.Page - 1) * query.PerPage).Limit(query.PerPage)
	}

	err := db.Preload("Lots").Find(&projects).Error
	return projects, total, err
}

func (r *projectRepository) FindAll(ctx context.Context) ([]models.Project, error) {
	var projects []models.Project
	err := r.db.WithContext(ctx).Find(&projects).Error
	return projects, err
}

// LotRepository defines the interface for lot data access
type LotRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Lot, error)
	FindByGUID(ctx context.Context, guid string) (*models.Lot, error)
	FindByProjectAndGUID(ctx context.Context, projectID uint, guid string) (*models.Lot, error)
	FindByProject(ctx context.Context, projectID uint) ([]models.Lot, error)
	ReserveIfAvailable(ctx context.Context, id uint) (bool, error)
	Create(ctx context.Context, lot *models.Lot) error
	Update(ctx context.Context, lot *models.Lot) error
	Delete(ctx context.Context, id uint) error
	List(ctx context.Context, projectID uint, query *ListQuery) ([]models.Lot, int64, error)
}

type lotRepository struct {
	db *gorm.DB
}

func NewLotRepository(db *gorm.DB) LotRepository {
	return &lotRepository{db: db}
}

func (r *lotRepository) FindByID(ctx context.Context, id uint) (*models.Lot, error) {
	var lot models.Lot
	err := r.db.WithContext(ctx).Preload("Project").First(&lot, id).Error
	if err != nil {
		return nil, err
	}
	return &lot, nil
}

func (r *lotRepository) FindByGUID(ctx context.Context, guid string) (*models.Lot, error) {
	var lot models.Lot
	err := r.db.WithContext(ctx).
		Preload("Project").
		Preload("Photos", func(db *gorm.DB) *gorm.DB {
			return db.Order("lot_photos.position ASC")
		}).
		Where("guid = ?", guid).
		First(&lot).Error
	if err != nil {
		return nil, err
	}
	return &lot, nil
}

func (r *lotRepository) FindByProjectAndGUID(ctx context.Context, projectID uint, guid string) (*models.Lot, error) {
	var lot models.Lot
	err := r.db.WithContext(ctx).
		Preload("Project").
		Preload("Photos", func(db *gorm.DB) *gorm.DB {
			return db.Order("lot_photos.position ASC")
		}).
		Where("project_id = ? AND guid = ?", projectID, guid).
		First(&lot).Error
	if err != nil {
		return nil, err
	}
	return &lot, nil
}

func (r *lotRepository) FindByProject(ctx context.Context, projectID uint) ([]models.Lot, error) {
	var lots []models.Lot
	err := r.db.WithContext(ctx).
		Where("project_id = ?", projectID).
		Order("name ASC").
		Find(&lots).Error
	return lots, err
}

func (r *lotRepository) Create(ctx context.Context, lot *models.Lot) error {
	return r.db.WithContext(ctx).Create(lot).Error
}

func (r *lotRepository) Update(ctx context.Context, lot *models.Lot) error {
	return r.db.WithContext(ctx).Save(lot).Error
}

// ReserveIfAvailable atomically moves a lot from available to reserved. It
// returns false when another request won the race.
func (r *lotRepository) ReserveIfAvailable(ctx context.Context, id uint) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.Lot{}).
		Where("id = ? AND status = ?", id, models.LotStatusAvailable).
		Update("status", models.LotStatusReserved)
	return result.RowsAffected > 0, result.Error
}

func (r *lotRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Lot{}, id).Error
}

func (r *lotRepository) List(ctx context.Context, projectID uint, query *ListQuery) ([]models.Lot, int64, error) {
	var lots []models.Lot
	var total int64

	db := r.db.WithContext(ctx).Model(&models.Lot{}).Where("project_id = ?", projectID)

	if query.Search != "" {
		search := "%" + query.Search + "%"
		db = db.Where("name ILIKE ? OR address ILIKE ?", search, search)
	}

	if query.Filters["status"] != "" {
		db = db.Where("lots.status = ?", query.Filters["status"])
	}

	db.Count(&total)

	// Apply sorting with allowlist to prevent SQL injection
	allowedSortColumns := map[string]bool{
		"id":                  true,
		"project_id":          true,
		"name":                true,
		"status":              true,
		"length":              true,
		"width":               true,
		"price":               true,
		"registration_number": true,
		"created_at":          true,
		"updated_at":          true,
	}

	if query.SortBy != "" && allowedSortColumns[query.SortBy] {
		sortDir := "ASC"
		if query.SortDir == "desc" {
			sortDir = "DESC"
		}
		db = db.Order(fmt.Sprintf("lots.%s %s", query.SortBy, sortDir))
	} else {
		db = db.Order("lots.name ASC")
	}

	if query.PerPage > 0 {
		db = db.Offset((query.Page - 1) * query.PerPage).Limit(query.PerPage)
	}

	err := db.Preload("Project").
		Preload("Contracts", func(db *gorm.DB) *gorm.DB {
			return db.Order("created_at DESC")
		}).
		Preload("Contracts.ApplicantUser").
		Preload("Contracts.Creator").
		Find(&lots).Error
	return lots, total, err
}

// NotificationRepository defines the interface for notification data access
type NotificationRepository interface {
	FindByID(ctx context.Context, id uint) (*models.Notification, error)
	// FindByUserPage returns one cursor page of notifications for a user,
	// newest first. cursorID selects rows older than that notification ID;
	// zero starts at the newest notification. The returned total counts every
	// notification matching the status filter, ignoring the cursor.
	FindByUserPage(ctx context.Context, userID uint, status string, cursorID uint, limit int) ([]models.Notification, int64, error)
	Create(ctx context.Context, notification *models.Notification) error
	Update(ctx context.Context, notification *models.Notification) error
	Delete(ctx context.Context, id uint) error
	MarkAllAsRead(ctx context.Context, userID uint) error
	CountUnread(ctx context.Context, userID uint) (int64, error)
}

type notificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) NotificationRepository {
	return &notificationRepository{db: db}
}

func (r *notificationRepository) FindByID(ctx context.Context, id uint) (*models.Notification, error) {
	var notification models.Notification
	err := r.db.WithContext(ctx).First(&notification, id).Error
	if err != nil {
		return nil, err
	}
	return &notification, nil
}

func (r *notificationRepository) notificationScope(ctx context.Context, userID uint, status string) *gorm.DB {
	db := r.db.WithContext(ctx).Model(&models.Notification{}).Where("user_id = ?", userID)

	switch strings.ToLower(status) {
	case "unread":
		db = db.Where("read_at IS NULL")
	case "read":
		db = db.Where("read_at IS NOT NULL")
	}

	return db
}

func (r *notificationRepository) FindByUserPage(ctx context.Context, userID uint, status string, cursorID uint, limit int) ([]models.Notification, int64, error) {
	var total int64
	if err := r.notificationScope(ctx, userID, status).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	db := r.notificationScope(ctx, userID, status)
	if cursorID > 0 {
		db = db.Where("id < ?", cursorID)
	}
	if limit > 0 {
		db = db.Limit(limit)
	}

	var notifications []models.Notification
	err := db.Order("id DESC").Find(&notifications).Error
	return notifications, total, err
}

func (r *notificationRepository) Create(ctx context.Context, notification *models.Notification) error {
	return r.db.WithContext(ctx).Create(notification).Error
}

func (r *notificationRepository) Update(ctx context.Context, notification *models.Notification) error {
	return r.db.WithContext(ctx).Save(notification).Error
}

func (r *notificationRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Notification{}, id).Error
}

func (r *notificationRepository) MarkAllAsRead(ctx context.Context, userID uint) error {
	now := time.Now()
	return r.db.WithContext(ctx).
		Model(&models.Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Update("read_at", now).Error
}

func (r *notificationRepository) CountUnread(ctx context.Context, userID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Count(&count).Error
	return count, err
}

// RefreshTokenRepository defines the interface for refresh token data access
type RefreshTokenRepository interface {
	FindByToken(ctx context.Context, token string) (*models.RefreshToken, error)
	Create(ctx context.Context, rt *models.RefreshToken) error
	Delete(ctx context.Context, token string) error
	DeleteByUser(ctx context.Context, userID uint) error
}

type refreshTokenRepository struct {
	db *gorm.DB
}

func NewRefreshTokenRepository(db *gorm.DB) RefreshTokenRepository {
	return &refreshTokenRepository{db: db}
}

func (r *refreshTokenRepository) FindByToken(ctx context.Context, token string) (*models.RefreshToken, error) {
	var rt models.RefreshToken
	err := r.db.WithContext(ctx).Where("token = ?", token).First(&rt).Error
	if err != nil {
		return nil, err
	}
	return &rt, nil
}

func (r *refreshTokenRepository) Create(ctx context.Context, rt *models.RefreshToken) error {
	return r.db.WithContext(ctx).Create(rt).Error
}

func (r *refreshTokenRepository) Delete(ctx context.Context, token string) error {
	return r.db.WithContext(ctx).Where("token = ?", token).Delete(&models.RefreshToken{}).Error
}

func (r *refreshTokenRepository) DeleteByUser(ctx context.Context, userID uint) error {
	return r.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&models.RefreshToken{}).Error
}
