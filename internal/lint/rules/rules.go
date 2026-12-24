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

// Package rules holds the lint rule catalog, one file per rule.
//
// A rule inspects one parsed statement, with the whole migration and the lock
// model's analysis in reach, and reports findings. Rule IDs are stable and
// never reused. A finding's message says what will happen in production; the
// detail line carries the lock mode and duration from the model.
//
// The credibility rule: a hazard whose cost is O(rows) is not reported
// against a table this same migration creates, because that table is empty
// when the statement runs. A linter that cries wolf gets disabled, and then
// it protects nothing.
package rules

import (
	"fmt"
	"time"

	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/lint/fix"
	"github.com/tochemey/mig/internal/lint/history"
	"github.com/tochemey/mig/internal/lint/lockmodel"
	"github.com/tochemey/mig/internal/lint/stats"
	"github.com/tochemey/mig/internal/parse"
	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/step"
)

// The rule IDs, spelled once here rather than at each rule and each test
// that names one. They are stable and never reused.
const (
	// L000 is the linter's own: not a hazard in the schema, but a lint
	// directive it cannot honour.
	L000 = "L000"

	L001 = "L001"
	L002 = "L002"
	L003 = "L003"
	L004 = "L004"
	L005 = "L005"
	L006 = "L006"
	L007 = "L007"
	L008 = "L008"
	L009 = "L009"
	L010 = "L010"
	L011 = "L011"

	L020 = "L020"
	L021 = "L021"
	L022 = "L022"
	L023 = "L023"
	L024 = "L024"
	L025 = "L025"

	L030 = "L030"
	L031 = "L031"
	L032 = "L032"
	L033 = "L033"
	L040 = "L040"
	L041 = "L041"
	L042 = "L042"
)

// descriptions says what each rule detects, in the words the catalog is read
// by. It is the one place the catalog is spelled out: a code-scanning UI is
// handed these, and a policy or a suppression naming a rule is checked
// against them, so a typo protects nothing quietly.
var descriptions = map[string]string{
	L000: "a lint directive the linter cannot honour",

	L001: "CREATE INDEX without CONCURRENTLY",
	L002: "CONCURRENTLY inside a transactional step",
	L003: "ADD COLUMN whose default rewrites the table",
	L004: "ALTER COLUMN TYPE causing a rewrite",
	L005: "SET NOT NULL without a proving validated CHECK",
	L006: "ADD FOREIGN KEY without NOT VALID",
	L007: "ADD CHECK without NOT VALID",
	L008: "ADD PRIMARY KEY without USING INDEX",
	L009: "inline UNIQUE in ADD COLUMN",
	L010: "VACUUM FULL or CLUSTER in a migration",
	L011: "REFRESH MATERIALIZED VIEW without CONCURRENTLY",

	L020: "several ACCESS EXCLUSIVE statements in one transaction",
	L021: "row work sharing a transaction with other DDL",
	L022: "an index built before the backfill that fills it",
	L023: "a foreign key added before the backfill that populates it",
	L024: "an enum value used in the transaction that added it",
	L025: "a blocking step with the lock timeout turned off",

	L030: "a column or table dropped out from under the application",
	L031: "a table or column renamed, which no deploy order survives",
	L032: "a table created and never granted to the application role",
	L033: "TRUNCATE in a migration",
	L040: "an UPDATE or DELETE over a whole table in one transaction",
	L041: "a DELETE over a large table, for the bloat it leaves",
	L042: "a concurrent index build reconciled by a hand-written predicate",
}

// The sizes at which a size-dependent hazard changes grade. The upper pair is
// the design's: a million rows or a gigabyte is where a rewrite stops being a
// deploy and starts being an outage. The lower pair is this package's, and
// exists so that the lookup tables every schema has do not train the reader
// to ignore warnings. A policy file may move all four.
const (
	bigRows    = 1_000_000
	bigBytes   = 1 << 30
	smallRows  = 10_000
	smallBytes = 8 << 20
)

