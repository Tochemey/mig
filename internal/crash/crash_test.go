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

package crash_test

import (
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/tochemey/mig/internal/crash"
)

// envChild marks the re-executed copy of this test that plays the victim.
const envChild = "MIG_CRASH_TEST_CHILD"

// TestAtKillsArmedPoint checks that an armed point ends the process outright.
// It re-executes the test binary because a kill cannot be observed from inside
// the process it kills.
func TestAtKillsArmedPoint(t *testing.T) {
	if os.Getenv(envChild) == "1" {
		crash.At(crash.BeforeLeaseAcquire)

		// Reached only if At declined to kill; the parent reads the exit code.
		os.Exit(0)
	}

	err := reexec(t, crash.BeforeLeaseAcquire)

	died(t, err)
}

// TestAtIgnoresOtherPoints checks that arming one point leaves the others
// inert, so a test can crash at a chosen site.
func TestAtIgnoresOtherPoints(t *testing.T) {
	if os.Getenv(envChild) == "1" {
		crash.At(crash.AfterLeaseAcquire)
		crash.At(crash.BeforeLeaseRelease)
		os.Exit(0)
	}

	if err := reexec(t, crash.BeforeLeaseAcquire); err != nil {
		t.Fatalf("child died at an unarmed point: %v", err)
	}
}

// TestAtIgnoresUnarmedProcess covers the shipping configuration, where the
// environment variable is absent and every call is inert.
func TestAtIgnoresUnarmedProcess(t *testing.T) {
	if os.Getenv(envChild) == "1" {
		crash.At(crash.BeforeLeaseAcquire)
		os.Exit(0)
	}

	if err := reexec(t, ""); err != nil {
		t.Fatalf("child died with no crash point armed: %v", err)
	}
}

// TestEveryPointFires checks each named point individually. A constant that is
// never armed anywhere is a crash the matrices believe they are exercising and
// are not.
func TestEveryPointFires(t *testing.T) {
	for _, point := range crash.Points() {
		t.Run(point, func(t *testing.T) {
			if os.Getenv(envChild) == "1" {
				crash.At(os.Getenv(crash.EnvPoint))
				os.Exit(0)
			}

			died(t, reexec(t, point))
		})
	}
}

// TestPointsAreDistinct keeps two sites from sharing a name, which would arm
// both at once and make the matrix row that used it prove nothing.
func TestPointsAreDistinct(t *testing.T) {
	seen := make(map[string]bool)

	for _, point := range crash.Points() {
		if point == "" {
			t.Fatal("a crash point has an empty name, which would arm on an unset variable")
		}

		if seen[point] {
			t.Fatalf("crash point %q is declared twice", point)
		}

		seen[point] = true
	}
}

// reexec runs this test again as a child with point armed, returning the exit
// error. An empty point leaves the process unarmed.
func reexec(t *testing.T, point string) error {
	t.Helper()

	//nolint:gosec // G204: the arguments are this test binary and its own name.
	cmd := exec.Command(os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$")
	cmd.Env = append(os.Environ(), envChild+"=1")

	if point != "" {
		cmd.Env = append(cmd.Env, crash.EnvPoint+"="+point)
	}

	return cmd.Run()
}
