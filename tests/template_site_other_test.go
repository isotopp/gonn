//go:build !darwin

package tests

import "testing"

// templateSite is only used on macOS, where gonn init writes out its
// preallocated cycbuff; see template_site_darwin_test.go.
var templateSite struct{ dir string }

// cloneTemplateSite reports false: the caller runs gonn init. On Linux,
// fallocate reserves the cycbuff's blocks without writing them.
func cloneTemplateSite(t *testing.T, binary, siteDir string) bool { return false }
