package services

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/jobs"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupPaymentConcurrencyLiveDB opens a second pool against DATABASE_URL so
// tests can run truly concurrent transactions. Skip-when-unset pattern as in
// assignment_transactions_live_test.go.
func setupPaymentConcurrencyLiveDB(t *testing.T) *gorm.DB {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL not set; skipping live payment concurrency test")
	}
	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	require.NoError(t, err)
	if !db.Migrator().HasTable(&models.Payment{}) || !db.Migrator().HasTable(&models.ContractLedgerEntry{}) {
		t.Skip("payment or ledger schema is not migrated")
	}
	return db
}

type paymentConcurrencyFixture struct {
	contract  *models.Contract
	payment   *models.Payment
	applicant *models.User
}

// seedPaymentConcurrencyFixture creates an active contract with the given
// status plus one pending payment of paymentType. projectRate is the annual
// interest percentage. dueInDays < 0 makes the installment overdue.
func seedPaymentConcurrencyFixture(t *testing.T, db *gorm.DB, contractStatus, paymentType string, dueInDays int, projectRate float64) paymentConcurrencyFixture {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	applicant := &models.User{
		Email:             fmt.Sprintf("payconc-%s@example.com", suffix),
		EncryptedPassword: "test-hash",
		Identity:          "payconc-" + suffix,
		RTN:               "payconc-" + suffix,
		Role:              models.RoleUser,
		FullName:          "PayConc Test",
		Status:            models.StatusActive,
		Score:             500,
	}
	require.NoError(t, db.Create(applicant).Error)

	seller := &models.User{
		Email:             fmt.Sprintf("payconc-seller-%s@example.com", suffix),
		EncryptedPassword: "test-hash",
		Identity:          "payconc-s-" + suffix,
		RTN:               "payconc-s-" + suffix,
		Role:              models.RoleSeller,
		FullName:          "PayConc Seller",
		Status:            models.StatusActive,
		Score:             500,
	}
	require.NoError(t, db.Create(seller).Error)

	project := &models.Project{
		Name: "PayConc " + suffix, Description: "fixture", Address: "fixture",
		LotCount: 1, PricePerSquareUnit: 100, InterestRate: projectRate,
		CommissionRate: 3, CommissionRateDirect: 3,
	}
	require.NoError(t, db.Create(project).Error)
	lot := &models.Lot{
		GUID: "payconc-lot-" + suffix, ProjectID: project.ID, Name: "PC-1",
		Length: 10, Width: 10, Price: 100000,
	}
	require.NoError(t, db.Create(lot).Error)

	amount := 100000.0
	contract := &models.Contract{
		LotID: lot.ID, ApplicantUserID: applicant.ID, PaymentTerm: 12,
		GUID: "payconc-contract-" + suffix, FinancingType: models.FinancingTypeDirect,
		Status: contractStatus, Active: true, Amount: &amount,
		SellerID: &seller.ID, AssignmentOrigin: models.AssignmentOriginManual,
		AssignmentStatus: models.AssignmentStatusAccepted,
	}
	require.NoError(t, db.Create(contract).Error)

	payment := &models.Payment{
		ContractID:  contract.ID,
		PaymentType: paymentType,
		Amount:      5000,
		Status:      models.PaymentStatusPending,
		DueDate:     time.Now().AddDate(0, 0, dueInDays),
	}
	require.NoError(t, db.Create(payment).Error)

	t.Cleanup(func() {
		db.Exec("DELETE FROM contract_ledger_entries WHERE contract_id = ?", contract.ID)
		db.Exec("DELETE FROM payments WHERE contract_id = ?", contract.ID)
		db.Exec("DELETE FROM notifications WHERE user_id IN ?", []uint{applicant.ID, seller.ID})
		db.Exec("DELETE FROM audit_logs WHERE user_id IN ?", []uint{applicant.ID, seller.ID})
		db.Exec("DELETE FROM contracts WHERE id = ?", contract.ID)
		db.Exec("DELETE FROM lots WHERE id = ?", lot.ID)
		db.Exec("DELETE FROM projects WHERE id = ?", project.ID)
		db.Exec("DELETE FROM users WHERE id IN ?", []uint{applicant.ID, seller.ID})
	})

	return paymentConcurrencyFixture{contract: contract, payment: payment, applicant: applicant}
}

