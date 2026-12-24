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

// l041 flags a DELETE over a table the catalog says is large.
//
// Even bounded, the rows it removes stay on disk as dead tuples until vacuum
// reaches them, and on a large table that is a lot of bloat arriving at once
// behind one long transaction. Deleting in batches lets vacuum keep up.
//
// It needs the catalog: "large" is not something the offline pass knows, and
// the rule stays silent rather than guessing.
type l041 struct{}

func (l041) ID() string { return L041 }

func (l041) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	if ctx.Step.Spec.Kind == step.KindBackfill {
		return nil
	}

	remove := stmt.GetStmt().GetDeleteStmt()
	if remove == nil {
		return nil
	}

	relation := remove.GetRelation()

	schema, name := relation.GetSchemaname(), relation.GetRelname()
	if !large(ctx, schema, name) || ctx.createdHere(schema, name) {
		return nil
	}

	return sized(ctx, schema, name, fmt.Sprintf(
		"DELETE over %s, which the catalog reports as large: the rows stay on disk as "+
			"dead tuples until vacuum reaches them, and one statement hands vacuum all "+
			"of them at once. Delete in batches",
		qualified(schema, name)))
}
