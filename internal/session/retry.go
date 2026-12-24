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

package session

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// lockNotAvailable is the SQLSTATE Postgres raises when lock_timeout expires.
const lockNotAvailable = "55P03"

// Retry bounds how often a step waits for a lock it could not get.
type Retry struct {
	// Attempts is the total number of tries, including the first.
	Attempts int

	// Base is the delay after the first failure; it doubles thereafter.
	Base time.Duration

	// Jitter is the fraction by which each delay is randomised, spreading out
	// runners that started together.
	Jitter float64
}

// DefaultRetry backs off from one second, doubling, up to ten tries.
func DefaultRetry() Retry {
	return Retry{Attempts: 10, Base: time.Second, Jitter: 0.2}
}

// WithLockRetry runs work, retrying while Postgres reports it could not take a
// lock in time.
//
// Only lock acquisition is retried. Every other failure is returned at once,
// because retrying a statement that failed on its own terms just fails again
// more slowly.
func WithLockRetry(ctx context.Context, retry Retry, work func(context.Context) error) error {
	delay := retry.Base

	for attempt := 1; ; attempt++ {
		err := work(ctx)
		if err == nil || !isLockNotAvailable(err) {
			return err
		}

		if attempt >= retry.Attempts {
			return fmt.Errorf("gave up waiting for a lock after %d attempts: %w", attempt, err)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for a lock: %w", ctx.Err())
		case <-time.After(jittered(delay, retry.Jitter)):
		}

		delay *= 2
	}
}

// isLockNotAvailable reports whether err is a lock timeout.
func isLockNotAvailable(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == lockNotAvailable
}

// jittered spreads a delay by ±fraction.
func jittered(delay time.Duration, fraction float64) time.Duration {
	if fraction <= 0 {
		return delay
	}

	spread := float64(delay) * fraction

	//nolint:gosec // G404: jitter needs spread between runners, not unpredictability.
	offset := (rand.Float64()*2 - 1) * spread

	jittered := time.Duration(float64(delay) + offset)
	if jittered < 0 {
		return 0
	}

	return jittered
}
