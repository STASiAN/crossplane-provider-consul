package clients

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestProviderConfiguration(t *testing.T) {
	cases := map[string]struct {
		creds   map[string]any
		want    map[string]any
		wantErr bool
	}{
		"Full": {
			creds: map[string]any{
				"address":        " consul.example.com:443 ",
				"scheme":         "https",
				"datacenter":     "dc1",
				keyToken:         "s3cr3t",
				"ca_pem":         "-----BEGIN CERTIFICATE-----\n",
				"insecure_https": "false",
				"ca_file":        "/ignored",
				"unknown":        "ignored",
			},
			want: map[string]any{
				"address":        "consul.example.com:443",
				"scheme":         "https",
				"datacenter":     "dc1",
				keyToken:         "s3cr3t",
				"ca_pem":         "-----BEGIN CERTIFICATE-----\n",
				"insecure_https": false,
			},
		},
		"InsecureBool": {
			creds: map[string]any{"address": "127.0.0.1:8500", "insecure_https": true},
			want:  map[string]any{"address": "127.0.0.1:8500", "insecure_https": true},
		},
		"MissingAddress": {
			creds:   map[string]any{keyToken: "s3cr3t"},
			wantErr: true,
		},
		"WrongType": {
			creds:   map[string]any{"address": "127.0.0.1:8500", keyToken: []any{"x"}},
			wantErr: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := providerConfiguration(tc.creds)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got error %v, want error: %t", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("providerConfiguration(...): -want, +got:\n%s", diff)
			}
		})
	}
}

func TestConfigureSDKProvider(t *testing.T) {
	p, err := configureSDKProvider(t.Context(), map[string]any{"address": "127.0.0.1:8500", keyToken: "s3cr3t"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Meta() == nil {
		t.Fatal("the configured provider has no meta")
	}
}
