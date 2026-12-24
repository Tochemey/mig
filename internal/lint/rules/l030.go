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

// l030 flags dropping a column or a table.
//
// The hazard is not the drop: it is the deploy. Code still holding a
// reference to the object fails the moment it commits, and a rollback of the
// migration cannot bring the data back. The safe order is to stop referencing
// it, ship that, and drop afterwards: a deploy boundary, which nothing here
// can see.
type l030 struct{}

func (l030) ID() string { return L030 }

func (l030) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	if dropped := droppedTables(ctx, stmt); len(dropped) > 0 {
		return finding(SeverityWarn, fmt.Sprintf(
			"dropping %s: any code still reading it fails the moment this commits, and "+
				"the rows do not come back. Ship the release that stops referencing it "+
				"first", dropped[0]), ctx)
	}

	alter, cmds := alterCommands(stmt)
	if alter == nil {
		return nil
	}

	schema, name := tableOf(alter)

	var findings []Finding

	for _, cmd := range cmds {
		if cmd.GetSubtype() != pgquery.AlterTableType_AT_DropColumn || ctx.createdHere(schema, name) {
			continue
		}

		findings = append(findings, finding(SeverityWarn, fmt.Sprintf(
			"dropping %s.%s: any code still reading it fails the moment this commits, "+
				"and the values do not come back. Ship the release that stops "+
				"referencing it first", qualified(schema, name), cmd.GetName()), ctx)...)
	}

	return findings
}

// droppedTables names the tables a DROP TABLE names, ignoring one this
// migration created for itself.
func droppedTables(ctx Context, stmt *pgquery.RawStmt) []string {
	drop := stmt.GetStmt().GetDropStmt()
	if drop.GetRemoveType() != pgquery.ObjectType_OBJECT_TABLE {
		return nil
	}

	var dropped []string

	for _, object := range drop.GetObjects() {
		schema, name := nameOf(object)
		if !ctx.createdHere(schema, name) {
			dropped = append(dropped, qualified(schema, name))
		}
	}

	return dropped
}

// nameOf reads a possibly qualified name out of an object list: the last part
// is the name and the one before it is the schema, so each part in turn
// becomes the name and pushes its predecessor into the schema.
func nameOf(object *pgquery.Node) (schema, name string) {
	for _, part := range object.GetList().GetItems() {
		schema, name = name, part.GetString_().GetSval()
	}

	return schema, name
}
