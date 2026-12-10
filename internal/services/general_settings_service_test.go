package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"gorm.io/gorm"
)

type stubGeneralSettingsRepository struct {
	row *models.GeneralSettings
}

func (r *stubGeneralSettingsRepository) Get(ctx context.Context) (*models.GeneralSettings, error) {
	if r.row == nil {
		return nil, gorm.ErrRecordNotFound
	}
	stored := *r.row
	return &stored, nil
}

func (r *stubGeneralSettingsRepository) Upsert(ctx context.Context, settings *models.GeneralSettings) error {
	settings.ID = 1
	stored := *settings
	r.row = &stored
	return nil
}

func TestValidateGeneralSettings(t *testing.T) {
	valid := withPolicyDefaults(models.GeneralSettings{
		SupportWhatsApp:      "+50499998888",
		SupportEmail:         "soporte@fintera.test",
		ReservationHoldHours: 48,
	})
	if err := validateGeneralSettings(valid); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := validateGeneralSettings(withPolicyDefaults(models.GeneralSettings{ReservationHoldHours: 48})); err != nil {
		t.Fatalf("empty contact should be valid: %v", err)
	}

	cases := []struct {
		name     string
		settings models.GeneralSettings
		want     error
	}{
		{"short whatsapp", models.GeneralSettings{SupportWhatsApp: "123", ReservationHoldHours: 48}, ErrInvalidSupportWhatsApp},
		{"letters in whatsapp", models.GeneralSettings{SupportWhatsApp: "504abc1234", ReservationHoldHours: 48}, ErrInvalidSupportWhatsApp},
		{"bad email", models.GeneralSettings{SupportEmail: "nope", ReservationHoldHours: 48}, ErrInvalidSupportEmail},
		{"zero hold", models.GeneralSettings{ReservationHoldHours: 0}, ErrInvalidHoldHours},
		{"hold too large", models.GeneralSettings{ReservationHoldHours: 721}, ErrInvalidHoldHours},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGeneralSettings(&tc.settings)
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestApplySettingsDefaults(t *testing.T) {
	settings := &models.GeneralSettings{SupportWhatsApp: "  +504  "}
	applySettingsDefaults(settings)
	if settings.ID != 1 {
		t.Errorf("id = %d, want 1", settings.ID)
	}
	if settings.SupportWhatsApp != "+504" {
		t.Errorf("whatsapp = %q", settings.SupportWhatsApp)
	}
	if settings.ReservationHoldHours != models.DefaultReservationHoldHours {
		t.Errorf("hold = %d, want %d", settings.ReservationHoldHours, models.DefaultReservationHoldHours)
	}
}

func TestApplySettingsDefaultsTrimsLegalFields(t *testing.T) {
	address := "  Tegucigalpa, Honduras  "
	termsES := "  Términos en español  "
	termsEN := "  Terms in English  "
	settings := &models.GeneralSettings{
		LegalName:            "  Omegatech S. de R.L.  ",
		LegalTaxID:           "  08019995123456  ",
		LegalAddress:         &address,
		Website:              "  https://omegatech.dev/  ",
		TermsContentES:       &termsES,
		TermsContentEN:       &termsEN,
		ReservationHoldHours: 48,
	}
	applySettingsDefaults(settings)

	if settings.LegalName != "Omegatech S. de R.L." {
		t.Errorf("legal name = %q", settings.LegalName)
	}
	if settings.LegalTaxID != "08019995123456" {
		t.Errorf("tax id = %q", settings.LegalTaxID)
	}
	if settings.LegalAddress == nil || *settings.LegalAddress != "Tegucigalpa, Honduras" {
		t.Errorf("legal address = %v", settings.LegalAddress)
	}
	if settings.Website != "https://omegatech.dev/" {
		t.Errorf("website = %q", settings.Website)
	}
	if settings.TermsContentES == nil || *settings.TermsContentES != "Términos en español" {
		t.Errorf("terms es = %v", settings.TermsContentES)
	}
	if settings.TermsContentEN == nil || *settings.TermsContentEN != "Terms in English" {
		t.Errorf("terms en = %v", settings.TermsContentEN)
	}
}

func TestValidateGeneralSettingsLegalFields(t *testing.T) {
	longName := strings.Repeat("a", 161)
	longTaxID := strings.Repeat("b", 61)
	longAddress := strings.Repeat("c", 501)
	longWebsite := "https://example.test/" + strings.Repeat("d", 181)
	longContent := strings.Repeat("e", 20001)
	address := "Tegucigalpa"
	content := "Términos"

	valid := models.GeneralSettings{
		LegalName:            "Omegatech S. de R.L.",
		LegalTaxID:           "08019995123456",
		LegalAddress:         &address,
		Website:              "https://omegatech.dev/",
		TermsContentES:       &content,
		TermsContentEN:       &content,
		ReservationHoldHours: 48,
	}
	if err := validateGeneralSettings(withPolicyDefaults(valid)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cases := []struct {
		name     string
		settings models.GeneralSettings
		want     error
	}{
		{"name too long", models.GeneralSettings{LegalName: longName, ReservationHoldHours: 48}, ErrLegalNameTooLong},
		{"tax id too long", models.GeneralSettings{LegalTaxID: longTaxID, ReservationHoldHours: 48}, ErrLegalTaxIDTooLong},
		{"address too long", models.GeneralSettings{LegalAddress: &longAddress, ReservationHoldHours: 48}, ErrLegalAddressTooLong},
		{"website too long", models.GeneralSettings{Website: longWebsite, ReservationHoldHours: 48}, ErrWebsiteTooLong},
		{"website without scheme", models.GeneralSettings{Website: "omegatech.dev", ReservationHoldHours: 48}, ErrInvalidWebsite},
		{"website with ftp scheme", models.GeneralSettings{Website: "ftp://omegatech.dev", ReservationHoldHours: 48}, ErrInvalidWebsite},
		{"terms too long", models.GeneralSettings{TermsContentES: &longContent, ReservationHoldHours: 48}, ErrTermsContentTooLong},
		{"english terms too long", models.GeneralSettings{TermsContentEN: &longContent, ReservationHoldHours: 48}, ErrTermsContentTooLong},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGeneralSettings(withPolicyDefaults(tc.settings))
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseTermsEffectiveDate(t *testing.T) {
	date, err := ParseTermsEffectiveDate("")
	if err != nil || date != nil {
		t.Fatalf("empty date = %v, err = %v", date, err)
	}

	date, err = ParseTermsEffectiveDate(" 2026-02-01 ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if date == nil || date.Format(models.TermsDateLayout) != "2026-02-01" {
		t.Errorf("date = %v", date)
	}

	if _, err := ParseTermsEffectiveDate("01/02/2026"); !errors.Is(err, ErrInvalidTermsDate) {
		t.Errorf("error = %v, want %v", err, ErrInvalidTermsDate)
	}
	if _, err := ParseTermsEffectiveDate("2026-13-01"); !errors.Is(err, ErrInvalidTermsDate) {
		t.Errorf("error = %v, want %v", err, ErrInvalidTermsDate)
	}
}

func TestGeneralSettingsResponseFormatsDateAndNils(t *testing.T) {
	date, _ := ParseTermsEffectiveDate("2026-02-01")
	address := "Tegucigalpa"
	terms := "Contenido"
	response := (&models.GeneralSettings{
		LegalName:            "Omegatech",
		LegalTaxID:           "0801",
		LegalAddress:         &address,
		Website:              "https://omegatech.dev/",
		TermsEffectiveDate:   date,
		TermsContentES:       &terms,
		ReservationHoldHours: 48,
	}).ToResponse()

	if response.TermsEffectiveDate != "2026-02-01" {
		t.Errorf("terms date = %q", response.TermsEffectiveDate)
	}
	if response.LegalAddress != "Tegucigalpa" || response.TermsContentES != "Contenido" {
		t.Errorf("unexpected legal values: %+v", response)
	}
	if response.TermsContentEN != "" {
		t.Errorf("expected empty english terms, got %q", response.TermsContentEN)
	}
}

func TestSanitizeTermsContentKeepsAllowedFormatting(t *testing.T) {
	input := `<h2>Título</h2><p><strong>Negrita</strong> y <em>cursiva</em> con ` +
		`<a href="https://fintera.test/terminos">enlace</a>, <u>subrayado</u> y <s>tachado</s>.</p>` +
		`<ul><li>Uno</li><li>Dos</li></ul><blockquote>Cita</blockquote>`
	clean := sanitizeTermsContent(&input)
	if clean == nil {
		t.Fatal("expected sanitized content")
	}
	for _, expected := range []string{"<h2>Título</h2>", "<strong>Negrita</strong>", "<em>cursiva</em>", "<u>subrayado</u>", "<s>tachado</s>", "<ul>", "<blockquote>"} {
		if !strings.Contains(*clean, expected) {
			t.Errorf("sanitized content missing %q: %s", expected, *clean)
		}
	}
	if !strings.Contains(*clean, `href="https://fintera.test/terminos"`) {
		t.Errorf("allowed link removed: %s", *clean)
	}
}

func TestSanitizeTermsContentDropsScriptsAndEventHandlers(t *testing.T) {
	input := `<p onclick="steal()">Texto</p><script>alert("xss")</script>` +
		`<img src="x" onerror="alert(1)">` +
		`<a href="javascript:alert(1)">malicioso</a>`
	clean := sanitizeTermsContent(&input)
	if clean == nil {
		t.Fatal("expected sanitized content")
	}
	lower := strings.ToLower(*clean)
	for _, forbidden := range []string{"script", "onclick", "onerror", "javascript:", "<img"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("sanitized content still contains %q: %s", forbidden, *clean)
		}
	}
	if !strings.Contains(*clean, "Texto") || !strings.Contains(*clean, "malicioso") {
		t.Errorf("visible text was removed: %s", *clean)
	}
}

func TestSanitizeTermsContentNormalizesEmptyMarkup(t *testing.T) {
	empty := "<p><br></p>"
	if clean := sanitizeTermsContent(&empty); clean != nil {
		t.Errorf("empty markup = %v, want nil", *clean)
	}
	if clean := sanitizeTermsContent(nil); clean != nil {
		t.Errorf("nil = %v, want nil", clean)
	}
}

func TestValidateGeneralSettingsCountsVisibleTermsText(t *testing.T) {
	visible := strings.Repeat("a", 20000)
	withMarkup := "<p><strong>" + visible + "</strong></p>"
	if len(withMarkup) <= 20000 {
		t.Fatal("expected markup to exceed the raw HTML limit")
	}
	if err := validateGeneralSettings(withPolicyDefaults(models.GeneralSettings{TermsContentES: &withMarkup, ReservationHoldHours: 48})); err != nil {
		t.Fatalf("visible text at limit should be valid: %v", err)
	}

	tooLong := "<p>" + strings.Repeat("a", 20001) + "</p>"
	if err := validateGeneralSettings(withPolicyDefaults(models.GeneralSettings{TermsContentES: &tooLong, ReservationHoldHours: 48})); !errors.Is(err, ErrTermsContentTooLong) {
		t.Errorf("error = %v, want %v", err, ErrTermsContentTooLong)
	}
}

func TestUpdateSanitizesTermsBeforePersisting(t *testing.T) {
	repo := &stubGeneralSettingsRepository{}
	service := NewGeneralSettingsService(repo, nil)
	unsafe := `<h2>Términos</h2><script>alert(1)</script><p onclick="x()"><strong>Seguro</strong></p>`
	settings, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		TermsContentES: &unsafe,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings.TermsContentES == nil || strings.Contains(*settings.TermsContentES, "script") || strings.Contains(*settings.TermsContentES, "onclick") {
		t.Errorf("unsafe content returned: %v", settings.TermsContentES)
	}
	if repo.row == nil || repo.row.TermsContentES == nil || !strings.Contains(*repo.row.TermsContentES, "<strong>Seguro</strong>") {
		t.Errorf("unexpected persisted row: %+v", repo.row)
	}
}

func TestValidatePolicyFields(t *testing.T) {
	cases := []struct {
		name string
		seed func(*models.GeneralSettings)
		want error
	}{
		{"negative minimum", func(s *models.GeneralSettings) { s.ReservationMinAmount = -1 }, ErrInvalidMinAmount},
		{"zero minimum is allowed", func(s *models.GeneralSettings) { s.ReservationMinAmount = 0 }, nil},
		{"reservation window too short", func(s *models.GeneralSettings) { s.ReservationDueDays = 0 }, ErrInvalidPaymentWindow},
		{"down payment window too long", func(s *models.GeneralSettings) { s.DownPaymentDueDays = 366 }, ErrInvalidPaymentWindow},
		{"reminder lead time too high", func(s *models.GeneralSettings) { s.UpcomingReminderDays = 31 }, ErrInvalidReminderDays},
		{"reminder lead time zero is allowed", func(s *models.GeneralSettings) { s.UpcomingReminderDays = 0 }, nil},
		{"currency with two letters", func(s *models.GeneralSettings) { s.DefaultCurrency = "HN" }, ErrInvalidDefaultCurrency},
		{"lowercase currency", func(s *models.GeneralSettings) { s.DefaultCurrency = "hnl" }, ErrInvalidDefaultCurrency},
		{"unsupported locale", func(s *models.GeneralSettings) { s.DefaultLocale = "fr" }, ErrInvalidDefaultLocale},
		{"invalid timezone", func(s *models.GeneralSettings) { s.Timezone = "Not/AZone" }, ErrInvalidTimezone},
		{"down payment before reservation", func(s *models.GeneralSettings) {
			s.ReservationDueDays = 5
			s.DownPaymentDueDays = 3
		}, ErrInvalidPaymentWindow},
		{"with-reservation before down payment", func(s *models.GeneralSettings) {
			s.DownPaymentDueDays = 10
			s.DownPaymentDueDaysWithReservation = 7
		}, ErrInvalidPaymentWindow},
		{"prima minimum not below maximum", func(s *models.GeneralSettings) {
			s.DownPaymentMinPercent = 90
			s.DownPaymentMaxPercent = 80
		}, ErrInvalidPercentRange},
		{"prima minimum zero", func(s *models.GeneralSettings) { s.DownPaymentMinPercent = 0 }, ErrInvalidPercentRange},
		{"default prima below the minimum", func(s *models.GeneralSettings) { s.DownPaymentDefaultPercent = 5 }, ErrInvalidDownPaymentDefault},
		{"default prima above the maximum", func(s *models.GeneralSettings) { s.DownPaymentDefaultPercent = 90 }, ErrInvalidDownPaymentDefault},
		{"default prima zero", func(s *models.GeneralSettings) { s.DownPaymentDefaultPercent = 0 }, ErrInvalidDownPaymentDefault},
		{"prima maximum above one hundred", func(s *models.GeneralSettings) { s.DownPaymentMaxPercent = 101 }, ErrInvalidPercentRange},
		{"reserve percent zero", func(s *models.GeneralSettings) { s.ReservationMinPercent = 0 }, ErrInvalidReservationPercent},
		{"reserve percent above one hundred", func(s *models.GeneralSettings) { s.ReservationMinPercent = 150 }, ErrInvalidReservationPercent},
		{"term minimum below one", func(s *models.GeneralSettings) { s.PaymentTermMin = 0 }, ErrInvalidPaymentTermRange},
		{"term minimum above maximum", func(s *models.GeneralSettings) {
			s.PaymentTermMin = 30
			s.PaymentTermMax = 24
		}, ErrInvalidPaymentTermRange},
		{"bank window zero", func(s *models.GeneralSettings) { s.BankPaymentDueMonths = 0 }, ErrInvalidPaymentWindow},
		{"bank window too long", func(s *models.GeneralSettings) { s.BankPaymentDueMonths = 101 }, ErrInvalidPaymentWindow},
		{"cash months above the ceiling", func(s *models.GeneralSettings) { s.CashPaymentDueMonths = 101 }, ErrInvalidCashPaymentWindow},
		{"cash months below one", func(s *models.GeneralSettings) { s.CashPaymentDueMonths = 0 }, ErrInvalidCashPaymentWindow},
		{"negative reservation target", func(s *models.GeneralSettings) { s.ReservationTargetAmount = -1 }, ErrInvalidReservationTarget},
		{"zero reservation target is allowed", func(s *models.GeneralSettings) { s.ReservationTargetAmount = 0 }, nil},
		{"negative financing markup", func(s *models.GeneralSettings) { s.DirectFinancingMarkupPercent = -1 }, ErrInvalidFinancingMarkup},
		{"zero financing markup is allowed", func(s *models.GeneralSettings) { s.DirectFinancingMarkupPercent = 0 }, nil},
		{"financing markup above one hundred", func(s *models.GeneralSettings) { s.DirectFinancingMarkupPercent = 101 }, ErrInvalidFinancingMarkup},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := models.DefaultGeneralSettings()
			tc.seed(settings)
			if err := validateGeneralSettings(settings); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}

	// A valid policy passes and the defaults satisfy the ordering.
	if err := validateGeneralSettings(withPolicyDefaults(models.GeneralSettings{ReservationHoldHours: 48})); err != nil {
		t.Errorf("default policy rejected: %v", err)
	}
	valid := models.DefaultGeneralSettings()
	valid.ReservationDueDays = 3
	valid.DownPaymentDueDays = 3
	valid.DownPaymentDueDaysWithReservation = 3
	if err := validateGeneralSettings(valid); err != nil {
		t.Errorf("equal windows rejected: %v", err)
	}

	// The bank window stands on its own: it may be shorter than the prima
	// windows because the schedule floors it at the prima date, not here.
	bankWindow := models.DefaultGeneralSettings()
	bankWindow.BankPaymentDueMonths = 6
	if err := validateGeneralSettings(bankWindow); err != nil {
		t.Errorf("bank window of 6 months rejected: %v", err)
	}

	// The cash window accepts any admin-chosen value inside 1-100.
	cashWindow := models.DefaultGeneralSettings()
	cashWindow.CashPaymentDueMonths = 24
	if err := validateGeneralSettings(cashWindow); err != nil {
		t.Errorf("cash window of 24 months rejected: %v", err)
	}
}

func TestSettingsMergeKeepsUnsentFields(t *testing.T) {
	repo := &stubGeneralSettingsRepository{
		row: func() *models.GeneralSettings {
			row := models.DefaultGeneralSettings()
			row.SupportEmail = "soporte@fintera.test"
			row.LegalName = "Empresa S.A."
			row.TermsContentES = termsPointer("<p>Términos</p>")
			row.ReservationHoldHours = 72
			row.ReservationMinAmount = 25000
			row.ReservationDueDays = 3
			row.DownPaymentDueDays = 3
			row.DownPaymentDueDaysWithReservation = 3
			return row
		}(),
	}
	service := NewGeneralSettingsService(repo, nil)

	// Only the reservation hold is sent: every other field survives.
	hold := 48
	settings, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		ReservationHoldHours: &hold,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings.ReservationHoldHours != 48 {
		t.Errorf("hold = %d, want 48", settings.ReservationHoldHours)
	}
	if settings.SupportEmail != "soporte@fintera.test" {
		t.Errorf("support email was erased: %q", settings.SupportEmail)
	}
	if settings.LegalName != "Empresa S.A." {
		t.Errorf("legal name was erased: %q", settings.LegalName)
	}
	if settings.ReservationMinAmount != 25000 {
		t.Errorf("minimum was erased: %v", settings.ReservationMinAmount)
	}
	if settings.ReservationDueDays != 3 || settings.DownPaymentDueDays != 3 || settings.DownPaymentDueDaysWithReservation != 3 {
		t.Errorf("payment windows were erased: %d/%d/%d", settings.ReservationDueDays, settings.DownPaymentDueDays, settings.DownPaymentDueDaysWithReservation)
	}
	if settings.TermsContentES == nil || strings.Contains(*settings.TermsContentES, "Términos") == false {
		t.Errorf("terms content was erased: %v", settings.TermsContentES)
	}
}

func TestFinancingPolicyDefaultsAndPartialUpdate(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })

	repo := &stubGeneralSettingsRepository{}
	service := NewGeneralSettingsService(repo, nil)

	settings, err := service.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if settings.ReservationTargetAmount != models.DefaultReservationTargetAmount {
		t.Errorf("reservation target = %v, want %v", settings.ReservationTargetAmount, models.DefaultReservationTargetAmount)
	}
	if settings.DirectFinancingMarkupPercent != models.DefaultDirectFinancingMarkupPercent {
		t.Errorf("markup = %v, want %v", settings.DirectFinancingMarkupPercent, models.DefaultDirectFinancingMarkupPercent)
	}

	// Saving only the markup keeps every other stored value.
	markup := 15.0
	updated, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		DirectFinancingMarkupPercent: &markup,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.DirectFinancingMarkupPercent != 15 {
		t.Errorf("markup = %v, want 15", updated.DirectFinancingMarkupPercent)
	}
	if updated.ReservationTargetAmount != models.DefaultReservationTargetAmount {
		t.Errorf("reservation target was erased: %v", updated.ReservationTargetAmount)
	}
	if policy := models.SettingsPolicySnapshot(); policy.DirectFinancingMarkupPercent != 15 {
		t.Errorf("policy markup = %v, want 15", policy.DirectFinancingMarkupPercent)
	}

	// Invalid values are rejected without changing the row.
	before := *repo.row
	invalidTarget := -1.0
	if _, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		ReservationTargetAmount: &invalidTarget,
	}); !errors.Is(err, ErrInvalidReservationTarget) {
		t.Fatalf("error = %v, want %v", err, ErrInvalidReservationTarget)
	}
	if repo.row.ReservationTargetAmount != before.ReservationTargetAmount {
		t.Errorf("stored target changed after a rejected update")
	}

	invalidMarkup := 101.0
	if _, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		DirectFinancingMarkupPercent: &invalidMarkup,
	}); !errors.Is(err, ErrInvalidFinancingMarkup) {
		t.Fatalf("error = %v, want %v", err, ErrInvalidFinancingMarkup)
	}
	if repo.row.DirectFinancingMarkupPercent != before.DirectFinancingMarkupPercent {
		t.Errorf("stored markup changed after a rejected update")
	}
}

