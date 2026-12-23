package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// canonicalForCompare resolves p as far as the filesystem allows -
// symlinks and Windows junctions on the existing ancestor chain, plus
// 8.3 short names on Windows - so path comparisons cannot be bypassed
// by an alias of the same folder. Lexical comparison alone let a move
// destination that was a junction into the current user-data folder (or
// a short-name spelling of it) pass validation, after which the copy
// merged the tree into itself and cleanup deleted the destination.
func canonicalForCompare(p string) string {
	p = filepath.Clean(strings.TrimSpace(p))
	rest := ""
	cur := p
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
	if resolved, err := filepath.EvalSymlinks(cur); err == nil {
		cur = resolved
	}
	cur = longPathName(cur)
	if rest != "" {
		cur = filepath.Join(cur, rest)
	}
	return filepath.Clean(cur)
}

// canonicalPathWithin is pathWithin on canonicalised paths.
func canonicalPathWithin(child, parent string) bool {
	return pathWithin(canonicalForCompare(child), canonicalForCompare(parent))
}
