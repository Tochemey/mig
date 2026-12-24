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

package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// drainPollInterval is how often [Harness.WaitBackendsGone] re-checks.
const drainPollInterval = 25 * time.Millisecond

// backendsQuery lists the server processes attached to a database. Excluding
// pg_backend_pid() covers a maintenance pool pointed at that same database.
const backendsQuery = `
SELECT pid,
       coalesce(state, ''),
       coalesce(query, ''),
       coalesce(application_name, '')
  FROM pg_stat_activity
 WHERE datname = $1
   AND pid <> pg_backend_pid()`

// Backend is a server process attached to a database.
type Backend struct {
	PID         int
	State       string
	Query       string
	Application string
}

// String renders a backend for failure messages, collapsing the query onto one
// line.
func (b Backend) String() string {
	query := strings.Join(strings.Fields(b.Query), " ")

	return fmt.Sprintf("pid=%d state=%q application=%q query=%q", b.PID, b.State, b.Application, query)
}

// Backends lists the server processes currently attached to a database.
func (h *Harness) Backends(ctx context.Context, database string) (_ []Backend, err error) {
	rows, err := h.admin.QueryContext(ctx, backendsQuery, database)
	if err != nil {
		return nil, fmt.Errorf("query backends of %q: %w", database, err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close backends of %q: %w", database, closeErr))
		}
	}()

	var backends []Backend

	for rows.Next() {
		var b Backend

		if err := rows.Scan(&b.PID, &b.State, &b.Query, &b.Application); err != nil {
			return nil, fmt.Errorf("scan backend of %q: %w", database, err)
		}

		backends = append(backends, b)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate backends of %q: %w", database, err)
	}

	return backends, nil
}

// WaitBackendsGone blocks until no server process is attached to database.
//
// Every restart of a killed migrator must go through here. Killing the client
// does not stop its backend, which keeps working until it notices the socket is
// gone, so a test that restarts immediately races a backend that still holds
// locks and may finish the work.
//
// Exceeding the timeout is a failure, and the error names the survivors.
func (h *Harness) WaitBackendsGone(ctx context.Context, database string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	ticker := time.NewTicker(drainPollInterval)
	defer ticker.Stop()

	for {
		backends, err := h.Backends(ctx, database)
		if err != nil {
			return err
		}

		if len(backends) == 0 {
			return nil
		}

		if !time.Now().Before(deadline) {
			return fmt.Errorf("%d backend(s) still attached to %q after %s: %s",
				len(backends), database, timeout, formatBackends(backends))
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for backends of %q to exit: %w", database, ctx.Err())
		case <-ticker.C:
		}
	}
}

// formatBackends renders backends as a single semicolon-separated line.
func formatBackends(backends []Backend) string {
	parts := make([]string, 0, len(backends))

	for _, b := range backends {
		parts = append(parts, b.String())
	}

	return strings.Join(parts, "; ")
}
