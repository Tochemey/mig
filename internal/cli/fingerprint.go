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

	"github.com/spf13/cobra"

	"github.com/tochemey/mig/pkg/mig"
)

// newFingerprintCommand builds the command that hashes the schema.
func newFingerprintCommand() *cobra.Command {
	var (
		cfg      config
		describe bool
	)

	cmd := &cobra.Command{
		Use:   "fingerprint",
		Short: "Print a canonical hash of the schema",
		Long: "Hash every relation, column, index and constraint into one digest, so\n" +
			"that two databases can be compared without diffing dumps.\n\n" +
			"Two runs that converge to the same schema produce the same digest. That\n" +
			"is what makes a killed-and-resumed run checkable against one that was\n" +
			"left alone.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runFingerprint(cmd.Context(), cfg, describe, cmd.OutOrStdout())
		},
	}

	bindDSN(cmd, &cfg)
	cmd.Flags().BoolVar(&describe, "describe", false,
		"print the hashed rows instead of the digest")

	return cmd
}

// runFingerprint prints the schema digest.
func runFingerprint(ctx context.Context, cfg config, describe bool, stdout io.Writer) (err error) {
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

	report := mig.Fingerprint
	if describe {
		report = mig.Describe
	}

	out, err := report(ctx, db)
	if err != nil {
		return err
	}

	if _, err := fmt.Fprintln(stdout, out); err != nil {
		return fmt.Errorf("write fingerprint: %w", err)
	}

	return nil
}
