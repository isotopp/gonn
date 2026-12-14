//go:build !darwin && !linux

package tests

import "testing"

// templateSite is only used on macOS and Linux, which can clone files;
// see template_site_darwin_test.go and template_site_linux_test.go.
var templateSite struct{ dir string }

// cloneTemplateSite reports false: the caller runs gonn init.
func cloneTemplateSite(t *testing.T, binary, siteDir string) bool { return false }
