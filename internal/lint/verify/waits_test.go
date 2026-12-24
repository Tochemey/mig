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
	"errors"
	"testing"
)

// TestReadWaitsReportsAnUnreadableAnswer covers the scan failing, which is
// how a reading that came back in a shape the sampler cannot use is handled.
func TestReadWaitsReportsAnUnreadableAnswer(t *testing.T) {
	control, _ := pools(t)

	rows, err := control.QueryContext(t.Context(), "SELECT 'a', 'b', 'c', 'not a number'")
	if err != nil {
		t.Fatalf("query: %v", err)
	}

	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close rows: %v", err)
		}
	}()

	if _, err := readWaits(rows); err == nil {
		t.Error("an unscannable answer was read as waits")
	}
}

// TestStopOrdersEquallyLoudWaitsByName covers the tie-break, so a report of
// the same run reads the same way twice.
func TestStopOrdersEquallyLoudWaitsByName(t *testing.T) {
	sampler := &Sampler{
		events:  map[string]int{"Lock:relation": 2, "IO:DataFileRead": 2, "Client:ClientRead": 1},
		samples: 5,
		stop:    func() {},
	}

	waits, _, _, _ := sampler.Stop()

	got := make([]string, 0, len(waits))
	for _, wait := range waits {
		got = append(got, wait.Event)
	}

	want := []string{"IO:DataFileRead", "Lock:relation", "Client:ClientRead"}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("waits = %v, want %v", got, want)
		}
	}
}

// TestFirstErrorPrefersTheRead covers the pair a reading is judged by: a read
// that failed is the finding, and a close that also failed does not hide it.
func TestFirstErrorPrefersTheRead(t *testing.T) {
	read := errors.New("read")
	closed := errors.New("close")

	if got := firstError(read, closed); !errors.Is(got, read) {
		t.Errorf("firstError = %v, want the read failure", got)
	}

	if got := firstError(nil, closed); !errors.Is(got, closed) {
		t.Errorf("firstError = %v, want the close failure", got)
	}

	if got := firstError(nil, nil); got != nil {
		t.Errorf("firstError = %v, want nothing", got)
	}
}
