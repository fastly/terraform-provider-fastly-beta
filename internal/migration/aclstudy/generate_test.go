package aclstudy

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/require"
)

const fixture = `resource "fastly_compute_acl" "example" {
  name = "fixture"
}
resource "fastly_compute_acl_entries" "members" {
  compute_acl_id = fastly_compute_acl.example.id
  manage_entries = true
  entries = {"2001:db8::/32" = "ALLOW", "192.0.2.0/24" = "BLOCK"}
}
`

func TestGenerate(t *testing.T) {
	out, err := Generate([]byte(fixture), "abc123")
	require.NoError(t, err)
	_, diags := hclsyntax.ParseConfig(out, "target.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags)
	require.Contains(t, string(out), "abc123/entries?prefixes=192.0.2.0/24,2001:db8::/32")
	require.Contains(t, string(out), "fastly_acl.example.id")
	require.NotContains(t, string(out), "manage_entries")
	require.NotContains(t, string(out), "fastly_compute_acl")
}

func TestGenerateRejectsUnmanagedEntries(t *testing.T) {
	for _, flag := range []string{"", "manage_entries = false", "manage_entries = var.enabled", "manage_entries = null"} {
		out, err := Generate([]byte(strings.ReplaceAll(fixture, "manage_entries = true", flag)), "abc123")
		require.ErrorContains(t, err, "fastly_compute_acl_entries.members requires explicit manage_entries = true")
		require.Empty(t, out)
	}
}

func TestGenerateRejectsAmbiguity(t *testing.T) {
	for _, tc := range [][2]string{
		{"manage_entries = true", "manage_entries = var.enabled"},
		{"manage_entries = true", "count = 2"},
		{"manage_entries = true", "lifecycle { prevent_destroy = true }"},
		{"fastly_compute_acl.example.id", "fastly_compute_acl.other.id"},
		{"192.0.2.0/24", "192.0.2.2/24"},
		{"\"BLOCK\"", "null"},
		{"\"ALLOW\"", "var.action"},
		{"\"BLOCK\"", "\"DENY\""},
		{"\"fixture\"", "local.name"},
	} {
		out, err := Generate([]byte(strings.ReplaceAll(fixture, tc[0], tc[1])), "abc123")
		require.Error(t, err, tc)
		require.Empty(t, out)
	}
	_, err := Generate([]byte(fixture), "abc123/entries")
	require.Error(t, err)
}
