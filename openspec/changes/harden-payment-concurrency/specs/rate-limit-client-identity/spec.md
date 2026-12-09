## Purpose

Make the per-IP rate limits on public endpoints resistant to spoofing and keep
them cheap under load, so guest reservation and catalog limits cannot be
bypassed by rotating forwarding headers and do not stall requests when many
clients are active.

## ADDED Requirements

### Requirement: Client identity uses only trusted proxies

The client address used for rate limiting SHALL be derived from forwarding
headers only when the immediate peer is in the configured trusted-proxy list.
For a trusted peer the limiter SHALL use `X-Real-IP` when it parses as an IP
address (the header Railway's public edge overwrites and recommends for
client-IP rate limiting), then fall back to the engine's `X-Forwarded-For`
resolution, and only then to the peer address. For any other peer the
immediate peer address SHALL be used and both headers SHALL be ignored.

#### Scenario: Spoofed forwarding header from an untrusted peer

- **GIVEN** a request from an untrusted address with a forged `X-Forwarded-For` or `X-Real-IP` header
- **WHEN** the rate limit is evaluated
- **THEN** the limit is counted against the peer's actual address, not the forged value

#### Scenario: Request through a trusted proxy

- **GIVEN** a request from a configured trusted proxy whose `X-Real-IP` and `X-Forwarded-For` carry different client addresses
- **WHEN** the rate limit is evaluated
- **THEN** the limit is counted against the `X-Real-IP` client address

#### Scenario: Trusted proxy without a usable X-Real-IP

- **GIVEN** a request from a configured trusted proxy with an invalid or missing `X-Real-IP`
- **WHEN** the rate limit is evaluated
- **THEN** the engine resolves `X-Forwarded-For`, falling back to the peer address

### Requirement: Rate-limit state is cleaned up off the request path

Expired rate-limit entries SHALL be removed by a periodic cleanup, not by a scan
during request handling, and request latency SHALL NOT grow with the number of
tracked clients.

#### Scenario: Many active clients

- **GIVEN** more than 10,000 tracked clients within their windows
- **WHEN** new requests arrive
- **THEN** each request completes without scanning all tracked clients
