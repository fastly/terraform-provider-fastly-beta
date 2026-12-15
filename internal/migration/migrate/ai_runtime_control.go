package migrate

import (
	"fmt"
	"path/filepath"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// compileAIRuntimeControlResource rewrites an AI Runtime Control resource in
// place. The type name is unchanged, so there is no moved block: the provider
// upgrades the legacy state on the next plan.
func compileAIRuntimeControlResource(key resourceKey, actions []selectedAction, index moduleIndex) ([]rewrite.Edit, *Move, []Issue) {
	var issues []Issue
	issue := func(ruleID, message string) {
		issues = append(issues, Issue{
			RuleID: ruleID, File: key.file, Message: message,
			Remediation: "Adjust the legacy configuration or migrate this resource manually.",
		})
	}

	module := filepath.ToSlash(filepath.Dir(key.file))
	address := key.typ + "." + key.name
	if index.resources[module][address] != key.file {
		issue("", fmt.Sprintf("resource %s was not found at its analyzed location", address))
	}

	foundResource := false
	var edits []rewrite.Edit
	var authentication []rewrite.ObjectField
	for _, a := range actions {
		rule := a.rule
		switch rule.Kind {
		case compatibility.ConstructResource:
			if rule.Legacy != key.typ ||
				rule.Target != key.typ ||
				rule.HCL != compatibility.HCLReshape ||
				rule.State != compatibility.StateUpgrade {
				issue(rule.ID, fmt.Sprintf("unimplemented resource conversion %s -> %s", rule.Legacy, rule.Target))
				continue
			}
			foundResource = true
		case compatibility.ConstructAttribute:
			if field, ok := authenticationObjectField(rule, key.typ, key.typ); ok {
				authentication = append(authentication, field)
				continue
			}
			edit, err := compileAttribute(key, rule, key.typ)
			if err != nil {
				issue(rule.ID, err.Error())
			} else if edit != nil {
				edits = append(edits, edit)
			}
		case compatibility.ConstructServiceBlock, compatibility.ConstructProduct:
			issue(rule.ID, fmt.Sprintf("unimplemented %s conversion for %s", rule.Kind, address))
		default:
			issue(rule.ID, fmt.Sprintf("unimplemented %s conversion for %s", rule.Kind, address))
		}
	}
	if !foundResource {
		issue("", fmt.Sprintf("resource %s has no supported conversion action", address))
	}
	if len(issues) != 0 {
		return nil, nil, issues
	}

	if len(authentication) != 0 {
		edits = append(edits, rewrite.NestObject{
			File: key.file, ResourceType: key.typ, ResourceName: key.name,
			Target: "authentication", Fields: authentication,
		})
	}
	return edits, &Move{Module: module, From: address, To: address, ReferenceOnly: true}, nil
}
