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

package mig_test

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/tochemey/mig/pkg/mig"
)

// TestImportAdoptsAndThenRunsClean covers the whole adoption path: the history
// says the column is there, and the run that follows does not try to add it.
func TestImportAdoptsAndThenRunsClean(t *testing.T) {
	db := newDatabase(t)

	// The state goose leaves behind.
	apply(t, db,
		"ALTER TABLE users ADD COLUMN email text",
		`CREATE TABLE goose_db_version (
			id serial PRIMARY KEY,
			version_id bigint NOT NULL,
			is_applied boolean NOT NULL,
			tstamp timestamp DEFAULT now())`,
		"INSERT INTO goose_db_version (version_id, is_applied) VALUES (20240817120000, true)")

	report, err := mig.Import(t.Context(), db, migrations(t), mig.Goose, mig.Options{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	if !slices.Equal(report.Adopted, []string{"20240817120000_add_email"}) {
		t.Fatalf("adopted %v", report.Adopted)
	}

	if !slices.Equal(report.Recheck, []string{"20240817120001_index_email"}) {
		t.Fatalf("recheck %v", report.Recheck)
	}

	summary, err := mig.Up(t.Context(), db, migrations(t), mig.Options{})
	if err != nil {
		t.Fatalf("up after import: %v", err)
	}

	if summary.Applied != 1 {
		t.Fatalf("the run applied %d steps, want only the unadopted one", summary.Applied)
	}
}

// TestImportRejectsAnUnknownSource covers a caller naming a tool no adapter
// handles.
func TestImportRejectsAnUnknownSource(t *testing.T) {
	db := newDatabase(t)

	_, err := mig.Import(t.Context(), db, migrations(t), "flyway", mig.Options{})
	if err == nil {
		t.Fatal("import accepted a source with no adapter")
	}
}

// TestImportRejectsAnUnloadableSource covers the migration files being
// unreadable, which must fail before the lease is taken.
func TestImportRejectsAnUnloadableSource(t *testing.T) {
	db := newDatabase(t)

	_, err := mig.Import(t.Context(), db, fstest.MapFS{}, mig.Goose, mig.Options{})
	if err == nil {
		t.Fatal("import accepted a source with no migrations")
	}
}

// TestImportReportsBeingLocked covers an import meeting a run in progress. Two
// writers to one ledger is what the lease exists to prevent.
func TestImportReportsBeingLocked(t *testing.T) {
	db := newDatabase(t)

	release := holdLease(t, db)
	defer release()

	_, err := mig.Import(t.Context(), db, migrations(t), mig.GolangMigrate,
		mig.Options{OnLocked: mig.Fail})

	if !errors.Is(err, mig.ErrLocked) {
		t.Fatalf("import returned %v, want ErrLocked", err)
	}
}
