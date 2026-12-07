## Context

`GenerateSchedule` branches once for bank/cash and then for direct. The
bank/cash branch requires `max_payment_date`, creates the reservation payment
and one `full` payment of `amount − reserve`, ignoring `DownPayment`. The
direct branch already implements the canonical rule: the reservation is an
advance on the prima, the prima balance is due after signing and the
installments amortize `amount − prima`.

`ContractService.Approve` persists the `approved` status (FSM + repo update +
ledger entry) **before** calling `GenerateSchedule`. When generation fails
(bank without a date), the contract is already `approved` in the database and
the retry is rejected by the FSM with "contract cannot be approved in current
state".

`ValidateContractPricing` returns early for bank/cash, so nothing validates
their amounts. The public preview endpoint (`/public/financing/preview`)
reuses `GenerateSchedule` and requires `max_payment_date` for bank/cash.

Policy inputs already available: `DownPaymentMinPercent`,
`DownPaymentMaxPercent`, `ReservationMinPercent`, `ReservationMinAmount`,
`DownPaymentDueDays`, `DownPaymentDueDaysWithReservation`,
`ReservationDueDays`.

## Goals / Non-Goals

**Goals:**
- One canonical pricing rule per modality, shared by schedule, preview and
  pricing validation.
- Bank contracts carry and charge a prima; cash mirrors bank once it
  declares one (the customer picks the balance months), and legacy cash with
  no prima keeps the reserve-only plan.
- Approval can never leave an approved contract without a schedule.
- The bank's date is not needed to reserve, only to know when the balance is
  due; a provisional date keeps the flow unblocked and it stays editable.

**Non-Goals:**
- Bank integrations or automatic disbursement detection.
- Changing the direct-financing behavior (it is correct today).
- Changing the deployment settings model (a new field is added, but the
  pricing/percent settings stay untouched).
- Editing the schedule of approved direct contracts.

## Decisions

1. **Split the bank/cash branch in `GenerateSchedule`.**
   Cash with a prima: reservation + `down_payment` (prima − reserve) + one
   `full` payment of `amount − prima` (the customer's months decide the date).
   Cash without a prima: reservation + one `full` payment of `amount − reserve`.
   Bank: reservation + `down_payment` of `prima − reserve` (when positive,
   due after `DownPaymentDueDaysWithReservation`) + one `full` payment of
   `amount − prima` due on `max_payment_date`.
   Alternative considered: keep one branch and treat `DownPayment` as
   `reserve` for cash — rejected because the bank's three-row plan needs its
   own branch anyway.

2. **Zero-prima bank contracts stay valid.** Legacy bank contracts created
   before this change have `down_payment = 0`; the branch falls back to the
   current two-row plan when the prima is zero, so no data migration is
   needed and approval of existing contracts keeps working.

3. **Pricing validation extends to bank.** `ValidateContractPricing` applies
   the prima window and the reserve-per-prima rule to bank contracts that
   declare a prima (`down_payment > 0`). Cash validates only the reserve
   range against the derived policy prima. Contracts that declare no prima
   (legacy bank) skip the prima checks, matching today's behavior.
   Alternative: validate everything for bank — rejected because it would
   break legacy contracts on every schedule-affecting PATCH.

4. **Provisional bank date.** When approving a bank contract with no
   `max_payment_date`, the service sets it to `now +
   BankPaymentDueMonths` (the new finance setting, 1–100 months, default
   90 — never shorter than the prima window) and stores it, so the full
   payment has a concrete due date and the admin can correct it later.
   Alternative: block approval until the date is registered — rejected
   because it re-creates the stuck-approval experience the user hit. The
   earlier attempt reused `DownPaymentDueDaysWithReservation` (21 days), which
   made a bank balance due alongside the prima; a dedicated, longer window
   matches how bank credits actually disburse.

5. **Approval ordering.** `Approve` runs the FSM transition in memory,
   generates the schedule, and only then persists status, ledger and
   payments. If generation fails, nothing is written and the retry is a
   first approval. Alternative: a DB transaction — same outcome, higher
   refactor cost in the repository layer; the reorder achieves the invariant
   without touching `repo` interfaces.

6. **Rescheduling on date change.** A dedicated service method updates the
   contract's `max_payment_date` and moves **only** pending `full` payments
   to the new date. The update handler allows the field for approved bank
   contracts (today it rejects schedule-affecting fields once approved) while
   keeping reserve/prima/term edits restricted to pending states.

7. **Repair action.** `POST /api/v1/projects/{p}/lots/{l}/contracts/{id}/schedule/repair`
   (admin only, audit-logged) regenerates missing payments: it keeps the
   reservation payment, applies the provisional bank date when needed and
   skips any payment type that already exists as pending/paid. The admin UI
   surfaces it; the same service method is callable from a one-off script.

8. **Preview.** No input changes; the bank preview now returns three rows and
   the summary reports `financed = price − prima`, `prima_balance = prima −
   reserve`. Cash preview keeps two rows with `financed = price − reserve`.

## Risks / Trade-offs

- [Approved legacy bank contracts become three-row plans only when a prima is
  present] → zero-prima contracts keep the two-row plan; no migration.
- [Provisional dates can be mistaken for real bank commitments] → the value
  comes from an existing policy setting and stays editable; the UI copy says
  the bank confirms the date.
- [Reordered approval changes failure modes] → covered by tests that assert
  the contract status after a forced schedule failure.
- [Repair duplicates if run concurrently] → the method skips payment types
  that already exist and is admin-only; idempotent by construction.

## Migration Plan

1. Deploy the API. The migration adds `bank_payment_due_months` (default 4).
   New approvals use the new schedule; existing contracts and payments are
   untouched.
2. After deploy, run the repair action for approved contracts without a
   schedule (at least the bank contract that triggered this change). Existing
   bank contracts with a 21-day provisional date keep it until the admin edits
   the payment date from the contract detail.
3. Rollback: the schedule code is additive per modality; reverting restores
   the previous behavior with no data cleanup (payments created under the new
   rules remain valid rows). The migration has a paired down file.
