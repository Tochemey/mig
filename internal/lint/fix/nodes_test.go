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

package fix

import (
	"testing"

	pgquery "github.com/pganalyze/pg_query_go/v6"
)

// TestGeneratedSQLQuotesReservedNames is the reason statements are built as
// trees and deparsed: a table or column named like a keyword must come out
// quoted, and no quoting rule lives in this package.
func TestGeneratedSQLQuotesReservedNames(t *testing.T) {
	// Inh is what a parsed relation carries; without it the deparser spells
	// the ONLY that suppresses inheritance.
	rel := &pgquery.RangeVar{Relname: "order", Inh: true}

	update, err := deparse(backfillUpdate(rel, "user", intConst(1), "id"))
	if err != nil {
		t.Fatalf("deparse update: %v", err)
	}

	want := `UPDATE "order" SET "user" = 1 WHERE id > $1 AND id <= $2 AND "user" IS NULL`
	if update != want {
		t.Errorf("update = %q, want %q", update, want)
	}

	predicate, err := deparse(noNullsRemain(rel, "user"))
	if err != nil {
		t.Fatalf("deparse predicate: %v", err)
	}

	want = `SELECT NOT EXISTS (SELECT 1 FROM "order" WHERE "user" IS NULL)`
	if predicate != want {
		t.Errorf("predicate = %q, want %q", predicate, want)
	}
}

// TestDupLeavesTheOriginalAlone pins the deep copy every builder relies on.
func TestDupLeavesTheOriginalAlone(t *testing.T) {
	original := &pgquery.RangeVar{Relname: "users"}

	copied := dup(original)
	copied.Relname = "changed"

	if original.GetRelname() != "users" {
		t.Error("dup shared memory with the original")
	}
}
