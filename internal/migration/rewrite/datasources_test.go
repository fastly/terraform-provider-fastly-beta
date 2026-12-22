package rewrite

import (
	"strings"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

func TestRenameDataSourcesRenamesFieldsOnlyOfIdentityProjections(t *testing.T) {
	t.Parallel()
	const signals = "data.fastly_ngwaf_workspace_signals.all.signals"
	source := `data "fastly_ngwaf_workspace_signals" "all" {}

locals {
  identity    = [for s in ` + signals + ` : s][0].tag_name
  parenthesed = [for s in ` + signals + ` : (s)][0].tag_name
  constructed = [for s in ` + signals + ` : { tag_name = s.name }][0].tag_name
  projected   = [for s in ` + signals + ` : s.name][0]
}
`
	edit := RenameDataSources{
		File:     "main.tf",
		Mappings: compatibility.Default().DataSourceRewrites(),
	}
	got, err := edit.apply([]byte(source), "main.tf")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		": s][0].reference_id",
		": (s)][0].reference_id",
		"{ tag_name = s.name }][0].tag_name",
		": s.name][0]",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
