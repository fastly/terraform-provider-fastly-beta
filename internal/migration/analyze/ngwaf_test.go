package analyze

import "testing"

// checkNGWAFUnsupported leaves a dynamic parent block to the ngwafRemovals
// check, so every target with a nested unsupported field needs a removal
// under the same parent.
func TestNGWAFUnsupportedParentsAreCoveredByRemovals(t *testing.T) {
	t.Parallel()
	for target, fields := range ngwafUnsupported {
		for _, field := range fields {
			for _, parent := range field.Parents {
				covered := false
				for _, removal := range ngwafRemovals[target] {
					if len(removal.Parents) > 0 && removal.Parents[0] == parent {
						covered = true
					}
				}
				if !covered {
					t.Errorf("%s: no removal rejects a dynamic %q block for %s", target, parent, field.Name)
				}
			}
		}
	}
}
