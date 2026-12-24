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
	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/step"
)

// validColumn is the catalog column that separates a finished concurrent
// index from the wreckage of an interrupted one. A hand-written predicate
// that names it has thought about the case; one that does not has not.
const validColumn = "indisvalid"

// l042 flags a concurrent index build whose reconciling predicate was written
// by hand.
//
// An author-supplied satisfied: replaces the inferred one, and the inferred
// one for this statement is "the index exists and is valid and ready". That
// wording is not decoration: an interrupted CREATE INDEX CONCURRENTLY leaves
// an index behind that exists and is invalid, which the planner ignores and
// every write to the table still maintains. A predicate that only asks
// whether the index is there reports that wreckage as done, and the next run
// skips the rebuild.
type l042 struct{}

func (l042) ID() string { return L042 }

func (l042) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	index := stmt.GetStmt().GetIndexStmt()
	if index == nil || !index.GetConcurrent() {
		return nil
	}

	// No predicate of the author's own means the inferred one, which is the
	// one that knows about invalid indexes.
	written := ctx.Step.Spec.Satisfied
	if written == "" || mentionsIdent(written, validColumn) {
		return nil
	}

	found := finding(SeverityInfo, fmt.Sprintf(
		"this step replaces the inferred predicate, which checks that %s is valid and "+
			"ready, with one that does not mention %s: an interrupted build leaves an "+
			"invalid index, and a predicate that only finds it reports the wreckage as "+
			"done. Drop the %s%s line and let it be inferred",
		index.GetIdxname(), validColumn,
		plan.AnnotationPrefix, plan.AnnotationSatisfied), ctx)

	if len(ctx.Step.Parsed) == 1 {
		found = withFix(found, fix.WithoutSatisfied(ctx.Step.Spec.Name,
			ctx.Step.Spec.Kind == step.KindDDLNoTx, stmt.GetStmt()))
	}

	return found
}
