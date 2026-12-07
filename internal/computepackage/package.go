package computepackage

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/packagehash"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	fastly "github.com/fastly/go-fastly/v19/fastly"
)

type Model struct {
	Content        types.String `tfsdk:"content"`
	Filename       types.String `tfsdk:"filename"`
	SourceCodeHash types.String `tfsdk:"source_code_hash"`
}

func CommonAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"content": schema.StringAttribute{
			Optional:    true,
			Description: "The contents of the Compute deployment package as a base64-encoded string. Conflicts with `filename`.",
			Validators: []validator.String{
				stringvalidator.ConflictsWith(
					path.MatchRelative().AtParent().AtName("filename"),
				),
			},
		},
		"filename": schema.StringAttribute{
			Optional:    true,
			Description: "The path to the Compute deployment package on the local filesystem. Conflicts with `content`.",
			Validators: []validator.String{
				stringvalidator.ConflictsWith(
					path.MatchRelative().AtParent().AtName("content"),
				),
			},
		},
		"source_code_hash": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Hash of the files within the Compute package (SHA512, in sorted filename order), used to detect local package changes. The usual way to set this is using the `fastly_package_hash` data source.",
		},
	}
}

func NestedBlockSchema() schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: "Compute package attached to this service version. At most one package block is supported.",
		NestedObject: schema.NestedBlockObject{
			Attributes: CommonAttributes(),
		},
	}
}

// Equal reports whether two compute package model slices represent the same package configuration.
// At most one package block is supported, so only the first element is compared when present.
//
// For two packages with local sources, content and filename are compared, and source_code_hash only
// when explicitly set (not null/unknown) in BOTH, so an API-populated hash is ignored.
//
// An imported package has no local source, only the hash the API reports. Its counterpart is verified
// against that hash: a configured source_code_hash is compared directly, otherwise the configured
// archive is hashed locally. A package that can't be verified is treated as different.
func Equal(a, b []Model) bool {
	if len(a) != len(b) {
		return false
	}

	if len(a) == 0 {
		return true
	}

	aModel := a[0]
	bModel := b[0]

	// An imported package has only source_code_hash: the API never returns the local filename or content.
	// Comparing filename/content against it would re-upload an identical package and create a new version,
	// so the configured package is verified against the imported hash instead.
	switch {
	case importedWithHash(aModel):
		return matchesImported(bModel, aModel)
	case importedWithHash(bModel):
		return matchesImported(aModel, bModel)
	}

	if !stringValuesEqual(aModel.Content, bModel.Content) ||
		!stringValuesEqual(aModel.Filename, bModel.Filename) {
		return false
	}

	return hashesEqualIfBothSet(aModel, bModel)
}

// MergeUnchanged returns the state package to persist when Equal reported no change. An imported state
// has no local source, so it takes the planned filename/content to match the config.
func MergeUnchanged(state, plan []Model) []Model {
	if len(state) == 0 || len(plan) == 0 || hasLocalSource(state[0]) {
		return state
	}
	merged := state[0]
	merged.Content = plan[0].Content
	merged.Filename = plan[0].Filename
	return []Model{merged}
}

// matchesImported reports whether the configured package is the one the imported state's hash
// describes. An explicitly configured hash is trusted; otherwise the local archive is hashed. A
// package that can't be verified (no hash, no readable source) is treated as different.
func matchesImported(configured, imported Model) bool {
	if known(configured.SourceCodeHash) {
		return configured.SourceCodeHash.ValueString() == imported.SourceCodeHash.ValueString()
	}
	local, err := localHash(configured)
	if err != nil {
		return false
	}
	return local == imported.SourceCodeHash.ValueString()
}

func localHash(m Model) (string, error) {
	switch {
	case known(m.Content) && m.Content.ValueString() != "":
		return packagehash.HashContent(m.Content.ValueString())
	case known(m.Filename) && m.Filename.ValueString() != "":
		return packagehash.HashFile(m.Filename.ValueString())
	default:
		return "", fmt.Errorf("package has no local source")
	}
}

func known(s types.String) bool {
	return !s.IsNull() && !s.IsUnknown()
}

