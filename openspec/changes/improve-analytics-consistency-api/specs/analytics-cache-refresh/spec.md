## Purpose

Keeps analytics caching lazy and on-demand: entries are computed when an
unfiltered request arrives, never pre-warmed on a schedule that no longer has
readers.

## ADDED Requirements

### Requirement: No scheduled analytics cache pre-warm

The API SHALL NOT run a scheduled job that recomputes analytics cache
entries. Unfiltered analytics requests SHALL continue to populate and read
the cache on demand with the existing TTL.

#### Scenario: Fresh process without requests

- **WHEN** the API has been running for an hour without analytics requests
- **THEN** no analytics refresh job has executed and `analytics_cache` holds
  no rows written by a scheduler

#### Scenario: Unfiltered request still caches

- **WHEN** an unfiltered `GET /analytics/overview` completes
- **THEN** its result is stored under the overview cache key and a repeat
  request within the TTL is served from it

#### Scenario: Filtered request bypasses cache

- **WHEN** the request carries `start_date`/`end_date` or `year`
- **THEN** the response is computed fresh and does not read or write cache
