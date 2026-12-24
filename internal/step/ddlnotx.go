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

package step

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/tochemey/mig/internal/catalog"
	"github.com/tochemey/mig/internal/crash"
	"github.com/tochemey/mig/internal/parse"
)

// Predicate reports whether a step's work is already present in the catalog.
type Predicate func(ctx context.Context, q catalog.Querier) (bool, error)

// DDLNoTx is a step that runs outside a transaction.
//
// Its ledger row cannot commit with its work, so it carries a predicate that
// recognises the finished work in the catalog and a repair that clears a
// partial one.
type DDLNoTx struct {
	meta       Meta
	statements []parse.Statement
	satisfied  Predicate
}

var _ NoTxStep = (*DDLNoTx)(nil)

// NewDDLNoTx builds a non-transactional step from its classified statements.
//
// The predicate is required: without one, a step that cannot be wrapped in a
// transaction has no way to tell finished work from unstarted work, and cannot
// converge. Refusing here is the point.
func NewDDLNoTx(meta Meta, statements []parse.Statement, satisfied Predicate) (*DDLNoTx, error) {
	if satisfied == nil {
		return nil, fmt.Errorf("step %q: %w", meta.Name, ErrNoPredicate)
	}

	return &DDLNoTx{meta: meta, statements: statements, satisfied: satisfied}, nil
}

// Meta describes the step.
func (s *DDLNoTx) Meta() Meta {
	return s.meta
}

// Satisfied consults the catalog, and only the catalog.
func (s *DDLNoTx) Satisfied(ctx context.Context, conn *sql.Conn) (bool, error) {
	return s.satisfied(ctx, conn)
}

// Apply runs the statements on the pinned connection.
func (s *DDLNoTx) Apply(ctx context.Context, conn *sql.Conn) error {
	for _, stmt := range s.statements {
		if _, err := conn.ExecContext(ctx, stmt.SQL); err != nil {
			return fmt.Errorf("step %q: %w", s.meta.Name, err)
		}
	}

	return nil
}

// Repair clears the partial state a killed statement can leave behind.
//
// Only a concurrent index build leaves one: an index that exists and is not
// valid, which the planner ignores while every write to the table still
// maintains it. Postgres will not resume such a build, so it has to be dropped
// before the step can run again.
//
// The repair is itself interruptible, so every statement it issues is
// idempotent — IF EXISTS rather than a bare DROP — and it re-reads the catalog
// rather than trusting what a previous call believed.
func (s *DDLNoTx) Repair(ctx context.Context, conn *sql.Conn) error {
	for _, stmt := range s.statements {
		if stmt.Kind != parse.KindCreateIndex {
			continue
		}

		if err := dropInvalidIndex(ctx, conn, stmt.Target); err != nil {
			return fmt.Errorf("repair step %q: %w", s.meta.Name, err)
		}
	}

	return nil
}

// dropInvalidIndex removes an index left behind by an interrupted build. A
// valid index is left alone: it is the finished work.
func dropInvalidIndex(ctx context.Context, conn *sql.Conn, target parse.Target) error {
	index, err := catalog.LookupIndex(ctx, conn, target.Schema, target.Name)
	if err != nil {
		return err
	}

	if !index.Exists || index.Usable() {
		return nil
	}

	crash.At(crash.DuringRepair)

	ident := catalog.QualifiedIdent(target.Schema, target.Name)

	concurrently := ""
	if target.Concurrent {
		concurrently = "CONCURRENTLY "
	}

	//nolint:gosec // G201: identifiers cannot be bound as parameters; QualifiedIdent quotes them.
	if _, err := conn.ExecContext(ctx, "DROP INDEX "+concurrently+"IF EXISTS "+ident); err != nil {
		return fmt.Errorf("drop invalid index %s: %w", ident, err)
	}

	return nil
}
