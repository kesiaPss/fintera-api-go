package services

import (
	"context"
	"fmt"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/pkg/logger"
)

const (
	baseCreditScore = 500
	minCreditScore  = 300
	maxCreditScore  = 850
)

// CreditScoreService handles credit score calculations
type CreditScoreService struct {
	userRepo     repository.UserRepository
	contractRepo repository.ContractRepository
}

func NewCreditScoreService(userRepo repository.UserRepository, contractRepo repository.ContractRepository) *CreditScoreService {
	return &CreditScoreService{
		userRepo:     userRepo,
		contractRepo: contractRepo,
	}
}

// UpdateScore calculates and updates credit score for a single user
func (s *CreditScoreService) UpdateScore(ctx context.Context, userID uint) error {
	// Calculate credit score based on payment history
	score := s.calculateCreditScore(ctx, userID)

	// Update only the score columns; saving the full user row would rewrite
	// unrelated fields such as the password hash.
	if err := s.userRepo.UpdateCreditScore(ctx, userID, score); err != nil {
		return fmt.Errorf("failed to update credit score: %w", err)
	}

	logger.Info(fmt.Sprintf("[CreditScoreService] Updated credit score for user %d: %d", userID, score))
	return nil
}

// UpdateAllScores updates credit scores for all users. Users are paged in
// batches of 100 and each page's contracts (with their payments preloaded) are
// read in one query, so the read cost grows with pages instead of users. Score
// writes stay per user; a failed write is logged and does not abort the run.
func (s *CreditScoreService) UpdateAllScores(ctx context.Context) error {
	logger.Info("[CreditScoreService] Updating all user credit scores...")

	// Process users in batches
	page := 1
	pageSize := 100
	totalProcessed := 0

	for {
		// Use List query for pagination
		query := repository.NewListQuery()
		query.Page = page
		query.PerPage = pageSize

		users, total, err := s.userRepo.List(ctx, query)
		if err != nil {
			return fmt.Errorf("failed to fetch users page %d: %w", page, err)
		}

		if len(users) == 0 {
			break
		}

		userIDs := make([]uint, len(users))
		for i := range users {
			userIDs[i] = users[i].ID
		}

		// One read for the whole page: contracts plus their payments.
		contracts, err := s.contractRepo.FindByUserIDs(ctx, userIDs)
		if err != nil {
			return fmt.Errorf("failed to fetch contracts for users page %d: %w", page, err)
		}
		contractsByUser := make(map[uint][]models.Contract, len(users))
		for i := range contracts {
			userID := contracts[i].ApplicantUserID
			contractsByUser[userID] = append(contractsByUser[userID], contracts[i])
		}

		for _, user := range users {
			score := scoreFromContracts(contractsByUser[user.ID])
			if err := s.userRepo.UpdateCreditScore(ctx, user.ID, score); err != nil {
				logger.Error(fmt.Sprintf("[CreditScoreService] Error updating score for user %d: %v", user.ID, err))
				continue
			}
			totalProcessed++
		}

		// Check if we've processed all users
		if int64(totalProcessed) >= total || len(users) < pageSize {
			break
		}

		page++
	}

	logger.Info(fmt.Sprintf("[CreditScoreService] Updated credit scores for %d users", totalProcessed))
	return nil
}

// calculateCreditScore calculates credit score based on payment history
func (s *CreditScoreService) calculateCreditScore(ctx context.Context, userID uint) int {
	// Get user's contracts (with their payments preloaded)
	contracts, err := s.contractRepo.FindByUser(ctx, userID)
	if err != nil {
		return baseCreditScore
	}

	return scoreFromContracts(contracts)
}

// scoreFromContracts scores the payment history and contract behavior of one
// applicant. It is pure so the batched and single-user paths agree.
func scoreFromContracts(contracts []models.Contract) int {
	score := baseCreditScore

	for _, contract := range contracts {
		for _, payment := range contract.Payments {
			if payment.Status == models.PaymentStatusPaid && payment.PaymentDate != nil {
				// Calculate days late
				daysLate := int(payment.PaymentDate.Sub(payment.DueDate).Hours() / 24)

				if daysLate <= 0 {
					// On-time payment: +5 points
					score += 5
				} else if daysLate <= 7 {
					// 1-7 days late: -2 points
					score -= 2
				} else if daysLate <= 30 {
					// 8-30 days late: -5 points
					score -= 5
				} else {
					// 30+ days late: -10 points
					score -= 10
				}
			}
		}

		// Penalize cancelled contracts
		if contract.Status == models.ContractStatusCancelled {
			score -= 20
		}

		// Bonus for closed contracts (fully paid)
		if contract.Status == models.ContractStatusClosed {
			score += 50
		}
	}

	// Ensure score stays within reasonable bounds
	if score < minCreditScore {
		score = minCreditScore
	}
	if score > maxCreditScore {
		score = maxCreditScore
	}

	return score
}
