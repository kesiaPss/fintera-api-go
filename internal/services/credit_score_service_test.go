package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type creditScoreUpdate struct {
	userID uint
	score  int
}

type creditScoreUserRepo struct {
	repository.UserRepository
	users                  []models.User
	listCalls              int
	updateCreditScoreCalls int
	updateCalls            int
	updatedUserID          uint
	updatedScore           int
	updates                []creditScoreUpdate
	failUserID             uint
}

func (m *creditScoreUserRepo) List(_ context.Context, query *repository.ListQuery) ([]models.User, int64, error) {
	m.listCalls++
	start := (query.Page - 1) * query.PerPage
	if start >= len(m.users) {
		return nil, int64(len(m.users)), nil
	}
	end := start + query.PerPage
	if end > len(m.users) {
		end = len(m.users)
	}
	return m.users[start:end], int64(len(m.users)), nil
}

func (m *creditScoreUserRepo) UpdateCreditScore(_ context.Context, userID uint, score int) error {
	m.updateCreditScoreCalls++
	if userID == m.failUserID {
		return errors.New("write failed")
	}
	m.updatedUserID = userID
	m.updatedScore = score
	m.updates = append(m.updates, creditScoreUpdate{userID: userID, score: score})
	return nil
}

func (m *creditScoreUserRepo) Update(_ context.Context, _ *models.User) error {
	m.updateCalls++
	return nil
}

type creditScoreContractRepo struct {
	repository.ContractRepository
	contractsByUser    map[uint][]models.Contract
	findByUserCalls    int
	findByUserIDsCalls int
	requestedUserIDs   [][]uint
}

func (m *creditScoreContractRepo) FindByUser(_ context.Context, userID uint) ([]models.Contract, error) {
	m.findByUserCalls++
	return m.contractsByUser[userID], nil
}

func (m *creditScoreContractRepo) FindByUserIDs(_ context.Context, userIDs []uint) ([]models.Contract, error) {
	m.findByUserIDsCalls++
	m.requestedUserIDs = append(m.requestedUserIDs, userIDs)

	var contracts []models.Contract
	for _, userID := range userIDs {
		contracts = append(contracts, m.contractsByUser[userID]...)
	}
	return contracts, nil
}

func TestCreditScoreService_UpdateScoreUsesMinimalUpdate(t *testing.T) {
	due := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	paidOnTime := due.AddDate(0, 0, -1)

	userRepo := &creditScoreUserRepo{}
	contractRepo := &creditScoreContractRepo{contractsByUser: map[uint][]models.Contract{
		42: {{
			ID:       1,
			Payments: []models.Payment{{Status: models.PaymentStatusPaid, DueDate: due, PaymentDate: &paidOnTime}},
		}},
	}}

	service := NewCreditScoreService(userRepo, contractRepo)

	require.NoError(t, service.UpdateScore(context.Background(), 42))

	assert.Equal(t, 1, userRepo.updateCreditScoreCalls)
	assert.Equal(t, 0, userRepo.updateCalls)
	assert.Equal(t, uint(42), userRepo.updatedUserID)
	assert.Equal(t, 505, userRepo.updatedScore)
	assert.Equal(t, 1, contractRepo.findByUserCalls)
}

// TestCreditScoreService_UpdateAllScoresBatchesPerPage is harden task 4.1: the
// reads grow with pages, not users, and the scores match the per-user formula.
func TestCreditScoreService_UpdateAllScoresBatchesPerPage(t *testing.T) {
	due := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	paidOnTime := due.AddDate(0, 0, -1)
	tenDaysLate := due.AddDate(0, 0, 10)

	users := make([]models.User, 250)
	for i := range users {
		users[i] = models.User{ID: uint(i + 1)}
	}

	contractRepo := &creditScoreContractRepo{contractsByUser: map[uint][]models.Contract{
		// On-time paid installment: 500 + 5.
		1: {{ID: 10, ApplicantUserID: 1, Payments: []models.Payment{{Status: models.PaymentStatusPaid, DueDate: due, PaymentDate: &paidOnTime}}}},
		// Cancelled contract: 500 - 20.
		2: {{ID: 20, ApplicantUserID: 2, Status: models.ContractStatusCancelled}},
		// Closed contract with a 10-days-late payment: 500 + 50 - 5.
		3: {{
			ID:              30,
			ApplicantUserID: 3,
			Status:          models.ContractStatusClosed,
			Payments:        []models.Payment{{Status: models.PaymentStatusPaid, DueDate: due, PaymentDate: &tenDaysLate}},
		}},
	}}
	userRepo := &creditScoreUserRepo{users: users}
	service := NewCreditScoreService(userRepo, contractRepo)

	require.NoError(t, service.UpdateAllScores(context.Background()))

	// One user page and one contract read per page: 100 + 100 + 50 users.
	assert.Equal(t, 3, userRepo.listCalls)
	assert.Equal(t, 3, contractRepo.findByUserIDsCalls)
	assert.Equal(t, 0, contractRepo.findByUserCalls, "the batch path must not read per user")
	require.Len(t, contractRepo.requestedUserIDs, 3)
	assert.Len(t, contractRepo.requestedUserIDs[0], 100)
	assert.Len(t, contractRepo.requestedUserIDs[1], 100)
	assert.Len(t, contractRepo.requestedUserIDs[2], 50)

	// One score write per user.
	assert.Equal(t, 250, userRepo.updateCreditScoreCalls)

	scores := make(map[uint]int, len(userRepo.updates))
	for _, update := range userRepo.updates {
		scores[update.userID] = update.score
	}
	assert.Equal(t, 505, scores[1])
	assert.Equal(t, 480, scores[2])
	assert.Equal(t, 545, scores[3])
	assert.Equal(t, 500, scores[4], "users without contracts keep the base score")
}

func TestCreditScoreService_UpdateAllScoresContinuesAfterWriteFailure(t *testing.T) {
	userRepo := &creditScoreUserRepo{
		users:      []models.User{{ID: 1}, {ID: 2}},
		failUserID: 1,
	}
	contractRepo := &creditScoreContractRepo{}
	service := NewCreditScoreService(userRepo, contractRepo)

	require.NoError(t, service.UpdateAllScores(context.Background()))

	assert.Equal(t, 2, userRepo.updateCreditScoreCalls)
	require.Len(t, userRepo.updates, 1)
	assert.Equal(t, uint(2), userRepo.updates[0].userID)
	assert.Equal(t, 500, userRepo.updates[0].score)
}
