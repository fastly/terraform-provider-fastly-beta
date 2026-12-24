package analyze

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

var terraformMetaAttributes = map[string]struct{}{
	"count":      {},
	"depends_on": {},
	"for_each":   {},
	"provider":   {},
}

var terraformMetaBlocks = map[string]struct{}{
	"connection":  {},
	"lifecycle":   {},
	"provisioner": {},
}

// Analyzer performs read-only static analysis of Terraform configuration.
type Analyzer struct {
	registry *compatibility.Registry
}

// New constructs an Analyzer backed by the provided compatibility registry.
func New(registry *compatibility.Registry) *Analyzer {
	return &Analyzer{registry: registry}
}

type parsedFile struct {
	moduleDir string
	body      *hclsyntax.Body
}

type analysisState struct {
	moduleCalls      map[string]map[string]string
	collectionOwners map[string]string
	root             string
	result           Result
	files            []parsedFile
	forEach          map[string]map[string]bool
	addressMap       map[string]map[string]string
	referenceTargets map[string]map[string]rewrite.ReferenceTarget
}

// Analyze inspects a Terraform working directory without modifying configuration or state.
func (a *Analyzer) Analyze(ctx context.Context, workingDir string) (Result, error) {
	if a == nil || a.registry == nil {
		return Result{}, errors.New("analyze: compatibility registry is required")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	root, err := filepath.Abs(workingDir)
	if err != nil {
		return Result{}, fmt.Errorf("resolve working directory: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Result{}, fmt.Errorf("resolve working directory symlinks: %w", err)
	}

	info, err := os.Stat(root)
	if err != nil {
		return Result{}, fmt.Errorf("stat working directory %q: %w", workingDir, err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("working directory %q is not a directory", workingDir)
	}

	state := &analysisState{
		root: root, moduleCalls: make(map[string]map[string]string),
		result:           Result{Root: root},
		addressMap:       make(map[string]map[string]string),
		referenceTargets: make(map[string]map[string]rewrite.ReferenceTarget),
	}

	state.result.SourceDigests = make(map[string][sha256.Size]byte)
	if err := a.discover(ctx, state); err != nil {
		return Result{}, err
	}

	for _, file := range state.files {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		a.analyzeFile(state, file)
	}
	checkCollectionForgets(state)
	checkSnippetOwnership(state)
	a.findReferences(state)
	a.checkSourceProviderVersion(state)

	state.result.sort()
	return state.result, nil
}

func (a *Analyzer) discover(ctx context.Context, state *analysisState) error {
	queue := []string{state.root}
	seen := make(map[string]struct{})

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}

		moduleDir := filepath.Clean(queue[0])
		queue = queue[1:]
		if _, ok := seen[moduleDir]; ok {
			continue
		}
		seen[moduleDir] = struct{}{}

		info, err := os.Stat(moduleDir)
		if err != nil {
			return fmt.Errorf("stat local module %q: %w", relativePath(state.root, moduleDir), err)
		}
		if !info.IsDir() {
			return fmt.Errorf("local module %q is not a directory", relativePath(state.root, moduleDir))
		}

		state.result.Modules = append(state.result.Modules, relativeModulePath(state.root, moduleDir))

		entries, err := os.ReadDir(moduleDir)
		if err != nil {
			return fmt.Errorf("read local module %q: %w", relativePath(state.root, moduleDir), err)
		}

		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			path := filepath.Join(moduleDir, name)

			if strings.HasSuffix(name, ".tf.json") {
				state.result.Files = append(state.result.Files, relativePath(state.root, path))
				state.result.Findings = append(state.result.Findings, Finding{
					Severity: SeverityError,
					Range:    fileStartRange(path),
					Message:  "Terraform JSON configuration is not supported by the migration rewriter.",
					Remediation: "Convert this file to native Terraform .tf syntax before running " +
						"fastly-tf-migrate.",
				})
				continue
			}
			if !strings.HasSuffix(name, ".tf") {
				continue
			}
			if name == "override.tf" || strings.HasSuffix(name, "_override.tf") {
				state.result.Findings = append(state.result.Findings, Finding{
					Severity: SeverityError, Range: fileStartRange(path),
					Message:     "Terraform override files cannot be resolved safely by the migration analyzer.",
					Remediation: "Consolidate override files into ordinary Terraform configuration before migration.",
				})
			}

			source, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read Terraform file %q: %w", relativePath(state.root, path), err)
			}
			state.result.SourceDigests[relativePath(state.root, path)] = sha256.Sum256(source)
			file, diags := hclsyntax.ParseConfig(source, path, hcl.Pos{Line: 1, Column: 1})
			state.result.Files = append(state.result.Files, relativePath(state.root, path))
			appendHCLDiagnostics(&state.result, path, diags)
			if file == nil {
				continue
			}

			body, ok := file.Body.(*hclsyntax.Body)
			if !ok {
				return fmt.Errorf("parse Terraform file %q: unexpected HCL body type %T",
					relativePath(state.root, path), file.Body)
			}
			state.files = append(state.files, parsedFile{
				moduleDir: moduleDir,
				body:      body,
			})
			for _, child := range localModuleSources(body) {
				if child.ambiguous {
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityError,
						Range:    child.sourceRange,
						Message:  "Local module source cannot be determined statically.",
						Remediation: "Use a literal local module source before running fastly-tf-migrate " +
							"so the complete configuration can be analyzed.",
					})
					continue
				}
				if child.source == "" {
					continue
				}
				if !isLocalModuleSource(child.source) {
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityWarning,
						Code:     FindingCodeRemoteModuleSource,
						Range:    child.sourceRange,
						Message:  "Remote module source is outside the selected local module tree.",
						Remediation: "If this module manages legacy Fastly resources, analyze and migrate " +
							"that module's source separately.",
					})
					continue
				}
				childPath := filepath.Clean(filepath.Join(moduleDir, child.source))
				rel, relErr := filepath.Rel(state.root, childPath)
				if relErr != nil || !filepath.IsLocal(rel) {
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityError, Range: child.sourceRange,
						Message:     "Local module source is outside the selected Terraform root.",
						Remediation: "Select a root that contains all local module sources before migrating.",
					})
					continue
				}
				resolved, resolveErr := filepath.EvalSymlinks(childPath)
				if resolveErr != nil {
					return fmt.Errorf("resolve local module %q: %w", rel, resolveErr)
				}
				if resolved != childPath {
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityError, Range: child.sourceRange,
						Message:     "Symlinked local module source cannot be migrated safely.",
						Remediation: "Use a canonical module path inside the selected root.",
					})
					continue
				}
				if state.moduleCalls[moduleDir] == nil {
					state.moduleCalls[moduleDir] = make(map[string]string)
				}
				state.moduleCalls[moduleDir][child.name] = childPath
				queue = append(queue, childPath)
			}
		}
	}

	return nil
}

