package config

import "github.com/crossplane/upjet/v2/pkg/config"

const (
	tfACLPolicy = "consul_acl_policy"

	// extractName extracts the `name` parameter of the referenced resource
	// instead of its external name (the ID): Consul ACL tokens link policies
	// by name.
	extractName = `github.com/crossplane/upjet/v2/pkg/resource.ExtractParamPath("name",false)`
)

// referenceMap lists, per resource and argument, the resource whose name the
// argument holds. Upjet generates a *Refs and a *Selector field for each of
// them.
var referenceMap = map[string]map[string]string{
	"consul_acl_token": {
		"policies": tfACLPolicy,
	},
}

// References wires the name arguments of every resource to the resources they
// identify.
func References() config.ResourceOption {
	return func(r *config.Resource) {
		for arg, target := range referenceMap[r.Name] {
			if _, ok := r.TerraformResource.Schema[arg]; !ok {
				continue
			}
			r.References[arg] = config.Reference{TerraformName: target, Extractor: extractName}
		}
	}
}