func importedWithHash(m Model) bool {
	return !hasLocalSource(m) && !m.SourceCodeHash.IsNull() && !m.SourceCodeHash.IsUnknown()
}

func hasLocalSource(m Model) bool {
	return (!m.Content.IsNull() && !m.Content.IsUnknown() && m.Content.ValueString() != "") ||
		(!m.Filename.IsNull() && !m.Filename.IsUnknown() && m.Filename.ValueString() != "")
}

// hashesEqualIfBothSet compares source_code_hash only when explicitly set in both packages,
// so an API-populated hash does not trigger changes.
func hashesEqualIfBothSet(a, b Model) bool {
	aHashSet := !a.SourceCodeHash.IsNull() && !a.SourceCodeHash.IsUnknown()
	bHashSet := !b.SourceCodeHash.IsNull() && !b.SourceCodeHash.IsUnknown()

	if aHashSet && bHashSet {
		return stringValuesEqual(a.SourceCodeHash, b.SourceCodeHash)
	}

	return true
}

func stringValuesEqual(a, b types.String) bool {
	if a.IsNull() && b.IsNull() {
		return true
	}
	if a.IsUnknown() && b.IsUnknown() {
		return true
	}
	if a.IsNull() != b.IsNull() || a.IsUnknown() != b.IsUnknown() {
		return false
	}
	if a.IsNull() || a.IsUnknown() {
		return true
	}
	return a.ValueString() == b.ValueString()
}

func ValidateInput(packages []Model) error {
	if len(packages) == 0 {
		return nil
	}

	if len(packages) > 1 {
		return fmt.Errorf("only one package block is supported")
	}

	pkg := packages[0]

	contentSet := !pkg.Content.IsNull() && !pkg.Content.IsUnknown() && pkg.Content.ValueString() != ""
	filenameSet := !pkg.Filename.IsNull() && !pkg.Filename.IsUnknown() && pkg.Filename.ValueString() != ""

	switch {
	case contentSet && filenameSet:
		return fmt.Errorf("package content and filename cannot both be set")
	case !contentSet && !filenameSet:
		return fmt.Errorf("package requires exactly one of content or filename")
	default:
		return nil
	}
}

func Update(ctx context.Context, client *fastly.Client, serviceID string, version int, packages []Model) error {
	if len(packages) == 0 {
		return nil
	}

	if err := ValidateInput(packages); err != nil {
		return err
	}

	pkg := packages[0]
	input := &fastly.UpdatePackageInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
	}

	if !pkg.Content.IsNull() && !pkg.Content.IsUnknown() && pkg.Content.ValueString() != "" {
		decoded, err := base64.StdEncoding.DecodeString(pkg.Content.ValueString())
		if err != nil {
			return fmt.Errorf("error decoding base64 package content for service %s version %d: %w", serviceID, version, err)
		}
		input.PackageContent = decoded
	}

	if !pkg.Filename.IsNull() && !pkg.Filename.IsUnknown() && pkg.Filename.ValueString() != "" {
		input.PackagePath = new(pkg.Filename.ValueString())
	}

	_, err := client.UpdatePackage(ctx, input)
	if err != nil {
		return fmt.Errorf("error updating Compute package for service %s version %d: %w", serviceID, version, err)
	}

	return nil
}

// forceRefresh lets a just-imported service (current empty) still pick up source_code_hash.
func ReadForVersion(ctx context.Context, client *fastly.Client, serviceID string, version int, current []Model, forceRefresh bool) ([]Model, error) {
	if len(current) == 0 && !forceRefresh {
		return current, nil
	}

	pkg, err := client.GetPackage(ctx, &fastly.GetPackageInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
	})
	if err != nil {
		if errors.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	var result Model
	if len(current) > 0 {
		result = current[0]
	}
	if pkg != nil && pkg.Metadata != nil && pkg.Metadata.FilesHash != nil && *pkg.Metadata.FilesHash != "" {
		result.SourceCodeHash = types.StringValue(*pkg.Metadata.FilesHash)
	} else if result.SourceCodeHash.IsUnknown() {
		result.SourceCodeHash = types.StringNull()
	}

	return []Model{result}, nil
}
