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

package harness

import (
	"context"
	"log"
	"os"
	"testing"
	"time"
)

const (
	// Template is the database that [Main] seeds and that [Harness.Clone]
	// copies for each test.
	Template = "mig_seed"

	// setupTimeout bounds container startup, seeding and any package setup.
	setupTimeout = 5 * time.Minute

	// EnvCoverDir names the directory where spawned binaries write coverage
	// counters.
	EnvCoverDir = "MIG_COVERDIR"
)

// Main is the standard TestMain body for a package that needs Postgres. It
// starts a container, seeds [Template] with rows fixture rows, runs setup, runs
// the tests, and tears everything down.
//
// When no docker daemon is reachable it logs and reports success without
// running anything, leaving the harness nil so tests skip rather than fail.
//
// Usage:
//
//	func TestMain(m *testing.M) {
//	    os.Exit(harness.Main(m, 0, func(_ context.Context, h *harness.Harness) error {
//	        shared = h
//	        return nil
//	    }))
//	}
func Main(m *testing.M, rows int, setup func(context.Context, *Harness) error) int {
	coverDir = os.Getenv(EnvCoverDir)

	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	h, err := New(ctx)
	if err != nil {
		log.Printf("harness: postgres container unavailable, skipping package: %v", err)
		return 0
	}

	defer func() {
		// A fresh context, since the setup context may already have expired.
		if err := h.Close(context.Background()); err != nil {
			log.Printf("harness: close: %v", err)
		}
	}()

	binDir, err := os.MkdirTemp("", "mig-bin-")
	if err != nil {
		log.Printf("harness: temp dir: %v", err)
		return 1
	}

	defer func() {
		if err := os.RemoveAll(binDir); err != nil {
			log.Printf("harness: remove %s: %v", binDir, err)
		}
	}()

	h.binDir = binDir

	if err := h.SeedTemplate(ctx, Template, rows); err != nil {
		log.Printf("harness: seed template: %v", err)
		return 1
	}

	if setup != nil {
		if err := setup(ctx, h); err != nil {
			log.Printf("harness: package setup: %v", err)
			return 1
		}
	}

	return m.Run()
}

// BinDir returns a temporary directory, removed when the package finishes, for
// binaries built by [Build].
func (h *Harness) BinDir() string {
	return h.binDir
}
