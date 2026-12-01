package services

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"strings"

	"github.com/resend/resend-go/v2"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/pkg/logger"
	"gorm.io/gorm"
)

//go:embed templates/email/*.html
var emailTemplates embed.FS

// BrandingProvider is the read-only branding lookup the email service needs.
// The full branding repository satisfies it; tests can provide a small stub.
type BrandingProvider interface {
	Get(ctx context.Context) (*models.Branding, error)
}

type EmailService struct {
	config       *config.Config
	resendClient *resend.Client
	brandingRepo BrandingProvider
}

func NewEmailService(cfg *config.Config) *EmailService {
	client := resend.NewClient(cfg.ResendAPIKey)
	return &EmailService{
		config:       cfg,
		resendClient: client,
	}
}

// SetBrandingRepository wires the source used to render the application name in
// outgoing emails. It is optional: without it, emails use models.DefaultAppName.
func (s *EmailService) SetBrandingRepository(repo BrandingProvider) {
	s.brandingRepo = repo
}

// brandName returns the application name configured in branding settings, with
// models.DefaultAppName as the fallback. Branding must never block an email, so
// read errors only produce a warning and the default name is used.
func (s *EmailService) brandName(ctx context.Context) string {
	if s.brandingRepo == nil {
		return models.DefaultAppName
	}

	branding, err := s.brandingRepo.Get(ctx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warn("failed to load branding for email", "error", err)
		}
		return models.DefaultAppName
	}

	if name := strings.TrimSpace(branding.AppName); name != "" {
		return name
	}
	return models.DefaultAppName
}

// Helper function to safely get string from pointer
func getStringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ensureEmailConfigured returns an error if Resend is not configured, so callers
// get a clear message instead of a Resend API error (e.g. 401).
func (s *EmailService) ensureEmailConfigured() error {
	if s.config.ResendAPIKey == "" {
		err := fmt.Errorf("email not configured: RESEND_API_KEY is not set (API loads .env)")
		logger.Warn(err.Error())
		return err
	}
	if s.config.FromEmail == "" {
		err := fmt.Errorf("email not configured: FROM_EMAIL is not set")
		logger.Warn(err.Error())
		return err
	}
	return nil
}

// validateEmail returns an error if the email address is invalid or empty
func (s *EmailService) validateEmail(email string) error {
	if email == "" {
		return fmt.Errorf("email address is empty")
	}
	return nil
}

// applyRecipientOverride redirects an outbound email to a test inbox when
// EMAIL_OVERRIDE_TO is configured. It prefixes the subject with the original
// recipients so test mail stays traceable, and returns the original recipients.
// An empty override leaves the message untouched (production behavior).
func applyRecipientOverride(params *resend.SendEmailRequest, overrideTo string) []string {
	overrideTo = strings.TrimSpace(overrideTo)
	if overrideTo == "" || params == nil || len(params.To) == 0 {
		return nil
	}
	original := append([]string(nil), params.To...)
	params.To = []string{overrideTo}
	params.Subject = fmt.Sprintf("[TEST → %s] %s", strings.Join(original, ", "), params.Subject)
	return original
}

// sendEmail applies the optional test-recipient override and sends through
// Resend. All email methods must go through this wrapper.
func (s *EmailService) sendEmail(params *resend.SendEmailRequest) error {
	if original := applyRecipientOverride(params, s.config.EmailOverrideTo); original != nil {
		logger.Info(fmt.Sprintf("📧 [Email Redirect] %s → %s", logger.MaskEmails(original), logger.MaskEmail(s.config.EmailOverrideTo)))
	}
	_, err := s.resendClient.Emails.Send(params)
	return err
}

// checkEmailPreconditions checks if email notifications are enabled and configured, and if the user has a valid email.
// It returns false if emails are disabled or if there's an error.
// The caller should return the error if this returns false.
func (s *EmailService) checkEmailPreconditions(user *models.User, operation string) (bool, error) {
	if !s.config.EnableEmailNotifications {
		logger.Info(fmt.Sprintf("🚫 [Email Disabled] Skipping %s to %s", operation, logger.MaskEmail(user.Email)))
		return false, nil
	}

	if err := s.ensureEmailConfigured(); err != nil {
		logger.Error(fmt.Sprintf("Failed to send %s to %s: %v", operation, logger.MaskEmail(user.Email), err))
		return false, err
	}
	if err := s.validateEmail(user.Email); err != nil {
		logger.Warn(fmt.Sprintf("Skipping %s for user %s (ID: %d): %v", operation, user.FullName, user.ID, err))
		return false, err
	}

	return true, nil
}

