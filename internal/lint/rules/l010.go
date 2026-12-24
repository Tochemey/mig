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
	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/lint/lockmodel"
)

// l010 flags VACUUM FULL and CLUSTER, which rewrite the table under ACCESS
// EXCLUSIVE. Neither belongs in a migration at any table size, so the rule
// does not soften for tables created here.
type l010 struct{}

func (l010) ID() string { return L010 }

func (l010) Check(ctx Context, stmt *pgquery.RawStmt) []Finding {
	if stmt.GetStmt().GetClusterStmt() != nil {
		return finding(SeverityError,
			"CLUSTER rewrites the table under ACCESS EXCLUSIVE and belongs in a "+
				"maintenance window, not a migration", ctx)
	}

	vacuum := stmt.GetStmt().GetVacuumStmt()
	if vacuum == nil {
		return nil
	}

	for _, option := range vacuum.GetOptions() {
		if option.GetDefElem().GetDefname() == lockmodel.OptionFull {
			return finding(SeverityError,
				"VACUUM FULL rewrites the table under ACCESS EXCLUSIVE and belongs in a "+
					"maintenance window, not a migration", ctx)
		}
	}

	return nil
}
