## ADDED Requirements

### Requirement: Receipts record the originating bank

Every payment receipt upload SHALL require a bank reference: either a registry
`bank_id` or, when the payer's bank is not in the registry, a free-text
`bank_name` of 1–120 characters. The upload SHALL be rejected with `400` when
neither is present, when both a `bank_id` and a free-text name are sent, or when
the `bank_id` does not exist. When `bank_id` is sent the API SHALL also store the
registry bank's name so historical receipts keep a readable label.

#### Scenario: Upload with a registry bank

- **WHEN** a seller uploads a receipt with `bank_id` set to an existing bank
- **THEN** the receipt is stored with that `bank_id` and the bank's name

#### Scenario: Upload with an "other" bank

- **WHEN** a client uploads a receipt with only `bank_name` set to "Banco del
  Pacífico"
- **THEN** the receipt is stored with `bank_id` null and the supplied name

#### Scenario: Missing bank

- **WHEN** a receipt is uploaded without `bank_id` and without `bank_name`
- **THEN** the request is rejected with `400` and the payment is unchanged

#### Scenario: Both references

- **WHEN** a receipt is uploaded with both `bank_id` and `bank_name`
- **THEN** the request is rejected with `400`

#### Scenario: Unknown bank id

- **WHEN** a receipt is uploaded with a `bank_id` that does not exist
- **THEN** the request is rejected with `400`

### Requirement: Every receipt endpoint enforces the bank

The seller/admin upload, the authenticated contract upload and the public
reservation receipt upload SHALL share the same bank requirement and the same
error shape.

#### Scenario: Public reservation receipt

- **WHEN** a guest uploads the reservation voucher without a bank
- **THEN** the request is rejected with `400` and the reservation stays unsubmitted

#### Scenario: Authenticated client upload

- **WHEN** a customer uploads an installment receipt without a bank
- **THEN** the request is rejected with `400` and the payment stays unchanged

### Requirement: Payment responses expose the bank

Payment responses SHALL include `bank_id` and `bank_name`. The payment listing
SHALL accept a `bank_id` filter. Receipts created before this change SHALL keep
working with null bank fields.

#### Scenario: Receipt bank is visible

- **WHEN** a payment with a stored bank is read
- **THEN** the response includes `bank_id` and the stored `bank_name`

#### Scenario: Legacy receipt

- **WHEN** a payment uploaded before this change is read
- **THEN** it returns null bank fields and no error
