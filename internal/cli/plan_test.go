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
	"path/filepath"
	"strings"
	"testing"

	"github.com/tochemey/mig/pkg/mig"
)

// The plan command is the one that answers "what will this run check?" before
// anyone points it at a database. It touches nothing, so it needs no container.

// TestPlanShowsWhatEachStepWillBeJudgedBy covers the whole inference table
// through the command that prints it.
func TestPlanShowsWhatEachStepWillBeJudgedBy(t *testing.T) {
	dir := t.TempDir()

	const body = `-- +mig step: add_column
ALTER TABLE users ADD COLUMN email text;

-- +mig step: index_email
-- +mig notx
CREATE INDEX CONCURRENTLY idx_users_email ON users (email);

-- +mig step: not_null
ALTER TABLE users ADD CONSTRAINT users_email_nn CHECK (email IS NOT NULL) NOT VALID;

-- +mig step: validate
-- +mig notx
ALTER TABLE users VALIDATE CONSTRAINT users_email_nn;

-- +mig step: audit
CREATE TABLE audit (id bigint PRIMARY KEY);

-- +mig step: drop_legacy
ALTER TABLE users DROP COLUMN legacy_email;

-- +mig step: mood
-- +mig notx
ALTER TYPE mood ADD VALUE 'ok';
`

	write(t, dir, "20240817120000_email.sql", body)

	stdout, _, err := run(t, "plan", "--dir", dir)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	want := []string{
		"20240817120000_email",
		"column users.email exists",
		"index idx_users_email exists and is valid and ready",
		"constraint users.users_email_nn exists",
		"constraint users.users_email_nn exists and is validated",
		"relation audit exists",
		"table users exists and column users.legacy_email does not",
		`enum mood has label "ok"`,
	}

	for _, line := range want {
		if !strings.Contains(stdout, line) {
			t.Fatalf("plan does not mention %q:\n%s", line, stdout)
		}
	}

	// Kinds are shown too, since they decide how a step is recovered.
	for _, kind := range []string{"ddl_tx", "ddl_notx"} {
		if !strings.Contains(stdout, kind) {
			t.Fatalf("plan does not show the %s kind:\n%s", kind, stdout)
		}
	}
}

// TestPlanReportsAnUnreconcilableStep covers the refusal being visible before a
// database is involved. Showing the step and failing is more useful than either
// hiding it or printing nothing.
func TestPlanReportsAnUnreconcilableStep(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "20240817120000_odd.sql", `-- +mig step: vacuum
-- +mig notx
VACUUM users;
`)

	stdout, _, err := run(t, "plan", "--dir", dir)
	if err == nil {
		t.Fatalf("plan accepted an unreconcilable step:\n%s", stdout)
	}

	if !strings.Contains(stdout, mig.Unreconcilable) {
		t.Fatalf("plan does not show which step cannot be reconciled:\n%s", stdout)
	}

	if !strings.Contains(err.Error(), "satisfied:") {
		t.Fatalf("the failure does not say how to fix it: %v", err)
	}
}

// TestPlanShowsATransactionalStepNeedsNoPredicate covers the one kind that is
// judged by its ledger row, because that row commits with its work.
func TestPlanShowsATransactionalStepNeedsNoPredicate(t *testing.T) {
	dir := t.TempDir()

	write(t, dir, "20240817120000_odd.sql", "VACUUM users;\n")

	stdout, _, err := run(t, "plan", "--dir", dir)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	if !strings.Contains(stdout, "ledger") {
		t.Fatalf("plan does not say what judges a transactional step:\n%s", stdout)
	}
}

// TestPlanRejectsAMissingDirectory covers a mistyped --dir.
func TestPlanRejectsAMissingDirectory(t *testing.T) {
	if _, _, err := run(t, "plan", "--dir", filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("plan accepted a directory that does not exist")
	}
}
