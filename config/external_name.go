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
			// Consul assigns the ID, so it is known only once the object
			// exists. Upjet's default asynchronous mode reports the creation
			// as successful before that: if the provider stops in between,
			// the ID is lost, a second Token is created (the first one stays
			// valid and unmanaged) and a Policy hangs in Creating because its
			// name is taken. In synchronous mode the ID is recorded as part
			// of the creation, crossplane-runtime refuses to repeat an
			// unfinished one, and errors show up in the Synced condition.
			// ACL calls are fast, so there is nothing to gain from async.
			r.UseAsync = false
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
