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

package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/tochemey/mig/internal/lint/rules"
)

// blank is what an empty cell holds in a rendered table, since a column that
// is truly empty reads as a rendering fault rather than as nothing to report.
const blank = "-"

// Markdown renders one pull-request comment: what these migrations lock, for
// how long, and what that blocks.
//
// It is a summary rather than a list of annotations. Those are [SARIF]'s, and
// this is the shape of the risk in one place, for a reviewer deciding whether
// to approve.
func Markdown(w io.Writer, findings []rules.Finding) error {
	out := &strings.Builder{}

	_, _ = fmt.Fprintf(out, "### %s\n\n", toolName)

	if len(findings) == 0 {
		_, _ = fmt.Fprintln(out, "No lock hazards found.")

		return flush(w, out.String())
	}

	errors, warnings, fixable := 0, 0, 0

	for _, finding := range findings {
		switch finding.Severity {
		case rules.SeverityError:
			errors++
		case rules.SeverityWarn:
			warnings++
		}

		if finding.Fix != "" {
			fixable++
		}
	}

	_, _ = fmt.Fprintf(out, "%s: %d error(s), %d warning(s).\n\n",
		count(len(findings), "finding"), errors, warnings)

	_, _ = fmt.Fprintln(out, "| file | rule | severity | what happens | lock | estimate |")
	_, _ = fmt.Fprintln(out, "| --- | --- | --- | --- | --- | --- |")

	for _, finding := range findings {
		_, _ = fmt.Fprintf(out, "| %s | %s | %s | %s | %s | %s |\n",
			cell(where(finding)), cell(finding.RuleID), cell(finding.Severity.String()),
			cell(finding.Message), cell(finding.Detail), cell(finding.Estimate))
	}

	if fixable > 0 {
		_, _ = fmt.Fprintf(out, "\n%s a rewrite available: `mig lint --fix`.\n",
			have(fixable))
	}

	for _, finding := range findings {
		if finding.FixError != "" {
			_, _ = fmt.Fprintf(out, "\n%s %s: %s\n",
				where(finding), finding.RuleID, cell(finding.FixError))
		}
	}

	return flush(w, out.String())
}

// where names the file and, when it is known, the line.
func where(finding rules.Finding) string {
	if finding.Span.Line == 0 {
		return fmt.Sprintf("`%s`", finding.File)
	}

	return fmt.Sprintf("`%s:%d`", finding.File, finding.Span.Line)
}

// have phrases the fix count as the sentence it opens.
func have(fixable int) string {
	if fixable == 1 {
		return "1 finding has"
	}

	return fmt.Sprintf("%d findings have", fixable)
}

// count renders a quantity with its noun, pluralised.
func count(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}

	return fmt.Sprintf("%d %ss", n, noun)
}

// cell escapes the text of one table cell: a pipe would end the column early,
// and a newline the row.
func cell(value string) string {
	if value == "" {
		return blank
	}

	value = strings.ReplaceAll(value, "|", `\|`)

	return strings.Join(strings.Fields(value), " ")
}

// flush writes the rendered comment.
func flush(w io.Writer, rendered string) error {
	if _, err := io.WriteString(w, rendered); err != nil {
		return fmt.Errorf("write report: %w", err)
	}

	return nil
}
