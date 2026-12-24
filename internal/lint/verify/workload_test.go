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

// minimal is a workload with everything required and nothing else, so the
// defaults are what the rest of the file is about.
const minimal = `
setup:
  - CREATE TABLE t (id int)
queries:
  - name: read
    sql: SELECT 1
slow_read:
  sql: SELECT pg_sleep(1)
`

func TestParseConfigFillsInWhatTheFileLeftOut(t *testing.T) {
	config, err := ParseConfig([]byte(minimal))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if config.Baseline != defaultBaseline || config.Settle != defaultSettle {
		t.Errorf("windows are %s and %s, want the defaults", config.Baseline, config.Settle)
	}

	if config.SlowRead.Every != defaultSlowRead {
		t.Errorf("slow read runs every %s, want the default", config.SlowRead.Every)
	}

	if config.Queries[0].Rate != defaultRate {
		t.Errorf("rate = %d, want the default", config.Queries[0].Rate)
	}
}

func TestParseConfigKeepsWhatTheFileSaid(t *testing.T) {
	config, err := ParseConfig([]byte(minimal + `
keys: 500
baseline: 2s
settle: 3s
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if config.Baseline != 2*time.Second || config.Settle != 3*time.Second {
		t.Errorf("windows are %s and %s, want 2s and 3s", config.Baseline, config.Settle)
	}

	if config.Keys != 500 {
		t.Errorf("keys = %d, want 500", config.Keys)
	}
}

// TestParseConfigRefusesWhatCannotBeMeasured covers the validation, and the
// slow reader in particular: the design's review checklist rejects a workload
// without one, because the hazard it exists to reproduce never forms.
func TestParseConfigRefusesWhatCannotBeMeasured(t *testing.T) {
	cases := map[string]string{
		"not yaml at all": "\tqueries: [",
		"no setup": `
queries:
  - name: read
    sql: SELECT 1
slow_read:
  sql: SELECT pg_sleep(1)
`,
		"no queries": `
setup:
  - CREATE TABLE t (id int)
slow_read:
  sql: SELECT pg_sleep(1)
`,
		"a query with no sql": `
setup:
  - CREATE TABLE t (id int)
queries:
  - name: read
slow_read:
  sql: SELECT pg_sleep(1)
`,
		"a key with no range": `
setup:
  - CREATE TABLE t (id int)
queries:
  - name: read
    sql: SELECT $1
    key: true
slow_read:
  sql: SELECT pg_sleep(1)
`,
		"no slow reader": `
setup:
  - CREATE TABLE t (id int)
queries:
  - name: read
    sql: SELECT 1
`,
	}

	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseConfig([]byte(text)); err == nil {
				t.Error("the workload was accepted")
			}
		})
	}
}

// TestParseConfigSaysWhyTheReaderIsRequired covers the wording, because the
// refusal is the only place a person learns what the reader is for.
func TestParseConfigSaysWhyTheReaderIsRequired(t *testing.T) {
	_, err := ParseConfig([]byte(`
setup:
  - CREATE TABLE t (id int)
queries:
  - name: read
    sql: SELECT 1
`))

	if err == nil || !strings.Contains(err.Error(), "blocks everything arriving after it") {
		t.Errorf("err = %v, want the reason the reader is required", err)
	}
}
