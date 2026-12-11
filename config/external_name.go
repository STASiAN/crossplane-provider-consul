package config

import "github.com/crossplane/upjet/v2/pkg/config"

// ExternalNameConfigs contains all external name configurations for this
// provider. This map also acts as the include list: only the Terraform
// resources listed here are generated. The provider starts with the resources
// that are in use and grows on demand.
//
// Consul assigns the identifiers of ACL objects (UUIDs), so the object is
// created first and its ID is recorded afterwards. To adopt an existing
// object, set the crossplane.io/external-name annotation to its ID.
var ExternalNameConfigs = map[string]config.ExternalName{
	// The policy ID. Policy names are unique: creating a policy whose name
	// is taken fails, so adopt the existing one instead.
	"consul_acl_policy": config.IdentifierFromProvider,
	// The token's accessor ID (not its secret).
	"consul_acl_token": config.IdentifierFromProvider,
}

// ExternalNameConfigurations applies all external name configs listed in the
// table ExternalNameConfigs.
func ExternalNameConfigurations() config.ResourceOption {
	return func(r *config.Resource) {
		if e, ok := ExternalNameConfigs[r.Name]; ok {
			r.ExternalName = e
		}
	}
}

// ExternalNameConfigured returns the list of all resources whose external name
// is configured manually.
func ExternalNameConfigured() []string {
	l := make([]string, 0, len(ExternalNameConfigs))
	for name := range ExternalNameConfigs {
		// $ is added to match the exact string since the format is regex.
		l = append(l, name+"$")
	}
	return l
}
