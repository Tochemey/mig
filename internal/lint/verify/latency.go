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

package verify

import (
	"math"
	"slices"
	"time"
)

// The percentiles a window reports. An average would hide the queries a
// migration hurt, which are the only ones being looked for.
const (
	quantileP50  = 0.50
	quantileP99  = 0.99
	quantileP999 = 0.999
)

// Latency is the set of samples one query class produced, kept whole.
//
// Every sample is stored rather than bucketed, so the percentiles are exact
// rather than an approximation with a stated error. The cost is eight bytes a
// query: a ten-minute run at a thousand a second is under five megabytes.
type Latency struct {
	samples []time.Duration
	sorted  bool
}

// Record adds one observation. It is not safe for concurrent use: the
// workload holds a mutex over the classes while its workers record.
func (l *Latency) Record(d time.Duration) {
	l.samples = append(l.samples, d)
	l.sorted = false
}

// Merge folds another set of samples in.
func (l *Latency) Merge(other *Latency) {
	if other == nil {
		return
	}

	l.samples = append(l.samples, other.samples...)
	l.sorted = false
}

// Count is how many observations there are.
func (l *Latency) Count() int {
	return len(l.samples)
}

// Quantile returns the sample at q, and zero when nothing was measured.
func (l *Latency) Quantile(q float64) time.Duration {
	if len(l.samples) == 0 {
		return 0
	}

	if !l.sorted {
		slices.Sort(l.samples)

		l.sorted = true
	}

	// Nearest rank: the smallest sample that at least q of them fall at or
	// below. For p99 of a hundred samples that is the ninety-ninth, not the
	// worst, which belongs to the maximum.
	rank := int(math.Ceil(q*float64(len(l.samples)))) - 1

	return l.samples[min(max(rank, 0), len(l.samples)-1)]
}

// Window is what one stretch of the run measured, overall and per class.
type Window struct {
	// Classes holds each query class by name.
	Classes map[string]*Latency

	// The overall figures, across every class.
	Count               int
	P50, P99, P999, Max time.Duration
}

// newWindow folds the classes into the figures a report and a budget read.
//
// The long reader is left out of them. It is the instrument rather than the
// traffic: it is slow on purpose, it is what makes the lock queue form, and
// averaging it into the percentiles would put a budget's p99 on a query
// nobody is waiting for. Its samples stay in Classes, where a reader can see
// what it did.
func newWindow(classes map[string]*Latency) Window {
	window := Window{Classes: classes}

	overall := &Latency{}

	for name, class := range classes {
		if name != slowReadClass {
			overall.Merge(class)
		}
	}

	window.Count = overall.Count()
	window.P50 = overall.Quantile(quantileP50)
	window.P99 = overall.Quantile(quantileP99)
	window.P999 = overall.Quantile(quantileP999)
	window.Max = overall.Quantile(1)

	return window
}