type moduleSource struct {
	name        string
	source      string
	sourceRange hcl.Range
	ambiguous   bool
}

func localModuleSources(body *hclsyntax.Body) []moduleSource {
	var result []moduleSource
	for _, block := range body.Blocks {
		if block.Type != "module" || len(block.Labels) != 1 {
			continue
		}
		attr, ok := block.Body.Attributes["source"]
		if !ok {
			continue
		}
		value, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String {
			result = append(result, moduleSource{
				sourceRange: attr.SrcRange,
				ambiguous:   true,
			})
			continue
		}
		result = append(result, moduleSource{
			name: block.Labels[0], source: value.AsString(),
			sourceRange: attr.SrcRange,
		})
	}
	return result
}

func isLocalModuleSource(source string) bool {
	return source == "." ||
		source == ".." ||
		strings.HasPrefix(source, "./") ||
		strings.HasPrefix(source, "../")
}

func (a *Analyzer) analyzeFile(state *analysisState, parsed parsedFile) {
	body := parsed.body
	a.analyzeProviderRequirements(state, body)

	for _, block := range body.Blocks {
		if block.Type == "removed" {
			inspectCollectionRemoval(state, parsed, block)
		}
		if len(block.Labels) != 2 {
			continue
		}
		start := len(state.result.Findings)
		switch block.Type {
		case "resource":
			a.analyzeResource(state, parsed.moduleDir, block)
		case "data":
			a.analyzeDataSource(state, parsed.moduleDir, block)
		}
		for i := start; i < len(state.result.Findings); i++ {
			if state.result.Findings[i].Severity == SeverityError {
				address := strings.Join(block.Labels, ".")
				if block.Type == "data" {
					address = "data." + address
				}
				state.result.Findings[i].Address = address
			}
		}
	}
	forEach := state.forEachDataSources(parsed.moduleDir)
	a.analyzeDataSourceReferences(state, body, forEach, state.dataSourceLocalAliases(parsed.moduleDir, forEach))
}

// dataSourceLocalAliases returns the locals of a module, across all of its
// files, that are exactly one data source attribute.
func (s *analysisState) dataSourceLocalAliases(moduleDir string, forEach map[string]bool) map[string]rewrite.DataSourceReference {
	aliases := make(map[string]rewrite.DataSourceReference)
	for _, file := range s.files {
		if file.moduleDir == moduleDir {
			maps.Copy(aliases, rewrite.DataSourceLocalAliases(file.body, forEach))
		}
	}
	return aliases
}

// forEachDataSources returns the data blocks that use for_each in a module,
// across all of its files.
func (s *analysisState) forEachDataSources(moduleDir string) map[string]bool {
	if cached, ok := s.forEach[moduleDir]; ok {
		return cached
	}
	names := make(map[string]bool)
	for _, file := range s.files {
		if file.moduleDir == moduleDir {
			for _, name := range rewrite.DataSourceForEach(file.body) {
				names[name] = true
			}
		}
	}
	if s.forEach == nil {
		s.forEach = make(map[string]map[string]bool)
	}
	s.forEach[moduleDir] = names
	return names
}

// dataSourceMetaArguments are accepted on any data block. A renamed data
// source has no other arguments, so any other attribute cannot be carried over.
var dataSourceMetaArguments = map[string]struct{}{
	"count": {}, "for_each": {}, "provider": {}, "depends_on": {},
}

// analyzeOrderDependentUses blocks any use of an order-changing list that is
// not on the short list of order-independent forms. A use that an earlier
// finding in the same file already covers is not reported twice.
func (a *Analyzer) analyzeOrderDependentUses(state *analysisState, body *hclsyntax.Body, forEach map[string]bool, aliases map[string]rewrite.DataSourceReference, first int) {
	lists := make(map[string]string, len(orderChangingLists))
	for typ, list := range orderChangingLists {
		lists[typ] = list.attribute
	}
	for _, use := range rewrite.OrderDependentUses(body, forEach, aliases, lists) {
		covered := false
		for _, existing := range state.result.Findings[first:] {
			if existing.Range.Filename == use.Range.Filename && existing.Range.Start.Byte <= use.Range.Start.Byte && use.Range.Start.Byte < existing.Range.End.Byte {
				covered = true
			}
		}
		if covered {
			continue
		}
		address := fmt.Sprintf("data.%s.%s", use.Type, use.Name)
		state.result.Findings = append(state.result.Findings, orderChangingLists[use.Type].useFinding(address, use))
	}
}

func (o orderChangingList) useFinding(address string, ref rewrite.DataSourceReference) Finding {
	return Finding{
		Address:  address,
		Severity: SeverityError,
		Code:     FindingCodeUnsupportedDataSourceReference,
		Range:    ref.Range,
		Message: fmt.Sprintf("%s.%s is used by %s, which depends on the order of the list, but %s.",
			address, ref.Attribute, ref.OrderUse, o.change),
		Remediation: fmt.Sprintf("Select the intended elements by %s instead, for example one([for %s in %s.%s : %s]). "+
			"These uses do not depend on order and are accepted: length, toset, contains, one, a splat, "+
			"and a for expression that does not use its key variable. Then run the migration again.",
			o.selectedBy, o.keyVariable, address, o.attribute, o.lookup),
	}
}

func removedFieldRead(ref rewrite.DataSourceReference, removed []string) (string, bool) {
	for _, field := range ref.NestedReads {
		if slices.Contains(removed, field.Name) {
			return field.Name, true
		}
	}
	return "", false
}

// orderChangingLists are result lists whose order differs in the target
// provider, so selecting an element by position can pick a different one.
type orderChangingList struct {
	attribute   string
	change      string
	selectedBy  string
	lookup      string
	keyVariable string
}

