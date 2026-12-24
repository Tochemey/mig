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

package exec

import "time"

// StepResult is what one step did.
type StepResult struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Attempts   int    `json:"attempts"`
	Repaired   bool   `json:"repaired"`
	DurationMs int64  `json:"duration_ms"`
}

// Summary is the machine-readable account of a run, written to stdout.
//
// It is a contract rather than a convenience: convergence is asserted by
// checking that a second run reports Applied == 0, and parsing that out of
// human-readable logs would be fragile in both directions.
type Summary struct {
	Migrations int          `json:"migrations"`
	StepsTotal int          `json:"steps_total"`
	Applied    int          `json:"applied"`
	Skipped    int          `json:"skipped"`
	Repaired   int          `json:"repaired"`
	DurationMs int64        `json:"duration_ms"`
	Steps      []StepResult `json:"steps"`
}

// apply records a step whose work this run performed.
func (s *Summary) apply(result StepResult, started time.Time) {
	s.Applied++
	s.record(result, started)
}

// skip records a step the catalog showed was already done.
func (s *Summary) skip(result StepResult, started time.Time) {
	s.Skipped++
	s.record(result, started)
}

// record appends a step's result.
func (s *Summary) record(result StepResult, started time.Time) {
	result.DurationMs = time.Since(started).Milliseconds()

	s.StepsTotal++
	s.Steps = append(s.Steps, result)
}

// finish stamps the total duration.
func (s *Summary) finish(started time.Time) {
	s.DurationMs = time.Since(started).Milliseconds()

	if s.Steps == nil {
		s.Steps = []StepResult{}
	}
}
