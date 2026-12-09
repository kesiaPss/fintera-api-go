package models

import (
	"testing"
	"time"
)

func TestPaymentToResponseExposesTheReceiptBank(t *testing.T) {
	bankID := uint(3)
	bankName := "BAC Credomatic"
	response := (&Payment{ID: 1, BankID: &bankID, BankName: &bankName}).ToResponse()
	if response.BankID == nil || *response.BankID != bankID {
		t.Errorf("bank_id = %v, want %d", response.BankID, bankID)
	}
	if response.BankName == nil || *response.BankName != bankName {
		t.Errorf("bank_name = %v, want %q", response.BankName, bankName)
	}

	legacy := (&Payment{ID: 2}).ToResponse()
	if legacy.BankID != nil || legacy.BankName != nil {
		t.Errorf("legacy bank fields = %v / %v, want nulls", legacy.BankID, legacy.BankName)
	}
}

func TestPaymentToResponseIncludesContractGUID(t *testing.T) {
	payment := &Payment{
		ID:         1,
		ContractID: 7,
		Amount:     1000,
		Contract: Contract{
			ID:     7,
			GUID:   "contract-guid-1234",
			Status: ContractStatusApproved,
		},
	}

	resp := payment.ToResponse()

	if resp.ContractGUID != "contract-guid-1234" {
		t.Fatalf("ContractGUID = %q, want %q", resp.ContractGUID, "contract-guid-1234")
	}
}

func TestPaymentToResponseOmitsContractGUIDWithoutContract(t *testing.T) {
	resp := (&Payment{ID: 2, ContractID: 9, Amount: 100}).ToResponse()

	if resp.ContractGUID != "" {
		t.Fatalf("ContractGUID = %q, want empty", resp.ContractGUID)
	}
}

func TestPaymentIsCancelled(t *testing.T) {
	payment := &Payment{Status: PaymentStatusCancelled}
	if !payment.IsCancelled() {
		t.Fatal("cancelled payment must report IsCancelled")
	}

	for _, status := range []string{
		PaymentStatusPending,
		PaymentStatusSubmitted,
		PaymentStatusPaid,
		PaymentStatusRejected,
		PaymentStatusReadjustment,
	} {
		payment.Status = status
		if payment.IsCancelled() {
			t.Errorf("IsCancelled(%q) = true, want false", status)
		}
	}
}

func TestPaymentEffectivePaidAmount(t *testing.T) {
	declared := 41200.0
	interest := 1200.0
	payment := &Payment{Amount: 40000, InterestAmount: &interest}

	if got := payment.EffectivePaidAmount(50000); got != 50000 {
		t.Fatalf("requested amount = %v, want 50000", got)
	}

	payment.DeclaredAmount = &declared
	if got := payment.EffectivePaidAmount(0); got != declared {
		t.Fatalf("declared amount = %v, want %v", got, declared)
	}

	payment.DeclaredAmount = nil
	if got := payment.EffectivePaidAmount(0); got != 41200 {
		t.Fatalf("expected total = %v, want 41200", got)
	}
}

func TestPaymentEffectivePaymentDate(t *testing.T) {
	declared := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	payment := &Payment{PaymentDate: &declared}
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

	if got := payment.EffectivePaymentDate(now); !got.Equal(declared) {
		t.Fatalf("payment date = %v, want declared %v", got, declared)
	}

	payment.PaymentDate = nil
	if got := payment.EffectivePaymentDate(now); !got.Equal(now) {
		t.Fatalf("payment date = %v, want now %v", got, now)
	}
}
