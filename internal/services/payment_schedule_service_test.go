package services

import (
	"context"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
)

func scheduleTestContract(financing string) *models.Contract {
	amount := 240000.0
	down := 20000.0
	reserve := 5000.0
	term := 12
	max := time.Now().AddDate(0, 0, 30)
	return &models.Contract{
		ID:             1,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		PaymentTerm:    term,
		FinancingType:  financing,
		MaxPaymentDate: &max,
	}
}

// withSchedulePolicy updates the process-wide policy for a test and restores it.
func withSchedulePolicy(t *testing.T, policy models.SettingsPolicy) {
	t.Helper()
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	models.SetSettingsPolicy(policy)
}

func TestScheduleUsesConfiguredReservationWindow(t *testing.T) {
	withSchedulePolicy(t, models.SettingsPolicy{
		HoldHours:                         72,
		MinAmount:                         5000,
		ReservationDueDays:                3,
		DownPaymentDueDays:                14,
		DownPaymentDueDaysWithReservation: 21,
		EmailNotificationsEnabled:         true,
		OverdueRemindersEnabled:           true,
		UpcomingReminderDays:              1,
		DefaultCurrency:                   "HNL",
		DefaultLocale:                     "es",
		Timezone:                          "America/Tegucigalpa",
	})

	service := NewPaymentScheduleService()
	payments, err := service.GenerateSchedule(context.Background(), scheduleTestContract(models.FinancingTypeDirect))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(payments) == 0 {
		t.Fatal("expected payments")
	}
	var reservation *models.Payment
	for i := range payments {
		if payments[i].PaymentType == models.PaymentTypeReservation {
			reservation = &payments[i]
		}
	}
	if reservation == nil {
		t.Fatal("expected a reservation payment")
	}
	days := int(time.Until(reservation.DueDate).Hours() / 24)
	if days < 2 || days > 3 {
		t.Errorf("reservation due in %d days, want 3", days)
	}

	var down *models.Payment
	for i := range payments {
		if payments[i].PaymentType == models.PaymentTypeDownPayment {
			down = &payments[i]
		}
	}
	if down == nil {
		t.Fatal("expected a down payment")
	}
	// The contract carries a reservation, so the wider window applies.
	days = int(time.Until(down.DueDate).Hours() / 24)
	if days < 20 || days > 21 {
		t.Errorf("down payment due in %d days, want 21", days)
	}
}

func TestScheduleDownPaymentWithoutReservation(t *testing.T) {
	withSchedulePolicy(t, models.SettingsPolicy{
		HoldHours:                         72,
		MinAmount:                         5000,
		ReservationDueDays:                3,
		DownPaymentDueDays:                14,
		DownPaymentDueDaysWithReservation: 21,
		EmailNotificationsEnabled:         true,
		OverdueRemindersEnabled:           true,
		UpcomingReminderDays:              1,
		DefaultCurrency:                   "HNL",
		DefaultLocale:                     "es",
		Timezone:                          "America/Tegucigalpa",
	})

	contract := scheduleTestContract(models.FinancingTypeDirect)
	zero := 0.0
	contract.ReserveAmount = &zero

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for i := range payments {
		if payments[i].PaymentType != models.PaymentTypeDownPayment {
			continue
		}
		days := int(time.Until(payments[i].DueDate).Hours() / 24)
		if days < 13 || days > 14 {
			t.Errorf("down payment due in %d days, want 14", days)
		}
		return
	}
	t.Fatal("expected a down payment")
}

func TestScheduleBankUsesConfiguredReservationWindow(t *testing.T) {
	withSchedulePolicy(t, models.SettingsPolicy{
		HoldHours:                         72,
		MinAmount:                         5000,
		ReservationDueDays:                3,
		DownPaymentDueDays:                14,
		DownPaymentDueDaysWithReservation: 21,
		EmailNotificationsEnabled:         true,
		OverdueRemindersEnabled:           true,
		UpcomingReminderDays:              1,
		DefaultCurrency:                   "HNL",
		DefaultLocale:                     "es",
		Timezone:                          "America/Tegucigalpa",
	})

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), scheduleTestContract(models.FinancingTypeBank))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var reservation *models.Payment
	for i := range payments {
		if payments[i].PaymentType == models.PaymentTypeReservation {
			reservation = &payments[i]
		}
	}
	if reservation == nil {
		t.Fatal("expected a reservation payment")
	}
	days := int(time.Until(reservation.DueDate).Hours() / 24)
	if days < 2 || days > 3 {
		t.Errorf("reservation due in %d days, want 3", days)
	}
}