// checkNotificationPreconditions applies the deployment-wide policy switch and
// the user's email_notifications preference on top of the global email checks.
// It is meant for notification emails (contract/payment reminders and updates):
// the email is skipped without an error when either silences it. Security and
// account emails must keep using checkEmailPreconditions so they can never be
// silenced.
func (s *EmailService) checkNotificationPreconditions(user *models.User, operation string) (bool, error) {
	if !models.SettingsPolicySnapshot().EmailNotificationsEnabled {
		logger.Info(fmt.Sprintf("🔕 [Notifications Disabled] Skipping %s to %s (disabled by the deployment policy)", operation, logger.MaskEmail(user.Email)))
		return false, nil
	}
	if !user.EmailNotifications {
		logger.Info(fmt.Sprintf("🔕 [Notifications Disabled] Skipping %s to %s (user %d opted out)", operation, logger.MaskEmail(user.Email), user.ID))
		return false, nil
	}
	return s.checkEmailPreconditions(user, operation)
}

func (s *EmailService) SendRecoveryCode(ctx context.Context, user *models.User, code string) error {
	if ok, err := s.checkEmailPreconditions(user, "recovery email"); !ok {
		return err
	}

	data := struct {
		Name    string
		Code    string
		Minutes int
		AppURL  string
	}{
		Name:    user.FullName,
		Code:    code,
		Minutes: 15,
		AppURL:  s.config.AppURL,
	}

	body, err := s.renderTemplate(ctx, "reset_code.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render reset_code template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{user.Email},
		Subject: "Código de reseteo",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(user.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Código de reseteo", logger.MaskEmail(user.Email)))

	return nil
}

func (s *EmailService) SendAccountCreated(ctx context.Context, user *models.User, tempPassword string) error {
	if ok, err := s.checkEmailPreconditions(user, "account created email"); !ok {
		return err
	}

	data := struct {
		Name         string
		AppURL       string
		TempPassword string
		ShowPassword bool
	}{
		Name:         user.FullName,
		AppURL:       strings.TrimRight(s.config.PortalURL, "/") + "/acceso",
		TempPassword: tempPassword,
		ShowPassword: tempPassword != "",
	}

	body, err := s.renderTemplate(ctx, "account_created.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render account_created template: %v", err))
		return err
	}

	subject := welcomeEmailSubject(s.brandName(ctx))
	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{user.Email},
		Subject: subject,
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(user.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: %s", logger.MaskEmail(user.Email), subject))
	return nil
}

func (s *EmailService) SendContractSubmitted(ctx context.Context, contract *models.Contract) error {
	if contract.ApplicantUser.ID == 0 {
		logger.Warn("skipping contract submitted email: applicant not loaded",
			"contract_id", contract.ID, "applicant_user_id", contract.ApplicantUserID, "reason", "unresolved_recipient")
		return nil
	}
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "contract submitted email"); !ok {
		return err
	}

	reserveAmount := 0.0
	if contract.ReserveAmount != nil {
		reserveAmount = *contract.ReserveAmount
	}
	downPayment := 0.0
	if contract.DownPayment != nil {
		downPayment = *contract.DownPayment
	}

	data := struct {
		Name          string
		ProjectName   string
		LotName       string
		LotAddress    string
		FinancingType string
		PaymentTerm   int
		ReserveAmount string
		DownPayment   string
		CreatedAt     string
		AppURL        string
		PortalURL     string
	}{
		Name:          contract.ApplicantUser.FullName,
		ProjectName:   contract.Lot.Project.Name,
		LotName:       contract.Lot.Name,
		LotAddress:    getStringValue(contract.Lot.Address),
		FinancingType: contract.FinancingType,
		PaymentTerm:   contract.PaymentTerm,
		ReserveAmount: fmt.Sprintf("L%.2f", reserveAmount),
		DownPayment:   fmt.Sprintf("L%.2f", downPayment),
		CreatedAt:     contract.CreatedAt.Format("02/01/2006 15:04"),
		AppURL:        s.config.AppURL,
		PortalURL:     strings.TrimRight(s.config.PortalURL, "/") + "/reserva/" + contract.GUID + "/seguimiento",
	}

	body, err := s.renderTemplate(ctx, "contract_submitted.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render contract_submitted template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Contrato Creado",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Contrato Creado", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

// SendReservationVoucherReminder warns a customer that their 48h hold is about
// to expire and that the reservation voucher is still missing.
func (s *EmailService) SendReservationVoucherReminder(ctx context.Context, contract *models.Contract) error {
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "reservation voucher reminder email"); !ok {
		return err
	}

	reserveAmount := 0.0
	if contract.ReserveAmount != nil {
		reserveAmount = *contract.ReserveAmount
	}
	holdExpiresAt := models.HoldExpiresAt(contract.CreatedAt)

	data := struct {
		Name          string
		ProjectName   string
		LotName       string
		ReserveAmount string
		HoldExpiresAt string
		PortalURL     string
	}{
		Name:          contract.ApplicantUser.FullName,
		ProjectName:   contract.Lot.Project.Name,
		LotName:       contract.Lot.Name,
		ReserveAmount: fmt.Sprintf("L%.2f", reserveAmount),
		HoldExpiresAt: holdExpiresAt.Format("02/01/2006 15:04"),
		PortalURL:     strings.TrimRight(s.config.PortalURL, "/") + "/reserva/" + contract.GUID + "/seguimiento",
	}

	body, err := s.renderTemplate(ctx, "reservation_reminder.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render reservation_reminder template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Tu reserva está por vencer",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Tu reserva está por vencer", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

func (s *EmailService) SendContractApproved(ctx context.Context, contract *models.Contract, monthlyPayment float64, firstPaymentDate string) error {
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "contract approved email"); !ok {
		return err
	}

	downPayment := 0.0
	if contract.DownPayment != nil {
		downPayment = *contract.DownPayment
	}

	financingTypeEs := map[string]string{
		models.FinancingTypeDirect: "Directo",
		models.FinancingTypeBank:   "Bancario",
		models.FinancingTypeCash:   "Contado",
	}
	financingType := contract.FinancingType
	if val, ok := financingTypeEs[contract.FinancingType]; ok {
		financingType = val
	}

	data := struct {
		Name             string
		ProjectName      string
		LotName          string
		FinancingType    string
		PaymentTerm      int
		DownPayment      string
		MonthlyPayment   string
		FirstPaymentDate string
		ApprovedAt       string
		AppURL           string
		PortalURL        string
	}{
		Name:             contract.ApplicantUser.FullName,
		ProjectName:      contract.Lot.Project.Name,
		LotName:          contract.Lot.Name,
		FinancingType:    financingType,
		PaymentTerm:      contract.PaymentTerm,
		DownPayment:      fmt.Sprintf("L%.2f", downPayment),
		MonthlyPayment:   fmt.Sprintf("L%.2f", monthlyPayment),
		FirstPaymentDate: firstPaymentDate,
		ApprovedAt:       contract.ApprovedAt.Format("02/01/2006 15:04"),
		AppURL:           s.config.AppURL,
		PortalURL:        strings.TrimRight(s.config.PortalURL, "/") + "/mis-reservas",
	}

	body, err := s.renderTemplate(ctx, "contract_approved.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render contract_approved template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Contrato Aprobado",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Contrato Aprobado", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

// SendContractRejected sends an email to the contract owner with the rejection reason.
func (s *EmailService) SendContractRejected(ctx context.Context, contract *models.Contract, reason string) error {
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "contract rejected email"); !ok {
		return err
	}

	projectName := ""
	lotName := ""
	if contract.Lot.Project.ID != 0 {
		projectName = contract.Lot.Project.Name
	}
	if contract.Lot.ID != 0 {
		lotName = contract.Lot.Name
	}
	reasonText := reason
	if reasonText == "" {
		reasonText = "No se proporcionó una razón específica."
	}
	data := struct {
		Name        string
		ProjectName string
		LotName     string
		Reason      string
		AppURL      string
		PortalURL   string
	}{
		Name:        contract.ApplicantUser.FullName,
		ProjectName: projectName,
		LotName:     lotName,
		Reason:      reasonText,
		AppURL:      s.config.AppURL,
		PortalURL:   strings.TrimRight(s.config.PortalURL, "/") + "/mis-reservas",
	}
	body, err := s.renderTemplate(ctx, "contract_rejected.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render contract_rejected template: %v", err))
		return err
	}
	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Contrato rechazado",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}
	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Contrato rechazado", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

func (s *EmailService) SendPaymentApproved(ctx context.Context, payment *models.Payment) error {
	if ok, err := s.checkNotificationPreconditions(&payment.Contract.ApplicantUser, "payment approved email"); !ok {
		return err
	}

	interest := 0.0
	if payment.InterestAmount != nil {
		interest = *payment.InterestAmount
	}
	totalAmount := payment.Amount + interest
	paidAmount := totalAmount
	if payment.PaidAmount != nil && *payment.PaidAmount > 0 {
		paidAmount = *payment.PaidAmount
	}
	overpayment := 0.0
	if paidAmount > totalAmount {
		overpayment = paidAmount - totalAmount
	}
	data := struct {
		Name              string
		ProjectName       string
		LotName           string
		PaymentAmount     string
		InterestAmount    string
		TotalAmount       string
		PaidAmount        string
		HasOverpayment    bool
		OverpaymentAmount string
		DueDate           string
		ApprovedAt        string
		AppURL            string
	}{
		Name:              payment.Contract.ApplicantUser.FullName,
		ProjectName:       payment.Contract.Lot.Project.Name,
		LotName:           payment.Contract.Lot.Name,
		PaymentAmount:     fmt.Sprintf("L%.2f", payment.Amount),
		InterestAmount:    fmt.Sprintf("L%.2f", interest),
		TotalAmount:       fmt.Sprintf("L%.2f", totalAmount),
		PaidAmount:        fmt.Sprintf("L%.2f", paidAmount),
		HasOverpayment:    overpayment > 0,
		OverpaymentAmount: fmt.Sprintf("L%.2f", overpayment),
		DueDate:           payment.DueDate.Format("02/01/2006"),
		ApprovedAt:        payment.ApprovedAt.Format("02/01/2006"),
		AppURL:            s.config.AppURL,
	}

	body, err := s.renderTemplate(ctx, "payment_approved.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render payment_approved template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{payment.Contract.ApplicantUser.Email},
		Subject: "Pago Aprobado",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(payment.Contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Pago Aprobado", logger.MaskEmail(payment.Contract.ApplicantUser.Email)))
	return nil
}

func (s *EmailService) SendPaymentRejected(ctx context.Context, contract *models.Contract, amount float64, dueDate string, reason string) error {
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "payment rejected email"); !ok {
		return err
	}

	data := struct {
		Name        string
		ProjectName string
		LotName     string
		Amount      string
		DueDate     string
		Reason      string
		AppURL      string
	}{
		Name:        contract.ApplicantUser.FullName,
		ProjectName: contract.Lot.Project.Name,
		LotName:     contract.Lot.Name,
		Amount:      fmt.Sprintf("L%.2f", amount),
		DueDate:     dueDate,
		Reason:      reason,
		AppURL:      s.config.AppURL,
	}

	body, err := s.renderTemplate(ctx, "payment_rejected.html", data)
	if err != nil {
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Pago Rechazado",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Pago Rechazado", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

type OverduePaymentData struct {
	LotName string
	Amount  string
	DueDate string
}

func (s *EmailService) SendOverduePayments(ctx context.Context, user *models.User, payments []models.Payment) error {
	if ok, err := s.checkNotificationPreconditions(user, "overdue payments email"); !ok {
		return err
	}

	var paymentData []OverduePaymentData
	for _, p := range payments {
		paymentData = append(paymentData, OverduePaymentData{
			LotName: p.Contract.Lot.Name,
			Amount:  fmt.Sprintf("L%.2f", p.Amount),
			DueDate: p.DueDate.Format("02/01/2006"),
		})
	}

	data := struct {
		Name     string
		Payments []OverduePaymentData
		AppURL   string
	}{
		Name:     user.FullName,
		Payments: paymentData,
		AppURL:   s.config.AppURL,
	}

	body, err := s.renderTemplate(ctx, "overdue_payment.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render overdue_payment template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{user.Email},
		Subject: fmt.Sprintf("Pagos Vencidos (%d pagos)", len(payments)),
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(user.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Pagos Vencidos (%d pagos)", logger.MaskEmail(user.Email), len(payments)))
	return nil
}

// SendUpcomingPayments sends a "payment due tomorrow" reminder to the user.
func (s *EmailService) SendUpcomingPayments(ctx context.Context, user *models.User, payments []models.Payment) error {
	if ok, err := s.checkNotificationPreconditions(user, "upcoming payment email"); !ok {
		return err
	}

	var paymentData []OverduePaymentData
	for _, p := range payments {
		paymentData = append(paymentData, OverduePaymentData{
			LotName: p.Contract.Lot.Name,
			Amount:  fmt.Sprintf("L%.2f", p.Amount),
			DueDate: p.DueDate.Format("02/01/2006"),
		})
	}

	data := struct {
		Name     string
		Payments []OverduePaymentData
		AppURL   string
	}{
		Name:     user.FullName,
		Payments: paymentData,
		AppURL:   s.config.AppURL,
	}

	body, err := s.renderTemplate(ctx, "upcoming_payment.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render upcoming_payment template: %v", err))
		return err
	}

	subject := "Recordatorio: Pago(s) vencen mañana"
	if len(payments) > 1 {
		subject = fmt.Sprintf("Recordatorio: %d pagos vencen mañana", len(payments))
	}
	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{user.Email},
		Subject: subject,
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(user.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: %s", logger.MaskEmail(user.Email), subject))
	return nil
}

func (s *EmailService) SendReservationApproved(ctx context.Context, contract *models.Contract) error {
	if ok, err := s.checkNotificationPreconditions(&contract.ApplicantUser, "reservation approved email"); !ok {
		return err
	}

	reserveAmount := 0.0
	if contract.ReserveAmount != nil {
		reserveAmount = *contract.ReserveAmount
	}

	data := struct {
		Name          string
		ContractID    uint
		ProjectName   string
		LotName       string
		ReserveAmount string
		AppURL        string
		PortalURL     string
	}{
		Name:          contract.ApplicantUser.FullName,
		ContractID:    contract.ID,
		ProjectName:   contract.Lot.Project.Name,
		LotName:       contract.Lot.Name,
		ReserveAmount: fmt.Sprintf("L%.2f", reserveAmount),
		AppURL:        s.config.AppURL,
		PortalURL:     strings.TrimRight(s.config.PortalURL, "/") + "/reserva/" + contract.GUID + "/seguimiento",
	}

	body, err := s.renderTemplate(ctx, "reservation_approved.html", data)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to render reservation_approved template: %v", err))
		return err
	}

	params := &resend.SendEmailRequest{
		From:    s.config.FromEmail,
		To:      []string{contract.ApplicantUser.Email},
		Subject: "Reserva Aprobada",
		Html:    body,
	}
	err = s.sendEmail(params)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to send email to %s: %v", logger.MaskEmail(contract.ApplicantUser.Email), err))
		return err
	}

	logger.Info(fmt.Sprintf("📧 [Email Sent] To: %s | Subject: Reserva Aprobada", logger.MaskEmail(contract.ApplicantUser.Email)))
	return nil
}

// welcomeEmailSubject builds the account-created subject with the configured
// application name.
func welcomeEmailSubject(appName string) string {
	return fmt.Sprintf("¡Bienvenido a %s!", appName)
}

func (s *EmailService) renderTemplate(ctx context.Context, name string, data interface{}) (string, error) {
	appName := s.brandName(ctx)
	tmpl, err := template.New(name).Funcs(template.FuncMap{
		"brandName": func() string { return appName },
	}).ParseFS(emailTemplates, "templates/email/"+name)
	if err != nil {
		return "", fmt.Errorf("failed to parse template %s: %w", name, err)
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return "", fmt.Errorf("failed to execute template %s: %w", name, err)
	}

	return buf.String(), nil
}
