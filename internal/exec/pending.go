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

package exec

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/tochemey/mig/internal/ledger"
	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/step"
)

// Outstanding names a step whose work the database does not yet show.
type Outstanding struct {
	Migration string
	Step      string
	Kind      string
}

// String renders an outstanding step for a message.
func (o Outstanding) String() string {
	return fmt.Sprintf("%s/%s (%s)", o.Migration, o.Step, o.Kind)
}

// Pending lists the steps whose work the database does not yet show.
//
// It takes no lease and writes nothing, which is what makes it safe to run from
// every replica at startup. Applying from there is the trap this exists to
// replace: every replica races, none of them is the leader, and a slow
// migration collides with the readiness probe.
//
// A ledger that has never been created means nothing has been applied, which is
// a plan's worth of pending work rather than an error.
func Pending(ctx context.Context, db *sql.DB, p *plan.Plan) (_ []Outstanding, err error) {
	built, err := build(p)
	if err != nil {
		return nil, err
	}

	recorded, err := ledger.Present(ctx, db)
	if err != nil {
		return nil, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("release connection: %w", closeErr))
		}
	}()

	var (
		outstanding []Outstanding
		gap         bool
	)

	for i, migration := range p.Migrations {
		for j, spec := range migration.Steps {
			// Once a step is outstanding, every later one is too, and asking
			// about them is not merely wasted work: a predicate routinely
			// refers to what an earlier step creates, so checking it before
			// that step has run fails against a column that does not exist yet.
			if !gap {
				done, err := stepDone(ctx, db, conn, migration, spec, built[i][j], recorded)
				if err != nil {
					return nil, err
				}

				if done {
					continue
				}

				gap = true
			}

			outstanding = append(outstanding, Outstanding{
				Migration: migration.ID,
				Step:      spec.Name,
				Kind:      string(spec.Kind),
			})
		}
	}

	return outstanding, nil
}

// stepDone reports whether one step's work is already present.
//
// The catalog answers first, exactly as it does when applying. Only a
// transactional step falls back to the ledger, and only because its row commits
// with its work.
func stepDone(ctx context.Context, db *sql.DB, conn *sql.Conn, migration plan.Migration,
	spec plan.Step, work step.Step, recorded bool) (bool, error) {
	done, err := work.Satisfied(ctx, conn)
	if err != nil {
		return false, fmt.Errorf("check step %q of %q: %w", spec.Name, migration.ID, err)
	}

	if done {
		return true, nil
	}

	if _, isTx := work.(step.TxStep); !isTx || !recorded {
		return false, nil
	}

	key := ledger.StepKey{MigrationID: migration.ID, Index: spec.Index}

	row, err := ledger.LoadStep(ctx, db, key)
	if errors.Is(err, ledger.ErrNotRecorded) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return row.Status == ledger.StatusSucceeded, nil
}
