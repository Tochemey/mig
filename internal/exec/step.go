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

package exec

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/tochemey/mig/internal/crash"
	"github.com/tochemey/mig/internal/ledger"
	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/session"
	"github.com/tochemey/mig/internal/step"
	"github.com/tochemey/mig/internal/throttle"
)

// The messages the executor's log records carry. The display in internal/cli
// dispatches on them, so they are spelled once here: a message reworded on
// one side only would stop rendering silently, and nothing would fail.
const (
	MsgStepRunning      = "step running"
	MsgStepDone         = "step done"
	MsgRepairing        = "repairing partial step"
	MsgBackfillResuming = "backfill resuming"
	MsgBackfillProgress = "backfill progress"
)

// The attribute keys on those records, read by the display and by anything
// consuming the JSON logs.
const (
	AttrMigration  = "migration"
	AttrStep       = "step"
	AttrKind       = "kind"
	AttrPosition   = "position"
	AttrTotal      = "total"
	AttrStatus     = "status"
	AttrRepaired   = "repaired"
	AttrError      = "error"
	AttrDurationMS = "duration_ms"
	AttrCursor     = "cursor"
	AttrRows       = "rows"
	AttrAttempts   = "attempts"
)

// The outcomes a closing record reports. A step that failed or succeeded is
// in the ledger's vocabulary; a step the catalog already showed as done is
// skipped, which the ledger has no state for because nothing was applied.
const (
	StatusFailed    = string(ledger.StatusFailed)
	StatusSucceeded = string(ledger.StatusSucceeded)
	StatusSkipped   = "skipped"
)

// setLocalLockTimeout bounds lock waits for one transaction.
//
// Batches run on the work pool rather than on a pinned connection, so the
// timeout is set on the transaction instead of the session. Without it a batch
// blocked on a row lock waits forever, and because Postgres orders lock
// requests, every later query wanting that table queues behind it.
const setLocalLockTimeout = "SELECT set_config('lock_timeout', $1, true)"

// stepRun is one step's execution: what to run, where it runs, and what will be
// reported about it.
type stepRun struct {
	spec    plan.Step
	work    step.Step
	key     ledger.StepKey
	conn    *sql.Conn
	result  StepResult
	started time.Time

	// skipped separates "the catalog already showed the work" from "this run
	// performed it", which the summary encodes in its counters and the closing
	// record has to name directly.
	skipped bool
}

// runStep converges one step.
//
// The order is the product. The catalog is asked first and always; only then
// does the ledger get consulted, and only to decide whether a repair is needed
// before the work is attempted again.
func (e *Executor) runStep(ctx context.Context, migration plan.Migration, spec plan.Step,
	work step.Step, summary *Summary, prog *progress) (err error) {
	run := &stepRun{
		spec:    spec,
		work:    work,
		key:     ledger.StepKey{MigrationID: migration.ID, Index: spec.Index},
		result:  StepResult{Name: spec.Name, Kind: string(spec.Kind)},
		started: time.Now(),
	}

	// Every step is numbered whether or not it runs, so the display counts
	// [2/3] by what the plan holds rather than by what this run worked on.
	prog.position++
	position := prog.position

	// One record per step whatever path it took, so the display and the JSON
	// logs both account for everything the summary will list.
	defer func() {
		e.opts.Log.Info(MsgStepDone,
			AttrMigration, migration.ID, AttrStep, spec.Name, AttrKind, string(spec.Kind),
			AttrPosition, position, AttrTotal, prog.total,
			AttrStatus, doneStatus(run, err), AttrRepaired, run.result.Repaired,
			AttrAttempts, run.result.Attempts,
			AttrDurationMS, time.Since(run.started).Milliseconds())
	}()

	conn, err := e.connect(ctx, migration, spec)
	if err != nil {
		return err
	}

	run.conn = conn

	// A connection that will not go back to the pool is reported: it may still
	// be holding the locks the next step needs.
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("release connection for step %s: %w", run.key, closeErr))
		}
	}()

	// The catalog first, unconditionally.
	done, err := work.Satisfied(ctx, conn)
	if err != nil {
		return e.fail(ctx, run.key, fmt.Errorf("check whether step %s is satisfied: %w", run.key, err))
	}

	if done {
		return e.skip(ctx, run, summary)
	}

	// Announced only once the catalog has said there is work, so a converged
	// database renders as silence rather than as a list of steps not run.
	e.opts.Log.Info(MsgStepRunning,
		AttrMigration, migration.ID, AttrStep, spec.Name, AttrKind, string(spec.Kind),
		AttrPosition, position, AttrTotal, prog.total)

	switch applier := work.(type) {
	case step.TxStep:
		return e.runTxStep(ctx, run, applier, summary)

	case step.NoTxStep:
		return e.runNoTxStep(ctx, run, applier, summary)

	case step.ResumableStep:
		return e.runResumableStep(ctx, run, applier, summary)

	default:
		return fmt.Errorf("step %s: %w", run.key, plan.ErrKindUnsupported)
	}
}

