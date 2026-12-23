//go:build !windows

package platform

// longPathName is a no-op outside Windows, where 8.3 short names do not
// exist; symlink resolution in canonicalForCompare still applies.
func longPathName(p string) string { return p }
