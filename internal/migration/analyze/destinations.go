package analyze

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

// Check the addresses the writer will declare, including standalone products
// which have no legacy resource address. Addresses are local to a module.
func generatedDestinations(state *analysisState) map[string]map[string]Action {
	targets := make(map[string]map[string]Action)
	for _, action := range state.result.Actions {
		if action.Kind != compatibility.ConstructProduct && (action.Kind != compatibility.ConstructResource || action.From == action.To) {
			continue
		}
		dir := filepath.Dir(action.Range.Filename)
		if targets[dir] == nil {
			targets[dir] = make(map[string]Action)
		}
		if previous, found := targets[dir][action.To]; found && previous.From != action.From {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError, RuleID: action.RuleID, Range: action.Range, Address: action.To,
				Message:     fmt.Sprintf("%s and %s would generate the same target address.", previous.From, action.From),
				Remediation: "Resolve the address collision in the legacy configuration and state before migrating.",
			})
		}
		targets[dir][action.To] = action
	}
	for _, file := range state.files {
		for _, block := range file.body.Blocks {
			if block.Type != "resource" || len(block.Labels) != 2 {
				continue
			}
			address := strings.Join(block.Labels, ".")
			if action, found := targets[file.moduleDir][address]; found {
				state.result.Findings = append(state.result.Findings, Finding{
					Severity: SeverityError, RuleID: action.RuleID, Range: block.TypeRange, Address: address,
					Message:     fmt.Sprintf("target resource %s already exists; %s would generate the same address.", address, action.From),
					Remediation: "Reconcile the existing declaration and its state before migrating.",
				})
			}
		}
	}
	return targets
}
