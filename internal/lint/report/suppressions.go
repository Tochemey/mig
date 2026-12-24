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
	"text/tabwriter"
	"time"

	"github.com/tochemey/mig/internal/lint/policy"
)

// day is the unit a suppression's age is reported in; anything finer is noise
// on a number this approximate.
const day = 24 * time.Hour

// The states a directive is reported in.
const (
	stateUsed   = "used"
	stateUnused = "unused"
	stateBroken = "broken"
)

// Suppressions renders the audit: every lint directive in the migrations,
// what it silences, how old it is and whether it is still doing anything.
//
// Age is the migration's, taken from the version in its file name, so a
// directive added to an old migration long after the fact reads older than it
// is, and one in a history adopted from another tool has no age at all. The
// clock is the caller's, so the report can be tested.
func Suppressions(w io.Writer, directives []policy.Directive, now time.Time) error {
	if len(directives) == 0 {
		if _, err := io.WriteString(w, "no lint directives\n"); err != nil {
			return fmt.Errorf("write report: %w", err)
		}

		return nil
	}

	// The rows are buffered until the columns are known, so the sink's own
	// failure surfaces at the flush and is reported there.
	out := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	_, _ = fmt.Fprintln(out, "FILE\tLINE\tRULE\tAGE\tSTATE\tREASON")

	for _, directive := range directives {
		reason := directive.Reason
		if directive.Problem != "" {
			reason = directive.Problem
		}

		_, _ = fmt.Fprintf(out, "%s\t%d\t%s\t%s\t%s\t%s\n",
			directive.File, directive.Span.Line, ruleOf(directive),
			age(directive.Written, now), state(directive), reason)
	}

	if err := out.Flush(); err != nil {
		return fmt.Errorf("write report: %w", err)
	}

	return nil
}

// ruleOf names the rule a directive silences.
func ruleOf(directive policy.Directive) string {
	if directive.RuleID == "" {
		return blank
	}

	return directive.RuleID
}

// state says whether the directive is still earning its place.
func state(directive policy.Directive) string {
	switch {
	case directive.Problem != "":
		return stateBroken
	case directive.Used:
		return stateUsed
	default:
		return stateUnused
	}
}

// age renders how long ago the migration was written.
func age(written, now time.Time) string {
	if written.IsZero() {
		return blank
	}

	days := int(now.Sub(written) / day)
	if days < 0 {
		days = 0
	}

	return fmt.Sprintf("%dd", days)
}
