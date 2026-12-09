package models

import (
	"strings"
	"sync/atomic"
	"time"
)

// DefaultReservationHoldHours is the fallback lot-hold duration.
const DefaultReservationHoldHours = 48

// DefaultGeneralSettingsValues are the fallbacks for every policy field. They
// match the defaults the admin portal already sends, so a deployment that
// upgrades without touching the form keeps its behaviour.
const (
	DefaultReservationMinAmount = 5000
	DefaultReservationDueDays   = 7
	// Document requirements. The portal asks for the DNI and the RTN of the
	// applicant when the deployment enables them.
	DefaultRequireIdentityDocument           = true
	DefaultRequireTaxDocument                = true
	DefaultDownPaymentDueDays                = 14
	DefaultDownPaymentDueDaysWithReservation = 21
	// BankPaymentDueMonths is the provisional window, in months, for a bank
	// contract's balance payment when the bank has not confirmed a date.
	DefaultBankPaymentDueMonths = 4
	// CashPaymentDueMonths is the admin-configured window, in months, for a
	// cash contract's balance payment: the schedule dates it at today + months.
	DefaultCashPaymentDueMonths      = 6
	DefaultUpcomingReminderDays      = 1
	DefaultEmailNotificationsEnabled = true
	DefaultOverdueRemindersEnabled   = true
	DefaultCurrency                  = "HNL"
	DefaultLocale                    = "es"
	DefaultTimezone                  = "America/Tegucigalpa"
	// Financing limits. A reservation is an advance on the down payment, so its
	// minimum is a share of the prima; the prima itself is bounded as a share of
	// the lot price.
	DefaultDownPaymentMinPercent = 10
	// DefaultDownPaymentDefaultPercent seeds the reservation form: direct
	// financing starts at half the lot price and is negotiable inside the range.
	DefaultDownPaymentDefaultPercent = 50
	DefaultDownPaymentMaxPercent     = 80
	DefaultPaymentTermMin            = 3
	DefaultPaymentTermMax            = 24
	DefaultReservationMinPercent     = 50
	// Financing policy. The reservation target only seeds the client input; the
	// API exposes it but keeps validating the percent-of-prima rule. The direct
	// markup is the deployment default a new project snapshots.
	DefaultReservationTargetAmount      = 100000
	DefaultDirectFinancingMarkupPercent = 10
)

// MaxSettingsPercent is the upper bound of every percent-valued policy field.
const MaxSettingsPercent = 100