func newLivePaymentService(db *gorm.DB) (*PaymentService, *ContractService, *jobs.Worker) {
	repos := repository.NewRepositories(db)
	audit := NewAuditService(db)
	notifications := NewNotificationService(repos.Notification, repos.User)
	emails := NewEmailService(&config.Config{EnableEmailNotifications: false})
	worker := jobs.NewWorker(1)
	contractSvc := NewContractService(
		repos.Contract, repos.Lot, repos.User, repos.Payment, repos.Ledger,
		notifications, emails, audit, worker,
	)
	contractSvc.SetTransactionRunner(repos.RunInTx)
	paymentSvc := NewPaymentService(
		repos.Payment, repos.Contract, repos.Lot, repos.Ledger, contractSvc,
		notifications, emails, audit, nil, worker,
	)
	paymentSvc.SetTransactionRunner(repos.RunInTx)
	return paymentSvc, contractSvc, worker
}

// countPaymentLedgerEntries counts credit ledger entries recorded for a payment.
func countPaymentLedgerEntries(t *testing.T, db *gorm.DB, paymentID uint, entryType string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&models.ContractLedgerEntry{}).
		Where("payment_id = ? AND entry_type = ?", paymentID, entryType).
		Count(&count).Error)
	return count
}

// TestConcurrentApprovalsApplyOnce is harden-payment-concurrency task 1.4:
// two admins approve the same pending payment at the same time. Exactly one
// request may succeed and the ledger must contain exactly one credit.
func TestConcurrentApprovalsApplyOnce(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusApproved, models.PaymentTypeInstallment, 30, 0)

	dbA := setupPaymentConcurrencyLiveDB(t)
	dbB := setupPaymentConcurrencyLiveDB(t)
	svcA, _, workerA := newLivePaymentService(dbA)
	svcB, _, workerB := newLivePaymentService(dbB)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	defer func() { _ = workerB.Shutdown(context.Background()) }()

	var wg sync.WaitGroup
	var successes atomic.Int32
	errs := make([]error, 2)
	start := make(chan struct{})

	for i, svc := range []*PaymentService{svcA, svcB} {
		wg.Add(1)
		go func(i int, s *PaymentService) {
			defer wg.Done()
			<-start
			_, err := s.Approve(context.Background(), fixture.payment.ID, 5000, 0, 5000, fixture.applicant.ID, "", "test")
			errs[i] = err
			if err == nil {
				successes.Add(1)
			}
		}(i, svc)
	}
	close(start)
	wg.Wait()

	require.Equal(t, int32(1), successes.Load(), "exactly one approval must succeed; errors: %v", errs)
	require.ErrorIs(t, loserError(errs), ErrInvalidState, "the loser must receive the invalid-state error")

	// Re-read: one credit ledger entry and a paid payment.
	var status string
	require.NoError(t, fixtureDB.Raw("SELECT status FROM payments WHERE id = ?", fixture.payment.ID).Scan(&status).Error)
	require.Equal(t, models.PaymentStatusPaid, status)
	require.Equal(t, int64(1), countPaymentLedgerEntries(t, fixtureDB, fixture.payment.ID, models.EntryTypePayment))
}

