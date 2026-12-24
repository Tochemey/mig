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
	"errors"
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/lint/report"
	"github.com/tochemey/mig/internal/lint/rules"
)

// failWriter refuses every write, for the paths where the sink is the
// problem.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("sink failed")
}

func TestHumanRendersPositionCaretAndDetail(t *testing.T) {
	source := "ALTER TABLE t DROP COLUMN c;\nCREATE INDEX i ON t (c);\n"

	finding := rules.Finding{
		RuleID:   rules.L001,
		Severity: rules.SeverityWarn,
		Message:  "blocks writes",
		Detail:   "SHARE on t (12 rows, 8.0 kB)",
		Estimate: "estimated 2m to 5m",
		File:     "m.sql",
		Span:     rules.Span{Start: 29, End: 53, Line: 2},
		Fix:      "-- +mig step: i\nCREATE INDEX CONCURRENTLY i ON t (c);\n",
	}

	var out strings.Builder

	if err := report.Human(&out, []rules.Finding{finding}, map[string]string{"m.sql": source}); err != nil {
		t.Fatalf("render: %v", err)
	}

	want := "m.sql:2: warn L001: blocks writes\n" +
		"    CREATE INDEX i ON t (c);\n" +
		"    ^\n" +
		"    SHARE on t (12 rows, 8.0 kB)\n" +
		"    estimated 2m to 5m\n" +
		"    a rewrite is available: mig lint --fix\n" +
		"\n" +
		"1 finding(s): 0 error(s), 1 warning(s)\n"

	if out.String() != want {
		t.Errorf("rendered:\n%q\nwant:\n%q", out.String(), want)
	}
}

func TestHumanDegradesWithoutSource(t *testing.T) {
	findings := []rules.Finding{
		{
			// No entry in sources, so no quoted line.
			RuleID: rules.L010, Severity: rules.SeverityError, Message: "no", File: "gone.sql",
			Span: rules.Span{Line: 3},
		},
		{
			// An unlocated statement has no line to point at, and no detail.
			RuleID: rules.L002, Severity: rules.SeverityInfo, Message: "hm", File: "m.sql",
		},
		{
			// A finding on a final line that ends without a newline.
			RuleID: rules.L001, Severity: rules.SeverityWarn, Message: "w", File: "m.sql",
			Span: rules.Span{Start: 0, End: 8, Line: 1},
		},
	}

	var out strings.Builder

	err := report.Human(&out, findings, map[string]string{"m.sql": "SELECT 1"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	rendered := out.String()

	for _, expect := range []string{
		"gone.sql:3: error L010: no\n",
		"m.sql:0: info L002: hm\n",
		"    SELECT 1\n    ^\n",
		"3 finding(s): 1 error(s), 1 warning(s)\n",
	} {
		if !strings.Contains(rendered, expect) {
			t.Errorf("rendered output lacks %q:\n%s", expect, rendered)
		}
	}

	if strings.Contains(rendered, "gone.sql:3: error L010: no\n    ") {
		t.Error("a finding without source still quoted a line")
	}
}

func TestHumanSaysWhyARewriteIsMissing(t *testing.T) {
	findings := []rules.Finding{{
		RuleID: rules.L007, Severity: rules.SeverityWarn, Message: "w", File: "m.sql",
		FixError: "the rewrite could not be rendered: boom",
	}}

	var out strings.Builder

	if err := report.Human(&out, findings, nil); err != nil {
		t.Fatalf("render: %v", err)
	}

	if !strings.Contains(out.String(), "    the rewrite could not be rendered: boom\n") {
		t.Errorf("the render error is missing:\n%s", out.String())
	}

	if strings.Contains(out.String(), "a rewrite is available") {
		t.Errorf("a failed rewrite was advertised:\n%s", out.String())
	}
}

func TestHumanStaysSilentWhenClean(t *testing.T) {
	var out strings.Builder

	if err := report.Human(&out, nil, nil); err != nil {
		t.Fatalf("render: %v", err)
	}

	if out.Len() != 0 {
		t.Errorf("clean run rendered %q", out.String())
	}
}

func TestHumanReportsitsSink(t *testing.T) {
	findings := []rules.Finding{{RuleID: rules.L001, Severity: rules.SeverityWarn, Message: "w"}}

	if err := report.Human(failWriter{}, findings, nil); err == nil {
		t.Error("a failed write went unreported")
	}
}
