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
	"strings"
	"testing"
	"time"
)

func TestParseBudgetReadsEveryTerm(t *testing.T) {
	budget, err := ParseBudget(" p50=1ms, p99=50ms ,p999=100ms,max_block=2s ")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	want := Budget{
		P50:      time.Millisecond,
		P99:      50 * time.Millisecond,
		P999:     100 * time.Millisecond,
		MaxBlock: 2 * time.Second,
	}

	if budget != want {
		t.Errorf("budget = %+v, want %+v", budget, want)
	}

	if budget.Empty() {
		t.Error("a budget with four terms reported itself empty")
	}
}

// TestParseBudgetAcceptsNothing covers the run that measures and reports
// without failing anything, which is what a first look at a migration is.
func TestParseBudgetAcceptsNothing(t *testing.T) {
	budget, err := ParseBudget("   ")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if !budget.Empty() {
		t.Errorf("budget = %+v, want nothing asked for", budget)
	}

	if exceeded := budget.Exceeded(Window{P99: time.Hour}, time.Hour); exceeded != nil {
		t.Errorf("a budget asking for nothing failed the run: %v", exceeded)
	}
}

func TestParseBudgetRefusesWhatItCannotRead(t *testing.T) {
	cases := map[string]string{
		"no value":         "p99",
		"not a duration":   "p99=soon",
		"a negative limit": "p99=-1s",
		"an unknown term":  "p95=10ms",
	}

	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseBudget(text); err == nil {
				t.Errorf("parsed %q", text)
			}
		})
	}
}

// TestExceededNamesEveryTermBroken covers the verdict: each term is compared
// against what the run reached, and the latency terms read the window during
// the migration rather than the baseline.
func TestExceededNamesEveryTermBroken(t *testing.T) {
	budget := Budget{
		P50:      time.Millisecond,
		P99:      10 * time.Millisecond,
		P999:     20 * time.Millisecond,
		MaxBlock: time.Second,
	}

	during := Window{
		P50:  2 * time.Millisecond,
		P99:  5 * time.Millisecond,
		P999: 50 * time.Millisecond,
	}

	exceeded := budget.Exceeded(during, 3*time.Second)

	if len(exceeded) != 3 {
		t.Fatalf("exceeded %+v, want p50, p999 and max_block", exceeded)
	}

	got := make([]string, 0, len(exceeded))
	for _, violation := range exceeded {
		got = append(got, violation.Term)
	}

	if want := []string{TermP50, TermP999, TermMaxBlock}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("terms = %v, want %v", got, want)
	}

	if line := exceeded[0].String(); !strings.Contains(line, "p50 reached 2ms, budget 1ms") {
		t.Errorf("violation reads %q", line)
	}
}