// GeneralSettings is the singleton row with deployment-wide customer settings.
type GeneralSettings struct {
	ID                                uint       `gorm:"primaryKey" json:"id"`
	SupportWhatsApp                   string     `gorm:"column:support_whatsapp;size:32" json:"support_whatsapp"`
	SupportEmail                      string     `gorm:"column:support_email;size:160" json:"support_email"`
	ReservationHoldHours              int        `gorm:"column:reservation_hold_hours;not null;default:48" json:"reservation_hold_hours"`
	ReservationMinAmount              float64    `gorm:"column:reservation_min_amount;type:numeric(12,2);not null;default:5000" json:"reservation_min_amount"`
	ReservationTargetAmount           float64    `gorm:"column:reservation_target_amount;type:numeric(12,2);not null;default:100000" json:"reservation_target_amount"`
	DirectFinancingMarkupPercent      float64    `gorm:"column:direct_financing_markup_percent;type:numeric(5,2);not null;default:10" json:"direct_financing_markup_percent"`
	DownPaymentMinPercent             float64    `gorm:"column:down_payment_min_percent;type:numeric(5,2);not null;default:10" json:"down_payment_min_percent"`
	DownPaymentDefaultPercent         float64    `gorm:"column:down_payment_default_percent;type:numeric(5,2);not null;default:50" json:"down_payment_default_percent"`
	DownPaymentMaxPercent             float64    `gorm:"column:down_payment_max_percent;type:numeric(5,2);not null;default:80" json:"down_payment_max_percent"`
	PaymentTermMin                    int        `gorm:"column:payment_term_min;not null;default:3" json:"payment_term_min"`
	PaymentTermMax                    int        `gorm:"column:payment_term_max;not null;default:24" json:"payment_term_max"`
	ReservationMinPercent             float64    `gorm:"column:reservation_min_percent;type:numeric(5,2);not null;default:50" json:"reservation_min_percent"`
	ReservationDueDays                int        `gorm:"column:reservation_due_days;not null;default:7" json:"reservation_due_days"`
	DownPaymentDueDays                int        `gorm:"column:down_payment_due_days;not null;default:14" json:"down_payment_due_days"`
	DownPaymentDueDaysWithReservation int        `gorm:"column:down_payment_due_days_with_reservation;not null;default:21" json:"down_payment_due_days_with_reservation"`
	BankPaymentDueMonths              int        `gorm:"column:bank_payment_due_months;not null;default:4" json:"bank_payment_due_months"`
	CashPaymentDueMonths              int        `gorm:"column:cash_payment_due_months;not null;default:6" json:"cash_payment_due_months"`
	EmailNotificationsEnabled         bool       `gorm:"column:email_notifications_enabled;not null;default:true" json:"email_notifications_enabled"`
	OverdueRemindersEnabled           bool       `gorm:"column:overdue_reminders_enabled;not null;default:true" json:"overdue_reminders_enabled"`
	UpcomingReminderDays              int        `gorm:"column:upcoming_reminder_days;not null;default:1" json:"upcoming_reminder_days"`
	RequireIdentityDocument           bool       `gorm:"column:require_identity_document;not null;default:true" json:"require_identity_document"`
	RequireTaxDocument                bool       `gorm:"column:require_tax_document;not null;default:true" json:"require_tax_document"`
	DefaultCurrency                   string     `gorm:"column:default_currency;size:3;not null;default:'HNL'" json:"default_currency"`
	DefaultLocale                     string     `gorm:"column:default_locale;size:8;not null;default:'es'" json:"default_locale"`
	Timezone                          string     `gorm:"column:timezone;size:64;not null;default:'America/Tegucigalpa'" json:"timezone"`
	LegalName                         string     `gorm:"column:legal_name;size:160;not null;default:''" json:"legal_name"`
	LegalTaxID                        string     `gorm:"column:legal_tax_id;size:60;not null;default:''" json:"legal_tax_id"`
	LegalAddress                      *string    `gorm:"column:legal_address" json:"legal_address"`
	Website                           string     `gorm:"column:website;size:200;not null;default:''" json:"website"`
	TermsEffectiveDate                *time.Time `gorm:"column:terms_effective_date;type:date" json:"terms_effective_date"`
	TermsContentES                    *string    `gorm:"column:terms_content_es" json:"terms_content_es"`
	TermsContentEN                    *string    `gorm:"column:terms_content_en" json:"terms_content_en"`
	CreatedAt                         time.Time  `json:"created_at"`
	UpdatedAt                         time.Time  `json:"updated_at"`
}

// GeneralSettingsPatch carries only the settings fields an update actually
// sent. A nil pointer means "not sent, keep the stored value"; a non-nil
// pointer carries the new value, including an empty string that clears it.
type GeneralSettingsPatch struct {
	SupportWhatsApp                   *string    `json:"support_whatsapp"`
	SupportEmail                      *string    `json:"support_email"`
	ReservationHoldHours              *int       `json:"reservation_hold_hours"`
	ReservationMinAmount              *float64   `json:"reservation_min_amount"`
	ReservationTargetAmount           *float64   `json:"reservation_target_amount"`
	DirectFinancingMarkupPercent      *float64   `json:"direct_financing_markup_percent"`
	DownPaymentMinPercent             *float64   `json:"down_payment_min_percent"`
	DownPaymentDefaultPercent         *float64   `json:"down_payment_default_percent"`
	DownPaymentMaxPercent             *float64   `json:"down_payment_max_percent"`
	PaymentTermMin                    *int       `json:"payment_term_min"`
	PaymentTermMax                    *int       `json:"payment_term_max"`
	ReservationMinPercent             *float64   `json:"reservation_min_percent"`
	ReservationDueDays                *int       `json:"reservation_due_days"`
	DownPaymentDueDays                *int       `json:"down_payment_due_days"`
	DownPaymentDueDaysWithReservation *int       `json:"down_payment_due_days_with_reservation"`
	BankPaymentDueMonths              *int       `json:"bank_payment_due_months"`
	CashPaymentDueMonths              *int       `json:"cash_payment_due_months"`
	EmailNotificationsEnabled         *bool      `json:"email_notifications_enabled"`
	OverdueRemindersEnabled           *bool      `json:"overdue_reminders_enabled"`
	UpcomingReminderDays              *int       `json:"upcoming_reminder_days"`
	RequireIdentityDocument           *bool      `json:"require_identity_document"`
	RequireTaxDocument                *bool      `json:"require_tax_document"`
	DefaultCurrency                   *string    `json:"default_currency"`
	DefaultLocale                     *string    `json:"default_locale"`
	Timezone                          *string    `json:"timezone"`
	LegalName                         *string    `json:"legal_name"`
	LegalTaxID                        *string    `json:"legal_tax_id"`
	LegalAddress                      *string    `json:"legal_address"`
	Website                           *string    `json:"website"`
	TermsEffectiveDate                *time.Time `json:"terms_effective_date"`
	TermsContentES                    *string    `json:"terms_content_es"`
	TermsContentEN                    *string    `json:"terms_content_en"`
}

