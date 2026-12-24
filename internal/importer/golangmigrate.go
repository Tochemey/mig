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

package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// migrateTableQuery locates golang-migrate's history table.
const migrateTableQuery = `SELECT to_regclass('schema_migrations')::text`

// migrateQuery reads the single row golang-migrate keeps.
const migrateQuery = `SELECT version, dirty FROM %s LIMIT 1`

// readGolangMigrate loads what golang-migrate recorded.
//
// It keeps one row holding where the history got to, not which migrations ran,
// so the result is a high-water mark: everything at or below it is applied.
//
// The dirty flag means that version was being applied when the run died. It is
// reported and excluded from the mark rather than refused: leaving it
// outstanding is what hands it to the catalog, which is the only thing that
// knows how much of it landed. Refusing to import until a human clears the flag
// by hand is the failure this tool exists to remove.
func readGolangMigrate(ctx context.Context, db *sql.DB) (History, error) {
	table, err := locate(ctx, db, migrateTableQuery)
	if err != nil {
		return History{}, err
	}

	var (
		version int64
		dirty   bool
	)

	err = db.QueryRowContext(ctx, fmt.Sprintf(migrateQuery, table)).Scan(&version, &dirty)

	// An empty table is a tool that was set up and never ran, which is a history
	// covering nothing rather than a missing history.
	if errors.Is(err, sql.ErrNoRows) {
		return History{Ceiling: true, Through: -1}, nil
	}

	if err != nil {
		return History{}, fmt.Errorf("read migration history: %w", err)
	}

	history := History{Ceiling: true, Through: version}

	if dirty {
		history.Through = version - 1
		history.Dirty = true
		history.DirtyVersion = version
	}

	return history, nil
}