var orderChangingLists = map[string]orderChangingList{
	"fastly_datacenters": {
		attribute: "pops", change: "pops is a set in the target provider and a set has no stable order",
		selectedBy: "a meaningful key", lookup: "pop if pop.code == \"SJC\"", keyVariable: "pop",
	},
	"fastly_ngwaf_account_signals": {
		attribute: "signals", change: "the target provider returns signals sorted by ID, not in API order",
		selectedBy: "ID", lookup: "signal if signal.id == \"<signal id>\"", keyVariable: "signal",
	},
	"fastly_ngwaf_account_rules": {
		attribute: "rules", change: "the target provider returns rules sorted by ID, not in API order",
		selectedBy: "ID", lookup: "rule if rule.id == \"<rule id>\"", keyVariable: "rule",
	},
	"fastly_ngwaf_account_lists": {
		attribute: "lists", change: "the target provider returns lists sorted by ID, not in API order",
		selectedBy: "ID", lookup: "list if list.id == \"<list id>\"", keyVariable: "list",
	},
	"fastly_ngwaf_workspace_signals": {
		attribute: "signals", change: "the target provider returns signals sorted by ID, not in API order",
		selectedBy: "ID", lookup: "signal if signal.id == \"<signal id>\"", keyVariable: "signal",
	},
}

func (o orderChangingList) finding(address string, ref rewrite.DataSourceReference) Finding {
	message := fmt.Sprintf("%s.%s is read by position, but %s.", address, ref.Attribute, o.change)
	if ref.KeyVariableRead {
		message = fmt.Sprintf("A for expression over %s.%s uses its key variable, which is the list position today, "+
			"but %s.", address, ref.Attribute, o.change)
	}
	return Finding{
		Address:  address,
		Severity: SeverityError,
		Code:     FindingCodeUnsupportedDataSourceReference,
		Range:    ref.Range,
		Message:  message,
		Remediation: fmt.Sprintf("Select the intended element by %s instead, for example one([for %s in %s.%s : %s]), "+
			"without using the loop key. Then run the migration again.", o.selectedBy, o.keyVariable, address, o.attribute, o.lookup),
	}
}

func (a *Analyzer) analyzeDataSourceReferences(state *analysisState, body *hclsyntax.Body, forEach map[string]bool, aliases map[string]rewrite.DataSourceReference) {
	refs := append(rewrite.DataSourceReferences(body, forEach, aliases), rewrite.DataSourceCallReads(body, forEach, aliases)...)
	first := len(state.result.Findings)
	defer func() { a.analyzeOrderDependentUses(state, body, forEach, aliases, first) }()
	for _, ref := range refs {
		address := fmt.Sprintf("data.%s.%s", ref.Type, ref.Name)
		if order, ok := orderChangingLists[ref.Type]; ok && (ref.KeyVariableRead || ref.PositionalIndex) {
			state.result.Findings = append(state.result.Findings, order.finding(address, ref))
			continue
		}
		mapping, ok := a.registry.DataSourceMapping(ref.Type)
		if ok && ref.Alias && ref.Attribute != "" {
			ok = len(mapping.RemovedFields[ref.Attribute]) != 0
		}
		if ok && ref.Attribute != "" {
			if removed := mapping.RemovedFields[ref.Attribute]; len(removed) != 0 {
				if field, read := removedFieldRead(ref, removed); read {
					state.result.Findings = append(state.result.Findings, Finding{
						Address:  address,
						Severity: SeverityError,
						Code:     FindingCodeUnsupportedDataSourceReference,
						Range:    ref.Range,
						Message: fmt.Sprintf("%s.%s reads %s of each element, which the target data source %q no longer returns.",
							address, ref.Attribute, field, mapping.To),
						Remediation: "Remove this read or take the value from another source, then run the migration again.",
					})
					continue
				}
			}
		}
		if !ok || ref.Attribute == "" || mapping.Attributes == nil || ref.Iterated {
			continue
		}
		if ref.Attribute == "id" && mapping.To != ref.Type && !ref.Call {
			state.result.Findings = append(state.result.Findings, Finding{
				Address:  address,
				Severity: SeverityError,
				Code:     FindingCodeUnsupportedDataSourceReference,
				Range:    ref.Range,
				Message: fmt.Sprintf("%s.id is a lookup ID that differs between the original provider and the target data source %q, "+
					"so anything that depends on it, such as triggers_replace, changes on the next apply.", address, mapping.To),
				Remediation: "Depend on a value from the result instead, for example an individual element's id, or remove " +
					"this reference. Then run the migration again.",
			})
			continue
		}
		if _, verified := mapping.Attributes[ref.Attribute]; verified || ref.Attribute == "id" {
			continue
		}
		state.result.Findings = append(state.result.Findings, Finding{
			Address:  address,
			Severity: SeverityError,
			Code:     FindingCodeUnsupportedDataSourceReference,
			Range:    ref.Range,
			Message: fmt.Sprintf("%s.%s is not verified on the target data source %q, so the rename cannot be applied safely.",
				address, ref.Attribute, mapping.To),
			Remediation: "Review the target data source schema, update this reference by hand, then run the migration again.",
		})
	}
}

// unsupportedLegacyDataSources are deprecated SDKv2 data sources that the target
// provider does not register. Their schemas differ from the replacement, so a
// rename could leave dependent references pointing at attributes that do not
// exist. They block migration until they are rewritten by hand.
var unsupportedLegacyDataSources = map[string]string{
	"fastly_domains_v1": "fastly_domains",
}

