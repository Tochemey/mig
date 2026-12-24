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

package lease

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// renewQuery extends the lease, and only for the runner that still holds it.
// Matching no row means the lease was taken and retrying cannot recover it.
//
// Ownership is read rather than written. A reader never queues behind the row
// lock a ledger write holds, so renewal keeps running while a batch that may
// last minutes is in flight.
const renewQuery = `
UPDATE mig.lease_expiry
   SET expires_at   = now() + make_interval(secs => $3),
       heartbeat_at = now()
 WHERE id = 1
   AND EXISTS (SELECT 1 FROM mig.lease WHERE id = 1 AND owner = $1 AND fence = $2)
RETURNING id`

// Keepalive renews the lease in the background and returns a context that is
// cancelled once the lease is no longer safely held, plus a function that
// stops renewing.
//
// The executor runs under the returned context, so losing the lease aborts the
// work instead of merely logging it. [context.Cause] reports [ErrLost].
//
// The holder gives up while validity remains, never after expiry, because a
// runner working past its expiry races whoever took over from it.
//
// Call it at most once per lease. The returned stop function is idempotent.
func (l *Lease) Keepalive(ctx context.Context) (context.Context, func()) {
	renewCtx, cancel := context.WithCancelCause(ctx)
	stop := make(chan struct{})
	stopped := make(chan struct{})

	go func() {
		defer close(stopped)

		l.renew(renewCtx, cancel, stop)
	}()

	var once sync.Once

	return renewCtx, func() {
		once.Do(func() {
			close(stop)
			<-stopped
			cancel(nil)
		})
	}
}

// renew is the heartbeat loop.
func (l *Lease) renew(ctx context.Context, cancel context.CancelCauseFunc, stop <-chan struct{}) {
	interval := l.ttl / renewDivisor

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-ticker.C:
		}

		// Each attempt is bounded by the interval it belongs to. A lost route
		// answers neither way: the socket stays open, the read waits, and an
		// unbounded attempt would sit inside this call while the lease expired
		// underneath it. The deadline below can only be reached by an attempt
		// that returns.
		err := l.renewBounded(ctx, interval)
		if err == nil {
			l.renewedAt = time.Now()
			continue
		}

		// Taken by someone else. The fence is stale from this instant, so there
		// is nothing to retry.
		if errors.Is(err, ErrLost) {
			cancel(err)
			return
		}

		// A transient error is tolerable only while enough validity remains to
		// recover in. time.Since reads the monotonic clock, so a wall-clock
		// adjustment cannot make this deadline arrive late.
		if time.Since(l.renewedAt) >= l.ttl-interval {
			cancel(fmt.Errorf("%w: %w", ErrLost, err))
			return
		}
	}
}

// renewBounded runs one renewal, giving up after limit.
func (l *Lease) renewBounded(ctx context.Context, limit time.Duration) error {
	attempt, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	return l.renewOnce(attempt)
}

// renewOnce extends the lease by one TTL, reporting [ErrLost] when the lease
// has been taken.
func (l *Lease) renewOnce(ctx context.Context) error {
	var id int

	err := l.db.QueryRowContext(ctx, renewQuery, l.fence.Owner, l.fence.Token, l.ttl.Seconds()).Scan(&id)

	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: fence %s no longer holds it", ErrLost, l.fence)
	}

	if err != nil {
		return fmt.Errorf("renew lease %s: %w", l.fence, err)
	}

	return nil
}
