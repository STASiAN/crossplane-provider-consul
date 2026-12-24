// Package tfprovider embeds the HashiCorp Consul Terraform provider.
//
// The upstream provider is a Terraform Plugin SDKv2 provider. It is used as
// is, with two exceptions:
//   - consul_acl_token gets a computed, sensitive `secret_id` attribute (see
//     withSecretID), which upjet publishes as a connection detail;
//   - the ACL resources do not take an invalid provider token for a missing
//     object (see withTokenCheck);
//   - the ACL resources only accept a UUID as the ID of an object (see
//     withIDCheck).
package tfprovider

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-consul/consul"
	"github.com/pkg/errors"
)

const (
	// ACLPolicy is the Terraform name of the ACL policy resource.
	ACLPolicy = "consul_acl_policy"
	// ACLToken is the Terraform name of the ACL token resource.
	ACLToken = "consul_acl_token"
	// aclTokenSecretID is the data source that reads the secret of a token.
	aclTokenSecretID = "consul_acl_token_secret_id"

	attrSecretID   = "secret_id"
	attrAccessorID = "accessor_id"
	attrNamespace  = "namespace"
	attrPartition  = "partition"
)

// SDK returns a new, unconfigured instance of the Consul SDKv2 provider.
// The upstream provider does not take a version.
func SDK() *schema.Provider {
	p := consul.Provider()
	if r, ok := p.ResourcesMap[ACLToken]; ok {
		if ds, ok := p.DataSourcesMap[aclTokenSecretID]; ok {
			withSecretID(r, ds)
		}
	}
	for _, name := range []string{ACLPolicy, ACLToken} {
		if r, ok := p.ResourcesMap[name]; ok {
			withTokenCheck(r)
			// Outermost, so that no request is made for an invalid ID.
			withIDCheck(r)
		}
	}
	return p
}

// uuidRE matches the IDs Consul assigns to ACL policies and tokens.
var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// checkID returns an error if id is not the UUID of an ACL object.
func checkID(id string) error {
	if !uuidRE.MatchString(id) {
		return errors.Errorf("%q is not the ID of an ACL object: a UUID is expected", id)
	}
	return nil
}

// withIDCheck makes Read, Update and Delete fail for an ID that is not a
// UUID.
//
// The ID is the crossplane.io/external-name annotation, which a user sets
// freely to adopt an object, and upstream puts it into the request path as it
// is. /v1/acl/token/self is an endpoint of its own that answers with the
// token of the request, i.e. the provider's own token: a Token named "self"
// would publish the secret of the provider's token as a connection detail.
func withIDCheck(r *schema.Resource) {
	wrap := func(fn func(*schema.ResourceData, any) error) func(*schema.ResourceData, any) error {
		if fn == nil {
			return nil
		}
		return func(d *schema.ResourceData, meta any) error {
			if id := d.Id(); id != "" {
				if err := checkID(id); err != nil {
					return err
				}
			}
			return fn(d, meta)
		}
	}
	r.Read = wrap(r.Read)     //nolint:staticcheck // the upstream resources use the deprecated CRUD functions
	r.Update = wrap(r.Update) //nolint:staticcheck // see above
	r.Delete = wrap(r.Delete) //nolint:staticcheck // see above
}

// withTokenCheck makes a read fail, instead of reporting the object as
// missing, when the provider's own ACL token is not valid.
//
// Consul answers "ACL not found" both for a missing object and for a request
// made with an unknown (revoked, expired) token, and the upstream read takes
// either for a missing object. Crossplane would then try to create the object
// again and, worse, consider a deleted one gone: the managed resource would
// disappear while the ACL token stays valid in Consul.
func withTokenCheck(r *schema.Resource) {
	read := r.Read                                          //nolint:staticcheck // the upstream resources use the deprecated CRUD functions
	r.Read = func(d *schema.ResourceData, meta any) error { //nolint:staticcheck // see above
		id := d.Id()
		if err := read(d, meta); err != nil {
			return err
		}
		if id == "" || d.Id() != "" {
			return nil
		}
		return errors.Wrapf(checkToken(meta), "cannot tell whether %q exists: the ACL token of the provider is not usable", id)
	}
}

// checkToken returns an error if Consul does not accept the ACL token the
// provider is configured with.
func checkToken(meta any) error {
	cfg, ok := meta.(*consul.Config)
	if !ok {
		return errors.Errorf("unexpected provider meta %T", meta)
	}
	client, err := cfg.Client()
	if err != nil {
		return err
	}
	_, _, err = client.ACL().TokenReadSelf(nil)
	return err
}

// withSecretID adds the token's secret to consul_acl_token.
//
// Upstream does not keep the secret in the state and offers the
// consul_acl_token_secret_id data source to read it instead. A Crossplane
// user needs the secret in a Secret to make use of the token, so the
// resource reads it after every read through that data source (unencrypted:
// no pgp_key) into a computed, sensitive attribute.
func withSecretID(r, ds *schema.Resource) {
	r.Schema[attrSecretID] = &schema.Schema{
		Type:        schema.TypeString,
		Computed:    true,
		Sensitive:   true,
		Description: "The secret ID of the token, read with the consul_acl_token_secret_id data source.",
	}

	// Create and Update end with the upstream read function itself, not with
	// r.Read, so every operation that leaves a token behind is wrapped.
	r.Create = setSecretIDAfter(r.Create, ds) //nolint:staticcheck // the upstream resource uses the deprecated CRUD functions
	r.Read = setSecretIDAfter(r.Read, ds)     //nolint:staticcheck // see above
	r.Update = setSecretIDAfter(r.Update, ds) //nolint:staticcheck // see above
}

// setSecretIDAfter runs fn and then, if the token exists, reads its secret.
func setSecretIDAfter(fn func(*schema.ResourceData, any) error, ds *schema.Resource) func(*schema.ResourceData, any) error {
	return func(d *schema.ResourceData, meta any) error {
		if err := fn(d, meta); err != nil {
			return err
		}
		if d.Id() == "" {
			// The token does not exist (any more).
			return nil
		}
		secret, err := readSecretID(ds, d, meta)
		if err != nil {
			return err
		}
		return d.Set(attrSecretID, secret)
	}
}

// readSecretID reads the secret of the token d stands for through the
// consul_acl_token_secret_id data source.
func readSecretID(ds *schema.Resource, d *schema.ResourceData, meta any) (string, error) {
	// Never ask for the secret of anything but a token named by its accessor
	// ID (see withIDCheck).
	if err := checkID(d.Id()); err != nil {
		return "", err
	}
	data := ds.TestResourceData()
	for _, k := range []string{attrNamespace, attrPartition} {
		if v, ok := d.GetOk(k); ok {
			if err := data.Set(k, v); err != nil {
				return "", err
			}
		}
	}
	if err := data.Set(attrAccessorID, d.Id()); err != nil {
		return "", err
	}
	if err := ds.Read(data, meta); err != nil { //nolint:staticcheck // the upstream data source uses the deprecated Read function
		return "", err
	}
	s, _ := data.Get(attrSecretID).(string)
	return s, nil
}
