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

package cli_test

import (
	"strings"
	"testing"
)

// TestFingerprintIsStableAndSensitive covers both halves of what a digest is
// for: the same schema hashes the same, a changed one does not.
func TestFingerprintIsStableAndSensitive(t *testing.T) {
	database := newDatabase(t)
	dsn := shared.DSN(database)

	before, _, err := run(t, "fingerprint", "--dsn", dsn)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}

	again, _, err := run(t, "fingerprint", "--dsn", dsn)
	if err != nil {
		t.Fatalf("second fingerprint: %v", err)
	}

	if before != again {
		t.Fatalf("an unchanged schema hashed to %q then %q", before, again)
	}

	if _, _, err := run(t, "up", "--dsn", dsn, "--dir", migrationDir(t)); err != nil {
		t.Fatalf("up: %v", err)
	}

	after, _, err := run(t, "fingerprint", "--dsn", dsn)
	if err != nil {
		t.Fatalf("fingerprint after up: %v", err)
	}

	if after == before {
		t.Fatal("adding a column did not change the fingerprint")
	}
}

// TestFingerprintDescribes covers the form that says what went into the digest,
// which is the only way to work out why two databases differ.
func TestFingerprintDescribes(t *testing.T) {
	database := newDatabase(t)

	stdout, _, err := run(t, "fingerprint", "--dsn", shared.DSN(database), "--describe")
	if err != nil {
		t.Fatalf("fingerprint --describe: %v", err)
	}

	if !strings.Contains(stdout, "users") {
		t.Fatalf("description %q does not mention the fixture table", stdout)
	}
}

// TestFingerprintRejectsBadInvocations covers being pointed nowhere.
func TestFingerprintRejectsBadInvocations(t *testing.T) {
	requireHarness(t)

	cases := map[string][]string{
		"no dsn":              {"fingerprint"},
		"unreachable":         {"fingerprint", "--dsn", shared.DSN("no_such_database")},
		"unexpected argument": {"fingerprint", "--dsn", "postgres://x/y", "extra"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := run(t, args...); err == nil {
				t.Fatalf("%v was accepted", args)
			}
		})
	}
}
