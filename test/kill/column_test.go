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

package kill_test

import (
	"testing"

	"github.com/tochemey/mig/internal/crash"
	"github.com/tochemey/mig/internal/ledger"
)

// A transactional step should prove the opposite property to a concurrent index
// build: because the DDL and the ledger row commit together, the window between
// doing the work and recording it does not exist.

// TestTransactionalStepRollsBackCompletely covers a kill with the DDL applied
// and nothing committed.
//
// This is the test that catches a ledger write which escaped the transaction.
// If the column is ever absent while the ledger says the step ran — or the
// other way round — the two are no longer atomic, and nothing else in the suite
// would notice.
func TestTransactionalStepRollsBackCompletely(t *testing.T) {
	t.Parallel()

	env := newRun(t, columnFixture)

	env.crash(crash.InTransaction)

	if env.hasColumn("email") {
		t.Fatal("the column survived a transaction that never committed")
	}

	recorded := env.recordedStep(0)

	if recorded.Status != ledger.StatusPending {
		t.Fatalf("step is %q, want %q: the ledger write escaped the transaction",
			recorded.Status, ledger.StatusPending)
	}

	if recorded.Attempts != 0 {
		t.Fatalf("step records %d attempts after a full rollback", recorded.Attempts)
	}

	env.converge()
	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}

// TestTransactionalStepSurvivesACommit covers a kill immediately after the
// commit: both the DDL and its ledger row landed, and the next run must skip
// the step rather than reapply it.
func TestTransactionalStepSurvivesACommit(t *testing.T) {
	t.Parallel()

	env := newRun(t, columnFixture)

	env.crash(crash.AfterCommit)

	if !env.hasColumn("email") {
		t.Fatal("the committed column is missing")
	}

	recorded := env.recordedStep(0)

	if recorded.Status != ledger.StatusSucceeded {
		t.Fatalf("step is %q, want %q: the ledger row did not commit with the DDL",
			recorded.Status, ledger.StatusSucceeded)
	}

	// Re-running must skip. ALTER TABLE ADD COLUMN carries no inferable
	// predicate, so the skip can only come from the ledger — which is
	// trustworthy here precisely because its row committed with the DDL.
	env.converge()
	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}

// TestTransactionalStepConvergesFromEveryCrashPoint covers the points around
// the transaction as well as inside it.
func TestTransactionalStepConvergesFromEveryCrashPoint(t *testing.T) {
	cases := []struct {
		name  string
		point string
	}{
		{name: "before the lease is acquired", point: crash.BeforeLeaseAcquire},
		{name: "lease held, nothing recorded", point: crash.AfterLeaseAcquire},
		{name: "about to apply, inside the transaction", point: crash.BeforeApply},
		{name: "DDL applied, nothing committed", point: crash.InTransaction},
		{name: "DDL and ledger row committed", point: crash.AfterCommit},
		{name: "step succeeded, lease not released", point: crash.BeforeLeaseRelease},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := newRun(t, columnFixture)

			env.crash(tc.point)
			env.converge()
			env.assertMatchesGolden()
			env.assertSecondRunDoesNothing()
		})
	}
}

// TestTransactionalStepAppliesOnce is the control, and it also pins down the
// count: a transactional step records the attempt in the same transaction as
// the work, so a converged step shows exactly one.
func TestTransactionalStepAppliesOnce(t *testing.T) {
	t.Parallel()

	env := newRun(t, columnFixture)

	summary := env.run()
	if summary.Applied != 1 {
		t.Fatalf("applied %d steps, want 1", summary.Applied)
	}

	if got := env.recordedStep(0).Attempts; got != 1 {
		t.Fatalf("step records %d attempts, want 1", got)
	}

	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}
