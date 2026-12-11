package tfprovider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const (
	accessorID = "6a1253d2-1785-24fd-91c2-f8e78c745511"
	secretID   = "45a3bd52-07c7-47a4-52fd-0745e0cfe967"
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
		switch {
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
		"token":   "management",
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