// severityNames maps each severity to its rendered form.
var severityNames = map[Severity]string{
	SeverityInfo:  "info",
	SeverityWarn:  "warn",
	SeverityError: "error",
}

// durations phrases each duration class for a detail line.
var durations = map[lockmodel.DurationClass]string{
	lockmodel.Instant:    "held for catalog work only",
	lockmodel.Scan:       "held for a full scan",
	lockmodel.Rewrite:    "held for a table rewrite",
	lockmodel.IndexBuild: "held for an index build",
}

// The units a size is reported in, largest first.
var (
	rowUnits = []struct {
		limit  int64
		suffix string
	}{{1e9, "B"}, {1e6, "M"}, {1e3, "k"}}

	byteUnits = []struct {
		limit  int64
		suffix string
	}{{1 << 40, "TB"}, {1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "kB"}}
)

// Describe returns what a rule detects, and the empty string for an ID the
// catalog does not have.
func Describe(id string) string {
	return descriptions[id]
}

// Thresholds are the sizes at which a hazard whose cost is the table's size
// changes grade. A field left at zero takes this package's default, so a
// policy naming one threshold does not silently reset the other three.
type Thresholds struct {
	// BigRows and BigBytes are where such a hazard becomes an error.
	BigRows  int64
	BigBytes int64

	// SmallRows and SmallBytes are where it stops being worth a warning.
	SmallRows  int64
	SmallBytes int64
}

// resolve fills in every field the caller left at zero.
func (t Thresholds) resolve() Thresholds {
	if t.BigRows == 0 {
		t.BigRows = bigRows
	}

	if t.BigBytes == 0 {
		t.BigBytes = bigBytes
	}

	if t.SmallRows == 0 {
		t.SmallRows = smallRows
	}

	if t.SmallBytes == 0 {
		t.SmallBytes = smallBytes
	}

	return t
}

// Severity grades a finding.
type Severity int

const (
	// SeverityInfo marks an observation worth knowing, not worth failing.
	SeverityInfo Severity = iota + 1

	// SeverityWarn marks a hazard whose cost depends on the table. Offline,
	// where the size is unknown, size-dependent hazards stay warnings.
	SeverityWarn

	// SeverityError marks a hazard that is wrong regardless of scale.
	SeverityError
)

// large reports whether the catalog says the table is big enough for a
// hazard that only matters at size. Offline it is never large, because
// nothing there knows, and a rule that needs the size does not fire at all.
func large(ctx Context, schema, name string) bool {
	table := ctx.Stats.Table(lockmodel.Relation{Schema: schema, Name: name})
	limits := ctx.Thresholds.resolve()

	return table.Exists && (table.Rows >= limits.BigRows || table.Bytes >= limits.BigBytes)
}

// count renders a quantity with its noun, pluralised.
func count(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}

	return fmt.Sprintf("%d %ss", n, noun)
}

// transactional reports whether the step's statements share one transaction,
// which is what makes the company a statement keeps its business. A notx step
// has no transaction, and a backfill commits every batch.
func transactional(ctx Context) bool {
	return ctx.Step.Spec.Kind == step.KindDDLTx
}

// String renders the severity.
func (s Severity) String() string {
	if name, ok := severityNames[s]; ok {
		return name
	}

	return "unknown"
}

// MarshalJSON renders the severity as its name rather than a number, so the
// JSON output and the golden fixtures read without a decoder ring.
func (s Severity) MarshalJSON() ([]byte, error) {
	return []byte(`"` + s.String() + `"`), nil
}

// Span is where a finding sits in its source file.
type Span struct {
	// Start and End are byte offsets into the file.
	Start int `json:"start"`
	End   int `json:"end"`

	// Line is 1-based, and 0 when the statement could not be located, which
	// is what a backfill's rewritten cursor placeholders produce.
	Line int `json:"line"`
}