// declaresDataSource reports whether any file of the module declares the data source.
func (s *analysisState) declaresDataSource(moduleDir, typ, name string) bool {
	for _, file := range s.files {
		if file.moduleDir != moduleDir {
			continue
		}
		for _, block := range file.body.Blocks {
			if block.Type == "data" && len(block.Labels) == 2 && block.Labels[0] == typ && block.Labels[1] == name {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) analyzeDataSource(state *analysisState, moduleDir string, block *hclsyntax.Block) {
	dataType := block.Labels[0]
	if mapping, ok := a.registry.DataSourceMapping(dataType); ok && mapping.To != dataType &&
		state.declaresDataSource(moduleDir, mapping.To, block.Labels[1]) {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityError,
			Range:    block.TypeRange,
			Message: fmt.Sprintf("Renaming data.%s.%s would duplicate data.%s.%s, which this module already declares.",
				dataType, block.Labels[1], mapping.To, block.Labels[1]),
			Remediation: fmt.Sprintf("Remove one of the two declarations, or give one a different name and update its references, "+
				"then run the migration again. Both would be %q once migrated.", mapping.To+"."+block.Labels[1]),
		})
		return
	}
	// The target virtual keys data source has no model filter, and dropping
	// the filter would silently return more keys.
	if dataType == "fastly_ai_runtime_control_virtual_keys" {
		if attr := block.Body.Attributes["model"]; attr != nil {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError,
				Range:    attr.SrcRange,
				Message:  fmt.Sprintf("data.%s.%s filters by model, which the target data source doesn't support.", dataType, block.Labels[1]),
				Remediation: "Remove model, then filter the returned virtual_keys in Terraform if you still need to. " +
					"Then run the migration again.",
			})
		}
		return
	}
	if mapping, ok := a.registry.DataSourceMapping(dataType); ok {
		for name, attr := range block.Body.Attributes {
			if _, meta := dataSourceMetaArguments[name]; meta {
				continue
			}
			rejected := slices.Contains(mapping.RejectedArguments, name) ||
				(mapping.To != dataType && !slices.Contains(mapping.Arguments, name))
			if rejected {
				state.result.Findings = append(state.result.Findings, Finding{
					Severity: SeverityError,
					Range:    attr.SrcRange,
					Message: fmt.Sprintf("data.%s.%s sets %s, which the target data source %q does not accept.",
						dataType, block.Labels[1], name, mapping.To),
					Remediation: "Remove the argument, then run the migration again.",
				})
			}
		}
		return
	}
	replacement, ok := unsupportedLegacyDataSources[dataType]
	if !ok {
		return
	}
	state.result.Findings = append(state.result.Findings, Finding{
		Severity: SeverityError,
		Code:     FindingCodeUnsupportedDataSource,
		Range:    block.TypeRange,
		Message:  fmt.Sprintf("Data source %q is not supported by the target provider and cannot be migrated automatically.", dataType),
		Remediation: fmt.Sprintf("Replace data.%s.%s with the %q data source and update every reference to it, "+
			"after checking the target schema, because the attributes and computed id differ. "+
			"Then run the migration again.", dataType, block.Labels[1], replacement),
	})
}

func (a *Analyzer) analyzeProviderRequirements(state *analysisState, body *hclsyntax.Body) {
	for _, terraformBlock := range body.Blocks {
		if terraformBlock.Type != "terraform" {
			continue
		}
		for _, requiredBlock := range terraformBlock.Body.Blocks {
			if requiredBlock.Type != "required_providers" {
				continue
			}
			for localName, attr := range requiredBlock.Body.Attributes {
				requirement, relevant, ambiguous := providerRequirement(localName, attr)
				if ambiguous {
					if relevant || strings.Contains(localName, "fastly") {
						state.result.Findings = append(state.result.Findings, Finding{
							Severity: SeverityError,
							Range:    attr.SrcRange,
							Message: fmt.Sprintf(
								"Fastly provider requirement %q cannot be determined statically.",
								localName,
							),
							Remediation: "Use a literal required_providers entry so the migration target " +
								"can be verified.",
						})
					}
					continue
				}
				if relevant {
					state.result.ProviderRequirements = append(state.result.ProviderRequirements, requirement)
				}
			}
		}
	}
}

func providerRequirement(localName string, attr *hclsyntax.Attribute) (ProviderRequirement, bool, bool) {
	requirement := ProviderRequirement{
		LocalName: localName,
		Range:     attr.SrcRange,
	}

	if object, ok := attr.Expr.(*hclsyntax.ObjectConsExpr); ok {
		source, sourcePresent, sourceKnown := objectAttributeString(object, "source")
		if sourcePresent && !sourceKnown {
			if localName == "fastly" || localName == "fastly-beta" {
				return ProviderRequirement{}, true, true
			}
			return ProviderRequirement{}, false, false
		}
		if !sourcePresent {
			if localName != "fastly" && localName != "fastly-beta" {
				return ProviderRequirement{}, false, false
			}
			source = "<implicit>"
		}
		if !isFastlyProviderSource(source) && localName != "fastly" && localName != "fastly-beta" {
			return ProviderRequirement{}, false, false
		}

		requirement.Source = source
		version, versionPresent, versionKnown := objectAttributeString(object, "version")
		if versionPresent && !versionKnown {
			return requirement, true, true
		}

		requirement.Version = version
		return requirement, true, false
	}

	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() {
		relevant := strings.Contains(localName, "fastly")
		return ProviderRequirement{}, relevant, relevant
	}
	if value.Type() != cty.String {
		relevant := strings.Contains(localName, "fastly")
		return ProviderRequirement{}, relevant, relevant
	}
	if localName != "fastly" && localName != "fastly-beta" {
		return ProviderRequirement{}, false, false
	}

	requirement.Source = "<implicit>"
	requirement.Version = value.AsString()
	return requirement, true, false
}

func objectAttributeString(
	object *hclsyntax.ObjectConsExpr,
	name string,
) (value string, present bool, known bool) {
	for _, item := range object.Items {
		key, keyDiags := item.KeyExpr.Value(nil)
		if keyDiags.HasErrors() || !key.IsKnown() || key.IsNull() || key.Type() != cty.String {
			continue
		}
		if key.AsString() != name {
			continue
		}

		rawValue, valueDiags := item.ValueExpr.Value(nil)
		if valueDiags.HasErrors() || !rawValue.IsKnown() || rawValue.IsNull() || rawValue.Type() != cty.String {
			return "", true, false
		}
		return rawValue.AsString(), true, true
	}
	return "", false, true
}

func isFastlyProviderSource(source string) bool {
	switch source {
	case "fastly/fastly",
		"fastly/fastly-beta",
		"registry.terraform.io/fastly/fastly",
		"registry.terraform.io/fastly/fastly-beta":
		return true
	default:
		return false
	}
}

