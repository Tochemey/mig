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

	"github.com/tochemey/mig/internal/lint/lockmodel"
)

// work names each duration class as the thing a step does, where durations
// phrases the same classes as how long a lock is held.
var work = map[lockmodel.DurationClass]string{
	lockmodel.Instant:    "catalog work on",
	lockmodel.Scan:       "a full scan of",
	lockmodel.Rewrite:    "a table rewrite of",
	lockmodel.IndexBuild: "an index build on",
}

// l021 flags row-by-row work sharing a transaction with other statements.
//
// The scan or rewrite decides how long the step takes, and every lock the
// step's other statements acquire is held for that whole time rather than for
// the microseconds their own catalog work needs. Alone in its own step, the
// long operation blocks only what it must.
type l021 struct{}

func (l021) ID() string { return L021 }

func (l021) Check(ctx Context, _ *pgquery.RawStmt) []Finding {
	// One finding for the step, reported against its first statement.
	if ctx.StmtIndex != 0 || !transactional(ctx) || len(ctx.Step.Analysed) < 2 {
		return nil
	}

	long, ok := longestWork(ctx)
	if !ok {
		return nil
	}

	// Only statements whose own locks stop traffic are being held hostage.
	// A read or a write in the same step holds a lock too, but ACCESS SHARE
	// and ROW EXCLUSIVE conflict with almost nothing, and counting them would
	// turn a real finding into a bigger number rather than a truer one. A
	// blocking lock on something the step itself creates stops nothing
	// either, however strong its mode.
	others := 0

	for i := range ctx.Step.Analysed {
		if i != long.index && len(blockableAt(ctx, i, lockmodel.Share)) > 0 {
			others++
		}
	}

	if others == 0 {
		return nil
	}

	return finding(SeverityWarn, fmt.Sprintf(
		"%s runs %s %s alongside %s, whose locks are held for the whole of it; "+
			"give the long one its own step",
		ctx.Step.Spec.Name, work[long.effect.Duration], long.effect.Relation,
		count(others, "other statement")), ctx)
}

// heaviest is the heaviest effect in a step and the statement it belongs to.
type heaviest struct {
	index  int
	effect lockmodel.LockEffect
}

// longestWork finds the step's heaviest row-by-row effect on a relation a
// lock can block, and reports false when every such statement is catalog
// work. A scan or build over a table this step creates runs against empty
// storage: it is over in an instant and stretches nothing. Implicit effects
// are passed over too: the referenced side of a foreign key carries the
// validation's duration, but the rows scanned are the referencing table's,
// and when that table is this step's own the scan is no work at all.
func longestWork(ctx Context) (heaviest, bool) {
	found := heaviest{}

	for i, analysis := range ctx.Step.Analysed {
		for _, effect := range analysis.Effects {
			if effect.Duration > found.effect.Duration && !effect.Implicit &&
				blockable(ctx, effect.Relation, i) {
				found = heaviest{index: i, effect: effect}
			}
		}
	}

	return found, found.effect.Duration > lockmodel.Instant
}
