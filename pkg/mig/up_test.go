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
	"errors"
	"testing"
	"testing/fstest"

	"github.com/tochemey/mig/pkg/mig"
)

// A program that migrates without shelling out to the binary is the point of
// this half of the package.

// TestUpAppliesAndConverges covers a run doing its work, and a second run over
// the same database finding nothing left to do.
func TestUpAppliesAndConverges(t *testing.T) {
	db := newDatabase(t)

	summary, err := mig.Up(t.Context(), db, migrations(t), mig.Options{})
	if err != nil {
		t.Fatalf("up: %v", err)
	}

	if summary.Applied != 2 {
		t.Fatalf("applied %d steps, want 2: %+v", summary.Applied, summary)
	}

	// What the run just did is what verify must now agree about.
	if err := mig.Verify(t.Context(), db, migrations(t)); err != nil {
		t.Fatalf("verify after up: %v", err)
	}

	again, err := mig.Up(t.Context(), db, migrations(t), mig.Options{})
	if err != nil {
		t.Fatalf("second up: %v", err)
	}

	if again.Applied != 0 {
		t.Fatalf("the second run applied %d steps: %+v", again.Applied, again)
	}
}

// TestUpReportsBeingLocked covers a second runner meeting the first. A caller
// has to tell contention from failure, because it retries one and reports the
// other.
func TestUpReportsBeingLocked(t *testing.T) {
	db := newDatabase(t)

	release := holdLease(t, db)
	defer release()

	_, err := mig.Up(t.Context(), db, migrations(t), mig.Options{OnLocked: mig.Fail})
	if !errors.Is(err, mig.ErrLocked) {
		t.Fatalf("up returned %v, want ErrLocked", err)
	}
}

// TestUpRejectsAnUnloadableSource covers a caller who embedded the wrong path.
// Nothing to apply and nothing embedded look identical from the outside, so the
// second has to be an error.
func TestUpRejectsAnUnloadableSource(t *testing.T) {
	db := newDatabase(t)

	if _, err := mig.Up(t.Context(), db, fstest.MapFS{}, mig.Options{}); err == nil {
		t.Fatal("up accepted a source with no migrations")
	}
}

// TestUpDetectsChecksumDrift covers a migration edited after it was applied,
// and the option that says the edit was deliberate.
func TestUpDetectsChecksumDrift(t *testing.T) {
	db := newDatabase(t)

	if _, err := mig.Up(t.Context(), db, migrations(t), mig.Options{}); err != nil {
		t.Fatalf("up: %v", err)
	}

	edited := fstest.MapFS{
		"20240817120000_add_email.sql": &fstest.MapFile{Data: []byte(
			"-- +mig step: add_email\nALTER TABLE users ADD COLUMN email varchar(320);\n")},
	}

	_, err := mig.Up(t.Context(), db, edited, mig.Options{})
	if !errors.Is(err, mig.ErrChecksumDrift) {
		t.Fatalf("up returned %v, want ErrChecksumDrift", err)
	}

	if _, err := mig.Up(t.Context(), db, edited, mig.Options{AllowDrift: true}); err != nil {
		t.Fatalf("up with AllowDrift: %v", err)
	}
}

// TestUpRunsBatchesOnTheirOwnPool covers the option that keeps batch traffic
// off the pool the heartbeat uses.
func TestUpRunsBatchesOnTheirOwnPool(t *testing.T) {
	name, db := newNamedDatabase(t)
	work := openOn(t, name)

	summary, err := mig.Up(t.Context(), db, migrations(t), mig.Options{Work: work})
	if err != nil {
		t.Fatalf("up: %v", err)
	}

	if summary.Applied != 2 {
		t.Fatalf("applied %d steps, want 2: %+v", summary.Applied, summary)
	}
}