// doneStatus names a step's outcome for its closing record.
func doneStatus(run *stepRun, err error) string {
	switch {
	case err != nil:
		return StatusFailed

	case run.skipped:
		return StatusSkipped

	default:
		return run.result.Status
	}
}

// skip records a step whose work the catalog already shows as done.
func (e *Executor) skip(ctx context.Context, run *stepRun, summary *Summary) error {
	run.skipped = true
	run.result.Status = StatusSucceeded
	summary.skip(run.result, run.started)

	return e.succeed(ctx, run.key)
}

// runTxStep applies a step whose DDL and ledger row commit together.
//
// Nothing is written before the transaction, so a crash part-way through leaves
// the ledger exactly as it was. That is the property the whole shape exists for,
// and it is why this path needs neither a repair nor a postcondition check.
func (e *Executor) runTxStep(ctx context.Context, run *stepRun,
	work step.TxStep, summary *Summary) error {
	// The one place the ledger is allowed to decide. A transactional step's row
	// commits with its DDL, so "succeeded" cannot describe work that did not
	// happen — which is exactly what makes trusting it safe here and nowhere
	// else. Without it, a step whose SQL carries no inferable predicate would
	// re-run on every invocation.
	recorded, err := ledger.LoadStep(ctx, e.control, run.key)

	switch {
	case errors.Is(err, ledger.ErrNotRecorded):
	case err != nil:
		return err
	case recorded.Status == ledger.StatusSucceeded:
		run.skipped = true
		run.result.Status = StatusSucceeded
		run.result.Attempts = recorded.Attempts
		summary.skip(run.result, run.started)

		return nil
	}

	attempt := func(ctx context.Context) error {
		return e.commitTxStep(ctx, run, work)
	}

	if err := session.WithLockRetry(ctx, e.opts.Retry, attempt); err != nil {
		return e.fail(ctx, run.key, err)
	}

	crash.At(crash.AfterCommit)

	run.result.Status = StatusSucceeded
	summary.apply(run.result, run.started)

	return nil
}

// commitTxStep runs one attempt at a transactional step.
//
// The order inside the transaction is the contract: the fence is asserted
// first, the DDL runs, and the ledger row is written last, all before a single
// commit. A refactor that moves the ledger write outside this function reopens
// the window that transactional steps exist to avoid.
func (e *Executor) commitTxStep(ctx context.Context, run *stepRun, work step.TxStep) (err error) {
	tx, err := run.conn.BeginTx(ctx, ledger.TxOptions())
	if err != nil {
		return fmt.Errorf("begin transaction for step %s: %w", run.key, err)
	}

	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("roll back step %s: %w", run.key, rollbackErr))
		}
	}()

	if err := ledger.Guard(ctx, tx, e.opts.Fence); err != nil {
		return err
	}

	crash.At(crash.BeforeApply)

	if err := work.ApplyTx(ctx, tx); err != nil {
		return err
	}

	crash.At(crash.InTransaction)

	attempts, err := ledger.IncrementAttempts(ctx, tx, run.key)
	if err != nil {
		return err
	}

	if err := ledger.SetStepStatus(ctx, tx, run.key, ledger.StatusSucceeded, ""); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit step %s: %w", run.key, err)
	}

	// Only once the commit has landed, since a rolled-back attempt leaves no
	// trace and reporting it would overstate what the ledger holds.
	run.result.Attempts = attempts

	return nil
}

// runNoTxStep applies a step that cannot share a transaction with its ledger
// row, and so must be reconciled instead of trusted.
func (e *Executor) runNoTxStep(ctx context.Context, run *stepRun,
	work step.NoTxStep, summary *Summary) error {
	repaired, err := e.reconcile(ctx, run.key, work, run.conn)
	if err != nil {
		return err
	}

	run.result.Repaired = repaired

	if repaired {
		summary.Repaired++

		// Clearing a partial state can complete the work outright: dropping an
		// invalid index left by an interrupted DROP INDEX CONCURRENTLY is the
		// whole of that step.
		done, err := work.Satisfied(ctx, run.conn)
		if err != nil {
			return e.fail(ctx, run.key, fmt.Errorf("check step %s after repair: %w", run.key, err))
		}

		if done {
			return e.skip(ctx, run, summary)
		}
	}

	attempts, err := e.beginAttempt(ctx, run.key)
	if err != nil {
		return err
	}

	run.result.Attempts = attempts

	if err := e.apply(ctx, run.key, work, run.conn); err != nil {
		return err
	}

	run.result.Status = StatusSucceeded
	summary.apply(run.result, run.started)

	return e.succeed(ctx, run.key)
}

