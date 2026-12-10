package handlers

import (
	"testing"
)

func TestParseMaxPaymentDate(t *testing.T) {
	t.Run("cash requires a date", func(t *testing.T) {
		if _, err := parseMaxPaymentDate("cash", ""); err == nil {
			t.Fatal("expected an error for cash without a date")
		}
	})

	t.Run("bank accepts no date", func(t *testing.T) {
		got, err := parseMaxPaymentDate("bank", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != nil {
			t.Fatalf("date = %v, want nil", got)
		}
	})

	t.Run("bank parses a provided date", func(t *testing.T) {
		got, err := parseMaxPaymentDate("bank", "2099-01-15")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || got.Year() != 2099 || got.Month() != 1 || got.Day() != 15 {
			t.Fatalf("date = %v, want 2099-01-15", got)
		}
	})

	t.Run("direct ignores the date", func(t *testing.T) {
		got, err := parseMaxPaymentDate("direct", "2099-01-15")
		if err != nil || got != nil {
			t.Fatalf("got %v, err %v; want nil, nil", got, err)
		}
	})

	t.Run("past dates are rejected", func(t *testing.T) {
		if _, err := parseMaxPaymentDate("cash", "2000-01-01"); err == nil {
			t.Fatal("expected an error for a past date")
		}
	})

	t.Run("malformed dates are rejected", func(t *testing.T) {
		if _, err := parseMaxPaymentDate("cash", "15/01/2099"); err == nil {
			t.Fatal("expected an error for a malformed date")
		}
	})
}

func TestParseBankDetails(t *testing.T) {
	t.Run("bank stores the id and status", func(t *testing.T) {
		id, status, err := parseBankDetails("bank", " 42 ", " Pre_Qualified ")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id == nil || *id != 42 {
			t.Fatalf("id = %v", id)
		}
		if status == nil || *status != "pre_qualified" {
			t.Fatalf("status = %v", status)
		}
	})

	t.Run("bank allows empty values", func(t *testing.T) {
		id, status, err := parseBankDetails("bank", "", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id != nil || status != nil {
			t.Fatalf("id = %v, status = %v; want nil, nil", id, status)
		}
	})

	t.Run("invalid status is rejected", func(t *testing.T) {
		if _, _, err := parseBankDetails("bank", "1", "maybe"); err == nil {
			t.Fatal("expected an error for an invalid credit status")
		}
	})

	t.Run("invalid ids are rejected", func(t *testing.T) {
		for _, raw := range []string{"abc", "0", "-1"} {
			if _, _, err := parseBankDetails("bank", raw, ""); err == nil {
				t.Fatalf("expected an error for bank_id %q", raw)
			}
		}
	})

	t.Run("non-bank modalities ignore the fields", func(t *testing.T) {
		for _, financingType := range []string{"direct", "cash"} {
			id, status, err := parseBankDetails(financingType, "42", "approved")
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", financingType, err)
			}
			if id != nil || status != nil {
				t.Fatalf("%s: id = %v, status = %v; want nil, nil", financingType, id, status)
			}
		}
	})
}
