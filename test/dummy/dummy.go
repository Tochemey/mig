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

// Package dummy stands in for the migrator while the harness itself is under
// test. It pins a connection and leaves the server-side backend busy, so a
// SIGKILL on the client leaves a live backend behind.
package dummy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver
)

const (
	// ReadyMarker is printed once the backend exists and is about to become
	// busy.
	ReadyMarker = "dummy: ready"

	// AppName identifies the dummy's backend in pg_stat_activity.
	AppName = "mig-dummy"
)

// Run pins one connection, announces readiness on w, then blocks the backend in
// a server-side sleep of hold until the process is killed.
func Run(ctx context.Context, dsn string, hold time.Duration, ready func(string)) (err error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}

	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close pool: %w", closeErr))
		}
	}()

	// A pinned connection, as the executor uses: session state on a pooled
	// handle is meaningless.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}

	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("return connection to pool: %w", closeErr))
		}
	}()

	// SET takes a literal, not a bind parameter; set_config is the
	// parameterisable form.
	if _, err := conn.ExecContext(ctx, "SELECT set_config('application_name', $1, false)", AppName); err != nil {
		return fmt.Errorf("set application_name: %w", err)
	}

	// Announced only once the backend exists, so the harness cannot race a
	// connection that is not established yet.
	ready(ReadyMarker)

	if _, err := conn.ExecContext(ctx, "SELECT pg_sleep($1)", hold.Seconds()); err != nil {
		return fmt.Errorf("hold backend: %w", err)
	}

	return nil
}