// connect pins a connection and configures it for the step.
func (e *Executor) connect(ctx context.Context, migration plan.Migration, spec plan.Step) (*sql.Conn, error) {
	conn, err := e.control.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("pin connection for step %q: %w", spec.Name, err)
	}

	cfg := session.Config{
		Application: fmt.Sprintf("mig/%s %s/%s", e.opts.Version, migration.ID, spec.Name),
		LockTimeout: session.DefaultLockTimeout,
	}

	if spec.NoLockTimeout {
		cfg.LockTimeout = 0
	}

	// A concurrent index build runs for as long as it runs; a statement timeout
	// would kill it part-way and leave an invalid index behind every time.
	if spec.Kind != step.KindDDLNoTx {
		cfg.StatementTimeout = session.DefaultStatementTimeout
	}

	if err := session.Prepare(ctx, conn, cfg); err != nil {
		prepared := fmt.Errorf("prepare session for step %q: %w", spec.Name, err)

		if closeErr := conn.Close(); closeErr != nil {
			return nil, errors.Join(prepared, fmt.Errorf("release connection: %w", closeErr))
		}

		return nil, prepared
	}

	return conn, nil
}

// reconcile repairs a step that an earlier run may have left part-way through.
//
// The trigger is the existence of any prior attempt, not the ledger's opinion
// of what happened. A crash between recording the attempt and issuing the DDL
// leaves a row that says running with nothing done, and a crash during the DDL
// leaves work half done under the same row.
func (e *Executor) reconcile(ctx context.Context, key ledger.StepKey, work step.Step, conn *sql.Conn) (bool, error) {
	recorded, err := ledger.LoadStep(ctx, e.control, key)
	if errors.Is(err, ledger.ErrNotRecorded) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if !recorded.Attempted() {
		return false, nil
	}

	e.opts.Log.Info(MsgRepairing,
		AttrStep, key.String(), AttrKind, string(work.Meta().Kind), AttrAttempts, recorded.Attempts)

	if err := work.Repair(ctx, conn); err != nil {
		return false, e.fail(ctx, key, fmt.Errorf("repair step %s: %w", key, err))
	}

	return true, nil
}

// beginAttempt records that work is about to start, and returns the attempt
// count. It commits before the work so a crash during the work leaves evidence.
func (e *Executor) beginAttempt(ctx context.Context, key ledger.StepKey) (int, error) {
	crash.At(crash.BeforeStepRunning)

	var attempts int

	write := func(ctx context.Context, tx *sql.Tx) error {
		count, err := ledger.IncrementAttempts(ctx, tx, key)
		if err != nil {
			return err
		}

		attempts = count

		return ledger.SetStepStatus(ctx, tx, key, ledger.StatusRunning, "")
	}

	if err := ledger.Write(ctx, e.control, e.opts.Fence, write); err != nil {
		return 0, fmt.Errorf("mark step %s running: %w", key, err)
	}

	return attempts, nil
}

// apply runs a non-transactional step and verifies that it did what it claimed.
func (e *Executor) apply(ctx context.Context, key ledger.StepKey, work step.NoTxStep, conn *sql.Conn) error {
	crash.At(crash.BeforeApply)

	attempt := 0

	run := func(ctx context.Context) error {
		attempt++

		// Every attempt after the first starts by clearing what the last one
		// left. A CREATE INDEX CONCURRENTLY cancelled by the lock timeout
		// leaves an invalid index behind, and running it again unrepaired
		// finds its own leftovers rather than a clean table: the retry fails
		// with "already exists" and the step never converges.
		if attempt > 1 {
			if err := work.Repair(ctx, conn); err != nil {
				return fmt.Errorf("repair before retrying step %s: %w", key, err)
			}
		}

		return work.Apply(ctx, conn)
	}

	if err := session.WithLockRetry(ctx, e.opts.Retry, run); err != nil {
		return e.fail(ctx, key, err)
	}

	crash.At(crash.AfterApply)

	// The postcondition. A step that reports success without changing the
	// catalog would otherwise be recorded as done, and the next run would skip
	// work that never happened.
	done, err := work.Satisfied(ctx, conn)
	if err != nil {
		return e.fail(ctx, key, fmt.Errorf("check step %s after apply: %w", key, err))
	}

	if !done {
		return e.fail(ctx, key, fmt.Errorf("step %s: %w", key, ErrPostconditionFailed))
	}

	return nil
}

// succeed records a step as done.
func (e *Executor) succeed(ctx context.Context, key ledger.StepKey) error {
	write := func(ctx context.Context, tx *sql.Tx) error {
		return ledger.SetStepStatus(ctx, tx, key, ledger.StatusSucceeded, "")
	}

	if err := ledger.Write(ctx, e.control, e.opts.Fence, write); err != nil {
		return fmt.Errorf("mark step %s succeeded: %w", key, err)
	}

	return nil
}

