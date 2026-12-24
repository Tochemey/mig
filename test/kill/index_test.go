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

package kill_test

import (
	"testing"

	"github.com/tochemey/mig/internal/crash"
)

// Killing the migrator at any of these points must leave a database that the
// next run converges, with no human intervention and no second run doing work.
//
// The interesting one is a kill after the DDL committed and before the ledger
// write: no transaction can cover both, so the ledger is left claiming work
// that finished. Recovery comes from asking the catalog, not from trusting the
// record.
func TestIndexBuildConvergesFromEveryCrashPoint(t *testing.T) {
	cases := []struct {
		name  string
		point string
	}{
		{name: "before the lease is acquired", point: crash.BeforeLeaseAcquire},
		{name: "lease held, nothing recorded", point: crash.AfterLeaseAcquire},
		{name: "recorded as running, no DDL issued", point: crash.BeforeStepRunning},
		{name: "running, about to issue the DDL", point: crash.BeforeApply},
		{name: "DDL committed, ledger not yet written", point: crash.AfterApply},
		{name: "step succeeded, lease not released", point: crash.BeforeLeaseRelease},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := newRun(t, indexFixture)

			env.crash(tc.point)
			env.converge()
			env.assertMatchesGolden()
			env.assertSecondRunDoesNothing()
		})
	}
}

// TestIndexBuildConvergesFromAnInterruptedBuild covers the crash with no
// shortcut: killed part-way through the build, the database is left with an
// index that exists and is not valid. Postgres will not resume it, so the next
// run has to recognise it and drop it before building again.
func TestIndexBuildConvergesFromAnInterruptedBuild(t *testing.T) {
	t.Parallel()

	env := newRun(t, indexFixture)

	env.killMidBuild()
	env.requireInvalidIndex()

	env.converge()
	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}

// TestRepairSurvivesBeingKilled covers the case people forget: the recovery
// path is code too, and it can be killed. Repair must be re-entrant, which is
// why it drops with IF EXISTS and re-reads the catalog rather than trusting
// what a previous call believed.
func TestRepairSurvivesBeingKilled(t *testing.T) {
	t.Parallel()

	env := newRun(t, indexFixture)

	env.killMidBuild()
	env.requireInvalidIndex()

	// The next run reaches the repair and dies inside it.
	env.crash(crash.DuringRepair)

	env.converge()
	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}

// TestUninterruptedRunConverges is the control. Without it, a suite where every
// run silently did nothing would still pass.
func TestUninterruptedRunConverges(t *testing.T) {
	t.Parallel()

	env := newRun(t, indexFixture)

	summary := env.run()
	if summary.Applied != 1 {
		t.Fatalf("applied %d steps, want 1", summary.Applied)
	}

	env.assertMatchesGolden()
	env.assertSecondRunDoesNothing()
}