// loserError returns the first non-nil error among the concurrent results.
func loserError(errs []error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// TestConcurrentApproveRejectOneWins is task 1.5: approval and rejection race
// on the same pending payment. Exactly one state change applies.
func TestConcurrentApproveRejectOneWins(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusApproved, models.PaymentTypeInstallment, 30, 0)

	dbA := setupPaymentConcurrencyLiveDB(t)
	dbB := setupPaymentConcurrencyLiveDB(t)
	svcA, _, workerA := newLivePaymentService(dbA)
	svcB, _, workerB := newLivePaymentService(dbB)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	defer func() { _ = workerB.Shutdown(context.Background()) }()

	var approveErr, rejectErr error
	var wg sync.WaitGroup
	start := make(chan struct{})

	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, approveErr = svcA.Approve(context.Background(), fixture.payment.ID, 5000, 0, 5000, fixture.applicant.ID, "", "test")
	}()
	go func() {
		defer wg.Done()
		<-start
		_, rejectErr = svcB.Reject(context.Background(), fixture.payment.ID, fixture.applicant.ID, "duplicate", "", "test")
	}()
	close(start)
	wg.Wait()

	var status string
	require.NoError(t, fixtureDB.Raw("SELECT status FROM payments WHERE id = ?", fixture.payment.ID).Scan(&status).Error)

	switch status {
	case models.PaymentStatusPaid:
		require.NoError(t, approveErr, "approve won, so it must not have errored")
		require.ErrorIs(t, rejectErr, ErrInvalidState, "reject must observe the paid state")
		require.Equal(t, int64(1), countPaymentLedgerEntries(t, fixtureDB, fixture.payment.ID, models.EntryTypePayment))
	case models.PaymentStatusRejected:
		require.NoError(t, rejectErr, "reject won, so it must not have errored")
		require.ErrorIs(t, approveErr, ErrInvalidState, "approve must observe the rejected state")
		require.Equal(t, int64(0), countPaymentLedgerEntries(t, fixtureDB, fixture.payment.ID, models.EntryTypePayment))
	default:
		t.Fatalf("unexpected final payment status %q (approveErr=%v rejectErr=%v)", status, approveErr, rejectErr)
	}
}

// TestConcurrentUndosApplyOnce is task 1.5 (undo race): two concurrent undos
// of the same paid payment create exactly one reversal entry.
func TestConcurrentUndosApplyOnce(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusApproved, models.PaymentTypeInstallment, -30, 0)

	paid := 5000.0
	approvedAt := time.Now()
	require.NoError(t, fixtureDB.Model(&models.Payment{}).Where("id = ?", fixture.payment.ID).Updates(map[string]interface{}{
		"status": models.PaymentStatusPaid, "paid_amount": paid, "payment_date": approvedAt, "approved_at": approvedAt,
	}).Error)
	require.NoError(t, fixtureDB.Create(&models.ContractLedgerEntry{
		ContractID: fixture.contract.ID, PaymentID: &fixture.payment.ID,
		Amount: paid, EntryType: models.EntryTypePayment, EntryDate: approvedAt, Description: "Pago",
	}).Error)

	dbA := setupPaymentConcurrencyLiveDB(t)
	dbB := setupPaymentConcurrencyLiveDB(t)
	svcA, _, workerA := newLivePaymentService(dbA)
	svcB, _, workerB := newLivePaymentService(dbB)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	defer func() { _ = workerB.Shutdown(context.Background()) }()

	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, svc := range []*PaymentService{svcA, svcB} {
		wg.Add(1)
		go func(i int, s *PaymentService) {
			defer wg.Done()
			<-start
			errs[i] = s.UndoPayment(context.Background(), fixture.payment.ID)
		}(i, svc)
	}
	close(start)
	wg.Wait()

	require.Equal(t, 1, countSuccesses(errs), "exactly one undo must succeed; errors: %v", errs)
	require.Equal(t, int64(1), countPaymentLedgerEntries(t, fixtureDB, fixture.payment.ID, models.EntryTypeAdjustment))
}

func countSuccesses(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}

// TestCancelVsReservationApprovalLive is task 2.4 and the cancellation spec:
// a voucher approval and a cancellation race on a submitted reservation. The
// approval can only succeed on an approved contract, so the deterministic
// outcome is: the reservation is cancelled and the approval is rejected.
func TestCancelVsReservationApprovalLive(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusSubmitted, models.PaymentTypeReservation, 1, 0)

	dbA := setupPaymentConcurrencyLiveDB(t)
	dbB := setupPaymentConcurrencyLiveDB(t)
	svcA, contractSvc, workerA := newLivePaymentService(dbA)
	_, contractSvcB, workerB := newLivePaymentService(dbB)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	defer func() { _ = workerB.Shutdown(context.Background()) }()

	var approveErr, cancelErr error
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, approveErr = svcA.Approve(context.Background(), fixture.payment.ID, 0, 0, 0, fixture.applicant.ID, "", "test")
	}()
	go func() {
		defer wg.Done()
		<-start
		_, cancelErr = contractSvcB.Cancel(context.Background(), fixture.contract.ID, "expired", SystemActorID)
	}()
	close(start)
	wg.Wait()

	require.NoError(t, cancelErr, "cancellation of the unpaid reservation must succeed")
	require.Error(t, approveErr, "the reservation approval must not succeed alongside the cancellation")

	var contractStatus, paymentStatus string
	require.NoError(t, fixtureDB.Raw("SELECT status FROM contracts WHERE id = ?", fixture.contract.ID).Scan(&contractStatus).Error)
	require.NoError(t, fixtureDB.Raw("SELECT status FROM payments WHERE id = ?", fixture.payment.ID).Scan(&paymentStatus).Error)
	require.Equal(t, models.ContractStatusCancelled, contractStatus)
	require.Equal(t, models.PaymentStatusCancelled, paymentStatus)
	_ = contractSvc
}

