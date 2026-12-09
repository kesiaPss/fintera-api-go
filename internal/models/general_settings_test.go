package models

import (
	"testing"
	"time"
)

func TestHoldExpiresAtUsesConfiguredHours(t *testing.T) {
	previous := SettingsPolicySnapshot()
	t.Cleanup(func() { restorePolicy(t, previous.HoldHours) })

	// The stored wall clock is 08:00; the expiry is that wall clock plus the
	// hold, regardless of which zone the process runs in.
	created := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	stored := time.Date(2026, 11, 10, 8, 0, 0, 0, time.Local)

	setHoldHours(t, 48)
	if got, want := HoldExpiresAt(created), stored.Add(48*time.Hour); !got.Equal(want) {
		t.Errorf("48h expiry = %v, want %v", got, want)
	}

	setHoldHours(t, 72)
	if got, want := HoldExpiresAt(created), stored.Add(72*time.Hour); !got.Equal(want) {
		t.Errorf("72h expiry = %v, want %v", got, want)
	}

	// An invalid hold falls back to the deployment default, not to the last
	// value: the service validates before storing, so the model only has to
	// guarantee a usable duration.
	setHoldHours(t, 0)
	if got := ReservationHoldHours(); got != DefaultReservationHoldHours {
		t.Errorf("invalid hold should fall back to the default, got %d", got)
	}
}

// setHoldHours updates the process-wide policy for the test and restores it.
func setHoldHours(t *testing.T, hours int) {
	t.Helper()
	policy := SettingsPolicySnapshot()
	policy.HoldHours = hours
	SetSettingsPolicy(policy)
}

func restorePolicy(t *testing.T, hours int) {
	t.Helper()
	setHoldHours(t, hours)
}

func TestFinancingPolicyDefaults(t *testing.T) {
	defaults := DefaultGeneralSettings()
	if defaults.ReservationTargetAmount != DefaultReservationTargetAmount {
		t.Errorf("reservation target = %v, want %v", defaults.ReservationTargetAmount, DefaultReservationTargetAmount)
	}
	if defaults.DirectFinancingMarkupPercent != DefaultDirectFinancingMarkupPercent {
		t.Errorf("markup = %v, want %v", defaults.DirectFinancingMarkupPercent, DefaultDirectFinancingMarkupPercent)
	}
	if policy := defaults.ToPolicy(); policy.ReservationTargetAmount != DefaultReservationTargetAmount ||
		policy.DirectFinancingMarkupPercent != DefaultDirectFinancingMarkupPercent {
		t.Errorf("policy defaults = %+v", policy)
	}
	if response := defaults.ToResponse(); response.ReservationTargetAmount != DefaultReservationTargetAmount ||
		response.DirectFinancingMarkupPercent != DefaultDirectFinancingMarkupPercent {
		t.Errorf("response defaults = %+v", response)
	}
}

func TestFinancingPolicyKeepsAnExplicitZeroMarkup(t *testing.T) {
	settings := DefaultGeneralSettings()
	settings.DirectFinancingMarkupPercent = 0
	if got := settings.ToResponse().DirectFinancingMarkupPercent; got != 0 {
		t.Errorf("response markup = %v, want an explicit 0", got)
	}
	if got := settings.ToPolicy().DirectFinancingMarkupPercent; got != 0 {
		t.Errorf("policy markup = %v, want an explicit 0", got)
	}

	settings.DirectFinancingMarkupPercent = 140
	if got := settings.ToPolicy().DirectFinancingMarkupPercent; got != DefaultDirectFinancingMarkupPercent {
		t.Errorf("out-of-range markup = %v, want the default", got)
	}
}

func TestPrimaDefaultPercentClampsIntoTheConfiguredRange(t *testing.T) {
	// A row predating the column falls back to 50 inside the stored window.
	legacy := DefaultGeneralSettings()
	legacy.DownPaymentDefaultPercent = 0
	legacy.DownPaymentMinPercent = 60
	legacy.DownPaymentMaxPercent = 80
	if got := legacy.ToResponse().DownPaymentDefaultPercent; got != 60 {
		t.Errorf("legacy default = %v, want 60 (clamped to the minimum)", got)
	}
	if got := legacy.ToPolicy().DownPaymentDefaultPercent; got != 60 {
		t.Errorf("legacy policy default = %v, want 60", got)
	}

	above := DefaultGeneralSettings()
	above.DownPaymentDefaultPercent = 95
	if got := above.ToResponse().DownPaymentDefaultPercent; got != 80 {
		t.Errorf("above-range default = %v, want 80 (clamped to the maximum)", got)
	}

	kept := DefaultGeneralSettings()
	kept.DownPaymentDefaultPercent = 40
	if got := kept.ToPolicy().DownPaymentDefaultPercent; got != 40 {
		t.Errorf("in-range default = %v, want 40", got)
	}
}
