package config

import (
	// Note(turkenh): we are importing this to embed provider schema document
	_ "embed"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"

	"github.com/STASiAN/crossplane-provider-consul/internal/tfprovider"
)

const (
	resourcePrefix = "consul"
	modulePath     = "github.com/STASiAN/crossplane-provider-consul"
)

//go:embed schema.json
var providerSchema string

//go:embed provider-metadata.yaml
var providerMetadata string

// GetProvider returns provider configuration
func GetProvider() *ujconfig.Provider {
	return newProvider("consul.crossplane.io")
}

// GetProviderNamespaced returns the namespaced provider configuration
func GetProviderNamespaced() *ujconfig.Provider {
	return newProvider("consul.m.crossplane.io",
		ujconfig.WithExampleManifestConfiguration(ujconfig.ExampleManifestConfiguration{
			ManagedResourceNamespace: "crossplane-system",
		}))
}

func newProvider(rootGroup string, opts ...ujconfig.ProviderOption) *ujconfig.Provider {
	pc := ujconfig.NewProvider([]byte(providerSchema), resourcePrefix, modulePath, []byte(providerMetadata),
		append([]ujconfig.ProviderOption{
			ujconfig.WithRootGroup(rootGroup),
			// No resource goes through the Terraform CLI: every resource is
			// served by the embedded SDKv2 provider.
			ujconfig.WithIncludeList([]string{}),
			ujconfig.WithTerraformProvider(tfprovider.SDK()),
			ujconfig.WithTerraformPluginSDKIncludeList(ExternalNameConfigured()),
			ujconfig.WithFeaturesPackage("internal/features"),
			ujconfig.WithDefaultResourceOptions(
				ExternalNameConfigurations(),
				GroupKindOverrides(),
				References(),
			),
		}, opts...)...)

	pc.ConfigureResources()
	return pc
}
