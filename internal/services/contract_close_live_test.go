package services

import (
	"context"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/require"
)

// TestClosePreservesConcurrentColumnsLive is the close counterpart of the
// balance-refresh test: a concurrent update to another column, held
// uncommitted while Close runs, survives the column-targeted close write.
func TestClosePreservesConcurrentColumnsLive(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusApproved, models.PaymentTypeInstallment, 30, 0)

	require.NoError(t, db.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("note", "original").Error)
	// MayClose requires the cached balance to be present and <= 0.
	require.NoError(t, db.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("balance", 0).Error)

	// Another session changes the note and holds the row lock uncommitted.
	txDB := setupPaymentConcurrencyLiveDB(t)
	tx := txDB.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("note", "concurrent").Error)

	_, contractSvc, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	done := make(chan error, 1)
	go func() {
		_, err := contractSvc.Close(context.Background(), fixture.contract.ID)
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, <-done)

	var got struct {
		Status   string
		Note     *string
		ClosedAt *time.Time
		Active   bool
	}
	require.NoError(t, db.Model(&models.Contract{}).Select("status", "note", "closed_at", "active").
		Where("id = ?", fixture.contract.ID).Scan(&got).Error)
	require.Equal(t, models.ContractStatusClosed, got.Status)
	require.NotNil(t, got.ClosedAt)
	require.False(t, got.Active)
	require.NotNil(t, got.Note)
	require.Equal(t, "concurrent", *got.Note, "close must not overwrite concurrent column writes")
}

// TestCloseRejectsCancellationCommittedFirstLive proves the state re-check
// under the lock: a cancellation committed while Close waits for the row lock
// is observed, so the contract is not closed over it.
func TestCloseRejectsCancellationCommittedFirstLive(t *testing.T) {
	db := setupPaymentConcurrencyLiveDB(t)
	fixture := seedPaymentConcurrencyFixture(t, db, models.ContractStatusApproved, models.PaymentTypeInstallment, 30, 0)
	// Cached balance <= 0 so the FSM would allow the close; the cancellation
	// must be the only reason it is rejected.
	require.NoError(t, db.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).Update("balance", 0).Error)

	txDB := setupPaymentConcurrencyLiveDB(t)
	tx := txDB.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Model(&models.Contract{}).Where("id = ?", fixture.contract.ID).
		Updates(map[string]interface{}{"status": models.ContractStatusCancelled, "active": false}).Error)

	_, contractSvc, worker := newLivePaymentService(db)
	defer func() { _ = worker.Shutdown(context.Background()) }()

	done := make(chan error, 1)
	go func() {
		_, err := contractSvc.Close(context.Background(), fixture.contract.ID)
		done <- err
	}()
	// Let Close block on the contract row lock, then let the cancellation win.
	time.Sleep(300 * time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	err := <-done
	require.ErrorContains(t, err, "cannot close contract")

	var got struct {
		Status   string
		ClosedAt *time.Time
	}
	require.NoError(t, db.Model(&models.Contract{}).Select("status", "closed_at").
		Where("id = ?", fixture.contract.ID).Scan(&got).Error)
	require.Equal(t, models.ContractStatusCancelled, got.Status, "the cancellation must survive")
	require.Nil(t, got.ClosedAt)
}