// Apply overlays the patch on top of `settings` in place. Only the fields the
// caller sent are written, so the untouched fields keep their stored value.
func (p *GeneralSettingsPatch) Apply(settings *GeneralSettings) {
	if p.SupportWhatsApp != nil {
		settings.SupportWhatsApp = *p.SupportWhatsApp
	}
	if p.SupportEmail != nil {
		settings.SupportEmail = *p.SupportEmail
	}
	if p.ReservationHoldHours != nil {
		settings.ReservationHoldHours = *p.ReservationHoldHours
	}
	if p.ReservationMinAmount != nil {
		settings.ReservationMinAmount = *p.ReservationMinAmount
	}
	if p.ReservationTargetAmount != nil {
		settings.ReservationTargetAmount = *p.ReservationTargetAmount
	}
	if p.DirectFinancingMarkupPercent != nil {
		settings.DirectFinancingMarkupPercent = *p.DirectFinancingMarkupPercent
	}
	if p.DownPaymentMinPercent != nil {
		settings.DownPaymentMinPercent = *p.DownPaymentMinPercent
	}
	if p.DownPaymentDefaultPercent != nil {
		settings.DownPaymentDefaultPercent = *p.DownPaymentDefaultPercent
	}
	if p.DownPaymentMaxPercent != nil {
		settings.DownPaymentMaxPercent = *p.DownPaymentMaxPercent
	}
	if p.PaymentTermMin != nil {
		settings.PaymentTermMin = *p.PaymentTermMin
	}
	if p.PaymentTermMax != nil {
		settings.PaymentTermMax = *p.PaymentTermMax
	}
	if p.ReservationMinPercent != nil {
		settings.ReservationMinPercent = *p.ReservationMinPercent
	}
	if p.ReservationDueDays != nil {
		settings.ReservationDueDays = *p.ReservationDueDays
	}
	if p.DownPaymentDueDays != nil {
		settings.DownPaymentDueDays = *p.DownPaymentDueDays
	}
	if p.DownPaymentDueDaysWithReservation != nil {
		settings.DownPaymentDueDaysWithReservation = *p.DownPaymentDueDaysWithReservation
	}
	if p.BankPaymentDueMonths != nil {
		settings.BankPaymentDueMonths = *p.BankPaymentDueMonths
	}
	if p.CashPaymentDueMonths != nil {
		settings.CashPaymentDueMonths = *p.CashPaymentDueMonths
	}
	if p.EmailNotificationsEnabled != nil {
		settings.EmailNotificationsEnabled = *p.EmailNotificationsEnabled
	}
	if p.OverdueRemindersEnabled != nil {
		settings.OverdueRemindersEnabled = *p.OverdueRemindersEnabled
	}
	if p.UpcomingReminderDays != nil {
		settings.UpcomingReminderDays = *p.UpcomingReminderDays
	}
	if p.RequireIdentityDocument != nil {
		settings.RequireIdentityDocument = *p.RequireIdentityDocument
	}
	if p.RequireTaxDocument != nil {
		settings.RequireTaxDocument = *p.RequireTaxDocument
	}
	if p.DefaultCurrency != nil {
		settings.DefaultCurrency = *p.DefaultCurrency
	}
	if p.DefaultLocale != nil {
		settings.DefaultLocale = *p.DefaultLocale
	}
	if p.Timezone != nil {
		settings.Timezone = *p.Timezone
	}
	if p.LegalName != nil {
		settings.LegalName = *p.LegalName
	}
	if p.LegalTaxID != nil {
		settings.LegalTaxID = *p.LegalTaxID
	}
	if p.LegalAddress != nil {
		trimmed := strings.TrimSpace(*p.LegalAddress)
		if trimmed == "" {
			settings.LegalAddress = nil
		} else {
			settings.LegalAddress = &trimmed
		}
	}
	if p.Website != nil {
		settings.Website = *p.Website
	}
	if p.TermsEffectiveDate != nil {
		settings.TermsEffectiveDate = p.TermsEffectiveDate
	}
	if p.TermsContentES != nil {
		trimmed := strings.TrimSpace(*p.TermsContentES)
		if trimmed == "" {
			settings.TermsContentES = nil
		} else {
			settings.TermsContentES = &trimmed
		}
	}
	if p.TermsContentEN != nil {
		trimmed := strings.TrimSpace(*p.TermsContentEN)
		if trimmed == "" {
			settings.TermsContentEN = nil
		} else {
			settings.TermsContentEN = &trimmed
		}
	}
}

