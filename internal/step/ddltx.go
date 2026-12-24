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

	"github.com/tochemey/mig/internal/parse"
)

// DDLTx is a step that runs inside a transaction shared with its ledger write.
//
// Unlike a non-transactional step it needs no predicate, because there is no
// window to reconcile: either the DDL and the ledger row both committed or
// neither did.
type DDLTx struct {
	meta       Meta
	statements []parse.Statement
	satisfied  Predicate
}

var _ TxStep = (*DDLTx)(nil)

// NewDDLTx builds a transactional step. The predicate may be nil.
func NewDDLTx(meta Meta, statements []parse.Statement, satisfied Predicate) *DDLTx {
	return &DDLTx{meta: meta, statements: statements, satisfied: satisfied}
}

// Meta describes the step.
func (s *DDLTx) Meta() Meta {
	return s.meta
}

// Satisfied consults the catalog when a predicate could be derived, and
// otherwise reports false.
//
// Reporting false for work that is in fact done is safe here and nowhere else:
// the executor falls back to the ledger for transactional steps, and a ledger
// row that says succeeded committed with the DDL it describes.
func (s *DDLTx) Satisfied(ctx context.Context, conn *sql.Conn) (bool, error) {
	if s.satisfied == nil {
		return false, nil
	}

	return s.satisfied(ctx, conn)
}

// Repair does nothing. A transactional step cannot be left part-way through.
func (s *DDLTx) Repair(context.Context, *sql.Conn) error {
	return nil
}

// ApplyTx executes the statements in the caller's transaction.
func (s *DDLTx) ApplyTx(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range s.statements {
		if _, err := tx.ExecContext(ctx, stmt.SQL); err != nil {
			return fmt.Errorf("step %q: %w", s.meta.Name, err)
		}
	}

	return nil
}
