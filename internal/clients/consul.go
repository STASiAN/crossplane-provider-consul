package clients

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	tfsdk "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/upjet/v2/pkg/terraform"

	clusterv1beta1 "github.com/STASiAN/crossplane-provider-consul/apis/cluster/v1beta1"
	namespacedv1beta1 "github.com/STASiAN/crossplane-provider-consul/apis/namespaced/v1beta1"
	"github.com/STASiAN/crossplane-provider-consul/internal/tfprovider"
)

const (
	// error messages
	errNoProviderConfig     = "no providerConfigRef provided"
	errGetProviderConfig    = "cannot get referenced ProviderConfig"
	errTrackUsage           = "cannot track ProviderConfig usage"
	errExtractCredentials   = "cannot extract credentials"
	errUnmarshalCredentials = "cannot unmarshal consul credentials as JSON"
	errConfigureProvider    = "cannot configure the Consul Terraform provider"
	errMissingAddress       = "the credentials do not set the required `address`"
	errCredentialType       = "credentials attribute %q must be a string, a number or a boolean, not %T"

	// Consul Terraform provider configuration attribute names.
	keyAddress       = "address"
	keyInsecureHTTPS = "insecure_https"
	keyToken         = "token"
)

// stringKeys are the string attributes of the Consul Terraform provider that
// the credentials may set. The file-based TLS attributes (ca_file, cert_file,
// key_file, ca_path) are left out: the provider runs in a pod, so the PEM
// attributes are the way to pass certificates.
var stringKeys = []string{
	keyAddress,   // host:port of the Consul HTTP API, required
	"scheme",     // http or https
	"datacenter", // defaults to the datacenter of the agent
	keyToken,     // ACL token, needs acl:write to manage ACLs
	"http_auth",  // user[:password] for HTTP basic auth
	"ca_pem",     // CA certificate to verify the server with
	"cert_pem",   // client certificate for mTLS
	"key_pem",    // client key for mTLS
	"namespace",  // Consul Enterprise namespace
}

// TerraformSetupBuilder builds Terraform a terraform.SetupFn function which
// returns Terraform provider setup configuration
func TerraformSetupBuilder(version, providerSource, providerVersion string) terraform.SetupFn {
	providers := &providerCache{providers: map[[sha256.Size]byte]*sdkschema.Provider{}}

	return func(ctx context.Context, client client.Client, mg resource.Managed) (terraform.Setup, error) {
		ps := terraform.Setup{
			Version: version,
			Requirement: terraform.ProviderRequirement{
				Source:  providerSource,
				Version: providerVersion,
			},
		}

		pcSpec, err := resolveProviderConfig(ctx, client, mg)
		if err != nil {
			return terraform.Setup{}, errors.Wrap(err, "cannot resolve provider config")
		}

		data, err := resource.CommonCredentialExtractor(ctx, pcSpec.Credentials.Source, client, pcSpec.Credentials.CommonCredentialSelectors)
		if err != nil {
			return ps, errors.Wrap(err, errExtractCredentials)
		}
		creds := map[string]any{}
		if err := json.Unmarshal(data, &creds); err != nil {
			return ps, errors.Wrap(err, errUnmarshalCredentials)
		}

		ps.Configuration, err = providerConfiguration(creds)
		if err != nil {
			return ps, err
		}

		// The SDKv2 resources take the configured Consul client as the
		// provider meta.
		sdk, err := providers.get(ctx, ps.Configuration)
		if err != nil {
			return ps, errors.Wrap(err, errConfigureProvider)
		}
		ps.Meta = sdk.Meta()
		return ps, nil
	}
}

