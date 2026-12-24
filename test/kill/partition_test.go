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
	"time"
)

// leaseTTL is the lease every runner in this file holds. Each assertion is
// measured against it, and it matches the one --lease-ttl the tests pass.
const leaseTTL = 3 * time.Second

// A partition is the failure the rest of this package cannot produce. Every
// other cell kills the runner, and a killed runner stops by definition. Here
// the process stays healthy and only its route to Postgres disappears, so
// stopping is something it has to decide to do.

// TestL4PartitionedRunnerStopsAndExits covers a runner losing its connection
// while it holds the lease.
//
// It has to give up while the lease is still valid, and then it has to exit.
// A process that hangs on a socket nobody will answer is no better than one
// that keeps working: the job never finishes and nothing says why.
func TestL4PartitionedRunnerStopsAndExits(t *testing.T) {
	r := newRun(t, indexFixture)

	_, cut := r.partition()

	proc := r.start("")

	// The build has to be under way, so the partition interrupts work rather
	// than arriving before any started.
	r.waitForIndexBuild()

	cutAt := time.Now()

	cut()

	// The runner gives up at two thirds of its lease, then has the rest of it
	// to hand the lease back or to give up on that too.
	code, err := proc.Wait(4 * leaseTTL)
	if err != nil {
		t.Fatalf("the runner never exited after the partition: %v", err)
	}

	elapsed := time.Since(cutAt)

	if code == 0 {
		t.Fatalf("the runner reported success after %s with no database", elapsed)
	}

	if elapsed > 3*leaseTTL {
		t.Fatalf("the runner took %s to exit, long past its %s lease", elapsed, leaseTTL)
	}
}

// TestL4PartitionedRunLeavesADatabaseThatConverges covers what the next run
// finds. A partition interrupts a concurrent build in the same way a kill
// does, and the recovery has to be the same: one further run, applied and
// repaired, matching a run that was never interrupted.
func TestL4PartitionedRunLeavesADatabaseThatConverges(t *testing.T) {
	r := newRun(t, indexFixture)

	proxy, cut := r.partition()

	// The build is pinned open rather than raced, exactly as the kill tests
	// pin it. A build over this fixture takes a few hundred milliseconds, so a
	// partition timed against it would land after it, sometimes.
	release := r.blockIndexBuild()

	proc := r.start("")

	r.waitForIndexBuild()

	cut()

	if _, err := proc.Wait(4 * leaseTTL); err != nil {
		t.Fatalf("the runner never exited after the partition: %v", err)
	}

	// Released before draining, since the blocker is itself a backend.
	release()

	r.endPartition(proxy)

	// The interrupted build is the state the repair exists to clear. Without
	// it the test would pass on a partition that arrived too early to matter.
	r.drain()
	r.requireInvalidIndex()

	// The lease the runner could not release is still recorded against it, so
	// the next run waits it out rather than being locked out for good.
	r.converge()
	r.assertMatchesGolden()
	r.assertSecondRunDoesNothing()
}
