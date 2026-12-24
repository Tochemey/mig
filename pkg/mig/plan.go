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

package mig

import (
	"errors"
	"io/fs"

	"github.com/tochemey/mig/internal/plan"
	"github.com/tochemey/mig/internal/step"
)

// Unreconcilable is what a step with no way to recognise its own finished work
// is described as.
const Unreconcilable = "cannot be reconciled: no predicate"

// PlannedStep is one step and the condition it will be judged by.
type PlannedStep struct {
	// Migration is the file the step came from.
	Migration string

	// Index orders the step within its migration.
	Index int

	Name string
	Kind string

	// Describe says what the catalog must show for the step to count as done.
	Describe string

	// Reconcilable reports whether the step can run at all. A step that cannot
	// recognise its own finished work stops a run before it starts, so it is
	// worth seeing without a database in hand.
	Reconcilable bool
}

// Plan reports what a run would check, without connecting to anything.
//
// It is the answer to "what will this do?" asked before a database is involved,
// which is when a step that cannot be reconciled is cheapest to find.
func Plan(fsys fs.FS) ([]PlannedStep, error) {
	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		return nil, err
	}

	var planned []PlannedStep

	for _, migration := range loaded.Migrations {
		for _, spec := range migration.Steps {
			describe, reconcilable := describe(spec)

			planned = append(planned, PlannedStep{
				Migration:    migration.ID,
				Index:        spec.Index,
				Name:         spec.Name,
				Kind:         string(spec.Kind),
				Describe:     describe,
				Reconcilable: reconcilable,
			})
		}
	}

	return planned, nil
}

// describe reports the condition a step will be judged by, and whether it can
// run at all.
func describe(spec plan.Step) (string, bool) {
	if _, err := spec.Build(); err != nil {
		if errors.Is(err, step.ErrNoPredicate) || errors.Is(err, step.ErrNoBackfillPredicate) {
			return Unreconcilable, false
		}

		return err.Error(), false
	}

	check := spec.Check()
	if check == nil {
		// A transactional step needs no predicate: its ledger row commits with
		// its work, so there is nothing to reconcile.
		return "ledger (commits with the step)", true
	}

	return check.Describe, true
}