// TestCancelRollsBackWhenPaymentUpdateFailsLive is task 2.2: a failure during
// the payment-status batch update must roll back the contract cancellation.
func TestCancelRollsBackWhenPaymentUpdateFailsLive(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusSubmitted, models.PaymentTypeReservation, 1, 0)

	fn := fmt.Sprintf("test_fail_payment_update_%d", time.Now().UnixNano())
	trigger := "trigger_" + fn
	// Fail any status write to this payment, simulating a mid-transaction
	// error after UpdateCancellation already ran.
	require.NoError(t, db.Exec(fmt.Sprintf(`
		CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.status = 'cancelled' THEN
				RAISE EXCEPTION 'injected failure';
			END IF;
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER %s BEFORE UPDATE ON payments
			FOR EACH ROW EXECUTE FUNCTION %s();
	`, fn, trigger, fn)).Error)
	defer func() {
		db.Exec("DROP TRIGGER IF EXISTS " + trigger + " ON payments")
		db.Exec("DROP FUNCTION IF EXISTS " + fn + "()")
	}()

	_, contractSvc, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	_, err := contractSvc.Cancel(context.Background(), fixture.contract.ID, "rollback probe", SystemActorID)
	require.Error(t, err, "cancellation must fail when the payment update fails")

	// Nothing persisted: the contract keeps its status and no ledger entries
	// were written.
	var status string
	require.NoError(t, db.Raw("SELECT status FROM contracts WHERE id = ?", fixture.contract.ID).Scan(&status).Error)
	require.Equal(t, models.ContractStatusSubmitted, status, "the contract row must survive the rollback")
	var ledgerCount int64
	require.NoError(t, db.Model(&models.ContractLedgerEntry{}).Where("contract_id = ?", fixture.contract.ID).Count(&ledgerCount).Error)
	require.Equal(t, int64(0), ledgerCount, "no refund or write-off entries may persist")
}

// TestConcurrentUndoVsApproveLive is the payment-approval spec scenario "Undo
// races with approve": whatever order they apply in, the ledger must match the
// final payment state exactly (net credit when paid, zero when pending).
func TestConcurrentUndoVsApproveLive(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusApproved, models.PaymentTypeInstallment, -30, 0)

	paid := 5000.0
	approvedAt := time.Now()
	require.NoError(t, fixtureDB.Model(&models.Payment{}).Where("id = ?", fixture.payment.ID).Updates(map[string]interface{}{
		"status": models.PaymentStatusPaid, "paid_amount": paid, "payment_date": approvedAt, "approved_at": approvedAt,
	}).Error)
	require.NoError(t, fixtureDB.Create(&models.ContractLedgerEntry{
		ContractID: fixture.contract.ID, PaymentID: &fixture.payment.ID,
		Amount: paid, EntryType: models.EntryTypePayment, EntryDate: approvedAt, Description: "Pago",
	}).Error)

	dbA := setupPaymentConcurrencyLiveDB(t)
	dbB := setupPaymentConcurrencyLiveDB(t)
	svcA, _, workerA := newLivePaymentService(dbA)
	svcB, _, workerB := newLivePaymentService(dbB)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	defer func() { _ = workerB.Shutdown(context.Background()) }()

	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_ = svcA.UndoPayment(context.Background(), fixture.payment.ID)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, _ = svcB.Approve(context.Background(), fixture.payment.ID, 5000, 0, 5000, fixture.applicant.ID, "", "test")
	}()
	close(start)
	wg.Wait()

	// Invariant: the net ledger effect for the payment equals the amount owed
	// by its final status.
	var status string
	require.NoError(t, fixtureDB.Raw("SELECT status FROM payments WHERE id = ?", fixture.payment.ID).Scan(&status).Error)
	var net float64
	require.NoError(t, fixtureDB.Raw(
		"SELECT COALESCE(SUM(amount), 0) FROM contract_ledger_entries WHERE payment_id = ? AND entry_type IN ?",
		fixture.payment.ID, []string{models.EntryTypePayment, models.EntryTypeAdjustment}).Scan(&net).Error)

	switch status {
	case models.PaymentStatusPaid:
		require.InDelta(t, paid, net, 0.01, "a paid payment must carry exactly one net credit")
	case models.PaymentStatusSubmitted, models.PaymentStatusPending:
		// Undo moves a paid payment back to submitted; the reversal must
		// cancel the original credit so the net effect is zero.
		require.InDelta(t, 0.0, net, 0.01, "an undone payment must have no net ledger effect")
	default:
		t.Fatalf("unexpected final payment status %q", status)
	}
}

