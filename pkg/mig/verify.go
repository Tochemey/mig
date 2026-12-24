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
	"strings"

	"github.com/tochemey/mig/internal/exec"
	"github.com/tochemey/mig/internal/plan"
)

// ErrPending reports migrations the database does not yet show.
//
// It is the error a service startup check acts on, so it is a sentinel rather
// than a message: a caller distinguishes "not migrated yet" from "could not
// tell", and the two call for different responses.
var ErrPending = errors.New("migrations pending")

// Verify reports whether every step in fsys is already applied.
//
// It writes nothing, takes no lease, and judges each step by the catalog, so it
// is safe to call from every replica at once. A database with work outstanding
// returns an error wrapping [ErrPending] that names what is missing.
func Verify(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	outstanding, err := Pending(ctx, db, fsys)
	if err != nil {
		return err
	}

	if len(outstanding) == 0 {
		return nil
	}

	names := make([]string, 0, len(outstanding))
	for _, step := range outstanding {
		names = append(names, step.String())
	}

	return fmt.Errorf("%w: %d step(s) outstanding: %s",
		ErrPending, len(outstanding), strings.Join(names, ", "))
}

// Outstanding names a step whose work the database does not yet show.
type Outstanding = exec.Outstanding

// Pending lists the steps that [Verify] would refuse on, for a caller that
// wants to report them itself rather than act on a single error.
func Pending(ctx context.Context, db *sql.DB, fsys fs.FS) ([]Outstanding, error) {
	loaded, err := plan.LoadFS(fsys)
	if err != nil {
		return nil, err
	}

	return exec.Pending(ctx, db, loaded)
}
