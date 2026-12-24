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

package harness

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// seedSchema is the fixture the tested migrations operate on. It omits the
// columns, indexes and constraints those migrations create.
const seedSchema = `
CREATE TABLE users (
    id           bigint PRIMARY KEY,
    name         text   NOT NULL,
    legacy_email text   NOT NULL
)`

// seedRows populates the fixture in a single server-side statement, since
// sending rows over the wire is what makes seeding slow.
const seedRows = `
INSERT INTO users (id, name, legacy_email)
SELECT g, 'user_' || g, 'user_' || g || '@example.test'
  FROM generate_series(1, $1) AS g`

// forceDropSince is the first major with DROP DATABASE ... WITH (FORCE).
// Before it, the sessions have to be sent away by hand.
const forceDropSince = 13

// templateDrainTimeout bounds the wait for the seeding connections to clear.
// CREATE DATABASE ... TEMPLATE fails while any session is attached to the
// template.
const templateDrainTimeout = 30 * time.Second

// SeedTemplate creates database name, populates it with rows fixture rows, and
// leaves it free of connections so it can serve as a clone template.
//
// It is idempotent: an existing database of that name is dropped first.
func (h *Harness) SeedTemplate(ctx context.Context, name string, rows int) error {
	if err := h.DropDatabase(ctx, name); err != nil {
		return err
	}

	//nolint:gosec // G201: identifiers cannot be bound as parameters; quoteIdent is the guard.
	if _, err := h.admin.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(name)); err != nil {
		return fmt.Errorf("create template %q: %w", name, err)
	}

	if err := h.seed(ctx, name, rows); err != nil {
		return err
	}

	// The pool above is closed but its backends linger briefly, and racing them
	// fails cloning with "source database is being accessed by other users".
	if err := h.WaitBackendsGone(ctx, name, templateDrainTimeout); err != nil {
		return fmt.Errorf("drain template %q: %w", name, err)
	}

	return nil
}

// seed fills a freshly created database with the fixture and closes its pool.
//
// The close is reported rather than discarded, because a pool that fails to
// close keeps backends attached and the caller is about to wait for this
// database to become connection-free.
func (h *Harness) seed(ctx context.Context, name string, rows int) (err error) {
	db, err := h.Open(ctx, name)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close seeding pool for %q: %w", name, closeErr))
		}
	}()

	if _, err := db.ExecContext(ctx, seedSchema); err != nil {
		return fmt.Errorf("create fixture schema in %q: %w", name, err)
	}

	if _, err := db.ExecContext(ctx, seedRows, rows); err != nil {
		return fmt.Errorf("seed %d rows into %q: %w", rows, name, err)
	}

	// Without statistics the planner picks sequential scans for keyset lookups,
	// which distorts the batch timings a throttle reacts to.
	if _, err := db.ExecContext(ctx, "ANALYZE users"); err != nil {
		return fmt.Errorf("analyze %q: %w", name, err)
	}

	return nil
}

// Clone creates a fresh database from template and returns its name. The copy
// happens inside the server, so it costs a file copy rather than a re-seed.
func (h *Harness) Clone(ctx context.Context, template string) (string, error) {
	name := fmt.Sprintf("mig_test_%d", h.seq.Add(1))

	//nolint:gosec // G201: identifiers cannot be bound as parameters; quoteIdent is the guard.
	stmt := "CREATE DATABASE " + quoteIdent(name) + " TEMPLATE " + quoteIdent(template)
	if _, err := h.admin.ExecContext(ctx, stmt); err != nil {
		return "", fmt.Errorf("clone %q from %q: %w", name, template, err)
	}

	return name, nil
}

// DropDatabase removes a database, disconnecting anything still attached to it.
// It is a no-op when the database does not exist.
func (h *Harness) DropDatabase(ctx context.Context, name string) error {
	//nolint:gosec // G201: identifiers cannot be bound as parameters; quoteIdent is the guard.
	stmt := "DROP DATABASE IF EXISTS " + quoteIdent(name)

	if h.major >= forceDropSince {
		stmt += " WITH (FORCE)"
	} else if err := h.evict(ctx, name); err != nil {
		return err
	}

	if _, err := h.admin.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("drop database %q: %w", name, err)
	}

	return nil
}

// evict disconnects every session attached to a database, which is what
// FORCE does on the majors that have it.
func (h *Harness) evict(ctx context.Context, name string) error {
	_, err := h.admin.ExecContext(ctx, `
		SELECT pg_terminate_backend(pid)
		  FROM pg_stat_activity
		 WHERE datname = $1 AND pid <> pg_backend_pid()`, name)
	if err != nil {
		return fmt.Errorf("disconnect sessions on %q: %w", name, err)
	}

	return nil
}
