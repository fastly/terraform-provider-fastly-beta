package cli

import (
	"context"
	"os"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/aclstudy"
)

func newACLStudyCommand(config Config) *urfavecli.Command {
	return &urfavecli.Command{
		Name:   "experimental-acl-import",
		Usage:  "Render scoped imports for the isolated Compute ACL test fixture",
		Writer: config.Writer,
		Flags: []urfavecli.Flag{
			&urfavecli.BoolFlag{Name: "accept-explicit-ownership", Usage: "Manage declared prefixes, leaving all other prefixes unmanaged"},
		},
		Action: func(_ context.Context, command *urfavecli.Command) error {
			args := command.Args().Slice()
			if !command.Bool("accept-explicit-ownership") || len(args) != 2 {
				return exitError{message: "expected --accept-explicit-ownership FIXTURE.tf ACL_ID", code: exitCodeUsage}
			}
			// #nosec G304 -- The CLI reads the fixture explicitly selected by its caller.
			source, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			target, err := aclstudy.Generate(source, args[1])
			if err != nil {
				return err
			}
			_, err = command.Writer.Write(target)
			return err
		},
	}
}
