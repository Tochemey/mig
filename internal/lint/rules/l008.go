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
)

// l008 flags ADD PRIMARY KEY without USING INDEX, whether as a constraint or
// inline on a new column. The index is built while ACCESS EXCLUSIVE is held;
// built concurrently first, it is adopted in catalog time.
type l008 struct{}

func (l008) ID() string { return L008 }

func (l008) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	schema, name := tableOf(alter)

	var findings []Finding

	for _, cmd := range cmds {
		if !addsPrimaryKey(cmd) {
			continue
		}

		if ctx.createdHere(schema, name) {
			continue
		}

		found := sized(ctx, schema, name, fmt.Sprintf(
			"ADD PRIMARY KEY builds its index while blocking all access to %s; "+
				"build a unique index concurrently first and adopt it with USING INDEX",
			qualified(schema, name)))

		// Only the constraint form is replaced; a key inline on a new column
		// would need the column split out first.
		constraint := cmd.GetDef().GetConstraint()
		if cmd.GetSubtype() == pgquery.AlterTableType_AT_AddConstraint && len(cmds) == 1 {
			found = withFix(found, fix.PrimaryKeyViaIndex(alter.GetRelation(), constraint))
		}

		findings = append(findings, found...)
	}

	return findings
}

// addsPrimaryKey reports a primary key built by this action rather than
// adopted from an existing index.
func addsPrimaryKey(cmd *pgquery.AlterTableCmd) bool {
	switch cmd.GetSubtype() {
	case pgquery.AlterTableType_AT_AddConstraint:
		constraint := cmd.GetDef().GetConstraint()

		return constraint.GetContype() == pgquery.ConstrType_CONSTR_PRIMARY &&
			constraint.GetIndexname() == ""

	case pgquery.AlterTableType_AT_AddColumn:
		for _, node := range cmd.GetDef().GetColumnDef().GetConstraints() {
			if node.GetConstraint().GetContype() == pgquery.ConstrType_CONSTR_PRIMARY {
				return true
			}
		}

		return false

	default:
		return false
	}
}
