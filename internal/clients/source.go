package clients

import "github.com/pkg/errors"

// sourceSecret is the only credentials source of a namespaced ProviderConfig.
const sourceSecret = "Secret"

const errNamespacedSource = "credentials source %q is not allowed in a namespaced ProviderConfig: only %q is; use a ClusterProviderConfig for the others"

// checkNamespacedSource returns an error unless the credentials of a
// namespaced ProviderConfig come from a Secret.
//
// A namespaced ProviderConfig is written by the users of a namespace. The
// Environment and Filesystem sources read from the provider's own pod, so
// they would let such a user point the provider at its environment and its
// files, e.g. at /dev/zero, which is read until the pod runs out of memory.
// The Secret is read from the namespace of the ProviderConfig.
func checkNamespacedSource[S ~string](source S) error {
	if string(source) != sourceSecret {
		return errors.Errorf(errNamespacedSource, string(source), sourceSecret)
	}
	return nil
}
