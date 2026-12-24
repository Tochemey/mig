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

	"github.com/tochemey/mig/internal/step"
)

// l040 flags an UPDATE or DELETE with no WHERE clause outside a backfill.
//
// Every row in one transaction: the locks are held to the end, the dead
// tuples all become garbage at once, and a failure two thirds through rolls
// the whole thing back to do again. A backfill step does the same work in
// batches that commit, checkpoint and resume.
//
// A statement that has a WHERE is left alone. Nothing here can tell how many
// rows a predicate matches, and warning about every predicated write is how a
// linter teaches its reader to skip warnings.
type l040 struct{}

func (l040) ID() string { return L040 }

func (l040) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	// A backfill is the shape being asked for, so it is never the finding.
	if ctx.Step.Spec.Kind == step.KindBackfill {
		return nil
	}

	what, relation, bounded := unboundedWrite(stmt)
	if relation == nil || bounded {
		return nil
	}

	schema, name := relation.GetSchemaname(), relation.GetRelname()
	if ctx.createdHere(schema, name) {
		return nil
	}

	return sized(ctx, schema, name, fmt.Sprintf(
		"%s over every row of %s in one transaction: the locks are held to the end "+
			"and a failure part-way rolls all of it back. Make it a backfill step, "+
			"which commits and checkpoints as it goes",
		what, qualified(schema, name)))
}

// unboundedWrite reports the statement's kind, the table it writes and
// whether the author bounded it with a WHERE clause.
func unboundedWrite(stmt *pgquery.RawStmt) (what string, relation *pgquery.RangeVar, bounded bool) {
	if update := stmt.GetStmt().GetUpdateStmt(); update != nil {
		return "UPDATE", update.GetRelation(), update.GetWhereClause() != nil
	}

	if remove := stmt.GetStmt().GetDeleteStmt(); remove != nil {
		return "DELETE", remove.GetRelation(), remove.GetWhereClause() != nil
	}

	return "", nil, false
}
