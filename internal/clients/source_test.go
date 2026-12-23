package clients

import "testing"

func TestCheckNamespacedSource(t *testing.T) {
	type source string
	for s, allowed := range map[source]bool{
		"Secret":           true,
		"Filesystem":       false,
		"Environment":      false,
		"InjectedIdentity": false,
		"None":             false,
		"":                 false,
		"secret":           false,
	} {
		err := checkNamespacedSource(s)
		if allowed && err != nil {
			t.Errorf("source %q: got error %v, want none", s, err)
		}
		if !allowed && err == nil {
			t.Errorf("source %q: got no error, want one", s)
		}
	}
}
