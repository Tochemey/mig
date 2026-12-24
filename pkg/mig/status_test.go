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

package mig_test

import (
	"testing"

	"github.com/tochemey/mig/pkg/mig"
)

// TestStatusReportsWhatTheLedgerHolds covers the attempts and states no catalog
// can report, which is the only reason to read the ledger at all.
func TestStatusReportsWhatTheLedgerHolds(t *testing.T) {
	db := newDatabase(t)

	empty, err := mig.Status(t.Context(), db)
	if err != nil {
		t.Fatalf("status before any run: %v", err)
	}

	if len(empty) != 0 {
		t.Fatalf("an untouched database reported %+v", empty)
	}

	if _, err := mig.Up(t.Context(), db, migrations(t), mig.Options{}); err != nil {
		t.Fatalf("up: %v", err)
	}

	reported, err := mig.Status(t.Context(), db)
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	if len(reported) != 2 {
		t.Fatalf("reported %+v, want both steps", reported)
	}

	for _, step := range reported {
		if step.Status != "succeeded" {
			t.Fatalf("step %q is %q, want succeeded", step.Name, step.Status)
		}

		if step.Attempts != 1 {
			t.Fatalf("step %q took %d attempts, want 1", step.Name, step.Attempts)
		}
	}
}

// TestStatusRejectsAClosedDatabase covers the read failing, which must not be
// reported as a database with nothing recorded.
func TestStatusRejectsAClosedDatabase(t *testing.T) {
	db := newDatabase(t)

	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := mig.Status(t.Context(), db); err == nil {
		t.Fatal("status accepted a closed database")
	}
}
