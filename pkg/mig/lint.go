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

package mig

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/tochemey/mig/internal/lint"
	"github.com/tochemey/mig/internal/lint/policy"
	"github.com/tochemey/mig/internal/lint/rules"
	"github.com/tochemey/mig/internal/lint/stats"
	"github.com/tochemey/mig/internal/plan"
)

// Finding is one hazard the linter reports.
type Finding = rules.Finding

// Policy is what a team decided about the rule catalog: the severity each
// rule carries, the sizes a size-dependent hazard is graded by, and the
// target version. A nil *Policy is the absence of one.
type Policy = policy.Policy

// Suppression is one "-- +mig lint:ignore" directive a migration carries.
type Suppression = policy.Directive

// PolicyFileName is the policy file's conventional name.
const PolicyFileName = policy.FileName

// Severity levels a linted migration's findings carry.
const (
	SeverityInfo  = rules.SeverityInfo
	SeverityWarn  = rules.SeverityWarn
	SeverityError = rules.SeverityError
)

// DefaultTargetVersion is the Postgres major the linter assumes when the
// caller does not name one: the newest supported by the test matrix.
const DefaultTargetVersion = 18

// LintReport is what linting a migration directory produces.
type LintReport struct {
	// Findings is ordered by file and position.
	Findings []Finding

	// Sources maps each linted file to its contents, which is what a
	// renderer needs to show the offending line.
	Sources map[string]string

	// Suppressions is every lint directive the migrations carry, each marked
	// with whether it silenced anything on this run. It is what an audit of
	// them reads: a suppression that no longer suppresses is one nobody has
	// looked at since it was written.
	Suppressions []Suppression

	// Uncalibrated is what went wrong while measuring the server, empty when
	// nothing did. Measuring needs a write, which a read-only standby will
	// not give: the rest of connected mode works there and the findings
	// simply carry no estimates, which is worth saying rather than silently
	// dropping a number the reader was told to expect.
	Uncalibrated string
}

// Errors counts the findings that should fail a build.
func (r *LintReport) Errors() int {
	count := 0

	for _, finding := range r.Findings {
		if finding.Severity == SeverityError {
			count++
		}
	}

	return count
}

// FixErrors joins the reasons rewrites could not be rendered, and is nil when
// every one of them was.
func (r *LintReport) FixErrors() error {
	var errs []error

	for _, finding := range r.Findings {
		if finding.FixError != "" {
			errs = append(errs, fmt.Errorf("%s:%d: %s: %s",
				finding.File, finding.Span.Line, finding.RuleID, finding.FixError))
		}
	}

	return errors.Join(errs...)
}

// LoadPolicy reads a policy file and resolves it for the migration directory
// being linted, which is what its per-directory overrides are keyed by.
func LoadPolicy(path, dir string) (*Policy, error) {
	return policy.Load(path, dir)
}

// Lint checks every migration in fsys against the offline rule catalog,
// without connecting to anything. The target version decides
// version-sensitive behaviour, such as whether an added default rewrites, and
// the policy may be nil.
//
// Offline, nothing here knows how large any table is, so every hazard whose
// cost is the table's size stays a warning. [LintConnected] is the same
// catalog with those sizes in hand.
func Lint(fsys fs.FS, targetVersion int, pol *Policy) (*LintReport, error) {
	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		return nil, err
	}

	result, err := lint.Run(fsys, loaded, targetVersion, nil, pol)
	if err != nil {
		return nil, err
	}

	return reportOf(result, ""), nil
}

// LintConnected checks every migration with the live catalog in reach.
//
// The target version is the server's own, whatever the policy says, the
// severity of a size-dependent hazard is the size of the table it names, and
// each such finding carries an estimate of how long the work will hold its
// lock. Nothing is written: the catalog is read, and the calibration probe
// builds a table it rolls back.
func LintConnected(ctx context.Context, db *sql.DB, fsys fs.FS, pol *Policy) (*LintReport, error) {
	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		return nil, err
	}

	major, err := stats.ServerMajor(ctx, db)
	if err != nil {
		return nil, err
	}

	relations, err := lint.Relations(loaded, major)
	if err != nil {
		return nil, err
	}

	snapshot, err := stats.Collect(ctx, db, relations)
	if err != nil {
		return nil, err
	}

	uncalibrated := ""
	if err := calibrate(ctx, db, snapshot); err != nil {
		uncalibrated = err.Error()
	}

	result, err := lint.Run(fsys, loaded, major, snapshot, pol)
	if err != nil {
		return nil, err
	}

	return reportOf(result, uncalibrated), nil
}

// reportOf is the public shape of what the engine produced.
func reportOf(result *lint.Result, uncalibrated string) *LintReport {
	return &LintReport{
		Findings:     result.Findings,
		Sources:      result.Sources,
		Suppressions: result.Suppressions,
		Uncalibrated: uncalibrated,
	}
}

// calibrate measures the server and hangs the result on the snapshot,
// returning why it could not rather than failing the run: a standby refuses
// the temporary table, and a report without estimates still carries every
// finding and every size.
func calibrate(ctx context.Context, db *sql.DB, snapshot *stats.Snapshot) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}

	defer func() {
		err = errors.Join(err, conn.Close())
	}()

	throughput, err := stats.Calibrate(ctx, conn)
	if err != nil {
		return err
	}

	snapshot.WithThroughput(throughput)

	return nil
}
