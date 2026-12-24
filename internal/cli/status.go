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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/tochemey/mig/pkg/mig"
)

// newStatusCommand builds the command that reports what the ledger holds.
func newStatusCommand() *cobra.Command {
	var (
		cfg    config
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Report what the ledger records about every step",
		Long: "Print each recorded step with its state, attempt count, checkpoint and\n" +
			"last error. It reads the ledger and writes nothing.\n\n" +
			"Whether work remains is a question for verify, which asks the catalog.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStatus(cmd.Context(), cfg, asJSON, cmd.OutOrStdout())
		},
	}

	bindDSN(cmd, &cfg)
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the report as JSON")

	return cmd
}

// runStatus prints the ledger's account of every step.
func runStatus(ctx context.Context, cfg config, asJSON bool, stdout io.Writer) (err error) {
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

	status, err := mig.Status(ctx, db)
	if err != nil {
		return err
	}

	if asJSON {
		return writeJSON(stdout, status)
	}

	return writeTable(stdout, status)
}

// writeJSON emits the report for a machine.
func writeJSON(stdout io.Writer, status []mig.StepStatus) error {
	encoded, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("encode status: %w", err)
	}

	if _, err := fmt.Fprintln(stdout, string(encoded)); err != nil {
		return fmt.Errorf("write status: %w", err)
	}

	return nil
}

// writeTable emits the report for a person.
func writeTable(stdout io.Writer, status []mig.StepStatus) error {
	if len(status) == 0 {
		if _, err := fmt.Fprintln(stdout, "no migrations recorded"); err != nil {
			return fmt.Errorf("write status: %w", err)
		}

		return nil
	}

	out := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)

	if _, err := fmt.Fprintln(out, "MIGRATION\tSTEP\tKIND\tSTATUS\tATTEMPTS\tDETAIL"); err != nil {
		return fmt.Errorf("write status: %w", err)
	}

	for _, s := range status {
		detail := s.Checkpoint
		if s.Error != "" {
			detail = s.Error
		}

		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%d\t%s\n",
			s.Migration, s.Name, s.Kind, s.Status, s.Attempts, detail); err != nil {
			return fmt.Errorf("write status: %w", err)
		}
	}

	if err := out.Flush(); err != nil {
		return fmt.Errorf("write status: %w", err)
	}

	return nil
}
