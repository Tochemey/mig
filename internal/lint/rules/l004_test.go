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
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/lint/rules"
)

// TestL004 runs the rule's fixture: the hazard in its flagged form next to
// the spellings and orderings that must stay silent.
func TestL004(t *testing.T) { golden(t, "l004") }

// TestL004KnowsTheNoRewriteTransitions pins the changes Postgres performs in
// place when the plan's own DDL shows the prior type, and that everything
// else, the unknown prior included, keeps the warning.
func TestL004KnowsTheNoRewriteTransitions(t *testing.T) {
	found := runFiles(t, rules.L004, map[string]string{
		"1_shape.sql": `
CREATE TABLE profiles (bio varchar(100), score numeric(10, 2), age integer, code varchar(8));
`,
		"2_change.sql": `
ALTER TABLE profiles ALTER COLUMN bio TYPE varchar(255);
ALTER TABLE profiles ALTER COLUMN bio TYPE varchar;
ALTER TABLE profiles ALTER COLUMN bio TYPE text;
ALTER TABLE profiles ALTER COLUMN score TYPE numeric(12, 2);
ALTER TABLE profiles ALTER COLUMN score TYPE numeric;
ALTER TABLE profiles ALTER COLUMN age TYPE integer;
ALTER TABLE profiles ALTER COLUMN age TYPE bigint;
ALTER TABLE profiles ALTER COLUMN code TYPE varchar(4);
ALTER TABLE profiles ALTER COLUMN score TYPE numeric(12, 4);
ALTER TABLE profiles ALTER COLUMN mystery TYPE text;
`,
	})

	// The widenings, the unbindings, the move to text and the no-op stay
	// silent; the bigint, the narrowed varchar, the reshaped numeric and the
	// column the plan never typed all warn.
	if len(found) != 4 {
		t.Fatalf("found %d L004 findings, want 4: %+v", len(found), found)
	}

	for _, finding := range found {
		if !strings.Contains(finding.Message, "profiles") {
			t.Errorf("a finding lost its table: %q", finding.Message)
		}
	}
}