// TestScheduleReserveReducesDownPayment pins the canonical rule: the reserva
// is an advance applied to the prima, so the down-payment line carries only
// the difference and the installments amortize Amount - DownPayment.
func TestScheduleReserveReducesDownPayment(t *testing.T) {
	amount := 240000.0
	down := 60000.0
	reserve := 30000.0
	term := 12
	contract := &models.Contract{
		ID:            1,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
		PaymentTerm:   term,
		FinancingType: models.FinancingTypeDirect,
	}

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var downTotal, installmentTotal float64
	var installments int
	for i := range payments {
		switch payments[i].PaymentType {
		case models.PaymentTypeReservation:
			if payments[i].Amount != reserve {
				t.Errorf("reservation payment = %v, want %v", payments[i].Amount, reserve)
			}
		case models.PaymentTypeDownPayment:
			downTotal = payments[i].Amount
		case models.PaymentTypeInstallment:
			installments++
			installmentTotal += payments[i].Amount
		}
	}
	if downTotal != down-reserve {
		t.Errorf("down payment total = %v, want %v", downTotal, down-reserve)
	}
	if installments != term {
		t.Fatalf("installments = %d, want %d", installments, term)
	}
	if diff := installmentTotal - (amount - down); diff > 0.005 || diff < -0.005 {
		t.Errorf("installment total = %v, want %v", installmentTotal, amount-down)
	}
}

// TestScheduleSkipsDownPaymentWhenReserveCoversPrima: a reserve equal to the
// prima leaves nothing due at signing, but must not reduce the financed base.
func TestScheduleSkipsDownPaymentWhenReserveCoversPrima(t *testing.T) {
	amount := 240000.0
	down := 30000.0
	reserve := 30000.0
	contract := &models.Contract{
		ID:            1,
		Amount:        &amount,
		DownPayment:   &down,
		ReserveAmount: &reserve,
		PaymentTerm:   12,
		FinancingType: models.FinancingTypeDirect,
	}

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var installmentTotal float64
	for i := range payments {
		if payments[i].PaymentType == models.PaymentTypeDownPayment {
			t.Fatalf("unexpected down payment of %v when the reserve covers the prima", payments[i].Amount)
		}
		if payments[i].PaymentType == models.PaymentTypeInstallment {
			installmentTotal += payments[i].Amount
		}
	}
	if diff := installmentTotal - (amount - down); diff > 0.005 || diff < -0.005 {
		t.Errorf("installment total = %v, want %v", installmentTotal, amount-down)
	}
}

// withPolicyZone pins the deployment time zone for a test and restores it.
func withPolicyZone(t *testing.T, name string) {
	t.Helper()
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })
	policy := previous
	policy.Timezone = name
	models.SetSettingsPolicy(policy)
}

// TestScheduleDueDatesFollowTheBusinessCalendar guards the business calendar:
// the windows the admin configures are counted in Honduras days, not in the
// days the server's process zone happens to be on. The before/after window
// tolerates the rare case of the test running across business midnight.
func TestScheduleDueDatesFollowTheBusinessCalendar(t *testing.T) {
	withPolicyZone(t, "America/Tegucigalpa")

	window := models.SettingsPolicySnapshot().ReservationDueDays
	before := models.BusinessNow().AddDate(0, 0, window).Format(models.DateOnlyLayout)
	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), scheduleTestContract(models.FinancingTypeDirect))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	after := models.BusinessNow().AddDate(0, 0, window).Format(models.DateOnlyLayout)

	var reservation *models.Payment
	for i := range payments {
		if payments[i].PaymentType == models.PaymentTypeReservation {
			reservation = &payments[i]
		}
	}
	if reservation == nil {
		t.Fatal("expected a reservation payment")
	}
	got := reservation.DueDate.Format(models.DateOnlyLayout)
	if got != before && got != after {
		t.Errorf("reservation due %s, want business day +%d (%s..%s)", got, window, before, after)
	}
}

