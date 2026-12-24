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
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/tochemey/mig/pkg/mig"
)

// newPlanCommand builds the command that shows what a run would check.
func newPlanCommand() *cobra.Command {
	var dir string

	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Show the steps and the predicate each will be judged by",
		Long: "Read the migration directory and print, for every step, its kind and the\n" +
			"condition the catalog must satisfy for the step to count as done.\n\n" +
			"It touches no database and writes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPlan(dir, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&dir, "dir", envOr(EnvDir, "migrations"), "directory holding migration files")

	return cmd
}

// runPlan prints every step and the predicate it will be judged by.
//
// A step that cannot be reconciled is shown rather than hidden, and reported
// through the exit code, so the refusal a run would make is visible before
// anyone reaches for a database.
func runPlan(dir string, stdout io.Writer) error {
	planned, err := mig.Plan(os.DirFS(dir))
	if err != nil {
		return err
	}

	out := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)

	refused := 0
	migration := ""

	for _, step := range planned {
		if step.Migration != migration {
			migration = step.Migration

			if _, err := fmt.Fprintln(out, migration); err != nil {
				return fmt.Errorf("write plan: %w", err)
			}
		}

		if !step.Reconcilable {
			refused++
		}

		if _, err := fmt.Fprintf(out, "  %d\t%s\t%s\t%s\n",
			step.Index, step.Name, step.Kind, step.Describe); err != nil {
			return fmt.Errorf("write plan: %w", err)
		}
	}

	if err := out.Flush(); err != nil {
		return fmt.Errorf("write plan: %w", err)
	}

	if refused > 0 {
		return fmt.Errorf(
			"%d step(s) cannot be reconciled; add a satisfied: annotation to each", refused)
	}

	return nil
}