// Finding is one hazard a rule reports. The rule fills severity, message and
// detail; the engine stamps the rest.
type Finding struct {
	RuleID   string   `json:"rule"`
	Severity Severity `json:"severity"`

	// Message says what will happen and what to do instead.
	Message string `json:"message"`

	// Detail carries the lock mode and duration behind the message, with the
	// table's size when the catalog was there to say.
	Detail string `json:"detail,omitempty"`

	// Estimate is how long the work is likely to hold that lock, empty
	// offline and whenever the server was not measured.
	Estimate string `json:"estimate,omitempty"`

	// File and Step locate the finding for a reader; Span locates it for a
	// renderer.
	File string `json:"file"`
	Step string `json:"step"`
	Span Span   `json:"span"`

	// Fix is the replacement in mig-format annotated SQL, empty when no safe
	// rewrite exists. FixScaffold marks a plan rather than a migration: the
	// text is fully commented out, is inserted above the statement instead
	// of replacing it, and must be completed by hand.
	Fix         string `json:"fix,omitempty"`
	FixScaffold bool   `json:"fix_scaffold,omitempty"`

	// FixError says why a rewrite this rule has could not be rendered. It is
	// a fault in the linter, not in the migration, and the hazard stands.
	FixError string `json:"fix_error,omitempty"`
}

// WithoutFix returns the finding with nothing said about a rewrite.
func (f Finding) WithoutFix() Finding {
	f.Fix = ""
	f.FixScaffold = false
	f.FixError = ""

	return f
}

// Step is the step a statement belongs to, with every statement in it already
// parsed and analysed.
//
// It is what the cross-statement rules read. A transactional step holds its
// locks until the last statement commits, so the hazard is often not in any
// one statement but in the company it keeps.
type Step struct {
	// Spec is the step as the executor will run it.
	Spec plan.Step

	// Parsed and Analysed hold every statement of the step, in order and
	// indexed alike, so a rule neither re-parses nor re-analyses what the
	// engine already did.
	Parsed   []*pgquery.RawStmt
	Analysed []lockmodel.Analysis
}

// Context is what a rule sees beyond the statement itself.
type Context struct {
	// TargetVersion is the Postgres major the migration is written for.
	TargetVersion int

	// Migration is the whole file, for a rule that needs to know what came
	// before its statement.
	Migration *plan.Migration

	// StepIndex says which step the statement belongs to, and StmtIndex
	// where it sits within that step.
	StepIndex int
	StmtIndex int

	// Analysis is the lock model's prediction for the statement.
	Analysis lockmodel.Analysis

	// Step is the whole step this statement belongs to, for a rule about the
	// shape of a transaction rather than about one statement.
	Step Step

	// Thresholds are the sizes a hazard whose cost is the table's size is
	// graded by, which a policy file may move. The zero value is the
	// package's own.
	Thresholds Thresholds

	// Stats is what the catalog said about the relations this plan names,
	// and is nil offline. A hazard whose cost is the table's size is graded
	// by it: without it, every such hazard stays a warning, because a linter
	// that calls a 12-row lookup table an outage gets muted.
	Stats *stats.Snapshot

	// History is one pass over the whole plan: what it creates, which index
	// belongs to which table, what a view reads, prior column types, and
	// whether the lineage grants at all. Nil answers as an empty plan would.
	History *history.History
}

// Rule inspects one statement.
type Rule interface {
	ID() string
	Check(ctx Context, stmt *pgquery.RawStmt) []Finding
}

// All returns the catalog in rule order.
func All() []Rule {
	return []Rule{
		l001{}, l002{}, l003{}, l004{}, l005{}, l006{},
		l007{}, l008{}, l009{}, l010{}, l011{},
		l020{}, l021{}, l022{}, l023{}, l024{}, l025{},
		l030{}, l031{}, l032{}, l033{}, l040{}, l041{}, l042{},
	}
}

