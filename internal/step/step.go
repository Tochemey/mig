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

// Package step defines the unit of migration work.
//
// The interface split encodes the reconciliation rule. A transactional step
// commits its ledger row with its DDL, so no window exists between the work and
// the record of it. A non-transactional step cannot, so it must instead be able
// to recognise its own completed work in the catalog.
package step

import (
	"context"
	"database/sql"
	"errors"
)

// ErrNoPredicate reports a non-transactional step with no way to recognise its
// own finished work.
//
// Such a step cannot converge: after a crash there is no way to tell work that
// completed from work that never started. Refusing it at plan time is the
// alternative to marking the database dirty later.
var ErrNoPredicate = errors.New("non-transactional step has no predicate; add a satisfied: annotation")

// Kind is how a step must be executed.
type Kind string

const (
	// KindDDLTx runs inside a transaction shared with its ledger write.
	KindDDLTx Kind = "ddl_tx"

	// KindDDLNoTx runs outside any transaction, as CONCURRENTLY requires.
	KindDDLNoTx Kind = "ddl_notx"

	// KindBackfill runs long and checkpoints as it goes.
	KindBackfill Kind = "backfill"
)

// Meta describes a step independently of how it runs.
type Meta struct {
	Name     string
	Kind     Kind
	Checksum []byte
	SQL      string
}

// Step is implemented by every kind of step.
type Step interface {
	// Meta describes the step.
	Meta() Meta

	// Satisfied reports whether the work is already done, judged only by the
	// catalog. It must never consult the ledger, and it must be safe to call at
	// any time, including before the step has ever run.
	Satisfied(ctx context.Context, conn *sql.Conn) (bool, error)

	// Repair returns the database from a known-partial state to one Apply can
	// run against. It must be idempotent and safe to interrupt, since the
	// recovery path can itself be killed. For steps that cannot be left
	// partial it is a no-op.
	Repair(ctx context.Context, conn *sql.Conn) error
}

// NoTxStep applies outside any transaction.
//
// A crash between Apply returning and the ledger write is expected, and is
// recovered by Satisfied on the next run.
type NoTxStep interface {
	Step

	Apply(ctx context.Context, conn *sql.Conn) error
}

// TxStep applies inside a transaction the executor supplies.
//
// The executor writes the ledger row in that same transaction, so the work and
// the record of it commit together and no reconciliation window exists. Moving
// that write out would silently reintroduce the window.
type TxStep interface {
	Step

	ApplyTx(ctx context.Context, tx *sql.Tx) error
}
