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
	"encoding/json"
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/ledger"
	"github.com/tochemey/mig/pkg/mig"
)

// TestStatusReportsWhatTheLedgerHolds covers the attempts, checkpoints and
// errors no catalog can report.
func TestStatusReportsWhatTheLedgerHolds(t *testing.T) {
	database := newDatabase(t)
	dir := migrationDir(t)
	dsn := shared.DSN(database)

	stdout, _, err := run(t, "status", "--dsn", dsn)
	if err != nil {
		t.Fatalf("status before any run: %v", err)
	}

	if !strings.Contains(stdout, "no migrations recorded") {
		t.Fatalf("stdout is %q", stdout)
	}

	if _, _, err := run(t, "up", "--dsn", dsn, "--dir", dir); err != nil {
		t.Fatalf("up: %v", err)
	}

	stdout, _, err = run(t, "status", "--dsn", dsn)
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	for _, want := range []string{"MIGRATION", "add_email", "succeeded"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout %q does not mention %q", stdout, want)
		}
	}
}

// TestStatusEmitsJSON covers the form a pipeline reads.
func TestStatusEmitsJSON(t *testing.T) {
	database := newDatabase(t)
	dsn := shared.DSN(database)

	stdout, _, err := run(t, "status", "--dsn", dsn, "--json")
	if err != nil {
		t.Fatalf("status before any run: %v", err)
	}

	empty := decodeStatus(t, stdout)
	if len(empty) != 0 {
		t.Fatalf("an untouched database reported %+v", empty)
	}

	if _, _, err := run(t, "up", "--dsn", dsn, "--dir", migrationDir(t)); err != nil {
		t.Fatalf("up: %v", err)
	}

	stdout, _, err = run(t, "status", "--dsn", dsn, "--json")
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	reported := decodeStatus(t, stdout)

	if len(reported) != 1 {
		t.Fatalf("reported %+v, want one step", reported)
	}

	step := reported[0]

	if step.Name != "add_email" || step.Status != ledger.StatusSucceeded || step.Attempts != 1 {
		t.Fatalf("step is %+v", step)
	}
}

// TestStatusRejectsBadInvocations covers the ways the report can be asked for
// and not produced.
func TestStatusRejectsBadInvocations(t *testing.T) {
	requireHarness(t)

	cases := map[string][]string{
		"no dsn":              {"status"},
		"unreachable":         {"status", "--dsn", shared.DSN("no_such_database")},
		"unexpected argument": {"status", "--dsn", "postgres://x/y", "extra"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := run(t, args...); err == nil {
				t.Fatalf("%v was accepted", args)
			}
		})
	}
}

// decodeStatus reads the JSON report from a status run.
func decodeStatus(t *testing.T, stdout string) []mig.StepStatus {
	t.Helper()

	var status []mig.StepStatus

	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &status); err != nil {
		t.Fatalf("decode status %q: %v", stdout, err)
	}

	return status
}
