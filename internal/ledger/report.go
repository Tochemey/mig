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

// StepReport is one step's recorded state.
//
// It is what the ledger holds rather than what the catalog shows. Attempts,
// checkpoints and prior errors are the things a catalog cannot report, and they
// are the whole reason to read the ledger at all.
type StepReport struct {
	Migration  string `json:"migration"`
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     Status `json:"status"`
	Attempts   int    `json:"attempts"`
	Checkpoint string `json:"checkpoint,omitempty"`
	Error      string `json:"error,omitempty"`
}

// reportQuery reads every recorded step, in the order they are applied.
const reportQuery = `
SELECT migration_id, idx, name, kind, status, attempts,
       coalesce(checkpoint::text, ''), coalesce(error, '')
  FROM mig.steps
 ORDER BY migration_id, idx`

// Report reads the ledger's account of every step.
//
// A database no run has touched has no ledger, which is an empty report rather
// than a failure: nothing has been applied, and saying so is the answer.
func Report(ctx context.Context, db *sql.DB) (_ []StepReport, err error) {
	present, err := Present(ctx, db)
	if err != nil {
		return nil, err
	}

	if !present {
		return []StepReport{}, nil
	}

	rows, err := db.QueryContext(ctx, reportQuery)
	if err != nil {
		return nil, fmt.Errorf("read step status: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close status rows: %w", closeErr))
		}
	}()

	report := []StepReport{}

	for rows.Next() {
		var step StepReport

		if err := rows.Scan(&step.Migration, &step.Index, &step.Name, &step.Kind,
			&step.Status, &step.Attempts, &step.Checkpoint, &step.Error); err != nil {
			return nil, fmt.Errorf("scan step status: %w", err)
		}

		report = append(report, step)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate step status: %w", err)
	}

	return report, nil
}
