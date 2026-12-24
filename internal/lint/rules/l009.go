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
)

// l009 flags an inline UNIQUE in ADD COLUMN, which builds its index under
// the ACCESS EXCLUSIVE the column addition already holds.
type l009 struct{}

func (l009) ID() string { return L009 }

func (l009) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	schema, name := tableOf(alter)

	var findings []Finding

	for _, cmd := range cmds {
		if cmd.GetSubtype() != pgquery.AlterTableType_AT_AddColumn ||
			!hasInlineUnique(cmd) {
			continue
		}

		if ctx.createdHere(schema, name) {
			continue
		}

		findings = append(findings, finding(SeverityWarn, fmt.Sprintf(
			"an inline UNIQUE builds its index while blocking all access to %s; "+
				"add the column plain, then create a unique index concurrently in a notx step",
			qualified(schema, name)), ctx)...)
	}

	return findings
}

// hasInlineUnique reports a UNIQUE spelt on the column itself.
func hasInlineUnique(cmd *pgquery.AlterTableCmd) bool {
	for _, node := range cmd.GetDef().GetColumnDef().GetConstraints() {
		if node.GetConstraint().GetContype() == pgquery.ConstrType_CONSTR_UNIQUE {
			return true
		}
	}

	return false
}
