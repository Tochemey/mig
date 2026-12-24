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
	"encoding/json"
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/lint/report"
	"github.com/tochemey/mig/internal/lint/rules"
)

func TestJSONRendersFindings(t *testing.T) {
	findings := []rules.Finding{{
		RuleID: rules.L001, Severity: rules.SeverityWarn, Message: "w",
		File: "m.sql", Step: "s", Span: rules.Span{Start: 1, End: 2, Line: 1},
	}}

	var out strings.Builder

	if err := report.JSON(&out, findings); err != nil {
		t.Fatalf("render: %v", err)
	}

	var decoded struct {
		Findings []map[string]any `json:"findings"`
	}

	if err := json.Unmarshal([]byte(out.String()), &decoded); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}

	if len(decoded.Findings) != 1 || decoded.Findings[0]["rule"] != rules.L001 ||
		decoded.Findings[0]["severity"] != "warn" {
		t.Errorf("decoded %+v", decoded.Findings)
	}
}

func TestJSONRendersAnEmptyListWhenClean(t *testing.T) {
	var out strings.Builder

	if err := report.JSON(&out, nil); err != nil {
		t.Fatalf("render: %v", err)
	}

	want := "{\n  \"findings\": []\n}\n"
	if out.String() != want {
		t.Errorf("rendered %q, want %q", out.String(), want)
	}
}

func TestJSONReportsItsSink(t *testing.T) {
	if err := report.JSON(failWriter{}, nil); err == nil {
		t.Error("a failed write went unreported")
	}
}
