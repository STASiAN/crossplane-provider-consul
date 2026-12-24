# crossplane-provider-consul

`crossplane-provider-consul` is a [Crossplane](https://crossplane.io/) provider
for [HashiCorp Consul](https://www.consul.io/). It is built with
[Upjet](https://github.com/crossplane/upjet) code generation from the
[hashicorp/consul](https://registry.terraform.io/providers/hashicorp/consul/latest)
Terraform provider (v2.24.0), which runs embedded in the controller (upjet
no-fork mode through the Terraform Plugin SDKv2): no Terraform CLI is involved
at runtime.

The provider starts with the resources that are in use — ACL policies and ACL
tokens — and grows on demand (see [Adding resources](#adding-resources)).

## Installation

Install the provider with Crossplane v2.x:

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: crossplane-provider-consul
spec:
  package: xpkg.upbound.io/stasian/crossplane-provider-consul:v0.1.1
```

## Configuration

Create a credentials secret and a `ProviderConfig` (namespaced),
`ClusterProviderConfig` or, for the cluster-scoped kinds, a cluster-scoped
`ProviderConfig`. The credentials are a JSON object whose keys mirror the
Terraform provider attributes:

| Key | Required | Meaning |
| --- | --- | --- |
| `address` | yes | `host:port` of the Consul HTTP API |
| `scheme` | | `http` or `https`; defaults to `http`, which sends the token in clear text |
| `datacenter` | | datacenter, defaults to the agent's |
| `token` | | ACL token; needs `acl = "write"` to manage ACLs |
| `http_auth` | | `user[:password]` for HTTP basic auth |
| `ca_pem` | | PEM CA certificate to verify the server with |
| `cert_pem`, `key_pem` | | client certificate and key for mTLS |
| `insecure_https` | | skip TLS verification (`true`/`false`); exposes the token to whoever can intercept the connection |
| `namespace` | | Consul Enterprise namespace |

Other keys are ignored. The file-based TLS attributes (`ca_file`, `cert_file`,
`key_file`, `ca_path`) are not passed on; use the `*_pem` ones.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: consul-creds
  namespace: crossplane-system
type: Opaque
stringData:
  credentials: |
    {
      "address": "consul.example.com:443",
      "scheme": "https",
      "datacenter": "dc1",
      "token": "<acl token>"
    }
---
apiVersion: consul.m.crossplane.io/v1beta1
kind: ProviderConfig
metadata:
  name: default
  namespace: crossplane-system
spec:
  credentials:
    source: Secret
    secretRef:
      name: consul-creds
      key: credentials
```

## Resources

The kinds live in `acl.consul.m.crossplane.io` (namespaced, Crossplane v2
style) and `acl.consul.crossplane.io` (cluster-scoped, legacy):

| Kind | Terraform resource | External name |
| --- | --- | --- |
| `Policy` | `consul_acl_policy` | policy ID |
| `Token` | `consul_acl_token` | token accessor ID |

```yaml
apiVersion: acl.consul.m.crossplane.io/v1alpha1
kind: Policy
metadata:
  name: victoriametrics-ro
  namespace: crossplane-system
spec:
  forProvider:
    name: victoriametrics_ro
    description: Victoriametrics token read only policy
    rules: |
      agent_prefix "" {
        policy = "read"
      }
  providerConfigRef:
    name: default
    kind: ProviderConfig
---
apiVersion: acl.consul.m.crossplane.io/v1alpha1
kind: Token
metadata:
  name: victoriametrics
  namespace: crossplane-system
spec:
  forProvider:
    description: victoriametrics
    local: true
    policiesRefs:
      - name: victoriametrics-ro
  providerConfigRef:
    name: default
    kind: ProviderConfig
  writeConnectionSecretToRef:
    name: consul-token-victoriametrics
```

See [`examples/`](examples/) for more.

### Token secrets

The Terraform resource does not keep the token's secret in its state (in
Terraform it is read with the `consul_acl_token_secret_id` data source). The
embedded provider adds a computed, sensitive `secret_id` attribute to
`consul_acl_token` that is read through that data source after every create,
read and update. Upjet publishes it as the connection detail
`attribute.secret_id`, so `writeConnectionSecretToRef` puts the token in a
Secret. Reading the secret needs `acl = "write"` for the provider's token.

Do not run the provider with `--debug` in production: the debug log of a
`Token` with a pending change that needs the token to be replaced (`local`,
`expirationTime`, ...) can include the secret.

### References

`Token` links policies by name. `spec.forProvider.policies` takes names
directly (e.g. the built-in `global-management`), while
`policiesRefs`/`policiesSelector` resolve them from `Policy` objects: the
reference extracts the policy's `spec.forProvider.name`, not its ID.

### External names and adoption

Consul assigns the identifiers of ACL objects, so both kinds create the object
first and record its ID as the external name. To adopt an object that already
exists (e.g. one managed with Terraform so far), set the
`crossplane.io/external-name` annotation to its ID — the policy ID, or the
token's accessor ID:

```bash
consul acl policy read -name victoriametrics_ro   # ID
consul acl token list                              # AccessorID
```

Without the annotation a `Policy` whose name is taken fails to be created
(policy names are unique), and a `Token` is created anew.

The ID must be a UUID; anything else, such as the `self` alias of the token a
request is made with, is rejected. Note that adopting a `Token` publishes its
secret as a connection detail and lets the resource change and delete it: the
permission to create `Token` and `Policy` objects for a ProviderConfig amounts
to ACL administration of that Consul cluster, including its existing tokens.

### Failure behaviour

Both kinds are reconciled synchronously, so the ID Consul assigns is recorded
as part of the creation and a restart of the provider in between does not
create a second token.

Consul answers `ACL not found` both for a missing object and for a request with
a revoked or expired token. When an object looks missing, the provider checks
its own token first: if that is not valid, the resource reports `Synced=False`
instead of being recreated or, on deletion, considered gone.

## Adding resources

Every Terraform resource of the provider is available to be generated:

1. Add it to `ExternalNameConfigs` in [`config/external_name.go`](config/external_name.go)
   with its ID format, and its group and kind to
   [`config/groups.go`](config/groups.go).
2. Wire name arguments to other kinds in
   [`config/references.go`](config/references.go) if needed.
3. Run `make generate` and add an example under `examples/`.

## Development

```bash
make submodules   # initialize the build submodule
make generate     # regenerate APIs/controllers from the Terraform schema
make build        # build binaries and packages
make test         # unit tests
make run          # run the controller out-of-cluster against $KUBECONFIG
```

The embedded Terraform provider is pinned in `go.mod`
(`github.com/hashicorp/terraform-provider-consul`, a pseudo-version of the
`v2.24.0` tag, because the upstream module path has no `/v2` suffix) and must
match `TERRAFORM_PROVIDER_VERSION` in the [`Makefile`](Makefile), from which
`config/schema.json` is generated.

## Releasing

Push a `v*` tag; the [`publish`](.github/workflows/publish.yml) workflow builds
the multi-arch package, pushes it to
`xpkg.upbound.io/stasian/crossplane-provider-consul` with the `XPKG_ACCESS_ID`
and `XPKG_TOKEN` secrets (an Upbound robot) and creates the GitHub release.
To publish a locally built release with the Upbound CLI instead:

```bash
make -j2 build.all PLATFORMS="linux_amd64 linux_arm64"
up xpkg push xpkg.upbound.io/stasian/crossplane-provider-consul:<tag> \
  -f _output/xpkg/linux_amd64/crossplane-provider-consul-<tag>.xpkg,_output/xpkg/linux_arm64/crossplane-provider-consul-<tag>.xpkg
```

## Licensing

crossplane-provider-consul is under the Apache 2.0 license.
