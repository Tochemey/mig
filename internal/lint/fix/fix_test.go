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

package fix

import (
	"strings"
	"testing"

	pgquery "github.com/pganalyze/pg_query_go/v6"
)

// stmt parses one statement for a hand-built step.
func stmt(t *testing.T, sql string) *pgquery.Node {
	t.Helper()

	tree, err := pgquery.Parse(sql)
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}

	return tree.Stmts[0].GetStmt()
}

func TestRenderAnnotatesEverySetting(t *testing.T) {
	f := &Fix{Steps: []Step{
		{
			Name:    "one",
			Comment: "why one exists",
			Stmts:   []*pgquery.Node{stmt(t, "SELECT 1")},
		},
		{
			Name:    "two",
			Comment: "why two exists",
			NoTx:    true,
			Backfill: &Backfill{
				Table:     "t",
				Key:       "id",
				Batch:     100,
				Satisfied: stmt(t, "SELECT true"),
			},
			Stmts: []*pgquery.Node{stmt(t, "UPDATE t SET c = 1 WHERE id > $1 AND id <= $2")},
		},
	}}

	got, err := f.Render()
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	want := "-- +mig step: one\n" +
		"-- why one exists\n" +
		"SELECT 1;\n" +
		"\n" +
		"-- +mig step: two\n" +
		"-- +mig notx\n" +
		"-- +mig backfill: table=t key=id batch=100\n" +
		"-- +mig satisfied: sql(SELECT true)\n" +
		"-- why two exists\n" +
		"UPDATE t SET c = 1 WHERE id > :cursor_lo AND id <= :cursor_hi;\n"

	if got != want {
		t.Errorf("rendered:\n%q\nwant:\n%q", got, want)
	}
}

func TestRenderScaffoldCommentsEverything(t *testing.T) {
	f := &Fix{
		Scaffold: true,
		TODO:     "decide something first",
		Steps: []Step{{
			Name:    "planned",
			Comment: "why\n\nwith a gap",
			Stmts:   []*pgquery.Node{stmt(t, "SELECT 1")},
		}},
	}

	got, err := f.Render()
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	if !strings.HasPrefix(got, "-- TODO: decide something first\n") {
		t.Errorf("scaffold does not lead with its TODO:\n%s", got)
	}

	for line := range strings.SplitSeq(strings.TrimRight(got, "\n"), "\n") {
		if line != "" && line != "--" && !strings.HasPrefix(line, "-- ") {
			t.Errorf("scaffold line %q is not commented out", line)
		}
	}

	if !strings.Contains(got, "-- -- +mig step: planned\n") {
		t.Errorf("scaffold lost its step annotation:\n%s", got)
	}
}

func TestRenderReportsAnUndeparsableStatement(t *testing.T) {
	f := &Fix{Steps: []Step{{Name: "broken", Comment: "c", Stmts: []*pgquery.Node{{}}}}}

	if _, err := f.Render(); err == nil {
		t.Error("an empty node rendered without error")
	}
}

func TestRenderReportsAnUndeparsablePredicate(t *testing.T) {
	f := &Fix{Steps: []Step{{
		Name:     "broken",
		Comment:  "c",
		Backfill: &Backfill{Table: "t", Key: "id", Batch: 1, Satisfied: &pgquery.Node{}},
		Stmts:    []*pgquery.Node{stmt(t, "SELECT 1")},
	}}}

	if _, err := f.Render(); err == nil {
		t.Error("an empty predicate rendered without error")
	}
}