func TestSettingsMergeClearsAFieldExplicitly(t *testing.T) {
	repo := &stubGeneralSettingsRepository{
		row: func() *models.GeneralSettings {
			row := models.DefaultGeneralSettings()
			row.LegalName = "Empresa S.A."
			row.TermsContentES = termsPointer("<p>Términos</p>")
			return row
		}(),
	}
	service := NewGeneralSettingsService(repo, nil)

	empty := ""
	settings, err := service.Update(context.Background(), 1, &models.GeneralSettingsPatch{
		LegalName:      &empty,
		TermsContentES: &empty,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings.LegalName != "" {
		t.Errorf("legal name = %q, want empty", settings.LegalName)
	}
	if settings.TermsContentES != nil {
		t.Errorf("terms content = %v, want nil", settings.TermsContentES)
	}
}

func TestUpdateRefreshesThePolicySnapshot(t *testing.T) {
	previous := models.SettingsPolicySnapshot()
	t.Cleanup(func() { models.SetSettingsPolicy(previous) })

	repo := &stubGeneralSettingsRepository{
		row: func() *models.GeneralSettings {
			row := models.DefaultGeneralSettings()
			row.ReservationHoldHours = 72
			row.ReservationMinAmount = 25000
			row.ReservationDueDays = 3
			row.DownPaymentDueDays = 3
			row.DownPaymentDueDaysWithReservation = 3
			return row
		}(),
	}
	service := NewGeneralSettingsService(repo, nil)

	if _, err := service.Get(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	policy := models.SettingsPolicySnapshot()
	if policy.HoldHours != 72 || policy.MinAmount != 25000 {
		t.Errorf("policy = %+v, want hold 72 and minimum 25000", policy)
	}
	if policy.ReservationDueDays != 3 || policy.DownPaymentDueDays != 3 || policy.DownPaymentDueDaysWithReservation != 3 {
		t.Errorf("policy windows = %d/%d/%d, want 3/3/3", policy.ReservationDueDays, policy.DownPaymentDueDays, policy.DownPaymentDueDaysWithReservation)
	}
}

func TestSanitizeTermsContentPreservesLegacyPlainText(t *testing.T) {
	legacy := "Primer párrafo con\rsalto.\n\nSegundo párrafo con 3 < 5."
	clean := sanitizeTermsContent(&legacy)
	if clean == nil {
		t.Fatal("expected legacy content to survive sanitization")
	}
	if !strings.Contains(*clean, "Primer párrafo") || !strings.Contains(*clean, "Segundo párrafo") {
		t.Errorf("legacy text lost: %q", *clean)
	}
	if !strings.Contains(*clean, "\n\n") {
		t.Errorf("paragraph breaks lost: %q", *clean)
	}
}

// termsPointer returns a pointer to the given string, for test fixtures.
func termsPointer(value string) *string { return &value }

// withPolicyDefaults fills the policy fields a fixture leaves at zero, so the
// validation rules that require a configured policy pass.
func withPolicyDefaults(s models.GeneralSettings) *models.GeneralSettings {
	def := models.DefaultGeneralSettings()
	s.ReservationMinAmount = def.ReservationMinAmount
	s.ReservationDueDays = def.ReservationDueDays
	s.DownPaymentDueDays = def.DownPaymentDueDays
	s.DownPaymentDueDaysWithReservation = def.DownPaymentDueDaysWithReservation
	s.BankPaymentDueMonths = def.BankPaymentDueMonths
	s.CashPaymentDueMonths = def.CashPaymentDueMonths
	s.DownPaymentMinPercent = def.DownPaymentMinPercent
	s.DownPaymentDefaultPercent = def.DownPaymentDefaultPercent
	s.DownPaymentMaxPercent = def.DownPaymentMaxPercent
	s.PaymentTermMin = def.PaymentTermMin
	s.PaymentTermMax = def.PaymentTermMax
	s.ReservationMinPercent = def.ReservationMinPercent
	s.UpcomingReminderDays = def.UpcomingReminderDays
	s.DefaultCurrency = def.DefaultCurrency
	s.DefaultLocale = def.DefaultLocale
	s.Timezone = def.Timezone
	return &s
}
