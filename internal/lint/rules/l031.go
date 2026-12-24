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

// renamed names what each renameable object is called in a finding.
var renamed = map[pgquery.ObjectType]string{
	pgquery.ObjectType_OBJECT_TABLE:  "table",
	pgquery.ObjectType_OBJECT_COLUMN: "column",
}

// l031 flags renaming a table or a column.
//
// A rename is atomic in the database and anything but atomic in the fleet:
// the moment it commits, every process still using the old name is broken,
// and the ones already using the new name were broken until then. There is no
// deploy order that makes it safe. What is safe is expand-contract: add the
// new name, write both, move readers, drop the old one, each its own release.
type l031 struct{}

func (l031) ID() string { return L031 }

func (l031) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	rename := stmt.GetStmt().GetRenameStmt()

	what, ok := renamed[rename.GetRenameType()]
	if !ok {
		return nil
	}

	relation := rename.GetRelation()

	schema, name := relation.GetSchemaname(), relation.GetRelname()
	if ctx.createdHere(schema, name) {
		return nil
	}

	from := qualified(schema, name)

	if what == renamed[pgquery.ObjectType_OBJECT_COLUMN] {
		// A column this migration itself added has a name nothing deployed
		// has ever read; renaming it is scaffolding, not a break.
		if ctx.History.ColumnAddedInFile(name, rename.GetSubname(),
			ctx.Migration.File, ctx.StepIndex, ctx.StmtIndex) {
			return nil
		}

		from += "." + rename.GetSubname()
	}

	return finding(SeverityError, fmt.Sprintf(
		"renaming the %s %s to %q breaks every process still using the old name at the "+
			"moment it commits, and no deploy order avoids it. Add the new name "+
			"alongside, move readers and writers to it, then drop the old one",
		what, from, rename.GetNewname()), ctx)
}