// TestInterestSkipsPaymentSettledDuringRun is task 3.2: an approval commits
// between the overdue scan and the batch write; accrual must re-check under
// the row lock and skip the payment.
func TestInterestSkipsPaymentSettledDuringRun(t *testing.T) {
	fixtureDB := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, fixtureDB, models.ContractStatusApproved, models.PaymentTypeInstallment, -30, 10)

	// The approver holds an uncommitted UPDATE on the payment, so the accrual
	// scan still sees it pending, but its FOR UPDATE lock waits. The approver
	// commits after a short delay; accrual must then skip the payment.
	dbApprove := setupPaymentConcurrencyLiveDB(t)
	svcApprove, _, workerApprove := newLivePaymentService(dbApprove)
	defer func() { _ = workerApprove.Shutdown(context.Background()) }()

	approveDone := make(chan error, 1)
	go func() {
		_, err := svcApprove.Approve(context.Background(), fixture.payment.ID, 5000, 0, 5000, fixture.applicant.ID, "", "test")
		approveDone <- err
	}()
	// Let the approval take the row lock and do its update.
	time.Sleep(300 * time.Millisecond)

	dbAccrue := setupPaymentConcurrencyLiveDB(t)
	svcAccrue, _, workerAccrue := newLivePaymentService(dbAccrue)
	defer func() { _ = workerAccrue.Shutdown(context.Background()) }()
	require.NoError(t, svcAccrue.CalculateOverdueInterest(context.Background()))
	require.NoError(t, <-approveDone)

	// The payment was paid by the approval; no interest may accrue on it.
	require.Equal(t, int64(0), countPaymentLedgerEntries(t, fixtureDB, fixture.payment.ID, models.EntryTypeInterest))
	var interest *float64
	require.NoError(t, fixtureDB.Raw("SELECT interest_amount FROM payments WHERE id = ?", fixture.payment.ID).Scan(&interest).Error)
	require.True(t, interest == nil || *interest == 0, "settled payment must not gain an interest amount: %v", interest)
}

// TestInterestAccrualConsistency is task 3.3: after accrual, the cached
// contract balance equals the ledger sum and the payment stores its interest.
func TestInterestAccrualConsistency(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusApproved, models.PaymentTypeInstallment, -30, 10)

	// Initial debt so the contract has a ledger.
	require.NoError(t, db.Create(&models.ContractLedgerEntry{
		ContractID: fixture.contract.ID, Amount: -100000,
		EntryType: models.EntryTypeInitial, EntryDate: time.Now(), Description: "Deuda inicial",
	}).Error)

	svc, _, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()
	require.NoError(t, svc.CalculateOverdueInterest(context.Background()))

	// Interest entry exists and payment keeps the amount.
	require.Equal(t, int64(1), countPaymentLedgerEntries(t, db, fixture.payment.ID, models.EntryTypeInterest))
	var interest *float64
	require.NoError(t, db.Raw("SELECT interest_amount FROM payments WHERE id = ?", fixture.payment.ID).Scan(&interest).Error)
	require.NotNil(t, interest)
	require.Greater(t, *interest, 0.0)

	// Cached balance equals the ledger sum.
	var cached float64
	require.NoError(t, db.Raw("SELECT balance FROM contracts WHERE id = ?", fixture.contract.ID).Scan(&cached).Error)
	balance, err := repository.NewLedgerRepository(db).CalculateBalance(context.Background(), fixture.contract.ID)
	require.NoError(t, err)
	require.InDelta(t, balance, cached, 0.01, "contracts.balance must equal the ledger sum after accrual")
}

