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

// Package fix builds executable replacements for flagged statements.
//
// A fix is ordered mig-format steps, not prose. Statements are carried as
// parse trees and deparsed at render time, so identifier quoting is the
// server's own. Every step carries a comment saying why it exists: the
// moment the output looks like machine noise, nobody reviews it, and the
// reviewability is the point.
//
// A fix that cannot be completed safely as pure SQL is a scaffold: the same
// steps rendered commented out, under a TODO naming what remains. Replacing
// a working statement with half a fix would be worse than no fix.
package fix

import (
	"fmt"
	"strings"
	"sync"

	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/plan"
)

// Backfill marks a step as a batched backfill.
type Backfill struct {
	// Table and Key feed the annotation. The key is assumed, not known:
	// offline nothing says which column is the primary key.
	Table string
	Key   string
	Batch int

	// Satisfied is the predicate deciding whether work remains, which the
	// format requires: the cursor lives in the ledger, and the ledger may
	// not decide that.
	Satisfied *pgquery.Node
}

// Step is one generated migration step.
type Step struct {
	Name     string
	Comment  string
	NoTx     bool
	Backfill *Backfill

	// Satisfied overrides the executor's inferred predicate, as SQL text. A
	// generated pattern needs it when a later step undoes what an earlier
	// step's inferred predicate would look for, which is what dropping a
	// scaffolding constraint does.
	Satisfied string

	// Stmts is the step's SQL. More than one statement means the step is a
	// single transaction doing all of them.
	Stmts []*pgquery.Node
}

// Fix is the ordered replacement for one flagged statement.
type Fix struct {
	Steps []Step

	// Scaffold marks a plan that must not run as written. It renders fully
	// commented out, and TODO says what has to happen first.
	Scaffold bool
	TODO     string
}

// The cursor placeholders of the backfill format. Deparsing renders the
// bound parameters $1 and $2; the format wants these spellings.
const (
	cursorLow  = ":cursor_lo"
	cursorHigh = ":cursor_hi"
)

// grammarVersion is the version the parser stamps on its trees. The deparser
// refuses a tree carrying any other, and the binding exports no constant for
// it. A failed parse yields zero, which the deparser then reports.
var grammarVersion = sync.OnceValue(func() int32 {
	tree, _ := pgquery.Parse("")

	return tree.GetVersion()
})

// Render turns the fix into mig-format annotated SQL.
func (f *Fix) Render() (string, error) {
	out := &strings.Builder{}

	if f.Scaffold {
		_, _ = fmt.Fprintf(out, "-- TODO: %s\n", f.TODO)
		_, _ = out.WriteString("-- The steps below are a plan, not a migration; uncomment them once the\n")
		_, _ = out.WriteString("-- TODO above is resolved.\n--\n")
	}

	for i, step := range f.Steps {
		if i > 0 {
			_, _ = out.WriteString("\n")
		}

		block, err := renderStep(step)
		if err != nil {
			return "", err
		}

		if f.Scaffold {
			block = commentOut(block)
		}

		_, _ = out.WriteString(block)
	}

	return out.String(), nil
}

// renderStep renders one step: annotations, comment, statements. The comment
// sits inside the step body; a comment above the step annotation would open
// an implicit step of its own and refuse to load.
func renderStep(step Step) (string, error) {
	out := &strings.Builder{}

	_, _ = fmt.Fprintf(out, "%s%s %s\n", plan.AnnotationPrefix, plan.AnnotationStep, step.Name)

	if step.NoTx {
		_, _ = fmt.Fprintf(out, "%s%s\n", plan.AnnotationPrefix, plan.AnnotationNoTx)
	}

	if step.Backfill != nil {
		_, _ = fmt.Fprintf(out, "%s%s %s=%s %s=%s %s=%d\n",
			plan.AnnotationPrefix, plan.AnnotationBackfill,
			plan.BackfillTable, step.Backfill.Table,
			plan.BackfillKey, step.Backfill.Key,
			plan.BackfillBatch, step.Backfill.Batch)

		satisfied, err := deparse(step.Backfill.Satisfied)
		if err != nil {
			return "", fmt.Errorf("step %q: render satisfied predicate: %w", step.Name, err)
		}

		_, _ = fmt.Fprintf(out, "%s%s sql(%s)\n",
			plan.AnnotationPrefix, plan.AnnotationSatisfied, satisfied)
	}

	if step.Satisfied != "" {
		_, _ = fmt.Fprintf(out, "%s%s sql(%s)\n",
			plan.AnnotationPrefix, plan.AnnotationSatisfied, step.Satisfied)
	}

	_, _ = fmt.Fprintf(out, "-- %s\n", step.Comment)

	for _, stmt := range step.Stmts {
		sql, err := deparse(stmt)
		if err != nil {
			return "", fmt.Errorf("step %q: render statement: %w", step.Name, err)
		}

		if step.Backfill != nil {
			sql = strings.ReplaceAll(sql, "$1", cursorLow)
			sql = strings.ReplaceAll(sql, "$2", cursorHigh)
		}

		_, _ = fmt.Fprintf(out, "%s;\n", sql)
	}

	return out.String(), nil
}

// commentOut prefixes every line of a rendered block.
func commentOut(block string) string {
	lines := strings.Split(strings.TrimRight(block, "\n"), "\n")

	for i, line := range lines {
		if line == "" {
			lines[i] = "--"
			continue
		}

		lines[i] = "-- " + line
	}

	return strings.Join(lines, "\n") + "\n"
}

// deparse renders one statement through the server's own grammar.
func deparse(stmt *pgquery.Node) (string, error) {
	return pgquery.Deparse(&pgquery.ParseResult{
		Version: grammarVersion(),
		Stmts:   []*pgquery.RawStmt{{Stmt: stmt}},
	})
}
