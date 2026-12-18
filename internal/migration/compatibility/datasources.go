package compatibility

// DataSourceRename describes a data source that exists in the target provider
// under a different name with a compatible shape. Only the attributes listed
// here are verified to read the same values, so a consumer of any other
// attribute cannot be rewritten safely.
type DataSourceRename struct {
	To         string
	Attributes []string
}

var dataSourceRenames = map[string]DataSourceRename{
	// Both expose id and a set of {id, name} objects named acls, and neither
	// accepts arguments.
	"fastly_compute_acls": {To: "fastly_acls", Attributes: []string{"id", "acls"}},
}

// DataSourceRename reports the target data source that replaces legacy.
func (r *Registry) DataSourceRename(legacy string) (DataSourceRename, bool) {
	rename, ok := dataSourceRenames[legacy]
	return rename, ok
}

// DataSourceRenames returns every verified data source rename keyed by legacy type.
func (r *Registry) DataSourceRenames() map[string]string {
	renames := make(map[string]string, len(dataSourceRenames))
	for legacy, rename := range dataSourceRenames {
		renames[legacy] = rename.To
	}
	return renames
}