// TestScheduleBankChargesThePrima pins the bank plan: reservation + prima
// balance + one full payment of amount − prima. With 300,000, prima 90,000 and
// reserve 45,000 the rows are 45,000 / 45,000 / 210,000.
func TestScheduleBankChargesThePrima(t *testing.T) {
	amount := 300000.0
	down := 90000.0
	reserve := 45000.0
	maxDate := time.Now().AddDate(0, 0, 30)
	contract := &models.Contract{
		ID:             1,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeBank,
		MaxPaymentDate: &maxDate,
	}

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var reservation, downPayment, full *models.Payment
	for i := range payments {
		switch payments[i].PaymentType {
		case models.PaymentTypeReservation:
			reservation = &payments[i]
		case models.PaymentTypeDownPayment:
			downPayment = &payments[i]
		case models.PaymentTypeFull:
			full = &payments[i]
		default:
			t.Errorf("unexpected payment type %s on a bank schedule", payments[i].PaymentType)
		}
	}
	if reservation == nil || reservation.Amount != reserve {
		t.Fatalf("reservation payment = %+v, want %v", reservation, reserve)
	}
	if downPayment == nil || downPayment.Amount != down-reserve {
		t.Fatalf("prima balance = %+v, want %v", downPayment, down-reserve)
	}
	if full == nil || full.Amount != amount-down {
		t.Fatalf("full payment = %+v, want %v", full, amount-down)
	}
	if full.DueDate.Format(models.DateOnlyLayout) != maxDate.Format(models.DateOnlyLayout) {
		t.Errorf("full payment due %s, want %s", full.DueDate, maxDate)
	}
}

// TestScheduleBankWithoutPrimaKeepsTwoRows keeps legacy bank contracts working:
// a zero prima means the schedule stays reservation + full balance.
func TestScheduleBankWithoutPrimaKeepsTwoRows(t *testing.T) {
	contract := scheduleTestContract(models.FinancingTypeBank)
	zero := 0.0
	contract.DownPayment = &zero

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(payments) != 2 {
		t.Fatalf("payments = %d, want 2", len(payments))
	}
	remaining := *contract.Amount - *contract.ReserveAmount
	if payments[1].PaymentType != models.PaymentTypeFull || payments[1].Amount != remaining {
		t.Errorf("full payment = %+v, want %v", payments[1], remaining)
	}
}

// TestScheduleCashChargesThePrima pins the cash plan once it declares a
// prima: reservation + prima balance + one full payment of amount − prima.
func TestScheduleCashChargesThePrima(t *testing.T) {
	amount := 300000.0
	down := 90000.0
	reserve := 45000.0
	maxDate := time.Now().AddDate(0, 0, 30)
	contract := &models.Contract{
		ID:             1,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeCash,
		MaxPaymentDate: &maxDate,
	}

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var reservation, downPayment, full *models.Payment
	for i := range payments {
		switch payments[i].PaymentType {
		case models.PaymentTypeReservation:
			reservation = &payments[i]
		case models.PaymentTypeDownPayment:
			downPayment = &payments[i]
		case models.PaymentTypeFull:
			full = &payments[i]
		default:
			t.Errorf("unexpected payment type %s on a cash schedule", payments[i].PaymentType)
		}
	}
	if reservation == nil || reservation.Amount != reserve {
		t.Fatalf("reservation payment = %+v, want %v", reservation, reserve)
	}
	if downPayment == nil || downPayment.Amount != down-reserve {
		t.Fatalf("prima balance = %+v, want %v", downPayment, down-reserve)
	}
	if full == nil || full.Amount != amount-down {
		t.Fatalf("full payment = %+v, want %v", full, amount-down)
	}
	if full.DueDate.Format(models.DateOnlyLayout) != maxDate.Format(models.DateOnlyLayout) {
		t.Errorf("full payment due %s, want %s", full.DueDate, maxDate)
	}
}

// TestScheduleCashWithoutPrimaKeepsTwoRows keeps legacy cash contracts
// working: a zero prima means the schedule stays reservation + full balance.
func TestScheduleCashWithoutPrimaKeepsTwoRows(t *testing.T) {
	contract := scheduleTestContract(models.FinancingTypeCash)
	zero := 0.0
	contract.DownPayment = &zero

	payments, err := NewPaymentScheduleService().GenerateSchedule(context.Background(), contract)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(payments) != 2 {
		t.Fatalf("payments = %d, want 2", len(payments))
	}
	remaining := *contract.Amount - *contract.ReserveAmount
	if payments[1].PaymentType != models.PaymentTypeFull || payments[1].Amount != remaining {
		t.Errorf("full payment = %+v, want %v", payments[1], remaining)
	}
}

