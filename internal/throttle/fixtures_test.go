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

package throttle_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
)

// The lag signal is mocked here. What the throttle does with a number is the
// logic worth pinning down. The SQL adapter that reads pg_stat_replication is
// covered with a stub driver.

// fixedLag reports a constant lag.
type fixedLag int64

// Lag reports the constant.
func (l fixedLag) Lag(context.Context) (int64, error) {
	return int64(l), nil
}

// failingLag stands in for a lag query that cannot run.
type failingLag struct{}

// Lag always fails.
func (failingLag) Lag(context.Context) (int64, error) {
	return 0, errors.New("no replication view")
}

// stubSeq keeps driver names unique across tests. database/sql registers
// drivers process-wide and refuses a second Open under the same name.
var stubSeq atomic.Uint64

// stubDriver answers the replication lag query with a fixed result.
type stubDriver struct {
	rows []driver.Value
	err  error
}

// Open returns a connection that serves the stubbed result.
func (d *stubDriver) Open(string) (driver.Conn, error) {
	return &stubConn{rows: d.rows, err: d.err}, nil
}

// stubConn is a single-query connection.
type stubConn struct {
	rows []driver.Value
	err  error
}

// Prepare is unused; QueryContext handles the lag read directly.
func (*stubConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

// Close is a no-op.
func (*stubConn) Close() error { return nil }

// Begin is unused.
func (*stubConn) Begin() (driver.Tx, error) {
	return nil, errors.New("begin not supported")
}

// QueryContext returns the stubbed lag row, or the stubbed error.
func (c *stubConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	if c.err != nil {
		return nil, c.err
	}

	return &stubRows{values: c.rows}, nil
}

// stubRows yields at most one row of values.
type stubRows struct {
	values []driver.Value
	done   bool
}

// Columns names the single lag column.
func (*stubRows) Columns() []string { return []string{"lag"} }

// Close is a no-op.
func (*stubRows) Close() error { return nil }

// Next advances to the stubbed row once, then ends.
func (r *stubRows) Next(dest []driver.Value) error {
	if r.done || r.values == nil {
		return io.EOF
	}

	r.done = true
	copy(dest, r.values)

	return nil
}

// openStub opens a pool backed by the stub driver.
func openStub(t *testing.T, rows []driver.Value, queryErr error) *sql.DB {
	t.Helper()

	name := fmt.Sprintf("throttle_stub_%d", stubSeq.Add(1))
	sql.Register(name, &stubDriver{rows: rows, err: queryErr})

	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatalf("open stub: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close stub: %v", err)
		}
	})

	return db
}
