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

package ledger_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/tochemey/mig/internal/ledger"
)

// TestReportReadsEveryRecordedStep covers the read behind the status command,
// including the checkpoint and error columns a catalog cannot report.
func TestReportReadsEveryRecordedStep(t *testing.T) {
	db := newLedger(t)

	fence := takeLease(t, db, heldFence)

	record := func(ctx context.Context, tx *sql.Tx) error {
		if err := ledger.UpsertMigration(ctx, tx, "20240817120000_add_email", "add_email"); err != nil {
			return err
		}

		key := ledger.StepKey{MigrationID: "20240817120000_add_email", Index: 0}

		if err := ledger.UpsertStep(ctx, tx, key, "add_email", "ddl_tx", []byte("sum")); err != nil {
			return err
		}

		if _, err := ledger.IncrementAttempts(ctx, tx, key); err != nil {
			return err
		}

		return ledger.SetStepStatus(ctx, tx, key, ledger.StatusFailed, "it did not work")
	}

	if err := ledger.Write(t.Context(), db, fence, record); err != nil {
		t.Fatalf("record the step: %v", err)
	}

	report, err := ledger.Report(t.Context(), db)
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	if len(report) != 1 {
		t.Fatalf("report is %+v, want one step", report)
	}

	step := report[0]

	if step.Name != "add_email" || step.Status != ledger.StatusFailed {
		t.Fatalf("step is %+v", step)
	}

	if step.Attempts != 1 || step.Error != "it did not work" {
		t.Fatalf("step is %+v, want the attempt and the cause recorded", step)
	}
}

// TestReportOfAnUntouchedDatabaseIsEmpty covers a database no run has reached.
// It has no ledger at all, which is nothing recorded rather than a failure.
func TestReportOfAnUntouchedDatabaseIsEmpty(t *testing.T) {
	db := newDatabase(t)

	report, err := ledger.Report(t.Context(), db)
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	if len(report) != 0 {
		t.Fatalf("report is %+v, want nothing", report)
	}
}

// TestReportRejectsAClosedDatabase covers the read failing, which must not be
// reported as a database with nothing recorded.
func TestReportRejectsAClosedDatabase(t *testing.T) {
	db := newLedger(t)

	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := ledger.Report(t.Context(), db); err == nil {
		t.Fatal("report accepted a closed database")
	}

	if _, err := ledger.Present(t.Context(), db); err == nil {
		t.Fatal("the ledger check accepted a closed database")
	}
}

// The writes below are all guarded by a row that must already exist. Writing to
// a step nobody recorded has to be reported: silently updating nothing would
// leave a run believing it had saved progress it had not.

// TestWritesToAnUnrecordedStepAreRefused covers each of them.
func TestWritesToAnUnrecordedStepAreRefused(t *testing.T) {
	db := newLedger(t)
	fence := takeLease(t, db, heldFence)

	key := ledger.StepKey{MigrationID: "never_recorded", Index: 0}

	cases := map[string]func(context.Context, *sql.Tx) error{
		"status": func(ctx context.Context, tx *sql.Tx) error {
			return ledger.SetStepStatus(ctx, tx, key, ledger.StatusSucceeded, "")
		},
		"attempts": func(ctx context.Context, tx *sql.Tx) error {
			_, err := ledger.IncrementAttempts(ctx, tx, key)

			return err
		},
		"checkpoint": func(ctx context.Context, tx *sql.Tx) error {
			return ledger.SetCheckpoint(ctx, tx, key, []byte(`{"at":1}`))
		},
		"migration status": func(ctx context.Context, tx *sql.Tx) error {
			return ledger.SetMigrationStatus(ctx, tx, "never_recorded", ledger.StatusSucceeded)
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			err := ledger.Write(t.Context(), db, fence, mutate)

			if !errors.Is(err, ledger.ErrNotRecorded) {
				t.Fatalf("write returned %v, want ErrNotRecorded", err)
			}
		})
	}
}

// TestLoadCheckpointOfAnUnrecordedStepIsRefused covers the read that resumes a
// backfill. A missing row is not an empty checkpoint: resuming from the start
// would redo work the ledger cannot account for.
func TestLoadCheckpointOfAnUnrecordedStepIsRefused(t *testing.T) {
	db := newLedger(t)

	key := ledger.StepKey{MigrationID: "never_recorded", Index: 0}

	if _, err := ledger.LoadCheckpoint(t.Context(), db, key); !errors.Is(err, ledger.ErrNotRecorded) {
		t.Fatalf("load returned %v, want ErrNotRecorded", err)
	}
}
