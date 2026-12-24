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

package cli_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/cli"
)

// chaosWorkload is small enough to run in a test and complete enough to be
// accepted: setup, traffic, and the long reader without which the command
// refuses to run at all.
const chaosWorkload = `
setup:
  - CREATE TABLE probe (id bigint PRIMARY KEY, name text)
  - INSERT INTO probe SELECT g, 'n' || g FROM generate_series(1, 100) g
keys: 100
baseline: 300ms
settle: 300ms
queries:
  - name: point_read
    sql: SELECT name FROM probe WHERE id = $1
    key: true
    rate: 100
slow_read:
  sql: SELECT count(*) FROM probe WHERE id <= 2 AND pg_sleep(0.1) IS NULL
  every: 300ms
`

// TestLintVerifyMeasuresOnADatabaseOfItsOwn covers the command end to end,
// including the part that keeps it safe to run: the --dsn names a server and
// the database it migrates is one the command made.
func TestLintVerifyMeasuresOnADatabaseOfItsOwn(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "workload.yaml", chaosWorkload)
	write(t, dir, "20240817120000_note.sql", "-- +mig step: add_note\n"+
		"ALTER TABLE probe ADD COLUMN note text;\n")

	stdout, _, err := run(t, "lint", "verify",
		"--dir", dir,
		"--dsn", shared.DSN(newDatabase(t)),
		"--workload", dir+"/workload.yaml")
	if err != nil {
		t.Fatalf("lint verify: %v\n%s", err, stdout)
	}

	for _, want := range []string{"BASELINE", "DURING", "Migration took"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, stdout)
		}
	}
}

// TestLintVerifyFailsOnItsBudget covers the gate: a budget nothing could meet
// makes the command exit non-zero, which is the whole reason it takes one.
func TestLintVerifyFailsOnItsBudget(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "workload.yaml", chaosWorkload)
	write(t, dir, "20240817120000_note.sql", "-- +mig step: add_note\n"+
		"ALTER TABLE probe ADD COLUMN note text;\n")

	stdout, _, err := run(t, "lint", "verify",
		"--dir", dir,
		"--dsn", shared.DSN(newDatabase(t)),
		"--workload", dir+"/workload.yaml",
		"--budget", "p50=1ns")

	if err == nil {
		t.Fatalf("a budget of one nanosecond passed:\n%s", stdout)
	}

	if !strings.Contains(stdout, "FAIL p50") {
		t.Errorf("the report does not say which term failed:\n%s", stdout)
	}
}

// TestLintVerifyKeepsTheDatabaseWhenAsked covers --keep, which is what a
// person reaches for when the report raised a question the report cannot
// answer.
func TestLintVerifyKeepsTheDatabaseWhenAsked(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "workload.yaml", chaosWorkload)
	write(t, dir, "20240817120000_note.sql", "-- +mig step: add_note\n"+
		"ALTER TABLE probe ADD COLUMN note text;\n")

	dsn := shared.DSN(newDatabase(t))

	if _, _, err := run(t, "lint", "verify", "--keep",
		"--dir", dir, "--dsn", dsn, "--workload", dir+"/workload.yaml"); err != nil {
		t.Fatalf("lint verify: %v", err)
	}

	// The maintenance database, which is the one place a list of databases
	// can be read from.
	db, err := requireHarness(t).Open(t.Context(), "postgres")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close pool: %v", err)
		}
	}()

	var kept []string

	rows, err := db.QueryContext(t.Context(),
		"SELECT datname FROM pg_database WHERE datname LIKE 'mig_verify_%'")
	if err != nil {
		t.Fatalf("list databases: %v", err)
	}

	for rows.Next() {
		var name string

		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}

		kept = append(kept, name)
	}

	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatalf("read databases: %v", err)
	}

	if len(kept) == 0 {
		t.Error("--keep dropped the database anyway")
	}

	for _, name := range kept {
		if err := requireHarness(t).DropDatabase(context.Background(), name); err != nil {
			t.Errorf("drop %q: %v", name, err)
		}
	}
}

// TestLintVerifyReportsARefusingTerminal covers the sink failing, where the
// measurements are taken and there is nowhere to put them.
func TestLintVerifyReportsARefusingTerminal(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "workload.yaml", chaosWorkload)
	write(t, dir, "20240817120000_note.sql", "-- +mig step: add_note\n"+
		"ALTER TABLE probe ADD COLUMN note text;\n")

	root := cli.New()
	root.SetOut(failingOut{})
	root.SetErr(io.Discard)
	root.SetArgs([]string{"lint", "verify",
		"--dir", dir, "--dsn", shared.DSN(newDatabase(t)), "--workload", dir + "/workload.yaml"})

	if err := root.ExecuteContext(t.Context()); err == nil {
		t.Fatal("a failed write went unreported")
	}
}

// TestLintVerifyRefusesWhatItCannotRun covers the arguments it needs, and the
// workload it will not accept.
func TestLintVerifyRefusesWhatItCannotRun(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "no_reader.yaml", strings.Split(chaosWorkload, "slow_read:")[0])
	write(t, dir, "20240817120000_note.sql", "SELECT 1;\n")

	dsn := shared.DSN(newDatabase(t))

	cases := map[string][]string{
		"no dsn":      {"lint", "verify", "--dir", dir, "--workload", dir + "/none.yaml"},
		"no workload": {"lint", "verify", "--dir", dir, "--dsn", dsn},
		"a workload not there": {"lint", "verify", "--dir", dir, "--dsn", dsn,
			"--workload", dir + "/none.yaml"},
		"a workload with no slow reader": {"lint", "verify", "--dir", dir, "--dsn", dsn,
			"--workload", dir + "/no_reader.yaml"},
		"a budget that is not one": {"lint", "verify", "--dir", dir, "--dsn", dsn,
			"--workload", dir + "/no_reader.yaml", "--budget", "p99=soon"},
		"a dsn that is not a server": {"lint", "verify", "--dir", dir,
			"--dsn", "not-a-url", "--workload", dir + "/no_reader.yaml"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := run(t, args...); err == nil {
				t.Error("the command ran")
			}
		})
	}
}