// createdHere reports whether the migration creates the relation before the
// statement under inspection runs. Such a table is empty at that point, so
// scans, rewrites and index builds over it cost nothing. A creation after
// the statement proves nothing: there the statement either fails, or the
// migration is recreating a table that holds rows right now.
func (c Context) createdHere(schema, name string) bool {
	for stepIndex, s := range c.Migration.Steps {
		if stepIndex > c.StepIndex {
			break
		}

		statements := s.Statements
		if stepIndex == c.StepIndex {
			statements = statements[:c.StmtIndex]
		}

		for _, statement := range statements {
			if statement.Kind != parse.KindCreateTable {
				continue
			}

			target := statement.Target
			if target.Name != name {
				continue
			}

			if schema == "" || target.Schema == "" || schema == target.Schema {
				return true
			}
		}
	}

	return false
}

// describe renders the analysis's strongest effect for a finding's detail
// line: the mode, the relation and its size, how long the lock is held, and
// what that blocks.
func describe(ctx Context) string {
	effects := ctx.Analysis.Effects
	if len(effects) == 0 {
		return ""
	}

	strongest := effects[0]

	for _, effect := range effects[1:] {
		if effect.Mode > strongest.Mode ||
			(effect.Mode == strongest.Mode && effect.Duration > strongest.Duration) {
			strongest = effect
		}
	}

	blocks := "blocks no traffic"

	switch profile := ctx.Analysis.Blocks(); {
	case profile.Reads:
		blocks = "blocks reads and writes"
	case profile.Writes:
		blocks = "blocks writes"
	}

	return fmt.Sprintf("%s on %s%s, %s; %s",
		strongest.Mode, strongest.Relation, size(ctx, strongest.Relation),
		durations[strongest.Duration], blocks)
}

// size renders what the catalog said a relation holds, in parentheses, and
// nothing at all offline or for a relation the catalog does not have.
func size(ctx Context, relation lockmodel.Relation) string {
	table := ctx.Stats.Table(relation)
	if !table.Exists {
		return ""
	}

	if table.Rows == 0 {
		// A table nobody has analysed has no row estimate, and its size on
		// disk is the only honest thing to report.
		return fmt.Sprintf(" (%s)", bytesOf(table.Bytes))
	}

	return fmt.Sprintf(" (%s rows, %s)", rowsOf(table.Rows), bytesOf(table.Bytes))
}

// rowsOf renders a row estimate the way a reader says it out loud.
func rowsOf(rows int64) string {
	for _, unit := range rowUnits {
		if rows >= unit.limit {
			return fmt.Sprintf("%.1f%s", float64(rows)/float64(unit.limit), unit.suffix)
		}
	}

	return fmt.Sprint(rows)
}

// bytesOf renders a size on disk.
func bytesOf(bytes int64) string {
	for _, unit := range byteUnits {
		if bytes >= unit.limit {
			return fmt.Sprintf("%.1f %s", float64(bytes)/float64(unit.limit), unit.suffix)
		}
	}

	return fmt.Sprintf("%d B", bytes)
}

// finding builds the rule-owned half of a finding.
func finding(severity Severity, message string, ctx Context) []Finding {
	return []Finding{{
		Severity: severity,
		Message:  message,
		Detail:   describe(ctx),
	}}
}

// sized reports a hazard whose cost is the size of the table it names.
//
// Offline it is a warning, because nothing here knows whether the table holds
// twelve rows or forty million. Connected, the catalog decides: an error on a
// table big enough for the hazard to be an outage, an observation on one too
// small for it to matter, and a warning in between or when the table is not
// there to ask about.
func sized(ctx Context, schema, name, message string) []Finding {
	relation := lockmodel.Relation{Schema: schema, Name: name}
	found := finding(grade(ctx, relation), message, ctx)
	found[0].Estimate = estimate(ctx, relation)

	return found
}

// pagingKey names the column a generated backfill should page by: the
// table's primary key when the catalog was there to say and the key is one
// column, and nothing otherwise, which leaves the fix to assume and say so.
//
// A composite key is left alone deliberately. The format pages by a single
// column, and paging by the first column of a composite key gives batches
// whose size nobody can predict.
func pagingKey(ctx Context, schema, name string) string {
	key := ctx.Stats.Table(lockmodel.Relation{Schema: schema, Name: name}).PrimaryKey
	if len(key) != 1 {
		return ""
	}

	return key[0]
}

