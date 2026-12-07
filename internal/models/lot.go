package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Lot represents a lot within a project
type Lot struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	GUID               string    `gorm:"column:guid;not null" json:"guid"`
	ProjectID          uint      `gorm:"not null;index" json:"project_id"`
	Name               string    `gorm:"not null" json:"name"`
	Status             string    `gorm:"default:available;index" json:"status"`
	Length             float64   `gorm:"type:decimal(10,2);not null" json:"length"`
	Width              float64   `gorm:"type:decimal(10,2);not null" json:"width"`
	Price              float64   `gorm:"type:decimal(15,2);not null" json:"price"`
	Address            *string   `json:"address"`
	MeasurementUnit    *string   `json:"measurement_unit"`
	OverridePrice      *float64  `gorm:"type:decimal(15,2)" json:"override_price"`
	RegistrationNumber *string   `gorm:"index" json:"registration_number"`
	Note               *string   `gorm:"type:text" json:"note"`
	OverrideArea       *float64  `json:"override_area"`
	North              *string   `gorm:"type:text" json:"north"`
	South              *string   `gorm:"type:text" json:"south"`
	East               *string   `gorm:"type:text" json:"east"`
	West               *string   `gorm:"type:text" json:"west"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`

	// Associations
	Project   Project    `gorm:"foreignKey:ProjectID" json:"project,omitempty"`
	Contracts []Contract `gorm:"foreignKey:LotID" json:"contracts,omitempty"`
	Photos    []LotPhoto `gorm:"foreignKey:LotID" json:"-"`
}

// TableName specifies the table name for Lot
func (Lot) TableName() string {
	return "lots"
}

// BeforeCreate assigns a public GUID when the caller did not provide one.
func (l *Lot) BeforeCreate(tx *gorm.DB) error {
	if l.GUID == "" {
		l.GUID = uuid.New().String()
	}
	return nil
}

// Lot status constants
const (
	LotStatusAvailable = "available"
	LotStatusReserved  = "reserved"
	LotStatusFinanced  = "financed"
	LotStatusFullyPaid = "fully_paid"
	LotStatusActive    = "active"
)

// effectiveUnit resolves the unit used for area conversions. Lots persist
// their own measurement unit in every create and update path; legacy rows
// without a unit are treated as m2, which keeps their historical behavior.
func (l *Lot) effectiveUnit() string {
	return ResolveMeasurementUnit(l.MeasurementUnit, "")
}

// Area returns the lot area expressed in the lot's measurement unit: the
// override area when set (it is stored in the unit), otherwise the metric
// dimensions converted from square meters.
func (l *Lot) Area() float64 {
	if l.OverrideArea != nil && *l.OverrideArea > 0 {
		return *l.OverrideArea
	}
	return ConvertArea(l.Length*l.Width, MeasurementUnitM2, l.effectiveUnit())
}

// AreaM2 returns the lot area in square meters: the metric dimensions, or
// the override area converted back from the lot's unit.
func (l *Lot) AreaM2() float64 {
	if l.OverrideArea != nil && *l.OverrideArea > 0 {
		return ConvertArea(*l.OverrideArea, l.effectiveUnit(), MeasurementUnitM2)
	}
	return l.Length * l.Width
}

// EffectivePrice returns the override price if set, otherwise the base price
func (l *Lot) EffectivePrice() float64 {
	if l.OverridePrice != nil && *l.OverridePrice > 0 {
		return *l.OverridePrice
	}
	return l.Price
}

// IsAvailable returns true if the lot can be reserved
func (l *Lot) IsAvailable() bool {
	return l.Status == LotStatusAvailable || l.Status == LotStatusActive
}

// LotResponse is the JSON response format for lots
type LotResponse struct {
	ID                    uint    `json:"id"`
	GUID                  string  `json:"guid"`
	ProjectID             uint    `json:"project_id"`
	ProjectName           string  `json:"project_name"`
	Name                  string  `json:"name"`
	Status                string  `json:"status"`
	Length                float64 `json:"length"`
	Width                 float64 `json:"width"`
	Area                  float64 `json:"area"`
	Price                 float64 `json:"price"`
	EffectivePrice        float64 `json:"effective_price"`
	Address               *string `json:"address"`
	MeasurementUnit       *string `json:"measurement_unit"`
	RegistrationNumber    *string `json:"registration_number"`
	Note                  *string `json:"note"`
	North                 *string `json:"north"`
	South                 *string `json:"south"`
	East                  *string `json:"east"`
	West                  *string `json:"west"`
	ReservedBy            string  `json:"reserved_by,omitempty"`
	ReservedByUserID      uint    `json:"reserved_by_user_id,omitempty"`
	ContractCreatedBy     string  `json:"contract_created_by,omitempty"`
	ContractCreatedUserID uint    `json:"contract_created_user_id,omitempty"`
	ContractID            uint    `json:"contract_id,omitempty"`
}

// ToResponse converts Lot to LotResponse
func (l *Lot) ToResponse() LotResponse {
	resp := LotResponse{
		ID:                 l.ID,
		GUID:               l.GUID,
		ProjectID:          l.ProjectID,
		ProjectName:        l.Project.Name,
		Name:               l.Name,
		Status:             l.Status,
		Length:             l.Length,
		Width:              l.Width,
		Area:               l.Area(),
		Price:              l.Price,
		EffectivePrice:     l.EffectivePrice(),
		Address:            l.Address,
		MeasurementUnit:    l.MeasurementUnit,
		RegistrationNumber: l.RegistrationNumber,
		Note:               l.Note,
		North:              l.North,
		South:              l.South,
		East:               l.East,
		West:               l.West,
	}

	// Find active contract for reservation info
	if l.Status == LotStatusReserved || l.Status == LotStatusFinanced || l.Status == LotStatusFullyPaid {
		for _, c := range l.Contracts {
			// Check for active/relevant contract statuses
			if c.Status != "rejected" && c.Status != "cancelled" {
				if c.ApplicantUser.ID != 0 {
					resp.ReservedBy = c.ApplicantUser.FullName
					resp.ReservedByUserID = c.ApplicantUser.ID
				}
				if c.Creator != nil {
					resp.ContractCreatedBy = c.Creator.FullName
					resp.ContractCreatedUserID = c.Creator.ID
				}
				resp.ContractID = c.ID
				break // Assume the first non-rejected/cancelled contract is the relevant one
			}
		}
	}

	return resp
}
