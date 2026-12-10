package models

import (
	"fmt"
	"strings"
	"time"
)

// Payment represents a payment for a contract
type Payment struct {
	ID                     uint       `gorm:"primaryKey" json:"id"`
	ContractID             uint       `gorm:"not null;index" json:"contract_id"`
	Amount                 float64    `gorm:"type:decimal(15,2);not null" json:"amount"`
	PaidAmount             *float64   `gorm:"type:decimal(15,2);default:0" json:"paid_amount"`
	DueDate                time.Time  `gorm:"type:date;not null;index" json:"due_date"`
	PaymentDate            *time.Time `gorm:"type:date" json:"payment_date"`
	Status                 string     `gorm:"default:pending;not null;index" json:"status"`
	PaymentType            string     `gorm:"default:installment" json:"payment_type"`
	Description            *string    `json:"description"`
	InterestAmount         *float64   `gorm:"type:decimal(15,2)" json:"interest_amount"`
	ApprovedAt             *time.Time `gorm:"index" json:"approved_at"`
	ApprovedByUserID       *uint      `gorm:"index" json:"approved_by_user_id"`
	RejectionReason        *string    `gorm:"type:text" json:"rejection_reason,omitempty"`
	DocumentPath           *string    `json:"-"` // Receipt file path
	AuthorizationNumber    *string    `gorm:"column:authorization_number;size:64" json:"authorization_number,omitempty"`
	PayerAccountName       *string    `gorm:"column:payer_account_name;size:64" json:"payer_account_name,omitempty"`
	DeclaredAmount         *float64   `gorm:"type:decimal(15,2)" json:"declared_amount,omitempty"`
	PaymentMethod          *string    `gorm:"column:payment_method;size:30" json:"payment_method,omitempty"`
	CollectionNote         *string    `gorm:"column:collection_note;type:text" json:"collection_note,omitempty"`
	BankID                 *uint      `gorm:"column:bank_id;index" json:"bank_id,omitempty"`
	BankName               *string    `gorm:"column:bank_name;size:120" json:"bank_name,omitempty"`
	OverdueReminderSentAt  *time.Time `gorm:"column:overdue_reminder_sent_at" json:"-"`  // When overdue reminder email was last sent
	UpcomingReminderSentAt *time.Time `gorm:"column:upcoming_reminder_sent_at" json:"-"` // When "due tomorrow" reminder was sent
	CreatedAt              time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`

	// Associations
	Contract       Contract `gorm:"foreignKey:ContractID" json:"contract,omitempty"`
	ApprovedByUser User     `gorm:"foreignKey:ApprovedByUserID" json:"approved_by_user,omitempty"`
}

// TableName specifies the table name for Payment
func (Payment) TableName() string {
	return "payments"
}

// Payment status constants
const (
	PaymentStatusPending      = "pending"
	PaymentStatusSubmitted    = "submitted"
	PaymentStatusPaid         = "paid"
	PaymentStatusRejected     = "rejected"
	PaymentStatusReadjustment = "readjustment"
	PaymentStatusCancelled    = "cancelled"
)

// Payment type constants
const (
	PaymentTypeReservation      = "reservation"
	PaymentTypeDownPayment      = "down_payment"
	PaymentTypeInstallment      = "installment"
	PaymentTypeFull             = "full"
	PaymentTypeAdvance          = "advance"
	PaymentTypeCapitalRepayment = "capital_repayment"
)

// Payment method constants (sellers register collections by transfer only).
const (
	PaymentMethodTransfer = "transfer"
)

// MaySubmit returns true if payment can transition to submitted
func (p *Payment) MaySubmit() bool {
	return p.Status == PaymentStatusPending && p.DocumentPath != nil
}

// MayApprove returns true if payment can be approved
func (p *Payment) MayApprove() bool {
	return p.Status == PaymentStatusPending || p.Status == PaymentStatusSubmitted
}

// MayReject returns true if payment can be rejected
func (p *Payment) MayReject() bool {
	return p.Status == PaymentStatusSubmitted
}

// MayUndo returns true if payment approval can be undone
func (p *Payment) MayUndo() bool {
	return p.Status == PaymentStatusPaid
}

// IsCancelled returns true when the payment belongs to a cancelled schedule.
// Cancelled rows are preserved so the history stays intact, but collection
// queries (pending/submitted) no longer pick them up.
func (p *Payment) IsCancelled() bool {
	return p.Status == PaymentStatusCancelled
}

// EffectivePaidAmount returns the amount to record on approval: the amount the
// admin requested, then the amount the seller declared with the receipt, then
// the full expected total (amount + interest).
func (p *Payment) EffectivePaidAmount(requested float64) float64 {
	if requested > 0 {
		return requested
	}
	if p.DeclaredAmount != nil && *p.DeclaredAmount > 0 {
		return *p.DeclaredAmount
	}
	total := p.Amount
	if p.InterestAmount != nil {
		total += *p.InterestAmount
	}
	return total
}

// EffectivePaymentDate keeps the date the seller declared with the receipt and
// falls back to the approval time when none was provided.
func (p *Payment) EffectivePaymentDate(now time.Time) time.Time {
	if p.PaymentDate != nil {
		return *p.PaymentDate
	}
	return now
}

// IsOverdue returns true if the payment's calendar due date has passed, in the
// deployment's business calendar. A payment due today is not overdue today,
// even when the process runs in a zone where that day already started.
func (p *Payment) IsOverdue() bool {
	return p.Status == PaymentStatusPending && IsBeforeBusinessDay(p.DueDate, time.Now())
}

// OverdueDays returns the number of calendar days between the due date and
// today, in the deployment's business calendar.
func (p *Payment) OverdueDays() int {
	if !p.IsOverdue() {
		return 0
	}
	return BusinessDayDiff(p.DueDate, time.Now())
}

// CollectionLabel returns the short, human label used when the payment is the
// next amount a seller must collect. It intentionally avoids internal values
// such as "down_payment" or "full".
func (p *Payment) CollectionLabel() string {
	switch p.PaymentType {
	case PaymentTypeReservation:
		return "Reserva"
	case PaymentTypeDownPayment:
		return "Prima"
	case PaymentTypeFull:
		return "Total"
	case PaymentTypeAdvance, PaymentTypeCapitalRepayment:
		return "Abono a capital"
	case PaymentTypeInstallment:
		if p.Description != nil {
			description := strings.TrimSpace(*p.Description)
			fields := strings.Fields(description)
			if len(fields) >= 2 && strings.EqualFold(fields[0], "Cuota") {
				return "Cuota " + fields[1]
			}
			if description != "" {
				return description
			}
		}
		return "Cuota"
	default:
		if p.Description != nil && strings.TrimSpace(*p.Description) != "" {
			return strings.TrimSpace(*p.Description)
		}
		return "Cuota"
	}
}

// PaymentResponse is the JSON response format for payments
type PaymentResponse struct {
	ID              uint       `json:"id"`
	ContractID      uint       `json:"contract_id"`
	DueDate         string     `json:"due_date"`
	Amount          float64    `json:"amount"`
	Status          string     `json:"status"`
	PaymentType     string     `json:"payment_type"`
	PaidAmount      float64    `json:"paid_amount"`
	InterestAmount  float64    `json:"interest_amount"`
	OverdueDays     int        `json:"overdue_days"`
	Description     *string    `json:"description"`
	PaymentDate     *string    `json:"payment_date"`
	PaidAt          *string    `json:"paid_at"`
	ApprovedAt      *time.Time `json:"approved_at"`
	Approver        string     `json:"approver,omitempty"`
	HasReceipt      bool       `json:"has_receipt"`
	ReceiptURL      *string    `json:"receipt_url,omitempty"`
	IsPDF           bool       `json:"is_pdf"`
	IsOverpayment   bool       `json:"is_overpayment"` // true when paid_amount > amount
	RejectionReason *string    `json:"rejection_reason,omitempty"`

	AuthorizationNumber *string  `json:"authorization_number,omitempty"`
	PayerAccountName    *string  `json:"payer_account_name,omitempty"`
	DeclaredAmount      *float64 `json:"declared_amount,omitempty"`
	PaymentMethod       *string  `json:"payment_method,omitempty"`
	CollectionNote      *string  `json:"collection_note,omitempty"`
	BankID              *uint    `json:"bank_id"`
	BankName            *string  `json:"bank_name"`

	// Contract details
	ContractStatus    string  `json:"contract_status,omitempty"`
	ContractGUID      string  `json:"contract_guid,omitempty"`
	ApplicantName     string  `json:"applicant_name,omitempty"`
	ApplicantPhone    string  `json:"applicant_phone,omitempty"`
	ApplicantIdentity string  `json:"applicant_identity,omitempty"`
	ProjectName       string  `json:"project_name,omitempty"`
	ProjectAddress    string  `json:"project_address,omitempty"`
	LotName           string  `json:"lot_name,omitempty"`
	LotAddress        *string `json:"lot_address,omitempty"`
	LotDimensions     string  `json:"lot_dimensions,omitempty"`
}

// NextPaymentResponse is the payment a seller must collect next. It flattens
// the regular payment payload and adds a human label ("Reserva", "Prima",
// "Cuota 1", "Total", "Abono a capital").
type NextPaymentResponse struct {
	PaymentResponse
	Label string `json:"label"`
}

// ToNextPaymentResponse converts a payment into the "next collection" payload.
func (p *Payment) ToNextPaymentResponse() NextPaymentResponse {
	return NextPaymentResponse{
		PaymentResponse: p.ToResponse(),
		Label:           p.CollectionLabel(),
	}
}

// ToResponse converts Payment to PaymentResponse
func (p *Payment) ToResponse() PaymentResponse {
	resp := PaymentResponse{
		ID:                  p.ID,
		ContractID:          p.ContractID,
		DueDate:             p.DueDate.Format(DateOnlyLayout),
		Amount:              p.Amount,
		Status:              p.Status,
		PaymentType:         p.PaymentType,
		OverdueDays:         p.OverdueDays(),
		Description:         p.Description,
		PaymentDate:         DateOnlyPtr(p.PaymentDate),
		PaidAt:              DateOnlyPtr(p.PaymentDate),
		ApprovedAt:          p.ApprovedAt,
		HasReceipt:          p.DocumentPath != nil && *p.DocumentPath != "",
		IsPDF:               p.DocumentPath != nil && strings.HasSuffix(strings.ToLower(*p.DocumentPath), ".pdf"),
		AuthorizationNumber: p.AuthorizationNumber,
		PayerAccountName:    p.PayerAccountName,
		DeclaredAmount:      p.DeclaredAmount,
		PaymentMethod:       p.PaymentMethod,
		CollectionNote:      p.CollectionNote,
		BankID:              p.BankID,
		BankName:            p.BankName,
	}

	if p.DocumentPath != nil && *p.DocumentPath != "" {
		// Receipts are stored under {StoragePath}/receipts and served from
		// /receipts, so the "receipts/" prefix of the stored path is dropped.
		relativePath := strings.TrimPrefix(strings.ReplaceAll(*p.DocumentPath, "\\", "/"), "/")
		relativePath = strings.TrimPrefix(relativePath, "receipts/")
		url := "/receipts/" + relativePath
		resp.ReceiptURL = &url
	}

	if p.ApprovedByUser.ID != 0 {
		resp.Approver = p.ApprovedByUser.FullName
	}

	if p.PaidAmount != nil {
		resp.PaidAmount = *p.PaidAmount
		resp.IsOverpayment = *p.PaidAmount > p.Amount
	}
	if p.InterestAmount != nil {
		resp.InterestAmount = *p.InterestAmount
	}
	if p.RejectionReason != nil {
		resp.RejectionReason = p.RejectionReason
	}

	// Add contract details if available
	if p.Contract.ID != 0 {
		resp.ContractStatus = p.Contract.Status
		resp.ContractGUID = p.Contract.GUID

		// Add applicant user details
		if p.Contract.ApplicantUser.ID != 0 {
			resp.ApplicantName = p.Contract.ApplicantUser.FullName
			resp.ApplicantPhone = p.Contract.ApplicantUser.Phone
			resp.ApplicantIdentity = maskIdentity(p.Contract.ApplicantUser.Identity)
		}

		// Add lot details
		if p.Contract.Lot.ID != 0 {
			resp.LotName = p.Contract.Lot.Name
			resp.LotAddress = p.Contract.Lot.Address

			// Format dimensions as "width x length" (stored in meters)
			if p.Contract.Lot.Width > 0 && p.Contract.Lot.Length > 0 {
				resp.LotDimensions = fmt.Sprintf("%.2f m x %.2f m", p.Contract.Lot.Width, p.Contract.Lot.Length)
			}

			// Add project details
			if p.Contract.Lot.Project.ID != 0 {
				resp.ProjectName = p.Contract.Lot.Project.Name
				resp.ProjectAddress = p.Contract.Lot.Project.Address
			}
		}
	}

	return resp
}
