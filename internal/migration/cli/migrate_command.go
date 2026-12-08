package cli

import (
	"context"
	"fmt"
	"io"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	migrationmigrate "github.com/fastly/terraform-provider-fastly-beta/internal/migration/migrate"
)

// MigrateDryRunFunc builds an in-memory migration plan without applying changes.
// The same plan is used by --dry-run and --write; applying a synthetic result
// without the original validated plan is rejected by migrate.Result.Apply.
type MigrateDryRunFunc func(context.Context, string) (migrationmigrate.Result, error)

func newMigrateCommand(config Config) *urfavecli.Command {
	withPlan := migrationmigrate.New(compatibility.Default()).PlanWithLegacyPlan
	planner := withPlan
	if config.MigrateDryRun != nil {
		planner = func(ctx context.Context, dir, evidence string) (migrationmigrate.Result, error) {
			if evidence != "" {
				return withPlan(ctx, dir, evidence)
			}
			return config.MigrateDryRun(ctx, dir)
		}
	}
	return &urfavecli.Command{
		Name:           "migrate",
		Usage:          "Preview or explicitly write supported Terraform migration changes",
		Writer:         config.Writer,
		ErrWriter:      config.ErrWriter,
		ExitErrHandler: returnExitErrorToCaller,
		Flags: []urfavecli.Flag{
			legacyPlanFlag(),
			&urfavecli.BoolFlag{
				Name:  "dry-run",
				Usage: "Preview deterministic HCL changes (source withheld for sensitive configurations); never write configuration or state",
			},
			&urfavecli.BoolFlag{
				Name:  "write",
				Usage: "Apply the exact previewed HCL plan after writing private recovery backups",
			},
			&urfavecli.StringFlag{
				Name:  "backup-dir",
				Usage: "Private backup storage outside the Terraform tree (default: ~/.fastly-tf-migrate); only with --write",
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			args := command.Args().Slice()
			if len(args) > 1 {
				return exitError{message: "migrate accepts at most one PATH argument", code: exitCodeUsage}
			}
			dryRun := command.Bool("dry-run")
			write := command.Bool("write")
			backupDir := command.String("backup-dir")
			if dryRun == write {
				return exitError{
					message: "migrate requires exactly one of --dry-run or --write",
					code:    exitCodeUsage,
				}
			}
			if backupDir != "" && !write {
				return exitError{
					message: "--backup-dir requires --write",
					code:    exitCodeUsage,
				}
			}
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			result, err := planner(ctx, dir, command.String("legacy-plan"))
			if err != nil {
				return exitError{
					message: fmt.Sprintf("plan migration %q: %v", dir, err),
					code:    exitCodeFailure,
				}
			}
			if write {
				// Stream the preview before touching Terraform files.
				// A short write or output error prevents the migration from applying.
				err = migrationmigrate.WriteApplyPreview(
					strictOutputWriter{Writer: command.Writer}, result)
			} else {
				err = migrationmigrate.WriteText(command.Writer, result)
			}
			if err != nil {
				return exitError{
					message: fmt.Sprintf("write migration preview: %v", err),
					code:    exitCodeFailure,
				}
			}
			if result.Blocked() {
				return exitError{
					message: "migration blocked by unsupported or incomplete transformations",
					code:    exitCodeAnalysisBlocked,
				}
			}
			if !write {
				return nil
			}

			applied, err := result.Apply(ctx, backupDir)
			if err != nil {
				return exitError{
					message: fmt.Sprintf("apply migration %q: %v", dir, err),
					code:    exitCodeFailure,
				}
			}
			if applied.FilesWritten == 0 {
				_, err = fmt.Fprintln(command.Writer, "Migration complete: no changes necessary.")
			} else {
				_, err = fmt.Fprintf(command.Writer,
					"Migration complete: %d file(s) written.\nRecovery backups: %s\n"+
						"Review and run terraform plan before applying state changes.\n",
					applied.FilesWritten, applied.BackupDir)
			}
			if err != nil {
				return exitError{
					message: fmt.Sprintf("write migration completion report: %v", err),
					code:    exitCodeFailure,
				}
			}
			return nil
		},
	}
}

func legacyPlanFlag() *urfavecli.StringFlag {
	return &urfavecli.StringFlag{Name: "legacy-plan", Usage: "Fresh terraform show -json plan from the current SDKv2 workspace, required for Compute ACL entries"}
}

// strictOutputWriter turns a short successful write into an error so the
// migration cannot proceed after an incomplete preview was printed.
type strictOutputWriter struct {
	io.Writer
}

func (w strictOutputWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}
