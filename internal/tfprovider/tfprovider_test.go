package tfprovider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const (
	accessorID = "6a1253d2-1785-24fd-91c2-f8e78c745511"
	secretID   = "45a3bd52-07c7-47a4-52fd-0745e0cfe967"

	providerToken = "management"
)

// fakeConsul serves the ACL token endpoints the token resource and the
// secret ID data source use.
func fakeConsul(t *testing.T, exists *bool) *httptest.Server {
	t.Helper()
	token := map[string]any{
		"AccessorID":  accessorID,
		"SecretID":    secretID,
		"Description": "test",
		"Local":       true,
		"Policies":    []map[string]string{{"Name": "global-management"}},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// As Consul does: the same error as for a missing token.
		if r.Header.Get("X-Consul-Token") != providerToken {
			http.Error(w, "ACL not found", http.StatusForbidden)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/acl/token/self":
		case r.Method == http.MethodPut && r.URL.Path == "/v1/acl/token":
			*exists = true
		case r.Method == http.MethodGet && r.URL.Path == "/v1/acl/token/"+accessorID && *exists:
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/acl/token/"):
			http.Error(w, "ACL not found", http.StatusForbidden)
			return
		default:
			http.Error(w, "unexpected request "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(token)
	}))
}

func TestTokenSecretID(t *testing.T) {
	exists := false
	srv := fakeConsul(t, &exists)
	defer srv.Close()

	p := SDK()
	if diags := p.Configure(t.Context(), terraform.NewResourceConfigRaw(map[string]any{
		"address": strings.TrimPrefix(srv.URL, "http://"),
		"scheme":  "http",
		"token":   providerToken,
	})); diags.HasError() {
		t.Fatalf("configure: %v", diags)
	}
	r := p.ResourcesMap[ACLToken]

	d := r.TestResourceData()
	if err := d.Set("description", "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("local", true); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("policies", []any{"global-management"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Create(d, p.Meta()); err != nil { //nolint:staticcheck // the upstream resource uses the deprecated CRUD functions
		t.Fatalf("create: %v", err)
	}
	if d.Id() != accessorID {
		t.Fatalf("got ID %q, want %q", d.Id(), accessorID)
	}
	if got := d.Get(attrSecretID); got != secretID {
		t.Errorf("after create: got secret_id %q, want %q", got, secretID)
	}

	// A token that is gone reads as missing, without asking for its secret.
	exists = false
	if err := r.Read(d, p.Meta()); err != nil { //nolint:staticcheck // see above
		t.Fatalf("read: %v", err)
	}
	if d.Id() != "" {
		t.Errorf("got ID %q for a missing token, want none", d.Id())
	}
}

func TestSecretIDIsSensitive(t *testing.T) {
	s := SDK().ResourcesMap[ACLToken].Schema[attrSecretID]
	if s == nil || !s.Sensitive || !s.Computed || s.Optional || s.Required {
		t.Fatalf("secret_id must be a computed, sensitive attribute: %+v", s)
	}
}

// TestInvalidProviderToken checks that an existing object is not reported as
// missing when Consul rejects the provider's own token.
func TestInvalidProviderToken(t *testing.T) {
	exists := true
	srv := fakeConsul(t, &exists)
	defer srv.Close()

	p := SDK()
	if diags := p.Configure(t.Context(), terraform.NewResourceConfigRaw(map[string]any{
		"address": strings.TrimPrefix(srv.URL, "http://"),
		"scheme":  "http",
		"token":   "revoked",
	})); diags.HasError() {
		t.Fatalf("configure: %v", diags)
	}
	for _, name := range []string{ACLPolicy, ACLToken} {
		d := p.ResourcesMap[name].TestResourceData()
		d.SetId(accessorID)
		if err := p.ResourcesMap[name].Read(d, p.Meta()); err == nil { //nolint:staticcheck // the upstream resources use the deprecated CRUD functions
			t.Errorf("%s: read with a revoked token succeeded, want an error", name)
		}
	}
}

// TestInvalidID checks that an ID that is not a UUID, such as the "self"
// alias of the provider's own token, is rejected before any request is made.
func TestInvalidID(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"AccessorID": accessorID, "SecretID": secretID, "ID": accessorID})
	}))
	defer srv.Close()

	p := SDK()
	if diags := p.Configure(t.Context(), terraform.NewResourceConfigRaw(map[string]any{
		"address": strings.TrimPrefix(srv.URL, "http://"),
		"scheme":  "http",
		"token":   providerToken,
	})); diags.HasError() {
		t.Fatalf("configure: %v", diags)
	}
	for _, name := range []string{ACLPolicy, ACLToken} {
		r := p.ResourcesMap[name]
		for _, id := range []string{"self", "../token/self", accessorID + "/clone", "6a1253d2"} {
			for op, fn := range map[string]func(*schema.ResourceData, any) error{
				"read":   r.Read,   //nolint:staticcheck // the upstream resources use the deprecated CRUD functions
				"update": r.Update, //nolint:staticcheck // see above
				"delete": r.Delete, //nolint:staticcheck // see above
			} {
				d := r.TestResourceData()
				d.SetId(id)
				if err := fn(d, p.Meta()); err == nil {
					t.Errorf("%s: %s of ID %q succeeded, want an error", name, op, id)
				}
				if name == ACLToken {
					if got := d.Get(attrSecretID); got != "" {
						t.Errorf("%s: %s of ID %q set secret_id %q", name, op, id, got)
					}
				}
			}
		}
	}
	if requests != 0 {
		t.Errorf("got %d requests for invalid IDs, want none", requests)
	}
}
