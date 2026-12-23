package config

import (
	"testing"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"

	"github.com/STASiAN/crossplane-provider-consul/internal/tfprovider"
)

func TestProviderConfiguresEveryResource(t *testing.T) {
	for name, pc := range map[string]func() *ujconfig.Provider{
		"cluster":    GetProvider,
		"namespaced": GetProviderNamespaced,
	} {
		t.Run(name, func(t *testing.T) {
			resources := pc().Resources
			if len(resources) != len(ExternalNameConfigs) {
				t.Fatalf("got %d resources, want %d", len(resources), len(ExternalNameConfigs))
			}
			if len(groupKindMap) != len(ExternalNameConfigs) {
				t.Fatalf("got %d group/kind entries, want %d", len(groupKindMap), len(ExternalNameConfigs))
			}
			for tf, gk := range groupKindMap {
				r, ok := resources[tf]
				if !ok {
					t.Errorf("%s is not configured", tf)
					continue
				}
				if r.UseAsync {
					t.Errorf("%s: must be synchronous, or a restart during creation loses the ID", tf)
				}
				if r.ShortGroup != gk.group || r.Kind != gk.kind {
					t.Errorf("%s: got %s/%s, want %s/%s", tf, r.ShortGroup, r.Kind, gk.group, gk.kind)
				}
			}
		})
	}
}

// TestResourcesAreServedByTheEmbeddedProvider guards against a Terraform
// provider upgrade dropping or renaming a configured resource.
func TestResourcesAreServedByTheEmbeddedProvider(t *testing.T) {
	sdk := tfprovider.SDK()
	for name := range ExternalNameConfigs {
		if sdk.ResourcesMap[name] == nil {
			t.Errorf("Terraform resource %s is not served by the embedded provider", name)
		}
	}
}

func TestReferences(t *testing.T) {
	resources := GetProviderNamespaced().Resources
	for res, want := range referenceMap {
		r, ok := resources[res]
		if !ok {
			t.Fatalf("resource %s is not configured", res)
		}
		if len(r.References) != len(want) {
			t.Errorf("%s: got %d references, want %d", res, len(r.References), len(want))
		}
		for arg, target := range want {
			ref := r.References[arg]
			if ref.TerraformName != target {
				t.Errorf("%s.%s: got reference to %q, want %q", res, arg, ref.TerraformName, target)
			}
			if ref.Extractor != extractName {
				t.Errorf("%s.%s: got extractor %q, want %q", res, arg, ref.Extractor, extractName)
			}
		}
	}
}

func TestTokenSecretIsSensitive(t *testing.T) {
	r := GetProviderNamespaced().Resources[tfprovider.ACLToken]
	s, ok := r.TerraformResource.Schema["secret_id"]
	if !ok {
		t.Fatal("consul_acl_token has no secret_id attribute")
	}
	if !s.Sensitive || !s.Computed {
		t.Errorf("secret_id: got sensitive %t, computed %t, want both", s.Sensitive, s.Computed)
	}
}
