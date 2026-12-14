package migrate

import (
	"strings"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// authenticationObjectField authorizes only the registry's automatic credential
// reshapes into the target's single-nested authentication object.
func authenticationObjectField(rule compatibility.Rule, legacyType, targetType string) (rewrite.ObjectField, bool) {
	if rule.Support != compatibility.SupportAutomatic || rule.HCL != compatibility.HCLReshape {
		return rewrite.ObjectField{}, false
	}
	name, ok := strings.CutPrefix(rule.Legacy, legacyType+".")
	if !ok || strings.Contains(name, ".") || rule.Target != targetType+".authentication."+name {
		return rewrite.ObjectField{}, false
	}
	return rewrite.ObjectField{From: name, To: name}, true
}
