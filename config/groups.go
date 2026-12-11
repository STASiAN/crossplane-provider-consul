package config

import "github.com/crossplane/upjet/v2/pkg/config"

// groupKind is the API group (below the root group) and the kind of a
// resource.
type groupKind struct {
	group string
	kind  string
}

// groupKindMap places the resources into API groups by Consul area, below
// consul.crossplane.io (cluster-scoped) and consul.m.crossplane.io
// (namespaced).
var groupKindMap = map[string]groupKind{
	"consul_acl_policy": {"acl", "Policy"},
	"consul_acl_token":  {"acl", "Token"},
}

// GroupKindOverrides sets the API group and kind of every resource.
func GroupKindOverrides() config.ResourceOption {
	return func(r *config.Resource) {
		if gk, ok := groupKindMap[r.Name]; ok {
			r.ShortGroup = gk.group
			r.Kind = gk.kind
		}
	}
}
