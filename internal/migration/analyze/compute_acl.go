package analyze

import (
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

type aclValues struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	ACL     string            `json:"compute_acl_id"`
	Managed bool              `json:"manage_entries"`
	Entries map[string]string `json:"entries"`
}

type planVariable struct {
	Value json.RawMessage `json:"value"`
}

type legacyACLPlan struct {
	variables map[string]planVariable
	resources map[string]aclValues
	owners    map[string]int
	parents   map[string]int
	problem   string
}

type aclChange struct {
	Actions   []string        `json:"actions"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
	Importing json.RawMessage `json:"importing"`
}

type priorACLModule struct {
	Resources []struct {
		Address string          `json:"address"`
		Type    string          `json:"type"`
		Mode    string          `json:"mode"`
		Source  string          `json:"provider_name"`
		Version int             `json:"schema_version"`
		Values  json.RawMessage `json:"values"`
	} `json:"resources"`
	Children []priorACLModule `json:"child_modules"`
}

func (m priorACLModule) collect(prior map[string]aclValues) error {
	for _, r := range m.Resources {
		if r.Mode != "managed" || (r.Type != "fastly_compute_acl" && r.Type != "fastly_compute_acl_entries") {
			continue
		}
		var v aclValues
		if _, duplicate := prior[r.Address]; duplicate || r.Version != 0 || r.Source != legacyProviderAddress || json.Unmarshal(r.Values, &v) != nil || v.ID == "" {
			return errors.New("unsupported or ambiguous Compute ACL prior state")
		}
		prior[r.Address] = v
	}
	for _, child := range m.Children {
		if err := child.collect(prior); err != nil {
			return err
		}
	}
	return nil
}

func (v aclValues) matches(other aclValues) bool {
	return v.ID == other.ID && v.Name == other.Name && v.ACL == other.ACL && v.Managed == other.Managed &&
		(v.Entries == nil) == (other.Entries == nil) && maps.Equal(v.Entries, other.Entries)
}

func loadLegacyACLPlan(path string) (*legacyACLPlan, error) {
	// #nosec G304 -- Explicitly requested local Terraform plan export.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var plan struct {
		Variables map[string]planVariable `json:"variables"`
		Format    string                  `json:"format_version"`
		Complete  bool                    `json:"complete"`
		Errored   bool                    `json:"errored"`
		Drift     []json.RawMessage       `json:"resource_drift"`
		Deferred  []json.RawMessage       `json:"deferred_changes"`
		Prior     struct {
			Values struct {
				Root priorACLModule `json:"root_module"`
			} `json:"values"`
		} `json:"prior_state"`
		Outputs map[string]aclChange `json:"output_changes"`
		Changes []struct {
			Address  string    `json:"address"`
			Source   string    `json:"provider_name"`
			Type     string    `json:"type"`
			Mode     string    `json:"mode"`
			Previous string    `json:"previous_address"`
			Change   aclChange `json:"change"`
		} `json:"resource_changes"`
	}
	if json.Unmarshal(data, &plan) != nil || !strings.HasPrefix(plan.Format, "1.") || !plan.Complete || plan.Errored || len(plan.Drift)+len(plan.Deferred) != 0 || len(plan.Changes) == 0 {
		return nil, errors.New("expected a complete, refreshed legacy plan without drift or deferred changes")
	}
	prior := make(map[string]aclValues)
	if err := plan.Prior.Values.Root.collect(prior); err != nil {
		return nil, err
	}
	noOp := []string{"no-op"}
	for _, change := range plan.Outputs {
		if !slices.Equal(change.Actions, noOp) {
			return nil, errors.New("the legacy plan changes an output")
		}
	}
	p := &legacyACLPlan{variables: plan.Variables, resources: make(map[string]aclValues), owners: make(map[string]int), parents: make(map[string]int)}
	for _, r := range plan.Changes {
		if r.Previous != "" || len(r.Change.Importing) != 0 || !slices.Equal(r.Change.Actions, noOp) {
			return nil, errors.New("the legacy plan must contain only no-op actions")
		}
		if r.Mode != "managed" || (r.Type != "fastly_compute_acl" && r.Type != "fastly_compute_acl_entries") {
			continue
		}
		if r.Source != legacyProviderAddress {
			return nil, errors.New("unexpected provider for Compute ACL in legacy plan")
		}
		var before, after aclValues
		if json.Unmarshal(r.Change.Before, &before) != nil || json.Unmarshal(r.Change.After, &after) != nil ||
			before.ID == "" || !before.matches(after) || !before.matches(prior[r.Address]) {
			return nil, errors.New("inconsistent Compute ACL values in legacy plan")
		}
		if _, exists := p.resources[r.Address]; exists {
			return nil, errors.New("duplicate Compute ACL address in legacy plan")
		}
		delete(prior, r.Address)
		p.resources[r.Address] = before
		if r.Type == "fastly_compute_acl_entries" {
			p.owners[before.ACL]++
		} else {
			p.parents[before.ID]++
		}
	}
	if len(prior) != 0 {
		return nil, errors.New("incomplete inventory of legacy Compute ACL resources")
	}
	return p, nil
}

func verifyComputeACLOwnership(state *analysisState, moduleDir string, b *hclsyntax.Block) string {
	flag := b.Body.Attributes["manage_entries"]
	if flag == nil {
		return "manage_entries is omitted (defaults to false). Choose which prefixes Terraform should own before migrating."
	}
	if manage, known := staticBool(flag.Expr); !known || !manage {
		return "automatic migration requires explicit manage_entries = true. Choose which prefixes Terraform should own before migrating."
	}
	if state.aclPlan == nil {
		return "supply --legacy-plan with a fresh full no-op SDKv2 plan from this workspace (terraform show -json)."
	}
	if state.aclPlan.problem != "" {
		return state.aclPlan.problem
	}
	parentAttr, entriesAttr := b.Body.Attributes["compute_acl_id"], b.Body.Attributes["entries"]
	if moduleDir != state.root || len(b.Body.Blocks) != 0 || len(b.Body.Attributes) != 3 || parentAttr == nil || entriesAttr == nil {
		return "expected a root-module collection with only compute_acl_id, entries and manage_entries."
	}
	tr, d := hcl.AbsTraversalForExpr(parentAttr.Expr)
	if d.HasErrors() || len(tr) != 3 || tr.RootName() != "fastly_compute_acl" {
		return "compute_acl_id must directly reference a migrated Compute ACL."
	}
	label, named := tr[1].(hcl.TraverseAttr)
	last, field := tr[2].(hcl.TraverseAttr)
	if !named || !field || last.Name != "id" {
		return "compute_acl_id must directly reference a migrated Compute ACL's id."
	}
	parent, problem := verifyACLParent(state, label.Name)
	if problem != "" {
		return problem
	}
	values, exists := state.aclPlan.resources[b.Labels[0]+"."+b.Labels[1]]
	if !exists || !values.Managed || parent.ID != values.ACL || values.ID != parent.ID+"/entries" || state.aclPlan.owners[parent.ID] != 1 || state.aclPlan.parents[parent.ID] != 1 || values.Entries == nil {
		return "the plan does not establish a unique managed entries resource for this ACL."
	}
	v, known := knownACLValue(state, entriesAttr.Expr)
	if !known || (!v.Type().IsObjectType() && !v.Type().IsMapType()) {
		return "entries must be a known map (literal or direct root input) matching the refreshed legacy prefixes and actions."
	}
	declared := v.AsValueMap()
	if len(declared) != len(values.Entries) {
		return "the configured prefixes differ from the refreshed legacy collection."
	}
	for key, action := range declared {
		prefix, err := netip.ParsePrefix(key)
		if err != nil || prefix.Masked().String() != key || action.IsNull() || action.Type() != cty.String ||
			(action.AsString() != "ALLOW" && action.AsString() != "BLOCK") || values.Entries[key] != action.AsString() {
			return "a configured prefix or action is invalid or differs from the refreshed legacy collection."
		}
	}
	return ""
}

// knownACLValue reads literal values or a declared root input supplied to the
// saved plan. Never print the input or evaluate arbitrary Terraform functions.
func knownACLValue(state *analysisState, expr hclsyntax.Expression) (cty.Value, bool) {
	if v, diags := expr.Value(nil); !diags.HasErrors() {
		return v, v.IsWhollyKnown() && !v.IsNull()
	}
	tr, diags := hcl.AbsTraversalForExpr(expr)
	if diags.HasErrors() || len(tr) != 2 || tr.RootName() != "var" {
		return cty.NilVal, false
	}
	step, ok := tr[1].(hcl.TraverseAttr)
	if !ok {
		return cty.NilVal, false
	}
	input, found := state.aclPlan.variables[step.Name]
	if !found {
		return cty.NilVal, false
	}
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, block := range file.body.Blocks {
			if block.Type == "variable" && slices.Equal(block.Labels, []string{step.Name}) {
				var v ctyjson.SimpleJSONValue
				if json.Unmarshal(input.Value, &v) == nil && !v.IsNull() {
					return v.Value, true
				}
			}
		}
	}
	return cty.NilVal, false
}

func verifyACLParent(state *analysisState, name string) (aclValues, string) {
	address := "fastly_compute_acl." + name
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, b := range file.body.Blocks {
			if b.Type != "resource" || !slices.Equal(b.Labels, []string{"fastly_compute_acl", name}) {
				continue
			}
			if len(b.Body.Blocks) > 0 {
				return aclValues{}, "parent " + address + " has an unsupported " + b.Body.Blocks[0].Type + " block. Only name is supported when migrating its entries."
			}
			for _, key := range slices.Sorted(maps.Keys(b.Body.Attributes)) {
				if key != "name" {
					return aclValues{}, "parent " + address + " has an unsupported attribute " + key + ". Only name is supported when migrating its entries."
				}
			}
			attr := b.Body.Attributes["name"]
			if attr == nil {
				return aclValues{}, "parent " + address + " is missing its required name attribute."
			}
			parent, exists := state.aclPlan.resources[address]
			if !exists {
				return aclValues{}, "parent " + address + " is missing from the refreshed plan."
			}
			v, known := knownACLValue(state, attr.Expr)
			if !known || v.Type() != cty.String {
				return aclValues{}, "the name of parent " + address + " must be a known string (literal or direct root input)."
			}
			if parent.Name == "" || v.AsString() != parent.Name {
				return aclValues{}, "the name of parent " + address + " does not match the refreshed plan."
			}
			return parent, ""
		}
	}
	return aclValues{}, "parent " + address + " is missing from the root module."
}

// alreadyMovedACLCollection recognizes an idempotent retry with the same plan
// export after the CLI has written this collection's target and moved block.
func alreadyMovedACLCollection(state *analysisState, source string) bool {
	label, ok := strings.CutPrefix(source, "fastly_compute_acl_entries.")
	if !ok || !hclsyntax.ValidIdentifier(label) {
		return false
	}
	matches := func(attr *hclsyntax.Attribute, typ string) bool {
		if attr == nil {
			return false
		}
		tr, diags := hcl.AbsTraversalForExpr(attr.Expr)
		if diags.HasErrors() || len(tr) != 2 || tr.RootName() != typ {
			return false
		}
		step, ok := tr[1].(hcl.TraverseAttr)
		return ok && step.Name == label
	}
	var target, moved bool
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, block := range file.body.Blocks {
			if block.Type == "resource" && slices.Equal(block.Labels, []string{"fastly_acl_entries", label}) {
				target = true
			}
			if block.Type == "moved" && matches(block.Body.Attributes["from"], "fastly_compute_acl_entries") &&
				matches(block.Body.Attributes["to"], "fastly_acl_entries") {
				moved = true
			}
		}
	}
	return target && moved
}
