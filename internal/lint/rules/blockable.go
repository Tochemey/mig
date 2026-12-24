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
	"github.com/tochemey/mig/internal/lint/lockmodel"
)

// blockable reports whether a lock the step's statement takes on the relation
// can block anyone. Two kinds cannot:
//
// A relation this migration itself creates before the statement runs is empty
// and invisible to traffic: nothing reads it, nothing writes it, and a lock
// on it is a lock on nothing. The check is per incarnation, so a drop of a
// pre-existing relation stays blockable even when the same step recreates it.
//
// A relation dropped IF EXISTS that no migration of the plan ever creates is
// reconciliation of a schema this plan never built. On a database the plan
// built, the drop is a no-op and takes no lock at all.
func blockable(ctx Context, relation lockmodel.Relation, stmtIndex int) bool {
	name := relation.Name

	if ctx.History.FreshAt(name, ctx.Migration.File, ctx.StepIndex, stmtIndex) {
		return false
	}

	if drop := ctx.Step.Parsed[stmtIndex].GetStmt().GetDropStmt(); drop != nil &&
		drop.GetMissingOk() && !ctx.History.EverCreated(name) {
		return false
	}

	return true
}

// blockableAt collects the effects of one statement whose mode is at least
// the given one and whose relation a lock can actually block.
func blockableAt(ctx Context, stmtIndex int, mode lockmodel.LockMode) []lockmodel.LockEffect {
	var found []lockmodel.LockEffect

	for _, effect := range ctx.Step.Analysed[stmtIndex].Effects {
		if effect.Mode >= mode && blockable(ctx, effect.Relation, stmtIndex) {
			found = append(found, effect)
		}
	}

	return found
}