func (a *Analyzer) analyzeResource(
	state *analysisState,
	moduleDir string,
	block *hclsyntax.Block,
) {
	resourceType, resourceName := block.Labels[0], block.Labels[1]
	resourceRules := filterKind(a.registry.RulesForLegacy(resourceType), compatibility.ConstructResource)
	if len(resourceRules) == 0 {
		// Target-model resources require no migration, and non-Fastly
		// resources are outside this CLI's scope. Unknown Fastly resources
		// must not be silently classified as READY.
		if strings.HasPrefix(resourceType, "fastly_") && !a.isKnownTargetResource(resourceType) {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError,
				Range:    block.TypeRange,
				Message:  fmt.Sprintf("No compatibility rule exists for Fastly resource type %q.", resourceType),
				Remediation: "Verify that this resource is supported by the target provider, or add a " +
					"reviewed compatibility rule before automatic migration.",
			})
		}
		return
	}

	rule, ok := a.selectResourceRule(state, block, resourceRules)
	if !ok {
		return
	}

	// An already-migrated dictionary collection retains its type and has no
	// ownership flag. Only a verified legacy service binding can mean forget.
	if resourceType == dictionaryItems && block.Body.Attributes["manage_items"] == nil {
		if directServiceName(block, "fastly_service_cdn_auto") != "" || directServiceName(block, "fastly_service_cdn") != "" {
			return
		}
	}
	family, collection := collectionFamilies[resourceType]
	if collection {
		address := resourceType + "." + resourceName
		forget, problem := classifyCollection(state, moduleDir, block, family)
		if problem != "" {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError, RuleID: rule.ID, Range: block.TypeRange, Message: address + ": " + problem,
			})
			return
		}
		if forget != nil {
			state.result.CollectionForgets = append(state.result.CollectionForgets, *forget)
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityWarning, RuleID: rule.ID, Range: block.TypeRange,
				Message: address + ": Terraform will forget this unmanaged collection with destroy = false during migration. " +
					"Existing entries will remain unchanged in Fastly. If Terraform recreates this " + family.noun + ", it will no longer populate it with the originally configured entries. " +
					"Offline analysis cannot verify state. Check the parent identity and forget action in the Terraform plan.",
			})
			return
		}
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityWarning, RuleID: rule.ID, Range: block.TypeRange,
			Message: address + ": future externally added " + family.members + " will remain unmanaged. Offline analysis cannot verify state. Apply only a reviewed plan with no remote changes.",
		})
	}
	a.applyRule(state, rule, block.TypeRange, resourceType, resourceName)
	if rule.Target != "" && rule.Target != resourceType {
		if state.addressMap[moduleDir] == nil {
			state.addressMap[moduleDir] = make(map[string]string)
		}
		state.addressMap[moduleDir][resourceType+"."+resourceName] = rule.Target + "." + resourceName
	}
	// A known mapping is not necessarily enabled. Only automatic resource
	// actions can authorize reference rewrites.
	if rule.Support == compatibility.SupportAutomatic && shouldPlan(rule) && rule.Target != "" {
		if state.referenceTargets[moduleDir] == nil {
			state.referenceTargets[moduleDir] = make(map[string]rewrite.ReferenceTarget)
		}
		address := resourceType + "." + resourceName
		state.referenceTargets[moduleDir][address] = rewrite.ResourceReferenceTarget(rule.Target+"."+resourceName, block)
	}

	if (collection || resourceType == "fastly_configstore" ||
		strings.HasPrefix(resourceType, "fastly_ngwaf_") ||
		strings.HasPrefix(resourceType, "fastly_ai_runtime_control_")) &&
		rule.Support == compatibility.SupportAutomatic {
		if strings.HasPrefix(resourceType, "fastly_ngwaf_") {
			analyzeNGWAF(state, block, rule)
		}
		a.analyzeStandaloneBody(state, block.Body, resourceType, resourceName)
		return
	}
	if resourceType != "fastly_service_vcl" && resourceType != "fastly_service_compute" {
		return
	}

	a.analyzeServiceBody(state, block.Body, resourceType, resourceName)
}

// analyzeStandaloneBody plans the verified attribute rules of a standalone resource.
// Unlike service bodies, unlisted attributes keep their name and shape: the
// resource rule covers them, and the compiler owns the per-type removals.
func (a *Analyzer) analyzeStandaloneBody(
	state *analysisState,
	body *hclsyntax.Body,
	resourceType string,
	resourceName string,
) {
	for name, attr := range body.Attributes {
		rules := filterKind(a.registry.RulesForLegacy(resourceType+"."+name), compatibility.ConstructAttribute)
		if len(rules) == 0 {
			continue
		}
		rule, ok := selectAttributeRule(rules, attr.Expr)
		if !ok {
			a.appendAmbiguousRuleFinding(state, attr.SrcRange, rules,
				fmt.Sprintf("Value of %q cannot be classified statically.", resourceType+"."+name))
			continue
		}
		a.applyRule(state, rule, attr.SrcRange, resourceType, resourceName)
	}
}

// isKnownTargetResource identifies resources that already use a target-model
// type. These do not need legacy-to-target compatibility rules.
func (a *Analyzer) isKnownTargetResource(resourceType string) bool {
	// These explicit-model parents have no SDKv2 resource rule targeting them.
	if resourceType == "fastly_service_cdn" || resourceType == "fastly_service_dictionary" {
		return true
	}
	for _, rule := range a.registry.All() {
		if (rule.Kind == compatibility.ConstructResource || rule.Kind == compatibility.ConstructProduct) &&
			rule.Target == resourceType {
			return true
		}
	}
	return false
}

func (a *Analyzer) selectResourceRule(
	state *analysisState,
	block *hclsyntax.Block,
	rules []compatibility.Rule,
) (compatibility.Rule, bool) {
	if len(rules) == 1 && rules[0].Selector == "" {
		return rules[0], true
	}

	selectorAttribute := ""
	for _, rule := range rules {
		name, _, ok := strings.Cut(rule.Selector, " = ")
		if !ok || name == "" {
			a.appendAmbiguousRuleFinding(
				state,
				block.TypeRange,
				rules,
				"Compatibility selector cannot be evaluated for this legacy resource.",
			)
			return compatibility.Rule{}, false
		}
		if selectorAttribute == "" {
			selectorAttribute = name
		} else if selectorAttribute != name {
			a.appendAmbiguousRuleFinding(
				state,
				block.TypeRange,
				rules,
				"Compatibility rules use multiple selectors for this legacy resource.",
			)
			return compatibility.Rule{}, false
		}
	}

	attr, ok := block.Body.Attributes[selectorAttribute]
	if !ok {
		a.appendAmbiguousRuleFinding(
			state,
			block.TypeRange,
			rules,
			fmt.Sprintf("Legacy resource selector %q is not configured.", selectorAttribute),
		)
		return compatibility.Rule{}, false
	}

	value, known := staticString(attr.Expr)
	if !known {
		a.appendAmbiguousRuleFinding(
			state,
			attr.SrcRange,
			rules,
			fmt.Sprintf("Legacy resource selector %q cannot be determined statically.", selectorAttribute),
		)
		return compatibility.Rule{}, false
	}
	selector := selectorAttribute + " = " + strconv.Quote(value)
	for _, rule := range rules {
		if rule.Selector == selector {
			return rule, true
		}
	}

	a.appendAmbiguousRuleFinding(
		state,
		attr.SrcRange,
		rules,
		fmt.Sprintf("No compatibility rule matches the configured %q selector.", selectorAttribute),
	)
	return compatibility.Rule{}, false
}

