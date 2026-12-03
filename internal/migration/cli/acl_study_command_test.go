package cli

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestACLStudyRequiresOwnershipDecision(t *testing.T) {
	var output bytes.Buffer
	command := NewCommand(Config{Writer: &output, ErrWriter: io.Discard})
	err := command.Run(context.Background(), []string{commandName, "experimental-acl-import", "fixture.tf", "abc"})
	require.ErrorContains(t, err, "--accept-explicit-ownership")
	require.Empty(t, output.String())
}
