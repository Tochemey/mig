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
	"io/fs"

	"github.com/tochemey/mig/internal/importer"
	"github.com/tochemey/mig/internal/ledger"
	"github.com/tochemey/mig/internal/plan"
)

// Source names a migration tool whose history can be adopted.
type Source = importer.Source

const (
	// Goose reads goose_db_version.
	Goose = importer.Goose

	// GolangMigrate reads schema_migrations.
	GolangMigrate = importer.GolangMigrate
)

// ErrUnknownSource reports a source no adapter handles.
var ErrUnknownSource = importer.ErrUnknownSource

// Sources lists the tools whose histories can be adopted.
func Sources() []Source {
	return importer.Sources()
}

// ImportReport is what an import adopted and what it left to reconcile.
type ImportReport = importer.Report

// Import adopts a history written by another tool, so that the migrations it
// already applied are not applied again.
//
// It takes the lease, because it writes to the same ledger rows a run does.
func Import(ctx context.Context, db *sql.DB, fsys fs.FS,
	source Source, opts Options) (ImportReport, error) {
	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		return ImportReport{}, err
	}

	var report ImportReport

	err = underLease(ctx, db, opts, func(ctx context.Context, fence ledger.Fence) error {
		var importErr error

		// The report is kept whatever happens: each migration is adopted in its
		// own transaction, so a failure part way through still has to say what
		// landed before it.
		report, importErr = importer.Import(ctx, db, fence, loaded, source)

		return importErr
	})

	return report, err
}