// TermsDateLayout is the ISO date format exposed by the settings API.
const TermsDateLayout = "2006-01-02"

// TableName specifies the table name for GeneralSettings.
func (GeneralSettings) TableName() string {
	return "general_settings"
}

// DefaultGeneralSettings returns the settings used when no row exists yet.
func DefaultGeneralSettings() *GeneralSettings {
	return &GeneralSettings{
		ID:                                1,
		ReservationHoldHours:              DefaultReservationHoldHours,
		ReservationMinAmount:              DefaultReservationMinAmount,
		ReservationTargetAmount:           DefaultReservationTargetAmount,
		DirectFinancingMarkupPercent:      DefaultDirectFinancingMarkupPercent,
		DownPaymentMinPercent:             DefaultDownPaymentMinPercent,
		DownPaymentDefaultPercent:         DefaultDownPaymentDefaultPercent,
		DownPaymentMaxPercent:             DefaultDownPaymentMaxPercent,
		PaymentTermMin:                    DefaultPaymentTermMin,
		PaymentTermMax:                    DefaultPaymentTermMax,
		ReservationMinPercent:             DefaultReservationMinPercent,
		ReservationDueDays:                DefaultReservationDueDays,
		DownPaymentDueDays:                DefaultDownPaymentDueDays,
		DownPaymentDueDaysWithReservation: DefaultDownPaymentDueDaysWithReservation,
		BankPaymentDueMonths:              DefaultBankPaymentDueMonths,
		CashPaymentDueMonths:              DefaultCashPaymentDueMonths,
		EmailNotificationsEnabled:         DefaultEmailNotificationsEnabled,
		OverdueRemindersEnabled:           DefaultOverdueRemindersEnabled,
		UpcomingReminderDays:              DefaultUpcomingReminderDays,
		RequireIdentityDocument:           DefaultRequireIdentityDocument,
		RequireTaxDocument:                DefaultRequireTaxDocument,
		DefaultCurrency:                   DefaultCurrency,
		DefaultLocale:                     DefaultLocale,
		Timezone:                          DefaultTimezone,
	}
}

// GeneralSettingsResponse is the public/admin JSON representation.
type GeneralSettingsResponse struct {
	SupportWhatsApp string `json:"support_whatsapp"`
	SupportEmail    string `json:"support_email"`
	// SupportsPartialUpdates is always true from the release that ships the
	// merge. A client keys its save strategy off this flag: when it is absent
	// the endpoint replaces the row and a partial write would erase the other
	// fields.
	SupportsPartialUpdates            bool    `json:"supports_partial_updates"`
	ReservationHoldHours              int     `json:"reservation_hold_hours"`
	ReservationMinAmount              float64 `json:"reservation_min_amount"`
	ReservationTargetAmount           float64 `json:"reservation_target_amount"`
	DirectFinancingMarkupPercent      float64 `json:"direct_financing_markup_percent"`
	ReservationDueDays                int     `json:"reservation_due_days"`
	DownPaymentDueDays                int     `json:"down_payment_due_days"`
	DownPaymentDueDaysWithReservation int     `json:"down_payment_due_days_with_reservation"`
	BankPaymentDueMonths              int     `json:"bank_payment_due_months"`
	CashPaymentDueMonths              int     `json:"cash_payment_due_months"`
	DownPaymentMinPercent             float64 `json:"down_payment_min_percent"`
	DownPaymentDefaultPercent         float64 `json:"down_payment_default_percent"`
	DownPaymentMaxPercent             float64 `json:"down_payment_max_percent"`
	PaymentTermMin                    int     `json:"payment_term_min"`
	PaymentTermMax                    int     `json:"payment_term_max"`
	ReservationMinPercent             float64 `json:"reservation_min_percent"`
	EmailNotificationsEnabled         bool    `json:"email_notifications_enabled"`
	OverdueRemindersEnabled           bool    `json:"overdue_reminders_enabled"`
	UpcomingReminderDays              int     `json:"upcoming_reminder_days"`
	RequireIdentityDocument           bool    `json:"require_identity_document"`
	RequireTaxDocument                bool    `json:"require_tax_document"`
	DefaultCurrency                   string  `json:"default_currency"`
	DefaultLocale                     string  `json:"default_locale"`
	Timezone                          string  `json:"timezone"`
	LegalName                         string  `json:"legal_name"`
	LegalTaxID                        string  `json:"legal_tax_id"`
	LegalAddress                      string  `json:"legal_address"`
	Website                           string  `json:"website"`
	TermsEffectiveDate                string  `json:"terms_effective_date"`
	TermsContentES                    string  `json:"terms_content_es"`
	TermsContentEN                    string  `json:"terms_content_en"`
}

