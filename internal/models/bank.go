package models

import (
	"strings"
	"time"
)

// Bank is an accepted financing bank. The registry is the single source for
// both bank financing and the bank reference of a payment receipt.
type Bank struct {
	ID                          uint      `gorm:"primaryKey" json:"id"`
	Name                        string    `gorm:"column:name;size:120;not null" json:"name"`
	ReferenceDownPaymentPercent float64   `gorm:"column:reference_down_payment_percent;type:numeric(5,2);not null;default:0" json:"reference_down_payment_percent"`
	Active                      bool      `gorm:"column:active;not null;default:true" json:"active"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
}

// TableName specifies the table name for Bank.
func (Bank) TableName() string {
	return "banks"
}

// NormalizeBankName trims a bank name for storage and comparison.
func NormalizeBankName(value string) string {
	return strings.TrimSpace(value)
}

// BankResponse is the JSON representation of a registry bank.
type BankResponse struct {
	ID                          uint      `json:"id"`
	Name                        string    `json:"name"`
	ReferenceDownPaymentPercent float64   `json:"reference_down_payment_percent"`
	Active                      bool      `json:"active"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
}

// ToResponse converts Bank into its response shape.
func (b *Bank) ToResponse() BankResponse {
	return BankResponse{
		ID:                          b.ID,
		Name:                        b.Name,
		ReferenceDownPaymentPercent: b.ReferenceDownPaymentPercent,
		Active:                      b.Active,
		CreatedAt:                   b.CreatedAt,
		UpdatedAt:                   b.UpdatedAt,
	}
}

// PublicBankResponse is the active-only payload exposed to the customer
// portals. It intentionally omits timestamps.
type PublicBankResponse struct {
	ID                          uint    `json:"id"`
	Name                        string  `json:"name"`
	ReferenceDownPaymentPercent float64 `json:"reference_down_payment_percent"`
	Active                      bool    `json:"active"`
}

// ToPublicResponse converts Bank into the public listing shape.
func (b *Bank) ToPublicResponse() PublicBankResponse {
	return PublicBankResponse{
		ID:                          b.ID,
		Name:                        b.Name,
		ReferenceDownPaymentPercent: b.ReferenceDownPaymentPercent,
		Active:                      b.Active,
	}
}
