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

// Package crash provides named fault injection points for recovery tests.
//
// The points are gated on an environment variable rather than a build tag, so
// the tested binary is the one that ships.
package crash

import (
	"os"
)

// EnvPoint names the environment variable that arms a crash point.
const EnvPoint = "MIG_CRASH_AT"

// The named crash points.
const (
	BeforeLeaseAcquire = "before_lease_acquire"
	AfterLeaseAcquire  = "after_lease_acquire"
	BeforeLeaseRelease = "before_lease_release"

	// BeforeStepRunning fires with the ledger claiming work that never started.
	BeforeStepRunning = "before_step_running"

	// BeforeApply fires with no DDL issued. What has been recorded by then
	// depends on the kind of step: a non-transactional one is already marked
	// running, while a transactional one has written nothing and is inside the
	// transaction that will carry both its DDL and its ledger row.
	BeforeApply = "before_apply"

	// AfterApply fires with the DDL committed and the ledger still saying
	// running. No transaction can close this window, which is why the catalog
	// rather than the ledger decides whether work remains.
	AfterApply = "after_apply"

	// DuringRepair fires part-way through clearing a partial state, since the
	// recovery path is code too and can itself be killed.
	DuringRepair = "during_repair"

	// InTransaction fires with a transactional step's DDL applied and nothing
	// committed. Everything must roll back, including the ledger row.
	InTransaction = "in_transaction"

	// AfterCommit fires once a transactional step's DDL and its ledger row have
	// committed together.
	AfterCommit = "after_commit"

	// MidBatch fires with a backfill's rows written and nothing committed.
	// Everything must roll back, cursor included.
	MidBatch = "mid_batch"

	// AfterCheckpoint fires once a batch and the cursor covering it have
	// committed together. The next run resumes from that cursor and must not
	// rewrite what it already covers.
	AfterCheckpoint = "after_checkpoint"

	// DuringThrottle fires between batches, while the backfill is pacing
	// itself.
	DuringThrottle = "during_throttle"
)

// At terminates the process when point is the armed crash point, and does
// nothing otherwise.
//
// The process is killed rather than exited, so that no deferred function runs,
// no buffered write lands, and no connection is closed gracefully. How that is
// spelled is the one thing here that differs by platform: see kill_unix.go and
// kill_windows.go.
func At(point string) {
	armed := os.Getenv(EnvPoint)
	if armed == "" || armed != point {
		return
	}

	kill()
}

// Points lists every named crash point.
//
// Tests enumerate it so that adding a point without wiring it up, or reusing a
// name at two sites, is caught rather than quietly weakening a matrix row.
func Points() []string {
	return []string{
		BeforeLeaseAcquire,
		AfterLeaseAcquire,
		BeforeLeaseRelease,
		BeforeStepRunning,
		BeforeApply,
		AfterApply,
		DuringRepair,
		InTransaction,
		AfterCommit,
		MidBatch,
		AfterCheckpoint,
		DuringThrottle,
	}
}
