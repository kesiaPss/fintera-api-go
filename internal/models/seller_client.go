package models

import "time"

// Derived states of a client inside a seller's portfolio. They are computed by
// the API so the list chips, the header subtotal and any future export agree.
const (
	ClientStateActive      = "active"
	ClientStateMora        = "mora"
	ClientStateReservation = "reservation"
	ClientStateProspect    = "prospect"
)

// PortfolioContractRow is the flat projection of one portfolio client's
// contract, hydrated by a single joined query instead of GORM preloads.
type PortfolioContractRow struct {
	ContractID      uint      `gorm:"column:contract_id"`
	ApplicantUserID uint      `gorm:"column:applicant_user_id"`
	LotName         string    `gorm:"column:lot_name"`
	ProjectName     string    `gorm:"column:project_name"`
	Status          string    `gorm:"column:status"`
	CreatedAt       time.Time `gorm:"column:created_at"`
}

// PortfolioContract is the compact contract line rendered by the seller clients
// page (#16 · Lote 011 · Mar de Plata).
type PortfolioContract struct {
	ID          uint      `json:"id"`
	LotName     string    `json:"lot_name"`
	ProjectName string    `json:"project_name"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// PortfolioReservedLot is the lot a client holds without an approved contract.
type PortfolioReservedLot struct {
	ContractID  uint   `json:"contract_id"`
	LotName     string `json:"lot_name"`
	ProjectName string `json:"project_name"`
}

// PortfolioClient is one row of a seller's client portfolio.
type PortfolioClient struct {
	ID          uint                  `json:"id"`
	FullName    string                `json:"full_name"`
	Email       string                `json:"email"`
	Phone       string                `json:"phone"`
	Identity    string                `json:"identity"`
	Status      string                `json:"status"`
	Historical  bool                  `json:"historical_client"`
	CreatedAt   time.Time             `json:"created_at"`
	CreatorID   *uint                 `json:"creator_id,omitempty"`
	CreatorName string                `json:"creator_name"`
	CreatorRole string                `json:"creator_role"`
	Contracts   []PortfolioContract   `json:"contracts"`
	ReservedLot *PortfolioReservedLot `json:"reserved_lot,omitempty"`
	State       string                `json:"state"`
}

// PortfolioSummary counts the whole portfolio, not only the current page, so the
// header subtotal stays honest while the admin searches or paginates.
type PortfolioSummary struct {
	Clients       int64 `json:"clients"`
	Contracts     int64 `json:"contracts"`
	InReservation int64 `json:"in_reservation"`
	Prospects     int64 `json:"prospects"`
}
