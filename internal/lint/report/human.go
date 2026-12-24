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

// Package report renders lint findings: human for a terminal, JSON for
// scripting.
package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/tochemey/mig/internal/lint/rules"
)

// Human renders findings for a terminal: position, severity, rule and
// message, the offending source line with a caret under it, and the lock
// detail. Sources maps each file to its contents; a finding whose file or
// position is unknown is rendered without the source line.
func Human(w io.Writer, findings []rules.Finding, sources map[string]string) error {
	if len(findings) == 0 {
		return nil
	}

	out := &strings.Builder{}
	errors, warnings := 0, 0

	for _, f := range findings {
		switch f.Severity {
		case rules.SeverityError:
			errors++
		case rules.SeverityWarn:
			warnings++
		}

		_, _ = fmt.Fprintf(out, "%s:%d: %s %s: %s\n", f.File, f.Span.Line, f.Severity, f.RuleID, f.Message)

		if source, ok := sources[f.File]; ok && f.Span.Line > 0 {
			line, column := lineAt(source, f.Span.Start)
			_, _ = fmt.Fprintf(out, "    %s\n    %s^\n", line, strings.Repeat(" ", column))
		}

		if f.Detail != "" {
			_, _ = fmt.Fprintf(out, "    %s\n", f.Detail)
		}

		if f.Estimate != "" {
			_, _ = fmt.Fprintf(out, "    %s\n", f.Estimate)
		}

		if f.Fix != "" {
			_, _ = fmt.Fprintln(out, "    a rewrite is available: mig lint --fix")
		}

		if f.FixError != "" {
			_, _ = fmt.Fprintf(out, "    %s\n", f.FixError)
		}

		_, _ = fmt.Fprintln(out)
	}

	_, _ = fmt.Fprintf(out, "%d finding(s): %d error(s), %d warning(s)\n", len(findings), errors, warnings)

	if _, err := io.WriteString(w, out.String()); err != nil {
		return fmt.Errorf("write report: %w", err)
	}

	return nil
}

// lineAt returns the line holding a byte offset and the offset's column
// within it.
func lineAt(source string, offset int) (string, int) {
	start := strings.LastIndexByte(source[:offset], '\n') + 1

	end := strings.IndexByte(source[start:], '\n')
	if end < 0 {
		end = len(source) - start
	}

	return source[start : start+end], offset - start
}
