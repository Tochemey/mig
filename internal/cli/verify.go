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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/tochemey/mig/pkg/mig"
)

// newVerifyCommand builds the read-only check a service makes at startup.
func newVerifyCommand() *cobra.Command {
	var cfg config

	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Report whether every migration has been applied, without applying any",
		Long: "Check the database against the migration directory and report what is\n" +
			"outstanding. It takes no lease and writes nothing.\n\n" +
			"This is the check a service makes as it starts. Applying on boot from the\n" +
			"service binary is the shape to avoid: every replica races, none is elected\n" +
			"to do it, and a slow migration collides with the readiness probe.\n\n" +
			"Exits 0 when nothing is outstanding, 3 when something is, 1 on failure.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runVerify(cmd.Context(), cfg, cmd.OutOrStdout())
		},
	}

	bindDatabase(cmd, &cfg)

	return cmd
}

// runVerify reports what the database has still to apply.
func runVerify(ctx context.Context, cfg config, stdout io.Writer) (err error) {
	if cfg.dsn == "" {
		return fmt.Errorf("no connection string: pass --dsn or set %s", EnvDSN)
	}

	db, err := open(ctx, cfg.dsn, controlConns)
	if err != nil {
		return err
	}

	defer func() {
		err = errors.Join(err, closePool(db))
	}()

	outstanding, err := mig.Pending(ctx, db, os.DirFS(cfg.dir))
	if err != nil {
		return err
	}

	if len(outstanding) == 0 {
		if _, err := fmt.Fprintln(stdout, "up to date"); err != nil {
			return fmt.Errorf("write result: %w", err)
		}

		return nil
	}

	for _, step := range outstanding {
		if _, err := fmt.Fprintln(stdout, "pending:", step); err != nil {
			return fmt.Errorf("write result: %w", err)
		}
	}

	// A distinct code, because a scheduler treats "not migrated yet" and "the
	// check itself failed" differently.
	return exitError{
		code: ExitPending,
		err:  fmt.Errorf("%w: %d step(s) outstanding", mig.ErrPending, len(outstanding)),
	}
}