func (a *Analyzer) analyzeServiceBody(
	state *analysisState,
	body *hclsyntax.Body,
	resourceType string,
	resourceName string,
) {
	for name, attr := range body.Attributes {
		if _, meta := terraformMetaAttributes[name]; meta {
			continue
		}
		legacy := resourceType + "." + name
		rules := filterKind(a.registry.RulesForLegacy(legacy), compatibility.ConstructAttribute)
		if len(rules) == 0 {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError,
				Range:    attr.SrcRange,
				Message:  fmt.Sprintf("No compatibility rule exists for legacy service attribute %q.", legacy),
				Remediation: "Remove or replace this attribute, or add a reviewed compatibility rule " +
					"before automatic migration.",
			})
			continue
		}
		rule, ok := selectAttributeRule(rules, attr.Expr)
		if !ok {
			a.appendAmbiguousRuleFinding(
				state,
				attr.SrcRange,
				rules,
				fmt.Sprintf("Value of %q cannot be classified statically.", legacy),
			)
			continue
		}
		a.applyRule(state, rule, attr.SrcRange, resourceType, resourceName)
	}

	if resourceType == "fastly_service_vcl" {
		analyzeVCLBlockValues(state, body)
	}
	for _, block := range body.Blocks {
		if _, meta := terraformMetaBlocks[block.Type]; meta {
			continue
		}
		if block.Type == "dynamic" {
			a.analyzeDynamicServiceBlock(state, block, resourceType)
			continue
		}

		legacy := resourceType + "." + block.Type
		rules := filterKind(a.registry.RulesForLegacy(legacy), compatibility.ConstructServiceBlock)
		if len(rules) == 0 {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError,
				Range:    block.TypeRange,
				Message:  fmt.Sprintf("No compatibility rule exists for legacy service block %q.", legacy),
				Remediation: "Remove or replace this block, or add a reviewed compatibility rule " +
					"before automatic migration.",
			})
			continue
		}

		if len(rules) != 1 {
			a.appendAmbiguousRuleFinding(
				state,
				block.TypeRange,
				rules,
				fmt.Sprintf("Multiple compatibility rules match legacy service block %q.", legacy),
			)
			continue
		}
		rule := rules[0]
		if block.Type != "product_enablement" {
			a.applyRule(state, rule, block.TypeRange, resourceType, resourceName)
		}
		if resourceType == "fastly_service_vcl" && block.Type == "rate_limiter" {
			analyzeRateLimiter(state, block, body)
			continue // The enclosing reshape rule covers the response and scalar fields.
		}
		a.analyzeNestedBlock(state, block, resourceType, resourceName)
	}
}

func (a *Analyzer) analyzeDynamicServiceBlock(
	state *analysisState,
	block *hclsyntax.Block,
	resourceType string,
) {
	if len(block.Labels) != 1 {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity:    SeverityError,
			Range:       block.TypeRange,
			Message:     "Dynamic service block has an invalid label shape.",
			Remediation: "Use statically declared service blocks before running fastly-tf-migrate.",
		})
		return
	}
	legacy := resourceType + "." + block.Labels[0]
	rules := filterKind(a.registry.RulesForLegacy(legacy), compatibility.ConstructServiceBlock)
	if len(rules) == 0 {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity:    SeverityError,
			Range:       block.TypeRange,
			Message:     fmt.Sprintf("No compatibility rule exists for dynamic legacy service block %q.", legacy),
			Remediation: "Remove or migrate this construct manually before automatic migration.",
		})
		return
	}
	state.result.Findings = append(state.result.Findings, Finding{
		Severity: SeverityError,
		Range:    block.TypeRange,
		Message: fmt.Sprintf(
			"Dynamic legacy service block %q cannot be expanded safely by static analysis.",
			legacy,
		),
		Remediation: "Replace the dynamic block with statically declared blocks, or migrate this " +
			"construct manually.",
	})
}

