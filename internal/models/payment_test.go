package models

import "testing"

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
