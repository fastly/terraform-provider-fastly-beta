package migrate

import (
	"fmt"
	"io"
	"strings"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/analyze"
)

// WriteText reports blockers, a source-free sensitive preview, or the proposed HCL diff.
// It never prints a partial diff when any required change is unsupported.
func WriteText(writer io.Writer, result Result) error {
	return writeText(writer, result, false)
}

// WriteApplyPreview renders the complete proposed plan before --write begins.
// It never claims files were changed or prints partial diffs for blocked plans.
func WriteApplyPreview(writer io.Writer, result Result) error {
	return writeText(writer, result, true)
}

func writeText(writer io.Writer, result Result, applying bool) error {
	status := "READY"
	if result.Blocked() {
		status = "BLOCKED"
	}
	mode := "dry-run"
	if applying {
		mode = "write"
	}
	if _, err := fmt.Fprintf(writer, "Migration %s: %s\n", mode, status); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(writer, "Analyzed files: %d\n", len(result.Analysis.Files)); err != nil {
		return err
	}
	if result.Blocked() {
		for _, finding := range result.Analysis.Findings {
			if err := analyze.WriteFinding(writer, result.Analysis.Root, finding); err != nil {
				return err
			}
		}
		for _, issue := range result.Issues {
			rule := ""
			if issue.RuleID != "" {
				rule = " [" + issue.RuleID + "]"
			}
			location := issue.File
			if issue.Pos.Line != 0 {
				location = fmt.Sprintf("%s:%d:%d", location, issue.Pos.Line, issue.Pos.Column)
			}
			if issue.Address != "" {
				location += " (" + issue.Address + ")"
			}
			if _, err := fmt.Fprintf(writer, "  BLOCKED%s %s: %s\n    %s\n",
				rule, location, issue.Message, issue.Remediation); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintln(writer, "No changes proposed; resolve all blockers before migration.")
		return err
	}

	if _, err := fmt.Fprintf(writer, "Resources to move: %d\nFiles to change: %d\n",
		len(result.Moves), len(result.Changes)); err != nil {
		return err
	}
	for _, step := range result.Analysis.CollectionForgets {
		if _, err := fmt.Fprintf(writer, "  Forget %s from state (destroy = false)\n", step.Address()); err != nil {
			return err
		}
	}
	for _, warning := range result.Warnings {
		if _, err := fmt.Fprintf(writer, "  WARNING %s (%s): %s\n", warning.Address, warning.File, warning.Message); err != nil {
			return err
		}
	}
	for _, move := range result.Moves {
		if _, err := fmt.Fprintf(writer, "  [%s] %s -> %s\n", move.Module, move.From, move.To); err != nil {
			return err
		}
	}
	for _, change := range result.Changes {
		kind := "modify"
		if !change.Exists {
			kind = "create"
		}
		if _, err := fmt.Fprintf(writer, "  %s (%s)\n", change.Path, kind); err != nil {
			return err
		}
	}
	for _, finding := range result.Analysis.Findings {
		if _, err := fmt.Fprintf(writer, "  %s %s: %s\n",
			strings.ToUpper(string(finding.Severity)),
			displayPath(result.Analysis.Root, finding.Range.Filename), finding.Message); err != nil {
			return err
		}
	}
	if len(result.Changes) != 0 {
		if _, err := fmt.Fprintln(writer, "\nProposed changes:"); err != nil {
			return err
		}
		if result.withholdDiff {
			// Avoid printing any source, including unchanged context lines
			// and values that may also occur in other files.
			message := "HCL diff withheld: sensitive configuration detected. "
			if applying {
				message += "Review changed files locally after writing."
			} else {
				message += "No files written. To write the proposed configuration, re-run with --write and review changed files locally before running Terraform."
			}
			if _, err := fmt.Fprintln(writer, message); err != nil {
				return err
			}
			for _, action := range result.Analysis.Actions {
				if _, err := fmt.Fprintf(writer, "  [%s] %s -> %s (hcl=%s)\n",
					action.RuleID, action.From, action.To, action.HCL); err != nil {
					return err
				}
			}
		} else if err := WriteDiff(writer, result.Changes); err != nil {
			return err
		}
	}
	if applying {
		_, err := fmt.Fprintln(writer,
			"\nWrite requested: the validated HCL plan summarized above will be applied after "+
				"private recovery backups are saved. Terraform state and Fastly will not be changed.")
		return err
	}
	_, err := fmt.Fprintln(writer,
		"\nPreview only: no files or Terraform state were changed. "+
			"Review provider version, state migration support, and terraform plan before applying.")
	return err
}