// ToResponse converts GeneralSettings to its response shape.
func (s *GeneralSettings) ToResponse() GeneralSettingsResponse {
	hours := s.ReservationHoldHours
	if hours <= 0 {
		hours = DefaultReservationHoldHours
	}
	termsDate := ""
	if s.TermsEffectiveDate != nil && !s.TermsEffectiveDate.IsZero() {
		termsDate = s.TermsEffectiveDate.Format(TermsDateLayout)
	}
	return GeneralSettingsResponse{
		SupportWhatsApp:                   s.SupportWhatsApp,
		SupportEmail:                      s.SupportEmail,
		SupportsPartialUpdates:            true,
		ReservationHoldHours:              hours,
		ReservationMinAmount:              nonNegative(s.ReservationMinAmount, DefaultReservationMinAmount),
		ReservationTargetAmount:           nonNegative(s.ReservationTargetAmount, DefaultReservationTargetAmount),
		DirectFinancingMarkupPercent:      percentInRangeOrDefault(s.DirectFinancingMarkupPercent, DefaultDirectFinancingMarkupPercent),
		ReservationDueDays:                positive(s.ReservationDueDays, DefaultReservationDueDays),
		DownPaymentDueDays:                positive(s.DownPaymentDueDays, DefaultDownPaymentDueDays),
		DownPaymentDueDaysWithReservation: positive(s.DownPaymentDueDaysWithReservation, DefaultDownPaymentDueDaysWithReservation),
		BankPaymentDueMonths:              positive(s.BankPaymentDueMonths, DefaultBankPaymentDueMonths),
		CashPaymentDueMonths:              positive(s.CashPaymentDueMonths, DefaultCashPaymentDueMonths),
		DownPaymentMinPercent:             percentOrDefault(s.DownPaymentMinPercent, DefaultDownPaymentMinPercent),
		DownPaymentDefaultPercent:         primaDefaultPercent(s.DownPaymentDefaultPercent, percentOrDefault(s.DownPaymentMinPercent, DefaultDownPaymentMinPercent), percentOrDefault(s.DownPaymentMaxPercent, DefaultDownPaymentMaxPercent)),
		DownPaymentMaxPercent:             percentOrDefault(s.DownPaymentMaxPercent, DefaultDownPaymentMaxPercent),
		PaymentTermMin:                    positive(s.PaymentTermMin, DefaultPaymentTermMin),
		PaymentTermMax:                    positive(s.PaymentTermMax, DefaultPaymentTermMax),
		ReservationMinPercent:             percentOrDefault(s.ReservationMinPercent, DefaultReservationMinPercent),
		EmailNotificationsEnabled:         s.EmailNotificationsEnabled,
		OverdueRemindersEnabled:           s.OverdueRemindersEnabled,
		UpcomingReminderDays:              nonNegative(s.UpcomingReminderDays, DefaultUpcomingReminderDays),
		RequireIdentityDocument:           s.RequireIdentityDocument,
		RequireTaxDocument:                s.RequireTaxDocument,
		DefaultCurrency:                   firstNonEmpty(s.DefaultCurrency, DefaultCurrency),
		DefaultLocale:                     firstNonEmpty(s.DefaultLocale, DefaultLocale),
		Timezone:                          firstNonEmpty(s.Timezone, DefaultTimezone),
		LegalName:                         s.LegalName,
		LegalTaxID:                        s.LegalTaxID,
		LegalAddress:                      derefString(s.LegalAddress),
		Website:                           s.Website,
		TermsEffectiveDate:                termsDate,
		TermsContentES:                    derefString(s.TermsContentES),
		TermsContentEN:                    derefString(s.TermsContentEN),
	}
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func nonNegative[T int | float64](value, fallback T) T {
	if value < 0 {
		return fallback
	}
	return value
}

func positive(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func percentOrDefault(value, fallback float64) float64 {
	if value <= 0 || value > MaxSettingsPercent {
		return fallback
	}
	return value
}

// percentInRangeOrDefault keeps a percentage that may legitimately be zero
// (such as the direct markup) and only falls back when it leaves the 0–100
// range.
func percentInRangeOrDefault(value, fallback float64) float64 {
	if value < 0 || value > MaxSettingsPercent {
		return fallback
	}
	return value
}

// primaDefaultPercent resolves the stored default prima into the configured
// window. A row predating the column falls back to 50 clamped into the range,
// so an older payload can never seed a prima outside the admin's bounds.
func primaDefaultPercent(value, min, max float64) float64 {
	resolved := percentOrDefault(value, DefaultDownPaymentDefaultPercent)
	if min > 0 && resolved < min {
		resolved = min
	}
	if max > 0 && resolved > max {
		resolved = max
	}
	return resolved
}

// ToPolicy converts the settings row into the process-wide policy snapshot.
func (s *GeneralSettings) ToPolicy() SettingsPolicy {
	return SettingsPolicy{
		HoldHours:                         ReservationHoldHoursValue(s.ReservationHoldHours),
		MinAmount:                         nonNegative(s.ReservationMinAmount, DefaultReservationMinAmount),
		ReservationTargetAmount:           nonNegative(s.ReservationTargetAmount, DefaultReservationTargetAmount),
		DirectFinancingMarkupPercent:      percentInRangeOrDefault(s.DirectFinancingMarkupPercent, DefaultDirectFinancingMarkupPercent),
		ReservationDueDays:                positive(s.ReservationDueDays, DefaultReservationDueDays),
		DownPaymentDueDays:                positive(s.DownPaymentDueDays, DefaultDownPaymentDueDays),
		DownPaymentDueDaysWithReservation: positive(s.DownPaymentDueDaysWithReservation, DefaultDownPaymentDueDaysWithReservation),
		BankPaymentDueMonths:              positive(s.BankPaymentDueMonths, DefaultBankPaymentDueMonths),
		CashPaymentDueMonths:              positive(s.CashPaymentDueMonths, DefaultCashPaymentDueMonths),
		DownPaymentMinPercent:             percentOrDefault(s.DownPaymentMinPercent, DefaultDownPaymentMinPercent),
		DownPaymentDefaultPercent:         primaDefaultPercent(s.DownPaymentDefaultPercent, percentOrDefault(s.DownPaymentMinPercent, DefaultDownPaymentMinPercent), percentOrDefault(s.DownPaymentMaxPercent, DefaultDownPaymentMaxPercent)),
		DownPaymentMaxPercent:             percentOrDefault(s.DownPaymentMaxPercent, DefaultDownPaymentMaxPercent),
		PaymentTermMin:                    positive(s.PaymentTermMin, DefaultPaymentTermMin),
		PaymentTermMax:                    positive(s.PaymentTermMax, DefaultPaymentTermMax),
		ReservationMinPercent:             percentOrDefault(s.ReservationMinPercent, DefaultReservationMinPercent),
		EmailNotificationsEnabled:         s.EmailNotificationsEnabled,
		OverdueRemindersEnabled:           s.OverdueRemindersEnabled,
		UpcomingReminderDays:              nonNegative(s.UpcomingReminderDays, DefaultUpcomingReminderDays),
		RequireIdentityDocument:           s.RequireIdentityDocument,
		RequireTaxDocument:                s.RequireTaxDocument,
		DefaultCurrency:                   firstNonEmpty(s.DefaultCurrency, DefaultCurrency),
		DefaultLocale:                     firstNonEmpty(s.DefaultLocale, DefaultLocale),
		Timezone:                          firstNonEmpty(s.Timezone, DefaultTimezone),
	}
}

// ReservationHoldHoursValue resolves a stored hold duration against the
// default, so a row created before the setting existed still works.
func ReservationHoldHoursValue(stored int) int {
	if stored <= 0 {
		return DefaultReservationHoldHours
	}
	return stored
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// SettingsPolicy is the process-wide snapshot of the deployment-wide policy.
// Response mappers and services that do not take the settings service as a
// dependency read it. The singleton settings service keeps it in sync on read
// and update.
type SettingsPolicy struct {
	HoldHours                         int
	MinAmount                         float64
	ReservationTargetAmount           float64
	DirectFinancingMarkupPercent      float64
	ReservationDueDays                int
	DownPaymentDueDays                int
	DownPaymentDueDaysWithReservation int
	BankPaymentDueMonths              int
	CashPaymentDueMonths              int
	DownPaymentMinPercent             float64
	DownPaymentDefaultPercent         float64
	DownPaymentMaxPercent             float64
	PaymentTermMin                    int
	PaymentTermMax                    int
	ReservationMinPercent             float64
	EmailNotificationsEnabled         bool
	OverdueRemindersEnabled           bool
	UpcomingReminderDays              int
	RequireIdentityDocument           bool
	RequireTaxDocument                bool
	DefaultCurrency                   string
	DefaultLocale                     string
	Timezone                          string
}

var settingsPolicy atomic.Value // stores SettingsPolicy

func init() {
	settingsPolicy.Store(defaultSettingsPolicy())
	deploymentLocation.Store(time.UTC)
	refreshDeploymentLocation(defaultSettingsPolicy().Timezone)
}

// deploymentLocation caches the time zone the deployment runs its business
// calendar in. `SetSettingsPolicy` refreshes it, so a settings change takes
// effect without a restart.
var deploymentLocation atomic.Value // *time.Location

func refreshDeploymentLocation(name string) {
	loc := time.UTC
	if name != "" {
		if parsed, err := time.LoadLocation(name); err == nil {
			loc = parsed
		}
	}
	deploymentLocation.Store(loc)
}

// DeploymentLocation returns the time zone the deployment runs its business
// calendar in. Calendar dates the API stores and exposes (due dates, payment
// dates, report ranges) belong to this zone, not to the process zone: the
// process may run in UTC while the business runs in Honduras.
func DeploymentLocation() *time.Location {
	if loc, ok := deploymentLocation.Load().(*time.Location); ok && loc != nil {
		return loc
	}
	return time.UTC
}

// BusinessNow returns "now" expressed in the deployment's business calendar.
func BusinessNow() time.Time {
	return time.Now().In(DeploymentLocation())
}

// DateOnlyLayout is the ISO date the API exposes for calendar-date columns.
const DateOnlyLayout = "2006-01-02"

// DateOnlyPtr renders an optional stored calendar date as an ISO date string.
// A `date` column carries no time of day, so the stored calendar date is
// exposed verbatim instead of as a midnight instant a browser would shift to
// the previous day.
func DateOnlyPtr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.Format(DateOnlyLayout)
	return &formatted
}

// FormatInDeployment renders an instant in the deployment's time zone using
// the given layout. Stored timestamps carry an instant, not a wall clock, so
// content shown to users (emails, reports) must localize them first: the
// process may run in UTC while the business runs in Honduras.
func FormatInDeployment(t time.Time, layout string) string {
	return t.In(DeploymentLocation()).Format(layout)
}

// StartOfBusinessDay returns midnight of the business-calendar date of a true
// instant (e.g. time.Now() or BusinessNow()).
func StartOfBusinessDay(t time.Time) time.Time {
	loc := DeploymentLocation()
	localized := t.In(loc)
	return time.Date(localized.Year(), localized.Month(), localized.Day(),
		0, 0, 0, 0, loc)
}

// StartOfStoredBusinessDay returns midnight of the calendar date a `date`
// column stores. pgx labels those values as UTC midnight, so the stored
// calendar date lives in the UTC fields and must not be re-expressed in the
// process zone.
func StartOfStoredBusinessDay(t time.Time) time.Time {
	loc := DeploymentLocation()
	stored := t.UTC()
	return time.Date(stored.Year(), stored.Month(), stored.Day(), 0, 0, 0, 0, loc)
}

// IsBeforeBusinessDay reports whether the calendar date stored in `due` is
// strictly before the business-calendar date of `now`. A payment due today is
// not overdue today, no matter which zone the process runs in.
func IsBeforeBusinessDay(due, now time.Time) bool {
	return StartOfStoredBusinessDay(due).Before(StartOfBusinessDay(now))
}

// BusinessDayDiff returns the whole business-calendar days between the stored
// calendar date `due` and the instant `now`.
func BusinessDayDiff(due, now time.Time) int {
	hours := StartOfBusinessDay(now).Sub(StartOfStoredBusinessDay(due)).Hours()
	if hours < 0 {
		return 0
	}
	return int(hours / 24)
}

func defaultSettingsPolicy() SettingsPolicy {
	return SettingsPolicy{
		HoldHours:                         DefaultReservationHoldHours,
		MinAmount:                         DefaultReservationMinAmount,
		ReservationTargetAmount:           DefaultReservationTargetAmount,
		DirectFinancingMarkupPercent:      DefaultDirectFinancingMarkupPercent,
		BankPaymentDueMonths:              DefaultBankPaymentDueMonths,
		CashPaymentDueMonths:              DefaultCashPaymentDueMonths,
		ReservationDueDays:                DefaultReservationDueDays,
		DownPaymentDueDays:                DefaultDownPaymentDueDays,
		DownPaymentDueDaysWithReservation: DefaultDownPaymentDueDaysWithReservation,
		DownPaymentMinPercent:             DefaultDownPaymentMinPercent,
		DownPaymentDefaultPercent:         DefaultDownPaymentDefaultPercent,
		DownPaymentMaxPercent:             DefaultDownPaymentMaxPercent,
		PaymentTermMin:                    DefaultPaymentTermMin,
		PaymentTermMax:                    DefaultPaymentTermMax,
		ReservationMinPercent:             DefaultReservationMinPercent,
		EmailNotificationsEnabled:         DefaultEmailNotificationsEnabled,
		OverdueRemindersEnabled:           DefaultOverdueRemindersEnabled,
		UpcomingReminderDays:              DefaultUpcomingReminderDays,
		RequireIdentityDocument:           DefaultRequireIdentityDocument,
		RequireTaxDocument:                DefaultRequireTaxDocument,
		DefaultCurrency:                   DefaultCurrency,
		DefaultLocale:                     DefaultLocale,
		Timezone:                          DefaultTimezone,
	}
}

// SettingsPolicySnapshot returns the process-wide policy snapshot.
func SettingsPolicySnapshot() SettingsPolicy {
	if value, ok := settingsPolicy.Load().(SettingsPolicy); ok {
		return value
	}
	return defaultSettingsPolicy()
}

// SetSettingsPolicy replaces the process-wide policy snapshot.
func SetSettingsPolicy(policy SettingsPolicy) {
	settingsPolicy.Store(policy)
	refreshDeploymentLocation(policy.Timezone)
}

// ReservationHoldHours returns the configured hold duration in hours.
func ReservationHoldHours() int {
	if hours := SettingsPolicySnapshot().HoldHours; hours > 0 {
		return hours
	}
	return DefaultReservationHoldHours
}

// ReservationHoldDuration returns the configured hold duration.
func ReservationHoldDuration() time.Duration {
	return time.Duration(ReservationHoldHours()) * time.Hour
}

// HoldExpiresAt returns when a lot hold created at `created` expires.
// HoldExpiresAt returns when a lot hold created at `created` expires.
//
// pgx decodes `timestamp without time zone` columns as UTC while GORM writes
// time.Now() in time.Local, so a value read back is shifted by the local
// offset. Reinterpreting it as wall-clock time in time.Local recovers the
// instant it was written with; in a process that runs in UTC this is a no-op.
func HoldExpiresAt(created time.Time) time.Time {
	return holdExpiryIn(created, time.Local)
}

// holdExpiryIn is HoldExpiresAt with the write zone injected, so tests can pin
// the process zone instead of depending on the machine running them.
func holdExpiryIn(created time.Time, local *time.Location) time.Time {
	if created.IsZero() {
		return created
	}
	wallClock := time.Date(created.Year(), created.Month(), created.Day(),
		created.Hour(), created.Minute(), created.Second(), created.Nanosecond(), local)
	return wallClock.Add(ReservationHoldDuration())
}
