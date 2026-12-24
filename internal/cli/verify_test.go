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
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tochemey/mig/internal/cli"
	"github.com/tochemey/mig/pkg/mig"
)

// The read-only commands. None of them takes a lease, and none writes anything
// a later run has to reconcile.

// TestVerifyDistinguishesPendingFromFailure covers the exit codes a scheduler
// branches on: nothing outstanding, work outstanding, and the check itself
// failing are three different things.
func TestVerifyDistinguishesPendingFromFailure(t *testing.T) {
	database := newDatabase(t)
	dir := migrationDir(t)
	dsn := shared.DSN(database)

	stdout, _, err := run(t, "verify", "--dsn", dsn, "--dir", dir)
	if !errors.Is(err, mig.ErrPending) {
		t.Fatalf("verify returned %v, want ErrPending", err)
	}

	if code := cli.ExitCode(err); code != cli.ExitPending {
		t.Fatalf("exit code is %d, want %d", code, cli.ExitPending)
	}

	if !strings.Contains(stdout, "add_email") {
		t.Fatalf("stdout %q does not name the outstanding step", stdout)
	}

	if _, _, err := run(t, "up", "--dsn", dsn, "--dir", dir); err != nil {
		t.Fatalf("up: %v", err)
	}

	stdout, _, err = run(t, "verify", "--dsn", dsn, "--dir", dir)
	if err != nil {
		t.Fatalf("verify after up: %v", err)
	}

	if !strings.Contains(stdout, "up to date") {
		t.Fatalf("stdout is %q", stdout)
	}
}

// TestVerifyRejectsBadInvocations covers the ways the check can be
// misconfigured. Each has to fail as an error, never as "up to date".
func TestVerifyRejectsBadInvocations(t *testing.T) {
	dir := migrationDir(t)

	cases := map[string][]string{
		"no dsn":            {"verify", "--dir", dir},
		"missing directory": {"verify", "--dsn", "postgres://x/y", "--dir", filepath.Join(dir, "absent")},
		"unexpected argument": {
			"verify", "--dsn", "postgres://x/y", "--dir", dir, "extra",
		},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := run(t, args...)
			if err == nil {
				t.Fatalf("%v was accepted", args)
			}

			if errors.Is(err, mig.ErrPending) {
				t.Fatalf("%v was reported as pending work", args)
			}
		})
	}
}

// TestVerifyRejectsAnUnreachableDatabase covers a connection string that parses
// and leads nowhere.
func TestVerifyRejectsAnUnreachableDatabase(t *testing.T) {
	requireHarness(t)

	_, _, err := run(t, "verify", "--dsn", shared.DSN("no_such_database"), "--dir", migrationDir(t))
	if err == nil {
		t.Fatal("verify accepted an unreachable database")
	}
}
