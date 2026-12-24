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
	"github.com/tochemey/mig/internal/lint/lockmodel"
	"github.com/tochemey/mig/internal/lint/rules"
	"github.com/tochemey/mig/internal/lint/stats"
	"github.com/tochemey/mig/internal/plan"
)

// TestL041 runs the rule's fixture, which is silent: the rule needs a size
// only the catalog knows, and the offline pass has none.
func TestL041(t *testing.T) { golden(t, "l041") }

// TestL041FiresOnlyOnASizeTheCatalogGave covers the half the fixture cannot
// show: the rule is about bloat on a large table, and large is not something
// the offline pass knows.
func TestL041FiresOnlyOnASizeTheCatalogGave(t *testing.T) {
	const migration = "-- +mig step: prune\nDELETE FROM sessions WHERE expires_at < now();\n"

	sessions := lockmodel.Relation{Name: "sessions"}

	cases := []struct {
		name     string
		snapshot *stats.Snapshot
		want     bool
	}{
		{name: "offline it stays silent"},
		{
			name: "a small table is not worth the words",
			snapshot: stats.Of(map[lockmodel.Relation]stats.Table{
				sessions: {Exists: true, Rows: 500, Bytes: 1 << 20},
			}),
		},
		{
			name: "a large table is",
			snapshot: stats.Of(map[lockmodel.Relation]stats.Table{
				sessions: {Exists: true, Rows: 40_000_000, Bytes: 8 << 30},
			}),
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"1_m.sql": &fstest.MapFile{Data: []byte(migration)}}

			loaded, err := plan.LoadFS(fsys)
			if err != nil {
				t.Fatalf("load: %v", err)
			}

			result, err := lint.Run(fsys, loaded, 18, tc.snapshot, nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}

			findings := result.Findings
			fired := false

			for _, finding := range findings {
				if finding.RuleID == rules.L041 {
					fired = true
				}
			}

			if fired != tc.want {
				t.Errorf("fired = %v, want %v: %+v", fired, tc.want, findings)
			}
		})
	}
}
