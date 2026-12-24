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
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/tochemey/mig/internal/lease"
	"github.com/tochemey/mig/internal/ledger"
	"github.com/tochemey/mig/test/harness"
)

// seedRows is enough rows for a backfill fixture to take more than one batch.
const seedRows = 5

// embedded is the shape a service ships: migrations compiled into the binary,
// checked at startup, with no directory alongside it.
//
//go:embed testdata/migrations
var embedded embed.FS

// shared is the container for this package, or nil when docker is absent.
var shared *harness.Harness

// TestMain brings up one container for the package.
func TestMain(m *testing.M) {
	os.Exit(harness.Main(m, seedRows, func(_ context.Context, h *harness.Harness) error {
		shared = h
		return nil
	}))
}

// migrations returns the embedded directory rooted where the files are.
func migrations(t *testing.T) fs.FS {
	t.Helper()

	sub, err := fs.Sub(embedded, "testdata/migrations")
	if err != nil {
		t.Fatalf("sub: %v", err)
	}

	return sub
}

// apply runs statements directly, standing in for work done by any means.
func apply(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()

	for _, statement := range statements {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

// ledgerExists asks whether anything has created the ledger.
func ledgerExists(ctx context.Context, db *sql.DB) (bool, error) {
	var present bool

	err := db.QueryRowContext(ctx, "SELECT to_regclass('mig.steps') IS NOT NULL").Scan(&present)

	return present, err
}

// newDatabase gives the test its own database and a pool onto it.
func newDatabase(t *testing.T) *sql.DB {
	t.Helper()

	_, db := newNamedDatabase(t)

	return db
}

// newNamedDatabase is the same, for a test that needs a second pool onto the
// database it was given.
func newNamedDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()

	if shared == nil {
		t.Skip("postgres container not available")
	}

	name, err := shared.Clone(t.Context(), harness.Template)
	if err != nil {
		t.Fatalf("clone template: %v", err)
	}

	t.Cleanup(func() {
		if err := shared.DropDatabase(context.Background(), name); err != nil {
			t.Errorf("drop clone %q: %v", name, err)
		}
	})

	return name, openOn(t, name)
}

// openOn connects to a database that already exists.
func openOn(t *testing.T, name string) *sql.DB {
	t.Helper()

	db, err := shared.Open(t.Context(), name)
	if err != nil {
		t.Fatalf("open %q: %v", name, err)
	}

	t.Cleanup(func() {
		// A test that closed the pool itself has already made its point.
		if err := db.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
			t.Errorf("close pool: %v", err)
		}
	})

	return db
}

// holdLease takes the lease so a run has to contend for it, and returns the
// call that hands it back.
func holdLease(t *testing.T, db *sql.DB) func() {
	t.Helper()

	if err := ledger.EnsureSchema(t.Context(), db); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	held, err := lease.Acquire(t.Context(), db, lease.Config{
		Owner:    lease.NewOwner(),
		TTL:      time.Minute,
		OnLocked: lease.Fail,
	})
	if err != nil {
		t.Fatalf("hold the lease: %v", err)
	}

	return func() {
		if err := held.Release(context.Background()); err != nil {
			t.Errorf("release the lease: %v", err)
		}
	}
}
