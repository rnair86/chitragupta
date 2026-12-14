package sandbox

import (
	"slices"
	"testing"
)

// Without execve rewriting it, the first of two entries with one name wins, so the sandbox's
// variables have to replace the host's rather than follow them.
func TestPassThroughEnvironmentReplacesProxyVariables(t *testing.T) {
	got := mergedEnvironment([]string{"PATH=/bin", "HTTP_PROXY=http://corp:3128", "no_proxy=*", "Https_Proxy=x"},
		[]string{"HTTP_PROXY=p", "HTTPS_PROXY=p", "NO_PROXY="})
	want := []string{"PATH=/bin", "HTTP_PROXY=p", "HTTPS_PROXY=p", "NO_PROXY="}
	if !slices.Equal(got, want) {
		t.Errorf("environment = %q, want %q", got, want)
	}
}
