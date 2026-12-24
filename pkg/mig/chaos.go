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
	"io"
	"io/fs"

	"github.com/tochemey/mig/internal/lint/verify"
)

// Workload is a chaos run's traffic, read from a file.
type Workload = verify.Config

// ChaosReport is what a chaos run measured.
type ChaosReport = verify.Report

// Budget is what a chaos run is allowed to cost.
type Budget = verify.Budget

// ParseWorkload reads a workload file.
func ParseWorkload(data []byte) (Workload, error) {
	return verify.ParseConfig(data)
}

// ParseBudget reads a budget as it is written on the command line, such as
// "p99=50ms,max_block=2s".
func ParseBudget(text string) (Budget, error) {
	return verify.ParseBudget(text)
}

// RenderChaos writes the report the way a person reads it.
func RenderChaos(w io.Writer, report ChaosReport) error {
	return verify.Render(w, report)
}

// Chaos applies the migrations under a workload and measures what it cost.
//
// Static analysis predicts; this measures. The traffic runs on work while the
// migration runs on control, which must be separate pools: a pool the
// workload has exhausted looks exactly like lock contention and would be
// reported as the migration's doing.
//
// It is destructive by design. Point it at a throwaway database, which is
// what the command builds for itself.
func Chaos(ctx context.Context, control, work *sql.DB, fsys fs.FS,
	workload Workload, budget Budget) (ChaosReport, error) {
	return verify.Run(ctx, control, work, verify.Options{
		Config:     workload,
		Migrations: fsys,
		Budget:     budget,
		Apply: func(ctx context.Context, db *sql.DB, migrations fs.FS) error {
			_, err := Up(ctx, db, migrations, Options{})

			return err
		},
	})
}
