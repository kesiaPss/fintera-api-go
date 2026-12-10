package services

import (
	"context"
	"fmt"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/statemachine"
)

// UndoPayment undoes an approved payment and reverses the ledger entry
func (s *PaymentService) UndoPayment(ctx context.Context, id uint) error {
	// Fast path, re-validated under the row lock.
	payment, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to load payment: %w", err)
	}

	// An obligation settled by a capital repayment has no ledger entry of its
	// own, so undoing it individually would leave the schedule and the ledger
	// inconsistent. Revert the capital repayment instead.
	if err := validateUndoPayment(payment); err != nil {
		return err
	}

	if err := statemachine.NewPaymentFSM(payment).Undo(ctx); err != nil {
		return fmt.Errorf("cannot undo payment: %w", err)
	}

	contractID := payment.ContractID
	if err := s.runLocked(ctx, func(tx *PaymentService, locking bool) error {
		target := payment
		if locking {
			// Lock order: contract row first, then payment row.
			if err := tx.contractRepo.LockByID(ctx, contractID); err != nil {
				return err
			}
			locked, err := tx.repo.FindByIDForUpdate(ctx, id)
			if err != nil {
				return err
			}
			if err := validateUndoPayment(locked); err != nil {
				return err
			}
			if err := statemachine.NewPaymentFSM(locked).Undo(ctx); err != nil {
				return fmt.Errorf("cannot undo payment: %w", err)
			}
			target = locked
		}

		// Get original ledger entry
		ledgerEntries, err := tx.ledgerRepo.FindByPaymentID(ctx, target.ID)
		if err != nil {
			return fmt.Errorf("failed to find ledger entries: %w", err)
		}

		// Create reversal entry (opposite sign)
		if len(ledgerEntries) > 0 {
			originalEntry := ledgerEntries[0]
			reversalEntry := &models.ContractLedgerEntry{
				ContractID:  target.ContractID,
				PaymentID:   &target.ID,
				Amount:      -originalEntry.Amount, // Reverse the sign
				Description: fmt.Sprintf("Reversión de Pago #%d", target.ID),
				EntryType:   models.EntryTypeAdjustment,
				EntryDate:   time.Now(),
			}
			if err := tx.ledgerRepo.Create(ctx, reversalEntry); err != nil {
				return fmt.Errorf("failed to create reversal entry: %w", err)
			}
		}

		// Clear payment details
		target.PaidAmount = nil
		target.PaymentDate = nil
		target.ApprovedAt = nil

		// Update payment
		if err := tx.repo.Update(ctx, target); err != nil {
			return err
		}

		*payment = *target
		return nil
	}); err != nil {
		return err
	}

	// Notify user (after commit, so async readers never see a half-undone payment)
	s.worker.EnqueueAsync(func(ctx context.Context) error {
		contract, _ := s.contractRepo.FindByIDWithDetails(ctx, payment.ContractID)
		if contract != nil {
			return s.notificationSvc.NotifyUser(ctx, contract.ApplicantUserID,
				"Pago revertido",
				"Un pago aprobado ha sido revertido",
				models.NotificationTypePaymentRejected)
		}
		return nil
	})

	return nil
}

// validateUndoPayment rejects undoing an obligation that was settled by a
// capital repayment: it has no ledger entry of its own, so reverting it alone
// would leave the schedule and the ledger inconsistent.
func validateUndoPayment(payment *models.Payment) error {
	if payment.Status == models.PaymentStatusPaid &&
		payment.PaymentType != models.PaymentTypeCapitalRepayment &&
		payment.PaidAmount != nil && *payment.PaidAmount == 0 {
		return fmt.Errorf("este pago fue liquidado por un abono a capital y no se puede revertir individualmente")
	}
	return nil
}
