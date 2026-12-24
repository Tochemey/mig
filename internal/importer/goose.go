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

// ErrNoHistory reports a database the named tool has never run against.
var ErrNoHistory = errors.New("no migration history found")

// gooseTableQuery locates goose's history table in any schema on the path.
const gooseTableQuery = `SELECT to_regclass('goose_db_version')::text`

// gooseQuery reads the current verdict for each version.
//
// Goose appends a row per apply and per rollback rather than deleting, so only
// the newest row for a version says anything about it. Taking the maximum id
// per version and keeping the ones still applied is what makes a rolled-back
// migration read as outstanding, which is what it is.
const gooseQuery = `
SELECT version_id
  FROM (
    SELECT DISTINCT ON (version_id) version_id, is_applied
      FROM %s
     ORDER BY version_id, id DESC
  ) current
 WHERE is_applied
   AND version_id > 0
 ORDER BY version_id`

// readGoose loads what goose recorded.
//
// Version 0 is goose's own bootstrap row and never corresponds to a file, so
// it is excluded in the query rather than reported as an unknown version.
func readGoose(ctx context.Context, db *sql.DB) (History, error) {
	table, err := locate(ctx, db, gooseTableQuery)
	if err != nil {
		return History{}, err
	}

	applied, err := readVersions(ctx, db, fmt.Sprintf(gooseQuery, table))
	if err != nil {
		return History{}, err
	}

	return History{Applied: applied}, nil
}

// locate resolves a history table, and reports its absence as such.
func locate(ctx context.Context, db *sql.DB, query string) (string, error) {
	var name sql.NullString

	if err := db.QueryRowContext(ctx, query).Scan(&name); err != nil {
		return "", fmt.Errorf("look for the history table: %w", err)
	}

	if !name.Valid {
		return "", ErrNoHistory
	}

	return name.String, nil
}

// readVersions runs a history query and collects the versions it returns.
func readVersions(ctx context.Context, db *sql.DB, query string) (_ []int64, err error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read migration history: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close history rows: %w", closeErr))
		}
	}()

	var versions []int64

	for rows.Next() {
		var version int64

		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan migration history: %w", err)
		}

		versions = append(versions, version)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate migration history: %w", err)
	}

	return versions, nil
}
