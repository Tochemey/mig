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
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tochemey/mig/test/harness"
)

// TestAnUnreconcilableStepStopsTheRunBeforeItStarts is the refusal the design
// trades for a dirty flag.
//
// A non-transactional step with no way to recognise its own finished work
// cannot converge after a crash. Refusing it is only worth anything if it
// happens before any migration is applied: a run that applies the first
// migration and then refuses the second leaves exactly the half-migrated
// database nobody can reason about, which is what the refusal exists to
// prevent.
func TestAnUnreconcilableStepStopsTheRunBeforeItStarts(t *testing.T) {
	t.Parallel()

	if shared == nil {
		t.Skip("postgres container not available")
	}

	database := newDatabase(t)
	dir := t.TempDir()

	files := map[string]string{
		"20240101000000_first.sql": "ALTER TABLE users ADD COLUMN email text;\n",
		"20240202000000_second.sql": `-- +mig step: unreconcilable
-- +mig notx
VACUUM users;
`,
	}

	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}

	proc, err := harness.Start(migBin,
		[]string{"up", "--dsn", shared.DSN(database), "--dir", dir, "--lease-ttl", "3s"}, nil)
	if err != nil {
		t.Fatalf("start mig: %v", err)
	}

	t.Cleanup(proc.Cleanup)

	code, err := proc.Wait(time.Minute)
	if err != nil {
		t.Fatalf("wait for mig: %v", err)
	}

	if code == 0 {
		t.Fatalf("mig accepted an unreconcilable step\nstdout: %s", proc.Stdout())
	}

	if !strings.Contains(proc.Stderr(), "satisfied:") {
		t.Fatalf("the refusal does not say how to fix it: %s", proc.Stderr())
	}

	db, err := shared.Open(t.Context(), database)
	if err != nil {
		t.Fatalf("open %q: %v", database, err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close %q: %v", database, err)
		}
	})

	// The first migration is applied only if the refusal came too late.
	if columnExists(t, db) {
		t.Fatal("the first migration was applied before the second was refused")
	}
}

// columnExists reports whether the first migration's column is present.
func columnExists(t *testing.T, db *sql.DB) bool {
	t.Helper()

	const query = `SELECT exists(
        SELECT 1 FROM information_schema.columns
         WHERE table_name = 'users' AND column_name = 'email')`

	var exists bool

	if err := db.QueryRowContext(t.Context(), query).Scan(&exists); err != nil {
		t.Fatalf("check for column: %v", err)
	}

	return exists
}
