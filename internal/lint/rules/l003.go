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

package rules

import (
	"fmt"

	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/lint/fix"
	"github.com/tochemey/mig/internal/lint/lockmodel"
)

// l003 flags ADD COLUMN forms that rewrite the table: a volatile default, a
// serial or identity column, a stored generated expression, or any default at
// all before Postgres 11. The lock model decides; the rule reports.
type l003 struct{}

func (l003) ID() string { return L003 }

func (l003) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	schema, name := tableOf(alter)
	if ctx.createdHere(schema, name) {
		return nil
	}

	table := lockmodel.Relation{Schema: schema, Name: name}

	var findings []Finding

	// Each action is classified on its own, so a rewrite caused by a
	// sibling action in the same statement is not pinned on the column.
	for _, cmd := range cmds {
		if cmd.GetSubtype() != pgquery.AlterTableType_AT_AddColumn {
			continue
		}

		column := cmd.GetDef().GetColumnDef()

		effect := lockmodel.AnalyzeAddColumn(table, column, ctx.TargetVersion)
		if effect.Duration != lockmodel.Rewrite {
			continue
		}

		found := sized(ctx, schema, name, fmt.Sprintf(
			"ADD COLUMN rewrites %s under ACCESS EXCLUSIVE (%s); "+
				"add the column nullable, backfill in batches, then constrain it",
			qualified(schema, name), effect.Reason))

		if def, notNull, ok := fixableAddColumn(column); ok && len(cmds) == 1 {
			found = withFix(found, fix.AddColumnWithDefault(alter.GetRelation(), column, def, notNull, pagingKey(ctx, schema, name)))
		}

		findings = append(findings, found...)
	}

	return findings
}

// fixableAddColumn reports whether the expand route replaces the column
// faithfully: the rewrite must come from a default, and nothing beyond NOT
// NULL may ride on the column. A serial, identity, generated or constrained
// column needs a fix this rule cannot write.
func fixableAddColumn(column *pgquery.ColumnDef) (def *pgquery.Node, notNull, ok bool) {
	for _, node := range column.GetConstraints() {
		switch c := node.GetConstraint(); c.GetContype() {
		case pgquery.ConstrType_CONSTR_DEFAULT:
			def = c.GetRawExpr()

		case pgquery.ConstrType_CONSTR_NOTNULL:
			notNull = true

		default:
			return nil, false, false
		}
	}

	return def, notNull, def != nil
}