// TestPreviewBankSummary pins the preview summary per modality.
func TestPreviewBankSummary(t *testing.T) {
	amount := 300000.0
	down := 90000.0
	reserve := 45000.0
	maxDate := time.Now().AddDate(0, 0, 30)
	service := NewPaymentScheduleService()

	bank := &models.Contract{
		ID:             1,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeBank,
		MaxPaymentDate: &maxDate,
	}
	preview, err := service.Preview(context.Background(), bank)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if preview.Summary.Financed != amount-down {
		t.Errorf("bank financed = %v, want %v", preview.Summary.Financed, amount-down)
	}
	if preview.Summary.PrimaBalance != down-reserve {
		t.Errorf("bank prima balance = %v, want %v", preview.Summary.PrimaBalance, down-reserve)
	}

	cash := &models.Contract{
		ID:             2,
		Amount:         &amount,
		DownPayment:    &down,
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeCash,
		MaxPaymentDate: &maxDate,
	}
	preview, err = service.Preview(context.Background(), cash)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if preview.Summary.Financed != amount-down {
		t.Errorf("cash financed = %v, want %v", preview.Summary.Financed, amount-down)
	}
	if preview.Summary.PrimaBalance != down-reserve {
		t.Errorf("cash prima balance = %v, want %v", preview.Summary.PrimaBalance, down-reserve)
	}

	// Legacy cash without a prima keeps the reserve-only breakdown.
	legacy := &models.Contract{
		ID:             3,
		Amount:         &amount,
		DownPayment:    ptrFloat(0),
		ReserveAmount:  &reserve,
		FinancingType:  models.FinancingTypeCash,
		MaxPaymentDate: &maxDate,
	}
	preview, err = service.Preview(context.Background(), legacy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if preview.Summary.Financed != amount-reserve {
		t.Errorf("legacy cash financed = %v, want %v", preview.Summary.Financed, amount-reserve)
	}
	if preview.Summary.PrimaBalance != 0 {
		t.Errorf("legacy cash prima balance = %v, want 0", preview.Summary.PrimaBalance)
	}
}

// TestResolveBankPaymentDateProvisional pins the provisional date rule: only a
// bank contract without a date gets one, and it follows the policy window.
func TestResolveBankPaymentDateProvisional(t *testing.T) {
	contract := scheduleTestContract(models.FinancingTypeBank)
	contract.MaxPaymentDate = nil

	if !ResolveBankPaymentDate(contract, time.Now()) {
		t.Fatal("expected the provisional date to be applied")
	}
	if contract.MaxPaymentDate == nil {
		t.Fatal("expected a provisional max_payment_date")
	}

	// Cash contracts keep requiring the date: no provisional fill.
	cash := scheduleTestContract(models.FinancingTypeCash)
	cash.MaxPaymentDate = nil
	if ResolveBankPaymentDate(cash, time.Now()) {
		t.Error("cash contracts must not get a provisional date")
	}

	// A bank contract with a date is left untouched.
	dated := scheduleTestContract(models.FinancingTypeBank)
	if ResolveBankPaymentDate(dated, time.Now()) {
		t.Error("a dated bank contract must not change")
	}
}

// TestProvisionalBankDateFollowsTheConfiguredWindow pins the configured bank
// window and its floor: the provisional date uses bank_payment_due_months and
// never lands before the prima-balance window.
func TestProvisionalBankDateFollowsTheConfiguredWindow(t *testing.T) {
	now := models.BusinessNow()

	// A 6-month window wins over the prima window.
	withSchedulePolicy(t, models.SettingsPolicy{
		DownPaymentDueDaysWithReservation: 21,
		BankPaymentDueMonths:              6,
	})
	want := addMonthsClamped(now, 6).Format(models.DateOnlyLayout)
	if got := ProvisionalBankDate(now).Format(models.DateOnlyLayout); got != want {
		t.Errorf("provisional date = %s, want %s", got, want)
	}

	// A window shorter than the prima window cannot move the balance payment
	// before the prima is due.
	withSchedulePolicy(t, models.SettingsPolicy{
		DownPaymentDueDaysWithReservation: 200,
		BankPaymentDueMonths:              1,
	})
	want = now.AddDate(0, 0, 200).Format(models.DateOnlyLayout)
	if got := ProvisionalBankDate(now).Format(models.DateOnlyLayout); got != want {
		t.Errorf("provisional date = %s, want the prima window %s", got, want)
	}

	// An unconfigured window falls back to the default months.
	withSchedulePolicy(t, models.SettingsPolicy{
		DownPaymentDueDaysWithReservation: 21,
	})
	want = addMonthsClamped(now, models.DefaultBankPaymentDueMonths).Format(models.DateOnlyLayout)
	if got := ProvisionalBankDate(now).Format(models.DateOnlyLayout); got != want {
		t.Errorf("provisional date = %s, want the fallback %s", got, want)
	}
}