// fail records why a step stopped and returns the original error.
//
// The recorded status is for a human to read. It is never consulted to decide
// whether work is required, so a failure to record it must not mask the failure
// that caused it.
func (e *Executor) fail(ctx context.Context, key ledger.StepKey, cause error) error {
	write := func(ctx context.Context, tx *sql.Tx) error {
		return ledger.SetStepStatus(ctx, tx, key, ledger.StatusFailed, cause.Error())
	}

	if err := ledger.Write(ctx, e.control, e.opts.Fence, write); err != nil {
		return errors.Join(cause, fmt.Errorf("record failure of step %s: %w", key, err))
	}

	return cause
}

// runResumableStep applies a step that records its progress as it goes.
//
// It is handed a way to open a fenced transaction on the work pool and a way to
// write its checkpoint into that same transaction, so a batch cannot commit
// without the cursor covering it.
func (e *Executor) runResumableStep(ctx context.Context, run *stepRun,
	work step.ResumableStep, summary *Summary) error {
	attempts, err := e.beginAttempt(ctx, run.key)
	if err != nil {
		return err
	}

	run.result.Attempts = attempts

	env := step.Env{
		Begin: func(ctx context.Context) (*sql.Tx, error) {
			return e.beginFenced(ctx)
		},
		Checkpoint: func(ctx context.Context, tx *sql.Tx, state []byte) error {
			return ledger.SetCheckpoint(ctx, tx, run.key, state)
		},
		Load: func(ctx context.Context) ([]byte, error) {
			return ledger.LoadCheckpoint(ctx, e.control, run.key)
		},
		Read: func(ctx context.Context, query string, args ...any) *sql.Row {
			return e.work.QueryRowContext(ctx, query, args...)
		},
		Retry: func(ctx context.Context, batch func(context.Context) error) error {
			return session.WithLockRetry(ctx, e.opts.Retry, batch)
		},
		Throttle: throttle.New(throttle.Config{
			Batch:       run.spec.Backfill.Batch,
			MaxLagBytes: run.spec.Backfill.MaxLagBytes,
			Lag:         throttle.Replication(e.control),
		}),
		Report: func(cursor step.Cursor) {
			e.opts.Log.Info(MsgBackfillProgress,
				AttrStep, run.key.String(), AttrCursor, cursor.Position, AttrRows, cursor.Rows)
		},
		Resume: func(cursor step.Cursor) {
			e.opts.Log.Info(MsgBackfillResuming,
				AttrStep, run.key.String(), AttrCursor, cursor.Position, AttrRows, cursor.Rows)
		},
	}

	if err := work.Run(ctx, env); err != nil {
		return e.fail(ctx, run.key, err)
	}

	// The postcondition. A backfill that walked its whole key range and left
	// rows behind has not done its job, and recording it as done would hide
	// them.
	done, err := work.Satisfied(ctx, run.conn)
	if err != nil {
		return e.fail(ctx, run.key, fmt.Errorf("check step %s after backfill: %w", run.key, err))
	}

	if !done {
		return e.fail(ctx, run.key, fmt.Errorf("step %s: %w", run.key, ErrPostconditionFailed))
	}

	run.result.Status = StatusSucceeded
	summary.apply(run.result, run.started)

	return e.succeed(ctx, run.key)
}

// beginFenced opens a transaction on the work pool with the lease fence already
// asserted, so a batch cannot be written by a runner that has been superseded.
func (e *Executor) beginFenced(ctx context.Context) (*sql.Tx, error) {
	tx, err := e.work.BeginTx(ctx, ledger.TxOptions())
	if err != nil {
		return nil, fmt.Errorf("begin batch: %w", err)
	}

	if err := e.prepareBatch(ctx, tx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return nil, errors.Join(err, fmt.Errorf("roll back batch: %w", rollbackErr))
		}

		return nil, err
	}

	return tx, nil
}

// prepareBatch bounds the transaction's lock waits and asserts the fence.
//
// The timeout comes first so that it covers the fence check too: asserting the
// fence takes the lease row, and an acquisition in flight would otherwise block
// the batch indefinitely.
func (e *Executor) prepareBatch(ctx context.Context, tx *sql.Tx) error {
	timeout := strconv.FormatInt(session.DefaultLockTimeout.Milliseconds(), 10)

	if _, err := tx.ExecContext(ctx, setLocalLockTimeout, timeout); err != nil {
		return fmt.Errorf("set lock timeout for batch: %w", err)
	}

	return ledger.Guard(ctx, tx, e.opts.Fence)
}
