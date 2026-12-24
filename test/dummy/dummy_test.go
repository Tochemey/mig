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

package dummy_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/tochemey/mig/test/dummy"
	"github.com/tochemey/mig/test/harness"
)

// shared is the container for this package, or nil when docker is absent.
var shared *harness.Harness

// TestMain brings up one container for the package.
func TestMain(m *testing.M) {
	os.Exit(harness.Main(m, 0, func(_ context.Context, h *harness.Harness) error {
		shared = h
		return nil
	}))
}

// TestRunHoldsThenReturns covers the ordinary path: connect, announce, hold the
// backend for the requested time, return.
func TestRunHoldsThenReturns(t *testing.T) {
	dsn := newDSN(t)

	var announced string

	start := time.Now()

	err := dummy.Run(t.Context(), dsn, 200*time.Millisecond, func(marker string) {
		announced = marker
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if announced != dummy.ReadyMarker {
		t.Fatalf("announced %q, want %q", announced, dummy.ReadyMarker)
	}

	if elapsed := time.Since(start); elapsed < 200*time.Millisecond {
		t.Fatalf("returned after %s without holding the backend", elapsed)
	}
}

// TestRunRejectsMalformedDSN covers the connection string never being parsed.
func TestRunRejectsMalformedDSN(t *testing.T) {
	err := dummy.Run(t.Context(), "://not-a-dsn", time.Second, func(string) {
		t.Error("announced readiness despite a malformed DSN")
	})

	if err == nil {
		t.Fatal("run accepted a malformed DSN")
	}
}

// TestRunRejectsUnreachableDatabase covers a DSN that parses but leads nowhere,
// which fails before readiness is announced.
func TestRunRejectsUnreachableDatabase(t *testing.T) {
	if shared == nil {
		t.Skip("postgres container not available")
	}

	err := dummy.Run(t.Context(), shared.DSN("no_such_database"), time.Second, func(string) {
		t.Error("announced readiness without a connection")
	})

	if err == nil {
		t.Fatal("run accepted an unreachable database")
	}
}

// TestRunStopsWithItsContext covers the hold being cut short by cancellation.
func TestRunStopsWithItsContext(t *testing.T) {
	dsn := newDSN(t)

	ctx, cancel := context.WithCancel(t.Context())

	ready := make(chan struct{})

	go func() {
		<-ready
		cancel()
	}()

	err := dummy.Run(ctx, dsn, time.Hour, func(string) {
		close(ready)
	})

	if err == nil {
		t.Fatal("run held the backend past its cancelled context")
	}
}

// newDSN gives the test its own database and returns a connection string.
func newDSN(t *testing.T) string {
	t.Helper()

	if shared == nil {
		t.Skip("postgres container not available")
	}

	name, err := shared.Clone(t.Context(), harness.Template)
	if err != nil {
		t.Fatalf("clone template: %v", err)
	}

	t.Cleanup(func() {
		if err := shared.DropDatabase(context.Background(), name); err != nil {
			t.Errorf("drop clone %q: %v", name, err)
		}
	})

	return shared.DSN(name)
}
