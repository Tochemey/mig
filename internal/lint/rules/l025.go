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
	"github.com/tochemey/mig/internal/plan"
)

// l025 flags a step that turns the lock timeout off while taking a lock
// strong enough to queue traffic behind it.
//
// Postgres grants locks in order, so a statement waiting for ACCESS EXCLUSIVE
// puts every later reader behind it: the wait itself is the outage, and it
// lasts as long as whatever is already holding the table. The timeout bounds
// it. Without one, nothing does.
type l025 struct{}

func (l025) ID() string { return L025 }

func (l025) Check(ctx Context, _ *pgquery.RawStmt) []Finding {
	// One finding for the step, reported against its first statement.
	if ctx.StmtIndex != 0 || !ctx.Step.Spec.NoLockTimeout {
		return nil
	}

	strongest, ok := blockingMode(ctx.Step.Analysed)
	if !ok {
		return nil
	}

	return finding(SeverityError, fmt.Sprintf(
		"%s waits for %s with the lock timeout off; a statement queued behind a long "+
			"read blocks every reader that arrives after it, for as long as that read "+
			"takes. Drop %s%s from the step",
		ctx.Step.Spec.Name, strongest,
		plan.AnnotationPrefix, plan.AnnotationNoLockTimeout), ctx)
}

// blockingMode reports the strongest mode the step takes, and whether it is
// strong enough to make waiting for it a hazard. SHARE is the first mode that
// stops writes, and the first that a queue behind it is worth a finding.
func blockingMode(analysed []lockmodel.Analysis) (lockmodel.LockMode, bool) {
	var strongest lockmodel.LockMode

	for _, analysis := range analysed {
		for _, effect := range analysis.Effects {
			if effect.Mode > strongest {
				strongest = effect.Mode
			}
		}
	}

	return strongest, strongest >= lockmodel.Share
}
