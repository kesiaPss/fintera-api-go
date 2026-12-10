## Context

`PublicCatalogService` builds the privacy-safe lot payloads consumed by the
customer portal. Those payloads already expose name, status, dimensions, area,
price, boundaries, unit and photos, but not the stored `Lot.Address`, even
though the authenticated `LotResponse` exposes it.

## Goals / Non-Goals

**Goals:**

- Return the lot address from both public lot endpoints.
- Keep the payload privacy-safe and backwards compatible (additive field).

**Non-Goals:**

- No database migration; `lots.address` already exists.
- No change to the authenticated admin lot payload.

## Decisions

- Add `Address *string` to `PublicLotResponse` and copy `lot.Address`, so an
  unset address is serialized as `null` and the field is additive for clients.
- Both list and detail endpoints share `publicLotResponse`, so one change
  covers them.

## Risks / Trade-offs

- [Exposing an address publicly] → the project-level address is already public
  in the catalog, and lot addresses are property locations, not personal data;
  no admin-only fields are added.