// providerConfiguration maps the credentials to the Consul Terraform provider
// configuration. `address` is required; see stringKeys for the others.
// insecure_https is a boolean, which may be given as a string, e.g. from a
// Secret's stringData. Unknown keys are ignored.
func providerConfiguration(creds map[string]any) (map[string]any, error) {
	cfg := map[string]any{}
	for _, k := range stringKeys {
		v, ok := creds[k]
		if !ok || v == nil {
			continue
		}
		s, err := stringValue(k, v)
		if err != nil {
			return nil, err
		}
		if s != "" {
			cfg[k] = s
		}
	}
	if _, ok := cfg[keyAddress]; !ok {
		return nil, errors.New(errMissingAddress)
	}
	switch v := creds[keyInsecureHTTPS].(type) {
	case bool:
		cfg[keyInsecureHTTPS] = v
	case string:
		cfg[keyInsecureHTTPS] = strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return cfg, nil
}

// stringValue returns the string form of a scalar credentials value.
func stringValue(key string, v any) (string, error) {
	switch t := v.(type) {
	case string:
		// Secrets and certificates are taken verbatim.
		if key == keyAddress {
			return strings.TrimSpace(t), nil
		}
		return t, nil
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(t), nil
	default:
		return "", errors.Errorf(errCredentialType, key, v)
	}
}

// providerCache keeps one configured SDKv2 provider per provider
// configuration, so that the Consul client (and its HTTP connection pool) is
// reused across reconciliations.
type providerCache struct {
	mu        sync.Mutex
	providers map[[sha256.Size]byte]*sdkschema.Provider
}

func (c *providerCache) get(ctx context.Context, cfg map[string]any) (*sdkschema.Provider, error) {
	key, err := configurationKey(cfg)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.providers[key]; ok {
		return p, nil
	}
	p, err := configureSDKProvider(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c.providers[key] = p
	return p, nil
}

// configureSDKProvider returns a new SDKv2 provider configured with cfg.
// Configuring does not call the Consul API.
func configureSDKProvider(ctx context.Context, cfg map[string]any) (*sdkschema.Provider, error) {
	p := tfprovider.SDK()
	if diags := p.Configure(ctx, tfsdk.NewResourceConfigRaw(cfg)); diags.HasError() {
		msgs := make([]string, 0, len(diags))
		for _, d := range diags {
			msgs = append(msgs, strings.TrimSpace(d.Summary+" "+d.Detail))
		}
		return nil, errors.New(strings.Join(msgs, "; "))
	}
	return p, nil
}

// configurationKey is a digest of the provider configuration.
func configurationKey(cfg map[string]any) ([sha256.Size]byte, error) {
	// The keys of a marshaled map are sorted.
	b, err := json.Marshal(cfg)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	return sha256.Sum256(b), nil
}

func toSharedPCSpec(pc *clusterv1beta1.ProviderConfig) (*namespacedv1beta1.ProviderConfigSpec, error) {
	if pc == nil {
		return nil, nil
	}
	data, err := json.Marshal(pc.Spec)
	if err != nil {
		return nil, err
	}

	var mSpec namespacedv1beta1.ProviderConfigSpec
	err = json.Unmarshal(data, &mSpec)
	return &mSpec, err
}

func resolveProviderConfig(ctx context.Context, crClient client.Client, mg resource.Managed) (*namespacedv1beta1.ProviderConfigSpec, error) {
	switch managed := mg.(type) {
	case resource.LegacyManaged: //nolint:staticcheck // still handling cluster-scoped behavior
		return resolveLegacy(ctx, crClient, managed)
	case resource.ModernManaged:
		return resolveModern(ctx, crClient, managed)
	default:
		return nil, errors.New("resource is not a managed resource")
	}
}

func resolveLegacy(ctx context.Context, client client.Client, mg resource.LegacyManaged) (*namespacedv1beta1.ProviderConfigSpec, error) { //nolint:staticcheck // still handling cluster-scoped behavior
	configRef := mg.GetProviderConfigReference()
	if configRef == nil {
		return nil, errors.New(errNoProviderConfig)
	}
	pc := &clusterv1beta1.ProviderConfig{}
	if err := client.Get(ctx, types.NamespacedName{Name: configRef.Name}, pc); err != nil {
		return nil, errors.Wrap(err, errGetProviderConfig)
	}

	t := resource.NewLegacyProviderConfigUsageTracker(client, &clusterv1beta1.ProviderConfigUsage{})
	if err := t.Track(ctx, mg); err != nil {
		return nil, errors.Wrap(err, errTrackUsage)
	}

	return toSharedPCSpec(pc)
}

func resolveModern(ctx context.Context, crClient client.Client, mg resource.ModernManaged) (*namespacedv1beta1.ProviderConfigSpec, error) {
	configRef := mg.GetProviderConfigReference()
	if configRef == nil {
		return nil, errors.New(errNoProviderConfig)
	}

	pcRuntimeObj, err := crClient.Scheme().New(namespacedv1beta1.SchemeGroupVersion.WithKind(configRef.Kind))
	if err != nil {
		return nil, errors.Wrap(err, "unknown GVK for ProviderConfig")
	}
	pcObj, ok := pcRuntimeObj.(client.Object)
	if !ok {
		// This indicates a programming error, types are not properly generated
		return nil, errors.New(" is not an Object")
	}

	// Namespace will be ignored if the PC is a cluster-scoped type
	if err := crClient.Get(ctx, types.NamespacedName{Name: configRef.Name, Namespace: mg.GetNamespace()}, pcObj); err != nil {
		return nil, errors.Wrap(err, errGetProviderConfig)
	}

	var pcSpec namespacedv1beta1.ProviderConfigSpec
	pcu := &namespacedv1beta1.ProviderConfigUsage{}
	switch pc := pcObj.(type) {
	case *namespacedv1beta1.ProviderConfig:
		pcSpec = pc.Spec
		if err := checkNamespacedSource(pcSpec.Credentials.Source); err != nil {
			return nil, err
		}
		if pcSpec.Credentials.SecretRef != nil {
			pcSpec.Credentials.SecretRef.Namespace = mg.GetNamespace()
		}
	case *namespacedv1beta1.ClusterProviderConfig:
		pcSpec = pc.Spec
	default:
		return nil, errors.New("unknown provider config type")
	}
	t := resource.NewProviderConfigUsageTracker(crClient, pcu)
	if err := t.Track(ctx, mg); err != nil {
		return nil, errors.Wrap(err, errTrackUsage)
	}
	return &pcSpec, nil
}
