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
	"strings"
	"testing"

	"github.com/tochemey/mig/pkg/mig"
)

// TestFingerprintIsStableAndSensitive covers both halves of what a digest is
// for: the same schema hashes the same, a changed one does not.
func TestFingerprintIsStableAndSensitive(t *testing.T) {
	db := newDatabase(t)

	before, err := mig.Fingerprint(t.Context(), db)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}

	again, err := mig.Fingerprint(t.Context(), db)
	if err != nil {
		t.Fatalf("second fingerprint: %v", err)
	}

	if before != again {
		t.Fatalf("an unchanged schema hashed to %q then %q", before, again)
	}

	if _, err := mig.Up(t.Context(), db, migrations(t), mig.Options{}); err != nil {
		t.Fatalf("up: %v", err)
	}

	after, err := mig.Fingerprint(t.Context(), db)
	if err != nil {
		t.Fatalf("fingerprint after up: %v", err)
	}

	if after == before {
		t.Fatal("applying a migration did not change the fingerprint")
	}
}

// TestDescribeNamesWhatWasHashed covers the form that says why two databases
// differ, which a bare digest cannot.
func TestDescribeNamesWhatWasHashed(t *testing.T) {
	db := newDatabase(t)

	described, err := mig.Describe(t.Context(), db)
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	if !strings.Contains(described, "users") {
		t.Fatalf("description %q does not mention the fixture table", described)
	}
}

// TestFingerprintRejectsAClosedDatabase covers the read failing rather than
// hashing to something an unrelated database might match.
func TestFingerprintRejectsAClosedDatabase(t *testing.T) {
	db := newDatabase(t)

	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := mig.Fingerprint(t.Context(), db); err == nil {
		t.Fatal("fingerprint accepted a closed database")
	}

	if _, err := mig.Describe(t.Context(), db); err == nil {
		t.Fatal("describe accepted a closed database")
	}
}
