package migrate

import (
	"fmt"
	"path/filepath"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/analyze"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

func compileNGWAFResource(key resourceKey, actions []selectedAction, index moduleIndex) ([]rewrite.Edit, *Move, []Issue) {
	var issues []Issue
	issue := func(ruleID, message string) {
		issues = append(issues, Issue{
			RuleID: ruleID, File: key.file, Message: message,
			Remediation: "Adjust the legacy configuration or migrate this resource manually.",
		})
	}

	var resourceRule *compatibility.Rule
	for i := range actions {
		rule := actions[i].rule
		if rule.Kind != compatibility.ConstructResource {
			continue
		}
		if resourceRule != nil || rule.Legacy != key.typ || rule.State != compatibility.StateMove ||
			(rule.HCL != compatibility.HCLRename && rule.HCL != compatibility.HCLSplit) {
			issue(rule.ID, fmt.Sprintf("unimplemented resource conversion %s -> %s", rule.Legacy, rule.Target))
			continue
		}
		resourceRule = &rule
	}
	if resourceRule == nil {
		issue("", fmt.Sprintf("resource %s.%s has no supported NGWAF conversion action", key.typ, key.name))
		return nil, nil, issues
	}
	target := resourceRule.Target

	module := filepath.ToSlash(filepath.Dir(key.file))
	fromAddress := key.typ + "." + key.name
	toAddress := target + "." + key.name
	issues = append(issues, moveIssues(key, module, fromAddress, toAddress, index)...)

	block, err := ngwafSourceBlock(index.snapshots[key.file], key)
	if err != nil {
		issue(resourceRule.ID, err.Error())
		return nil, nil, issues
	}

	for _, message := range analyze.CheckNGWAF(block, target) {
		issue(resourceRule.ID, message)
	}

	var edits []rewrite.Edit
	for _, removal := range analyze.NGWAFRemovals(target) {
		if removal.Present(block) {
			edits = append(edits, rewrite.RemoveAttribute{
				File: key.file, ResourceType: key.typ, ResourceName: key.name,
				Parents: removal.Parents, Attribute: removal.Name,
			})
		}
	}

	var authentication []rewrite.ObjectField
	for _, a := range actions {
		rule := a.rule
		if rule.Kind != compatibility.ConstructAttribute {
			continue
		}
		if field, ok := authenticationObjectField(rule, key.typ, target); ok {
			authentication = append(authentication, field)
			continue
		}
		edit, err := compileAttribute(key, rule, target)
		if err != nil {
			issue(rule.ID, err.Error())
		} else if edit != nil {
			edits = append(edits, edit)
		}
	}
	if len(authentication) != 0 {
		edits = append(edits, rewrite.NestObject{
			File: key.file, ResourceType: key.typ, ResourceName: key.name,
			Target: "authentication", Fields: authentication,
		})
	}
	if len(issues) != 0 {
		return nil, nil, issues
	}

	// Attribute edits run against the legacy resource type; rename it last.
	edits = append(edits, rewrite.RenameResource{File: key.file, FromType: key.typ, ToType: target, Name: key.name})
	if _, exists := index.moves[module][fromAddress]; !exists {
		edits = append(edits, rewrite.AddMoved{
			File: filepath.ToSlash(filepath.Join(module, "migration.tf")), From: fromAddress, To: toAddress,
		})
	}
	return edits, &Move{Module: module, From: fromAddress, To: toAddress}, nil
}

func ngwafSourceBlock(source []byte, key resourceKey) (*hclsyntax.Block, error) {
	parsed, diags := hclsyntax.ParseConfig(source, key.file, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() || parsed == nil {
		return nil, fmt.Errorf("cannot inspect %s.%s", key.typ, key.name)
	}
	for _, block := range parsed.Body.(*hclsyntax.Body).Blocks {
		if block.Type == "resource" && len(block.Labels) == 2 && block.Labels[0] == key.typ && block.Labels[1] == key.name {
			return block, nil
		}
	}
	return nil, fmt.Errorf("resource %s.%s was not found at its analyzed location", key.typ, key.name)
}
