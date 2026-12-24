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

package report_test

import (
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/lint/report"
	"github.com/tochemey/mig/internal/lint/rules"
)

// markdownOf renders one comment.
func markdownOf(t *testing.T, findings []rules.Finding) string {
	t.Helper()

	var out strings.Builder

	if err := report.Markdown(&out, findings); err != nil {
		t.Fatalf("render: %v", err)
	}

	return out.String()
}

func TestMarkdownSummarisesTheLocks(t *testing.T) {
	findings := []rules.Finding{
		{
			RuleID: rules.L004, Severity: rules.SeverityError,
			Message:  "this changes the column's type, which rewrites the table",
			Detail:   "ACCESS EXCLUSIVE on users (41.2M rows, 340.0 GB); blocks reads and writes",
			Estimate: "estimated 38m to 55m",
			File:     "20240817120000_widen.sql", Span: rules.Span{Line: 3},
			Fix: "-- +mig step: x\n",
		},
		{
			RuleID: rules.L001, Severity: rules.SeverityWarn,
			Message: "this build takes SHARE",
			File:    "20240817120000_widen.sql",
		},
	}

	got := markdownOf(t, findings)

	for _, want := range []string{
		"### mig lint",
		"2 findings: 1 error(s), 1 warning(s).",
		"| file | rule | severity | what happens | lock | estimate |",
		"| `20240817120000_widen.sql:3` | L004 | error |",
		"ACCESS EXCLUSIVE on users (41.2M rows, 340.0 GB); blocks reads and writes",
		"estimated 38m to 55m",
		"1 finding has a rewrite available: `mig lint --fix`.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("comment lacks %q:\n%s", want, got)
		}
	}

	// A finding the engine could not place is named by its file alone rather
	// than pointed at line zero, and its empty columns keep their shape.
	if !strings.Contains(got, "| `20240817120000_widen.sql` | L001 | warn | this build takes SHARE | - | - |") {
		t.Errorf("the unlocated finding rendered wrong:\n%s", got)
	}
}

// TestMarkdownEscapesTheTable pins that a finding cannot break out of its
// cell: a pipe would end the column and a newline the row.
func TestMarkdownEscapesTheTable(t *testing.T) {
	findings := []rules.Finding{{
		RuleID: rules.L040, Severity: rules.SeverityWarn,
		Message: "this UPDATE has no WHERE\nand touches a | b",
		File:    "1_m.sql", Span: rules.Span{Line: 1},
	}}

	got := markdownOf(t, findings)

	if strings.Contains(got, "a | b") {
		t.Errorf("an unescaped pipe reached the table:\n%s", got)
	}

	if !strings.Contains(got, `this UPDATE has no WHERE and touches a \| b`) {
		t.Errorf("the message did not survive escaping:\n%s", got)
	}

	// One finding is one row: the heading, the count and the table's two
	// header lines are the rest, and a message with a newline in it must not
	// have added a seventh.
	if lines := strings.Count(strings.TrimSpace(got), "\n"); lines != 6 {
		t.Errorf("comment has %d line breaks:\n%s", lines, got)
	}
}

// TestMarkdownSaysSoWhenThereIsNothing covers the comment a clean run posts,
// which has to replace the previous one rather than leave it standing.
func TestMarkdownSaysSoWhenThereIsNothing(t *testing.T) {
	got := markdownOf(t, nil)

	if !strings.Contains(got, "No lock hazards found.") {
		t.Errorf("a clean run rendered:\n%s", got)
	}
}

// TestMarkdownCountsOneOfEach covers the singular phrasings.
func TestMarkdownCountsOneOfEach(t *testing.T) {
	got := markdownOf(t, []rules.Finding{{
		RuleID: rules.L001, Severity: rules.SeverityWarn, File: "1_m.sql",
	}})

	if !strings.Contains(got, "1 finding: 0 error(s), 1 warning(s).") {
		t.Errorf("comment lacks the singular count:\n%s", got)
	}

	if strings.Contains(got, "rewrite available") {
		t.Errorf("a finding without a fix advertised one:\n%s", got)
	}
}

// TestMarkdownCountsSeveralFixes covers the plural of the fix line.
func TestMarkdownCountsSeveralFixes(t *testing.T) {
	fixable := rules.Finding{
		RuleID: rules.L001, Severity: rules.SeverityWarn, File: "1_m.sql", Fix: "-- +mig step: x\n",
	}

	got := markdownOf(t, []rules.Finding{fixable, fixable})

	if !strings.Contains(got, "2 findings have a rewrite available") {
		t.Errorf("comment lacks the plural fix line:\n%s", got)
	}
}

func TestMarkdownSaysWhyARewriteIsMissing(t *testing.T) {
	got := markdownOf(t, []rules.Finding{{
		RuleID: rules.L007, Severity: rules.SeverityWarn, File: "1_m.sql",
		Span:     rules.Span{Line: 2},
		FixError: "the rewrite could not be rendered: boom",
	}})

	if !strings.Contains(got, "\n`1_m.sql:2` L007: the rewrite could not be rendered: boom\n") {
		t.Errorf("the render error is missing:\n%s", got)
	}

	if strings.Contains(got, "rewrite available") {
		t.Errorf("a failed rewrite was advertised:\n%s", got)
	}
}

func TestMarkdownReportsItsSink(t *testing.T) {
	if err := report.Markdown(failWriter{}, nil); err == nil {
		t.Error("a failed write went unreported")
	}
}