func (a *Analyzer) analyzeNestedBlock(
	state *analysisState,
	block *hclsyntax.Block,
	resourceType string,
	resourceName string,
) {
	if compatibility.IsTLSLoggingBlock(block.Type) {
		analyzeTLSLoggingBlock(state, block, resourceType == "fastly_service_vcl")
	}
	if compatibility.IsStorageLoggingBlock(block.Type) {
		analyzeStorageLoggingBlock(state, block, resourceType == "fastly_service_vcl")
	}
	if compatibility.IsRemainingCDNLoggingBlock(block.Type) &&
		(resourceType == "fastly_service_vcl" || compatibility.IsRemainingComputeLoggingBlock(block.Type)) {
		analyzeRemainingLoggingBlock(state, block, resourceType == "fastly_service_vcl")
	}
	if resourceType == "fastly_service_vcl" && block.Type == "backend" {
		analyzeBackendIAM(state, block)
	}
	for name, attr := range block.Body.Attributes {
		legacy := resourceType + "." + block.Type + "." + name
		if block.Type == "backend" && name == "ssl_client_secrets" {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity:    SeverityError,
				Range:       attr.SrcRange,
				Message:     "Legacy backend already contains target ssl_client_secrets object.",
				Remediation: "Use the legacy flat certificate and key fields before migrating; mixed shapes cannot be verified.",
			})
			continue
		}

		if block.Type == "product_enablement" {
			productRules := filterKind(a.registry.RulesForLegacy(legacy), compatibility.ConstructProduct)
			if len(productRules) > 0 {
				if len(productRules) != 1 {
					a.appendAmbiguousRuleFinding(
						state,
						attr.SrcRange,
						productRules,
						fmt.Sprintf("Multiple compatibility rules match product field %q.", legacy),
					)
					continue
				}

				// Literal and statically known null values are absent; they
				// must not produce a standalone product resource or import.
				// Other expressions can be preserved by the HCL migration writer
				// without resolving their value during static analysis.
				value, diags := attr.Expr.Value(nil)
				if !diags.HasErrors() && value.IsKnown() {
					if value.IsNull() {
						continue
					}
					if value.Type() != cty.Bool {
						state.result.Findings = append(state.result.Findings, Finding{
							Severity:    SeverityError,
							Range:       attr.SrcRange,
							Message:     fmt.Sprintf("Product enablement field %q must be a boolean or null.", legacy),
							Remediation: "Use a boolean or null expression for product enablement.",
						})
						continue
					}
				} else {
					// A null value means no standalone product resource,
					// while true/false means a managed import. We cannot
					// safely choose between them for an unknown expression.
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityError,
						Range:    attr.SrcRange,
						Message: fmt.Sprintf(
							"Product enablement field %q cannot be determined statically.",
							legacy,
						),
						Remediation: "Use a literal true, false or null before migrating; " +
							"an unknown expression could change whether the product is managed.",
					})
					continue
				}
				a.applyRule(state, productRules[0], attr.SrcRange, resourceType, resourceName)
				continue
			}
		}

		attributeRules := filterKind(a.registry.RulesForLegacy(legacy), compatibility.ConstructAttribute)
		if len(attributeRules) == 0 {
			if block.Type == "product_enablement" {
				state.result.Findings = append(state.result.Findings, Finding{
					Severity:    SeverityError,
					Range:       attr.SrcRange,
					Message:     fmt.Sprintf("No compatibility rule exists for product enablement field %q.", legacy),
					Remediation: "Remove or migrate this product setting manually before automatic migration.",
				})
			}
			continue
		}

		rule, ok := selectAttributeRule(attributeRules, attr.Expr)
		if !ok {
			a.appendAmbiguousRuleFinding(
				state,
				attr.SrcRange,
				attributeRules,
				fmt.Sprintf("Value of %q cannot be classified statically.", legacy),
			)
			continue
		}
		a.applyRule(state, rule, attr.SrcRange, resourceType, resourceName)
	}

	for _, nested := range block.Body.Blocks {
		legacy := resourceType + "." + block.Type + "." + nested.Type
		rules := a.registry.RulesForLegacy(legacy)

		if block.Type == "product_enablement" {
			productRules := filterKind(rules, compatibility.ConstructProduct)
			if len(productRules) > 0 {
				if len(productRules) != 1 {
					a.appendAmbiguousRuleFinding(
						state,
						nested.TypeRange,
						productRules,
						fmt.Sprintf("Multiple compatibility rules match product block %q.", legacy),
					)
					continue
				}
				a.applyRule(state, productRules[0], nested.TypeRange, resourceType, resourceName)
				continue
			}
		}

		// A rule for a different construct kind does not establish that this
		// nested block can be migrated. Fail closed rather than reporting READY.
		blockRules := filterKind(rules, compatibility.ConstructServiceBlock)
		if len(blockRules) == 0 {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError,
				Range:    nested.TypeRange,
				Message:  fmt.Sprintf("Nested legacy construct %q has no service-block compatibility rule.", legacy),
				Remediation: "Flatten, remove, or migrate this nested construct manually before " +
					"automatic migration.",
			})
			continue
		}

		// Nested service-block selectors are not currently supported. A
		// selector must be resolved, not silently treated as an unconditional rule.
		if len(blockRules) != 1 || blockRules[0].Selector != "" {
			a.appendAmbiguousRuleFinding(
				state,
				nested.TypeRange,
				blockRules,
				fmt.Sprintf("Nested block %q cannot be classified unambiguously.", legacy),
			)
			continue
		}
		a.applyRule(state, blockRules[0], nested.TypeRange, resourceType, resourceName)
	}
}

func selectAttributeRule(
	rules []compatibility.Rule,
	expression hclsyntax.Expression,
) (compatibility.Rule, bool) {
	if len(rules) == 1 && rules[0].Selector == "" {
		return rules[0], true
	}

	value, diags := expression.Value(nil)
	if !diags.HasErrors() && value.IsKnown() && value.IsNull() {
		var omittedRule compatibility.Rule
		omittedMatches := 0
		for _, rule := range rules {
			if strings.Contains(rule.Selector, "omitted") {
				omittedRule = rule
				omittedMatches++
			}
		}
		// Explicit null uses omitted semantics only when the registry
		// supplies exactly one matching rule; never rely on rule ordering.
		if omittedMatches == 1 {
			return omittedRule, true
		}
		return compatibility.Rule{}, false
	}

	for _, rule := range rules {
		switch rule.Selector {
		case "true or omitted", "false or omitted", "true", "false":
			value, known := staticBool(expression)
			if !known {
				return compatibility.Rule{}, false
			}
			if (value && (rule.Selector == "true" || rule.Selector == "true or omitted")) ||
				(!value && (rule.Selector == "false" || rule.Selector == "false or omitted")) {
				return rule, true
			}
		case "empty or omitted", "non-empty":
			value, known := staticString(expression)
			if !known {
				return compatibility.Rule{}, false
			}
			if (value == "" && rule.Selector == "empty or omitted") ||
				(value != "" && rule.Selector == "non-empty") {
				return rule, true
			}
		}
	}
	return compatibility.Rule{}, false
}

func staticBool(expression hclsyntax.Expression) (bool, bool) {
	value, diags := expression.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.Bool {
		return false, false
	}
	return value.True(), true
}

func staticString(expression hclsyntax.Expression) (string, bool) {
	value, diags := expression.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String {
		return "", false
	}
	return value.AsString(), true
}

func (a *Analyzer) applyRule(
	state *analysisState,
	rule compatibility.Rule,
	sourceRange hcl.Range,
	resourceType string,
	resourceName string,
) {
	switch rule.Support {
	case compatibility.SupportAutomatic:
		if shouldPlan(rule) {
			state.result.Actions = append(state.result.Actions, Action{
				RuleID: rule.ID,
				Kind:   rule.Kind,
				From:   qualifyLegacy(rule.Legacy, resourceType, resourceName),
				To:     qualifyTarget(rule.Target, resourceName),
				HCL:    rule.HCL,
				State:  rule.State,
				Range:  sourceRange,
			})
		}
	case compatibility.SupportBlocked, compatibility.SupportManual, compatibility.SupportUnsupported:
		state.result.Findings = append(state.result.Findings, findingForRule(rule, sourceRange))
	}
}

