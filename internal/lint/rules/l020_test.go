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

package rules_test

import (
	"testing"
	"testing/fstest"

	"github.com/tochemey/mig/internal/lint"
	"github.com/tochemey/mig/internal/lint/rules"
	"github.com/tochemey/mig/internal/plan"
)

// TestL020 runs the rule's fixture: two tables locked for one transaction,
// next to the shapes that hold one lock or none.
func TestL020(t *testing.T) { golden(t, "l020") }

// runFiles lints a plan of several files and returns the findings for one
// rule, which is what the cross-file shapes need: a fixture is one file, and
// a relation created in an earlier file of the same plan is not fresh.
func runFiles(t *testing.T, rule string, files map[string]string) []rules.Finding {
	t.Helper()

	fsys := fstest.MapFS{}

	for name, body := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(body)}
	}

	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	result, err := lint.Run(fsys, loaded, 18, nil, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	var found []rules.Finding

	for _, finding := range result.Findings {
		if finding.RuleID == rule {
			found = append(found, finding)
		}
	}

	return found
}

// TestL020CollapsesLockDomains pins that an index, a sequence and a view of
// the plan all belong to their table's lock domain: a step churning every
// dependent of one table alongside the table itself is one window, and a
// view whose base goes untouched stays a window of its own.
func TestL020CollapsesLockDomains(t *testing.T) {
	found := runFiles(t, rules.L020, map[string]string{
		"1_shape.sql": `
CREATE SEQUENCE accounts_id_seq;
CREATE TABLE accounts (id integer NOT NULL DEFAULT nextval('accounts_id_seq'::regclass));
CREATE INDEX idx_accounts_id ON accounts (id);
CREATE VIEW account_names AS SELECT id FROM accounts;
`,
		"2_one_domain.sql": `
DROP VIEW account_names;
DROP INDEX idx_accounts_id;
DROP SEQUENCE accounts_id_seq;
ALTER TABLE accounts ADD COLUMN note text;
CREATE VIEW account_names AS SELECT id, note FROM accounts;
`,
		"3_two_domains.sql": `
DROP VIEW account_names;
ALTER TABLE users ADD COLUMN note text;
`,
	})

	if len(found) != 1 {
		t.Fatalf("found %d L020 findings, want only the untouched-base one: %+v", len(found), found)
	}

	if found[0].File != "3_two_domains.sql" {
		t.Errorf("the finding sits in %s, want the file whose view base goes untouched", found[0].File)
	}
}