// grade picks the severity the table's size calls for.
func grade(ctx Context, relation lockmodel.Relation) Severity {
	table := ctx.Stats.Table(relation)
	if !table.Exists {
		return SeverityWarn
	}

	limits := ctx.Thresholds.resolve()

	switch {
	case table.Rows >= limits.BigRows || table.Bytes >= limits.BigBytes:
		return SeverityError
	case table.Rows < limits.SmallRows && table.Bytes < limits.SmallBytes:
		return SeverityInfo
	default:
		return SeverityWarn
	}
}

// estimate renders how long the statement is likely to hold its lock on the
// relation, empty unless the server was measured and the work is the kind
// whose cost is the table's size.
func estimate(ctx Context, relation lockmodel.Relation) string {
	table := ctx.Stats.Table(relation)
	if !table.Exists {
		return ""
	}

	low, high, ok := ctx.Stats.Throughput().
		Estimate(durationFor(ctx.Analysis, relation), table.Rows, table.Bytes)

	// Work that is over before anyone notices does not need an estimate, and
	// "estimated 0s to 0s" is the kind of line that teaches a reader to skip
	// the rest of them.
	if !ok || high < time.Second {
		return ""
	}

	return fmt.Sprintf("estimated %s to %s, from this server's measured throughput; "+
		"a cold or busy table is slower", round(low), round(high))
}

// durationFor picks the analysis's heaviest duration for one relation, and
// catalog work when the analysis says nothing about it: work nobody predicted
// is not work anybody should be handed a number for.
func durationFor(analysis lockmodel.Analysis, relation lockmodel.Relation) lockmodel.DurationClass {
	heaviest := lockmodel.Instant

	for _, effect := range analysis.Effects {
		if effect.Relation == relation && effect.Duration > heaviest {
			heaviest = effect.Duration
		}
	}

	return heaviest
}

// round trims an estimate to a figure a reader can act on. Sub-second
// precision on a number that carries a factor of three in it is noise.
func round(d time.Duration) time.Duration {
	switch {
	case d >= time.Hour:
		return d.Round(time.Minute)
	case d >= time.Minute:
		return d.Round(time.Second)
	default:
		return d.Round(100 * time.Millisecond)
	}
}

// withFix renders the replacement onto findings. When rendering fails the
// findings stand without a fix and carry the reason.
func withFix(findings []Finding, f *fix.Fix) []Finding {
	text, err := f.Render()

	for i := range findings {
		if err != nil {
			findings[i].FixError = fmt.Sprintf("the rewrite could not be rendered: %v", err)
			continue
		}

		findings[i].Fix = text
		findings[i].FixScaffold = f.Scaffold
	}

	return findings
}

// alterCommands unwraps an ALTER TABLE statement into its actions, which is
// where most of the catalog starts.
func alterCommands(stmt *pgquery.RawStmt) (*pgquery.AlterTableStmt, []*pgquery.AlterTableCmd) {
	alter := stmt.GetStmt().GetAlterTableStmt()
	if alter == nil {
		return nil, nil
	}

	cmds := make([]*pgquery.AlterTableCmd, 0, len(alter.GetCmds()))

	for _, node := range alter.GetCmds() {
		cmds = append(cmds, node.GetAlterTableCmd())
	}

	return alter, cmds
}

// tableOf names the relation an ALTER TABLE statement works on.
func tableOf(alter *pgquery.AlterTableStmt) (schema, name string) {
	relation := alter.GetRelation()

	return relation.GetSchemaname(), relation.GetRelname()
}

// qualified renders a possibly schema-qualified name for a message.
func qualified(schema, name string) string {
	if schema == "" {
		return name
	}

	return schema + "." + name
}
