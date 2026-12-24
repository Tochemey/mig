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

// l033 flags TRUNCATE.
//
// It takes ACCESS EXCLUSIVE, and what it removes is not recoverable by
// rolling the migration back. Emptying a table is a data change, and belongs
// wherever the rest of the data changes are reviewed.
type l033 struct{}

func (l033) ID() string { return L033 }

func (l033) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	truncate := stmt.GetStmt().GetTruncateStmt()
	if truncate == nil {
		return nil
	}

	var tables []string

	for _, relation := range truncate.GetRelations() {
		rel := relation.GetRangeVar()
		if !ctx.createdHere(rel.GetSchemaname(), rel.GetRelname()) {
			tables = append(tables, qualified(rel.GetSchemaname(), rel.GetRelname()))
		}
	}

	if len(tables) == 0 {
		return nil
	}

	return finding(SeverityError, fmt.Sprintf(
		"TRUNCATE empties %s under ACCESS EXCLUSIVE, and rolling the migration back "+
			"does not bring the rows back. Emptying a table is a data change, not a "+
			"schema change", tables[0]), ctx)
}
