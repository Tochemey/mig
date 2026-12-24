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

// Package session prepares the pinned connections that steps run on.
//
// Every step runs on a pinned *sql.Conn rather than the pool. Session state —
// SET, advisory locks, search_path — is meaningless on a pooled handle, and
// getting that wrong produces failures that appear only under concurrency.
package session

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// DefaultLockTimeout bounds how long a statement waits for a lock.
	//
	// Postgres queues lock requests, so a migration blocked behind a long
	// SELECT blocks every later query on that table behind itself. Waiting for
	// the lock, not the migration, is what takes the outage.
	DefaultLockTimeout = 3 * time.Second

	// DefaultStatementTimeout bounds a transactional step.
	DefaultStatementTimeout = 30 * time.Second

	// IdleInTransactionTimeout stops a wedged step from holding locks forever.
	IdleInTransactionTimeout = 30 * time.Second

	// Postgres GUC names applied by [Prepare].
	applicationName   = "application_name"
	lockTimeout       = "lock_timeout"
	statementTimeout  = "statement_timeout"
	idleInTransaction = "idle_in_transaction_session_timeout"
)

// ErrTransactionPooling reports a pooler that discards session state.
var ErrTransactionPooling = errors.New(
	"connection is behind a transaction-pooling pooler (PgBouncer); " +
		"session settings and advisory locks do not survive, so migrations cannot run safely. " +
		"Use a direct connection to Postgres, or a session-pooling port")

// Config describes the session a step needs.
type Config struct {
	// Application is the value for application_name, which is how an operator
	// finds this runner in pg_stat_activity.
	Application string

	// LockTimeout bounds lock waits. Zero disables the timeout, which the
	// no_lock_timeout annotation asks for explicitly.
	LockTimeout time.Duration

	// StatementTimeout bounds the statement itself. Zero means no limit, which
	// is what a non-transactional index build needs.
	StatementTimeout time.Duration
}

// Prepare applies cfg to a pinned connection.
func Prepare(ctx context.Context, conn *sql.Conn, config Config) error {
	settings := []struct {
		name  string
		value string
	}{
		{applicationName, config.Application},
		{lockTimeout, milliseconds(config.LockTimeout)},
		{statementTimeout, milliseconds(config.StatementTimeout)},
		{idleInTransaction, milliseconds(IdleInTransactionTimeout)},
	}

	for _, setting := range settings {
		// SET takes a literal, not a bind parameter; set_config is the
		// parameterisable form.
		const query = "SELECT set_config($1, $2, false)"

		if _, err := conn.ExecContext(ctx, query, setting.name, setting.value); err != nil {
			return fmt.Errorf("set %s: %w", setting.name, err)
		}
	}

	return nil
}

// milliseconds renders a duration as Postgres expects it. Zero means no limit.
func milliseconds(d time.Duration) string {
	if d <= 0 {
		return "0"
	}

	return fmt.Sprintf("%d", d.Milliseconds())
}

// DetectPooling reports whether the connection is behind a transaction-pooling
// pooler, which silently discards everything [Prepare] sets.
//
// The probe is two round trips on the same pinned connection: set a value, then
// read it back. Under transaction pooling the second lands on a different
// server connection and the value is gone.
func DetectPooling(ctx context.Context, conn *sql.Conn) error {
	probe := "mig-probe-" + rand.Text()

	if _, err := conn.ExecContext(ctx, "SELECT set_config($1, $2, false)", applicationName, probe); err != nil {
		return fmt.Errorf("probe for connection pooling: %w", err)
	}

	var observed string

	if err := conn.QueryRowContext(ctx, "SELECT current_setting($1)", applicationName).Scan(&observed); err != nil {
		return fmt.Errorf("probe for connection pooling: %w", err)
	}

	if observed != probe {
		return ErrTransactionPooling
	}

	return nil
}
