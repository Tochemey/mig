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
	"slices"
	"strings"

	pgquery "github.com/pganalyze/pg_query_go/v6"

	"github.com/tochemey/mig/internal/lint/lockmodel"
)

// l020 flags a transactional step that takes ACCESS EXCLUSIVE on more than
// one table.
//
// Each lock is held until the step commits, so the tables are not blocked one
// after another but all at once, for the sum of the work. Two tables locked
// for ten seconds each is one window of twenty seconds across both, and every
// reader of either waits it out.
type l020 struct{}

func (l020) ID() string { return L020 }

func (l020) Check(ctx Context, _ *pgquery.RawStmt) []Finding {
	// One finding for the step, reported against its first statement.
	if ctx.StmtIndex != 0 || !transactional(ctx) {
		return nil
	}

	domains, statements := lockDomains(ctx)

	// Two statements, and two lock domains between them. One statement
	// locking a table and its own index is not two windows: it is one piece
	// of work that cannot be split. Two statements against the same table
	// are not two windows either, and doing them together is the better
	// shape. Locks on what the step itself creates block nobody at all.
	if statements < 2 || len(domains) < 2 {
		return nil
	}

	return finding(SeverityWarn, fmt.Sprintf(
		"%s holds ACCESS EXCLUSIVE on %s at once, each until the step commits; "+
			"give each table its own step so the windows do not overlap",
		ctx.Step.Spec.Name, strings.Join(domains, " and ")), ctx)
}

// lockDomains names the independent populations of traffic the step's ACCESS
// EXCLUSIVE locks can stop, in a stable order, and counts the statements
// taking one. An index is its table's traffic: dropping it locks the table
// too. A view whose base is itself locked adds nothing, because every query
// through the view already waits on the base.
func lockDomains(ctx Context) (domains []string, statements int) {
	locked := make(map[string]bool)

	var effects []lockmodel.LockEffect

	for i := range ctx.Step.Analysed {
		found := blockableAt(ctx, i, lockmodel.AccessExclusive)
		if len(found) == 0 {
			continue
		}

		statements++

		for _, effect := range found {
			locked[effect.Relation.Name] = true
		}

		effects = append(effects, found...)
	}

	seen := make(map[string]bool)

	for _, effect := range effects {
		name := effect.Relation.Name

		if parent, ok := ctx.History.Parent(name); ok {
			name = parent
		} else if bases := ctx.History.ViewBases(name); covered(bases, locked) {
			continue
		}

		if !seen[name] {
			seen[name] = true

			domains = append(domains, name)
		}
	}

	slices.Sort(domains)

	return domains, statements
}

// covered reports whether any of the view's bases is itself locked.
func covered(bases []string, locked map[string]bool) bool {
	for _, base := range bases {
		if locked[base] {
			return true
		}
	}

	return false
}
