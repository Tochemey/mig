// BSD 3-Clause License
//
// Copyright (c) 2026 Arsene Tochemey Gandote
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are met:
//
// 1. Redistributions of source code must retain the above copyright notice, this
//    list of conditions and the following disclaimer.
//
// 2. Redistributions in binary form must reproduce the above copyright notice,
//    this list of conditions and the following disclaimer in the documentation
//    and/or other materials provided with the distribution.
//
// 3. Neither the name of the copyright holder nor the names of its
//    contributors may be used to endorse or promote products derived from
//    this software without specific prior written permission.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
// AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
// IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
// DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
// FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
// DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
// SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
// CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
// OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
// OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
//

// Package leaser drives the lease and ledger packages from a cold start, so
// tests can race, freeze and kill actual processes.
//
// It is a fixture rather than a mock: everything it calls is production code.
// It stands in for the executor, which does not exist yet.
package leaser

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver

	"github.com/tochemey/mig/internal/crash"
	"github.com/tochemey/mig/internal/lease"
	"github.com/tochemey/mig/internal/ledger"
)

// Markers printed on stdout, which tests synchronise on rather than sleeping.
const (
	// MarkerAcquired is followed by the fence token.
	MarkerAcquired = "leaser: acquired fence="

	// MarkerClaimed reports the first fenced ledger write.
	MarkerClaimed = "leaser: claimed"

	// MarkerCommitted reports the final fenced ledger write.
	MarkerCommitted = "leaser: committed"

	// MarkerReleased reports a clean handback.
	MarkerReleased = "leaser: released"

	// MarkerLocked reports that another runner holds the lease.
	MarkerLocked = "leaser: locked"

	// MarkerFenced reports that a write was rejected by the fence.
	MarkerFenced = "leaser: fenced"
)

// Exit codes, distinct so that "another runner held the lease" and "this
// runner was superseded" can be told apart.
const (
	// ExitOK means the run completed and released the lease.
	ExitOK = 0

	// ExitError means something unrelated to leasing went wrong.
	ExitError = 1

	// ExitFenced means a ledger write was rejected: this runner was superseded.
	ExitFenced = 3

	// ExitLocked means the lease was held by another runner.
	ExitLocked = 4
)

// controlConns caps the control pool. Ledger and lease traffic stay on their
// own pool so a saturated work pool cannot starve the heartbeat.
const controlConns = 2

// Config parameterises [Run].
type Config struct {
	// DSN is the only state carried across a restart; everything else the
	// runner must rediscover.
	DSN string

	// MigrationID is the ledger row this run writes.
	MigrationID string

	// TTL is the lease validity window.
	TTL time.Duration

	// Hold is how long to keep the lease after claiming it, standing in for the
	// work the executor will do.
	Hold time.Duration

	// OnLocked selects waiting or failing when another runner holds the lease.
	OnLocked lease.OnLocked

	// WaitTimeout bounds waiting for a held lease.
	WaitTimeout time.Duration
}

// Run performs one leased run and returns the process exit code, reporting
// progress through out.
func Run(ctx context.Context, cfg Config, out func(string)) int {
	db, err := sql.Open("pgx", cfg.DSN)
	if err != nil {
		out(fmt.Sprintf("leaser: open: %v", err))
		return ExitError
	}

	db.SetMaxOpenConns(controlConns)

	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			out(fmt.Sprintf("leaser: close: %v", closeErr))
		}
	}()

	if err := ledger.EnsureSchema(ctx, db); err != nil {
		out(fmt.Sprintf("leaser: ensure schema: %v", err))
		return ExitError
	}

	crash.At(crash.BeforeLeaseAcquire)

	held, err := acquire(ctx, db, cfg)
	if err != nil {
		if errors.Is(err, lease.ErrLocked) {
			out(MarkerLocked)
			return ExitLocked
		}

		out(fmt.Sprintf("leaser: acquire: %v", err))

		return ExitError
	}

	crash.At(crash.AfterLeaseAcquire)
	out(fmt.Sprintf("%s%d", MarkerAcquired, held.Fence().Token))

	return hold(ctx, db, cfg, held, out)
}

// acquire takes the lease with the configured contention policy.
func acquire(ctx context.Context, db *sql.DB, cfg Config) (*lease.Lease, error) {
	return lease.Acquire(ctx, db, lease.Config{
		Owner:       lease.NewOwner(),
		TTL:         cfg.TTL,
		OnLocked:    cfg.OnLocked,
		WaitTimeout: cfg.WaitTimeout,
	})
}

// hold claims the ledger row, waits, then commits it.
func hold(ctx context.Context, db *sql.DB, cfg Config, held *lease.Lease, out func(string)) int {
	fence := held.Fence()

	work, stop := held.Keepalive(ctx)
	defer stop()

	claim := func(ctx context.Context, tx *sql.Tx) error {
		if err := ledger.UpsertMigration(ctx, tx, cfg.MigrationID, cfg.MigrationID); err != nil {
			return err
		}

		return ledger.SetMigrationStatus(ctx, tx, cfg.MigrationID, ledger.StatusRunning)
	}

	if code := write(work, db, fence, claim, MarkerClaimed, out); code != ExitOK {
		return code
	}

	// Interruptible: losing the lease stops the work rather than being logged.
	select {
	case <-work.Done():
	case <-time.After(cfg.Hold):
	}

	// Deliberately on a context the keepalive cannot cancel, standing in for a
	// runner frozen past its expiry that wakes believing it still owns the
	// lease. A working fence rejects this write.
	final := context.WithoutCancel(ctx)

	commit := func(ctx context.Context, tx *sql.Tx) error {
		return ledger.SetMigrationStatus(ctx, tx, cfg.MigrationID, ledger.StatusSucceeded)
	}

	if code := write(final, db, fence, commit, MarkerCommitted, out); code != ExitOK {
		return code
	}

	crash.At(crash.BeforeLeaseRelease)

	if err := held.Release(final); err != nil {
		out(fmt.Sprintf("leaser: release: %v", err))
		return ExitError
	}

	out(MarkerReleased)

	return ExitOK
}

// write performs one fenced ledger write and maps its outcome to an exit code.
func write(ctx context.Context, db *sql.DB, fence ledger.Fence,
	fn func(context.Context, *sql.Tx) error, marker string, out func(string)) int {
	err := ledger.Write(ctx, db, fence, fn)

	switch {
	case err == nil:
		out(marker)
		return ExitOK

	case errors.Is(err, ledger.ErrFenced):
		out(fmt.Sprintf("%s: %v", MarkerFenced, err))
		return ExitFenced

	default:
		out(fmt.Sprintf("leaser: write: %v", err))
		return ExitError
	}
}
