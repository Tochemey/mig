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

// l006 flags ADD FOREIGN KEY without NOT VALID, which validates every
// existing row while SHARE ROW EXCLUSIVE is held on both tables.
type l006 struct{}

func (l006) ID() string { return L006 }

func (l006) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	schema, name := tableOf(alter)

	var findings []Finding

	for _, cmd := range cmds {
		constraint := cmd.GetDef().GetConstraint()
		if constraint.GetContype() != pgquery.ConstrType_CONSTR_FOREIGN ||
			constraint.GetSkipValidation() {
			continue
		}

		// A table this migration creates has nothing to validate, so the key
		// is checked in catalog time regardless of spelling.
		if ctx.createdHere(schema, name) {
			continue
		}

		parent := constraint.GetPktable()

		found := sized(ctx, schema, name, fmt.Sprintf(
			"ADD FOREIGN KEY validates every row of %s while blocking writes to both it and %s; "+
				"add the key NOT VALID, then VALIDATE CONSTRAINT in its own step",
			qualified(schema, name),
			qualified(parent.GetSchemaname(), parent.GetRelname())))

		// An anonymous key gets its name from the server, so the validation
		// step would have nothing to name; that fix stays unwritten.
		if constraint.GetConname() != "" && len(cmds) == 1 {
			found = withFix(found, fix.ForeignKeyTwoStep(alter.GetRelation(), constraint))
		}

		findings = append(findings, found...)
	}

	return findings
}
