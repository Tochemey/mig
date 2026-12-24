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

// Command leaser is the executable wrapper around package leaser.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/tochemey/mig/internal/lease"
	"github.com/tochemey/mig/test/leaser"
)

func main() {
	cfg := leaser.Config{}

	onLocked := flag.String("on-locked", string(lease.Wait), "wait or fail when another runner holds the lease")

	flag.StringVar(&cfg.DSN, "dsn", "", "postgres connection string")
	flag.StringVar(&cfg.MigrationID, "id", "run", "ledger migration id to write")
	flag.DurationVar(&cfg.TTL, "ttl", lease.DefaultTTL, "lease validity window")
	flag.DurationVar(&cfg.Hold, "hold", time.Second, "how long to hold the lease after claiming")
	flag.DurationVar(&cfg.WaitTimeout, "wait-timeout", 30*time.Second, "how long to wait for a held lease")
	flag.Parse()

	cfg.OnLocked = lease.OnLocked(*onLocked)

	// Unbuffered, so a SIGKILL cannot swallow a marker a test is waiting on.
	out := func(line string) {
		_, _ = fmt.Fprintln(os.Stdout, line)
	}

	os.Exit(leaser.Run(context.Background(), cfg, out))
}