func shouldPlan(rule compatibility.Rule) bool {
	switch rule.Kind {
	case compatibility.ConstructResource, compatibility.ConstructProduct:
		return rule.HCL != compatibility.HCLUnchanged ||
			rule.State != compatibility.StateUnchanged
	case compatibility.ConstructServiceBlock, compatibility.ConstructAttribute:
		return rule.HCL != compatibility.HCLUnchanged ||
			rule.State == compatibility.StateImport
	}
	return false
}

func findingForRule(rule compatibility.Rule, sourceRange hcl.Range) Finding {
	message := fmt.Sprintf(
		"%s is %s for automatic migration",
		rule.Legacy,
		rule.Support,
	)
	if rule.Selector != "" {
		message += fmt.Sprintf(" when %s", rule.Selector)
	}
	message += "."

	remediation := rule.Notes
	if rule.Support == compatibility.SupportBlocked && rule.ProviderPrerequisite != "" {
		remediation = rule.ProviderPrerequisite
		if rule.Notes != "" {
			remediation += " " + rule.Notes
		}
	}
	if remediation == "" {
		remediation = "Resolve this construct manually before running migration."
	}

	return Finding{
		Severity:    SeverityError,
		RuleID:      rule.ID,
		Range:       sourceRange,
		Message:     message,
		Remediation: remediation,
	}
}

func (a *Analyzer) appendAmbiguousRuleFinding(
	state *analysisState,
	sourceRange hcl.Range,
	rules []compatibility.Rule,
	message string,
) {
	selectors := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule.Selector != "" {
			selectors = append(selectors, rule.Selector)
		}
	}
	remediation := "Replace the selector with a literal or otherwise resolve it before running migration."
	if len(selectors) > 0 {
		remediation = fmt.Sprintf(
			"Resolve the value to one of the compatibility selectors: %s.",
			strings.Join(selectors, ", "),
		)
	}
	state.result.Findings = append(state.result.Findings, Finding{
		Severity:    SeverityError,
		Range:       sourceRange,
		Message:     message,
		Remediation: remediation,
	})
}

func filterKind(rules []compatibility.Rule, kind compatibility.ConstructKind) []compatibility.Rule {
	result := make([]compatibility.Rule, 0, len(rules))
	for _, rule := range rules {
		if rule.Kind == kind {
			result = append(result, rule)
		}
	}
	return result
}

func qualifyLegacy(legacy, resourceType, resourceName string) string {
	if legacy == resourceType {
		return legacy + "." + resourceName
	}
	prefix := resourceType + "."
	if strings.HasPrefix(legacy, prefix) {
		return resourceType + "." + resourceName + "." + strings.TrimPrefix(legacy, prefix)
	}
	return legacy
}

func qualifyTarget(target, resourceName string) string {
	if target == "" {
		return "<removed>"
	}
	resource, rest, found := strings.Cut(target, ".")
	if !found {
		return target + "." + resourceName
	}
	return resource + "." + resourceName + "." + rest
}

func (a *Analyzer) findReferences(state *analysisState) {
	all := make(map[string]bool)
	destinations := generatedDestinations(state)
	for _, targets := range state.referenceTargets {
		for source, target := range targets {
			all[source], all[target.To] = true, true
		}
	}
	for _, parsed := range state.files {
		targets := state.referenceTargets[parsed.moduleDir]
		if len(all) != 0 {
			inspection := (rewrite.References{
				Routes: targets, AllRoutes: all, Registry: a.registry,
				PlannedProduct: func(calls []string, address string) bool {
					dir := parsed.moduleDir
					for _, call := range calls {
						dir = state.moduleCalls[dir][call]
					}
					return destinations[dir][address].Kind == compatibility.ConstructProduct
				},
			}).Inspect(parsed.body)
			for _, reference := range inspection.References {
				if !reference.Changed {
					continue
				}
				state.result.References = append(state.result.References, Reference{
					From: reference.From, To: reference.To, Range: reference.Range,
				})
			}
			for _, problem := range inspection.Problems {
				state.result.Findings = append(state.result.Findings, Finding{
					Severity: SeverityError, Range: problem.Range, Message: problem.Message,
					Remediation: "Resolve the reference or state address manually before automatic migration.",
				})
			}
		}

		// Keep reporting known but blocked resource mappings. These never
		// authorize edits; their existing compatibility finding blocks migration.
		moduleAddresses := state.addressMap[parsed.moduleDir]
		if len(moduleAddresses) == 0 {
			continue
		}
		walkExpressions(parsed.body, func(expression hclsyntax.Expression) {
			for _, traversal := range expression.Variables() {
				if len(traversal) < 2 {
					continue
				}
				root, ok := traversal[0].(hcl.TraverseRoot)
				if !ok {
					continue
				}
				name, ok := traversal[1].(hcl.TraverseAttr)
				if !ok {
					continue
				}
				address := root.Name + "." + name.Name
				if _, enabled := targets[address]; enabled {
					continue
				}
				target, ok := moduleAddresses[address]
				if !ok {
					continue
				}
				state.result.References = append(state.result.References, Reference{
					From: address, To: target, Range: traversal.SourceRange(),
				})
			}
		})
	}
}

func walkExpressions(body *hclsyntax.Body, visit func(hclsyntax.Expression)) {
	for _, attr := range body.Attributes {
		visit(attr.Expr)
	}
	for _, block := range body.Blocks {
		walkExpressions(block.Body, visit)
	}
}

func appendHCLDiagnostics(result *Result, filename string, diags hcl.Diagnostics) {
	for _, diagnostic := range diags {
		if diagnostic.Severity != hcl.DiagError {
			continue
		}
		sourceRange := fileStartRange(filename)
		if diagnostic.Subject != nil {
			sourceRange = *diagnostic.Subject
		}
		result.Findings = append(result.Findings, Finding{
			Severity: SeverityError,
			Range:    sourceRange,
			Message:  "Invalid native Terraform syntax (source text omitted).",
			Remediation: "Fix the Terraform syntax error before running " +
				"fastly-tf-migrate analyze again.",
		})
	}
}

func fileStartRange(filename string) hcl.Range {
	return hcl.Range{
		Filename: filename,
		Start:    hcl.Pos{Line: 1, Column: 1},
		End:      hcl.Pos{Line: 1, Column: 1},
	}
}

func relativeModulePath(root, path string) string {
	relative := relativePath(root, path)
	if relative == "" {
		return "."
	}
	return relative
}

func relativePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.Clean(path)
	}
	if relative == "." {
		return "."
	}
	return filepath.ToSlash(relative)
}
