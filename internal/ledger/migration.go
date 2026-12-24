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

package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// setMigrationStatusQuery returns a row only when the migration exists, so a
// write against an unrecorded migration is reported rather than lost.
const setMigrationStatusQuery = `
UPDATE mig.migrations
   SET status      = $2,
       started_at  = CASE WHEN $2 = 'running' THEN now() ELSE started_at END,
       finished_at = CASE WHEN $2 IN ('succeeded', 'failed') THEN now() ELSE finished_at END
 WHERE id = $1
RETURNING id`

const loadMigrationQuery = `SELECT id, name, status FROM mig.migrations WHERE id = $1`

// Status is the recorded state of a migration or a step. It is diagnostic:
// whether work is required is decided from the catalog.
type Status string

const (
	// StatusPending means the row has been recorded but not started.
	StatusPending Status = "pending"

	// StatusRunning means a runner claimed the work. It does not mean the work
	// happened.
	StatusRunning Status = "running"

	// StatusSucceeded means a runner observed the work as done.
	StatusSucceeded Status = "succeeded"

	// StatusFailed records an error for a human to read.
	StatusFailed Status = "failed"
)

// ErrNotRecorded reports that no ledger row exists for the requested migration.
var ErrNotRecorded = errors.New("migration not recorded in ledger")

// Migration is a migration's ledger row.
type Migration struct {
	ID     string
	Name   string
	Status Status
}

const upsertMigrationQuery = `
INSERT INTO mig.migrations (id, name, status)
VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET name = excluded.name`

// UpsertMigration records a migration as pending without disturbing the status
// of one already recorded. It must be called inside a fenced transaction.
func UpsertMigration(ctx context.Context, tx *sql.Tx, id, name string) error {
	if _, err := tx.ExecContext(ctx, upsertMigrationQuery, id, name, StatusPending); err != nil {
		return fmt.Errorf("upsert migration %q: %w", id, err)
	}

	return nil
}

// SetMigrationStatus records a migration's status. It must be called inside a
// fenced transaction.
func SetMigrationStatus(ctx context.Context, tx *sql.Tx, id string, status Status) error {
	var updated string

	err := tx.QueryRowContext(ctx, setMigrationStatusQuery, id, status).Scan(&updated)

	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("set migration %q status to %q: %w", id, status, ErrNotRecorded)
	}

	if err != nil {
		return fmt.Errorf("set migration %q status to %q: %w", id, status, err)
	}

	return nil
}

// LoadMigration reads a migration's ledger row, returning [ErrNotRecorded]
// when there is none. Reads are not fenced; only writes need to be.
func LoadMigration(ctx context.Context, db *sql.DB, id string) (Migration, error) {
	var m Migration

	err := db.QueryRowContext(ctx, loadMigrationQuery, id).Scan(&m.ID, &m.Name, &m.Status)

	if errors.Is(err, sql.ErrNoRows) {
		return Migration{}, fmt.Errorf("load migration %q: %w", id, ErrNotRecorded)
	}

	if err != nil {
		return Migration{}, fmt.Errorf("load migration %q: %w", id, err)
	}

	return m, nil
}
