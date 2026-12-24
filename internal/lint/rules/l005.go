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
	"github.com/tochemey/mig/internal/parse"
)

// l005 flags SET NOT NULL, which verifies every row under ACCESS EXCLUSIVE.
// From Postgres 12 the scan is skipped when a validated CHECK already proves
// the column, so a migration that follows the safe pattern, adding the check
// NOT VALID and validating it first, is not flagged.
type l005 struct{}

func (l005) ID() string { return L005 }

func (l005) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	var findings []Finding

	schema, name := tableOf(alter)

	for _, cmd := range cmds {
		if cmd.GetSubtype() != pgquery.AlterTableType_AT_SetNotNull {
			continue
		}

		if ctx.createdHere(schema, name) {
			continue
		}

		column := cmd.GetName()
		if ctx.TargetVersion >= 12 && validatedNotNullCheck(ctx, name, column) {
			continue
		}

		found := sized(ctx, schema, name, fmt.Sprintf(
			"SET NOT NULL scans %s under ACCESS EXCLUSIVE to verify %q; "+
				"add CHECK (%s IS NOT NULL) NOT VALID, validate it, then set NOT NULL",
			qualified(schema, name), column, column))

		// Before 12 the server rescans at SET NOT NULL regardless, so the
		// pattern would add steps without removing the scan.
		if ctx.TargetVersion >= 12 && len(cmds) == 1 {
			found = withFix(found, fix.NotNullPattern(alter.GetRelation(), column))
		}

		findings = append(findings, found...)
	}

	return findings
}

// validatedNotNullCheck reports whether the migration adds and validates a
// CHECK on this table proving the column is not null, which is what lets the
// server skip the verification scan. Tables are matched by bare name: a
// migration mixing two same-named tables from different schemas is beyond
// what the offline pass can distinguish.
func validatedNotNullCheck(ctx Context, table, column string) bool {
	validated := make(map[string]bool)

	for _, s := range ctx.Migration.Steps {
		for _, statement := range s.Statements {
			if statement.Kind == parse.KindValidateConstraint &&
				statement.Target.Name == table {
				validated[statement.Target.Member] = true
			}
		}
	}

	for _, s := range ctx.Migration.Steps {
		for _, statement := range s.Statements {
			if statement.Kind != parse.KindAddConstraint ||
				statement.Target.Name != table {
				continue
			}

			name, proven, immediate := notNullCheck(statement.SQL, column)
			if proven && (immediate || validated[name]) {
				return true
			}
		}
	}

	return false
}

// notNullCheck reads an ADD CONSTRAINT statement and reports whether it is a
// CHECK (column IS NOT NULL), under what name, and whether it was validated
// at creation rather than deferred with NOT VALID.
func notNullCheck(sql, column string) (name string, proven, immediate bool) {
	// The plan already parsed this statement. Were it somehow unparseable
	// here, the empty tree says what the failure means: nothing on it proves
	// the column.
	tree, _ := pgquery.Parse(sql)

	for _, raw := range tree.GetStmts() {
		alter := raw.GetStmt().GetAlterTableStmt()

		for _, node := range alter.GetCmds() {
			constraint := node.GetAlterTableCmd().GetDef().GetConstraint()
			if constraint.GetContype() != pgquery.ConstrType_CONSTR_CHECK {
				continue
			}

			if !isNotNullTest(constraint.GetRawExpr(), column) {
				continue
			}

			return constraint.GetConname(), true, !constraint.GetSkipValidation()
		}
	}

	return "", false, false
}

// isNotNullTest reports whether an expression is exactly column IS NOT NULL.
func isNotNullTest(expr *pgquery.Node, column string) bool {
	test := expr.GetNullTest()
	if test == nil || test.GetNulltesttype() != pgquery.NullTestType_IS_NOT_NULL {
		return false
	}

	fields := test.GetArg().GetColumnRef().GetFields()
	if len(fields) == 0 {
		return false
	}

	return fields[len(fields)-1].GetString_().GetSval() == column
}
