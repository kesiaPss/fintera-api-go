## Purpose

Ensure that each scheduled background job runs on at most one application
replica at a time, so duplicated tickers do not double-send notifications,
double-accrue interest or double-cancel reservations when the service is scaled
horizontally.

## ADDED Requirements

### Requirement: One replica runs a scheduled job per tick

Before a scheduled job runs, the process SHALL acquire an exclusive lock keyed
by the job name. A replica that cannot acquire the lock SHALL skip that tick
without running the job.

#### Scenario: Two replicas tick at the same time

- **GIVEN** two replicas with the same scheduled job
- **WHEN** both reach the same tick
- **THEN** exactly one replica runs the job
- **AND** the other replica logs that it skipped the tick

#### Scenario: Lock holder crashes

- **GIVEN** a replica that holds a job lock and then loses its database connection
- **WHEN** the next tick occurs on another replica
- **THEN** the other replica acquires the lock and runs the job

### Requirement: Lock is released when the job ends

The lock SHALL be released when the job returns, whether it succeeded or failed,
and SHALL NOT remain held after graceful shutdown.

#### Scenario: Job fails

- **GIVEN** a job that returns an error
- **WHEN** the run ends
- **THEN** the lock is released and the next tick can acquire it