// TestInterestBatchRollsBackOnPaymentFailure is task 3.4: a failure in the
// payment-interest write rolls back the batch's ledger entries.
func TestInterestBatchRollsBackOnPaymentFailure(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusApproved, models.PaymentTypeInstallment, -30, 10)

	fn := fmt.Sprintf("test_fail_interest_update_%d", time.Now().UnixNano())
	trigger := "trigger_" + fn
	// Fail the interest_amount write, which happens after the ledger upsert.
	require.NoError(t, db.Exec(fmt.Sprintf(`
		CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.interest_amount IS DISTINCT FROM OLD.interest_amount AND OLD.contract_id = %d THEN
				RAISE EXCEPTION 'injected failure';
			END IF;
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER %s BEFORE UPDATE ON payments
			FOR EACH ROW EXECUTE FUNCTION %s();
	`, fn, fixture.contract.ID, trigger, fn)).Error)
	defer func() {
		db.Exec("DROP TRIGGER IF EXISTS " + trigger + " ON payments")
		db.Exec("DROP FUNCTION IF EXISTS " + fn + "()")
	}()

	svc, _, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	require.Error(t, svc.CalculateOverdueInterest(context.Background()))

	// The batch's ledger entries must have rolled back with the payment write.
	require.Equal(t, int64(0), countPaymentLedgerEntries(t, db, fixture.payment.ID, models.EntryTypeInterest))
}

// TestApproveRejectedOnCancelledContractLive covers the guard end-to-end with
// the real locking path: a pending payment on a cancelled contract cannot be
// approved.
func TestApproveRejectedOnCancelledContractLive(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusCancelled, models.PaymentTypeInstallment, 30, 0)

	svc, _, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	_, err := svc.Approve(context.Background(), fixture.payment.ID, 5000, 0, 5000, fixture.applicant.ID, "", "test")
	require.ErrorIs(t, err, ErrContractNotPayable)

	var status string
	require.NoError(t, db.Raw("SELECT status FROM payments WHERE id = ?", fixture.payment.ID).Scan(&status).Error)
	require.Equal(t, models.PaymentStatusPending, status)
	require.Equal(t, int64(0), countPaymentLedgerEntries(t, db, fixture.payment.ID, models.EntryTypePayment))
}

// TestUpdateContractBalancePreservesConcurrentColumnsLive proves the balance
// refresh no longer rewrites the whole contract row: a concurrent update to
// another column, held uncommitted while the refresh reads the row, survives.
func TestUpdateContractBalancePreservesConcurrentColumnsLive(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusApproved, models.PaymentTypeInstallment, 30, 0)

	// Seed debt so the refreshed balance stays negative (no auto-close) and
	// set a column that must survive the refresh.
	require.NoError(t, db.Create(&models.ContractLedgerEntry{
		ContractID: fixture.contract.ID, Amount: -100000,
		EntryType: models.EntryTypeInitial, EntryDate: time.Now(), Description: "Deuda inicial",
	}).Error)
	require.NoError(t, db.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("note", "original").Error)

	// Another session changes the note and holds the row lock uncommitted, so
	// the refresh reads the old row (stale snapshot) and then waits on the lock.
	txDB := setupPaymentConcurrencyLiveDB(t)
	tx := txDB.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("note", "concurrent").Error)

	svc, _, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	done := make(chan error, 1)
	go func() { done <- svc.updateContractBalance(context.Background(), fixture.contract.ID) }()
	// Let the refresh read the stale row and block on the balance write.
	time.Sleep(300 * time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, <-done)

	var got struct {
		Note    *string
		Balance *float64
	}
	require.NoError(t, db.Model(&models.Contract{}).Select("note", "balance").Where("id = ?", fixture.contract.ID).Scan(&got).Error)
	require.NotNil(t, got.Note)
	require.Equal(t, "concurrent", *got.Note, "the balance refresh must not overwrite concurrent column writes")
	require.NotNil(t, got.Balance)
	require.InDelta(t, -100000.0, *got.Balance, 0.01)
}
