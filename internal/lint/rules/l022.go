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
	"strings"

	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/step"
)

// l022 flags an index built before the backfill that fills the rows it will
// hold.
//
// Every batch of the backfill then maintains the index as it writes, which is
// slower than building the index once over the finished data, and leaves the
// index bloated by the churn. Built afterwards, it is one pass over rows that
// have stopped moving.
type l022 struct{}

func (l022) ID() string { return L022 }

func (l022) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	index := stmt.GetStmt().GetIndexStmt()
	if index == nil {
		return nil
	}

	relation := index.GetRelation()

	table := qualified(relation.GetSchemaname(), relation.GetRelname())
	if !backfilledAfter(ctx, relation.GetRelname()) {
		return nil
	}

	return finding(SeverityInfo, fmt.Sprintf(
		"this index on %s is built before the backfill that fills it, so every batch "+
			"maintains it as it writes; move the index after the backfill",
		table), ctx)
}

// backfilledAfter reports whether a later step backfills the table.
//
// Tables are matched by bare name: the backfill annotation names its table as
// the author wrote it, and a migration mixing two same-named tables from
// different schemas is beyond what this pass can distinguish.
func backfilledAfter(ctx Context, table string) bool {
	for _, s := range ctx.Migration.Steps[ctx.StepIndex+1:] {
		if backfills(s, table) {
			return true
		}
	}

	return false
}

// backfills reports whether the step is a backfill over the table.
func backfills(s plan.Step, table string) bool {
	return s.Kind == step.KindBackfill && bareName(s.Backfill.Table) == table
}

// bareName drops a schema qualifier, so "app.users" and "users" compare as
// the same table.
func bareName(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		return name[dot+1:]
	}

	return name
}
