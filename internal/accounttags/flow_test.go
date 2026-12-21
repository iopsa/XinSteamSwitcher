package accounttags

import (
	"path/filepath"
	"testing"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
)

// flowTestEnv scaffolds a temp exeDir + install dir for integration tests.
// Do NOT call t.Parallel() in tests using this — it sets global path singletons.
type flowTestEnv struct {
	t       *testing.T
	exeDir  string
	instDir string
}

func newFlowTestEnv(t *testing.T) *flowTestEnv {
	t.Helper()
	exeDir := t.TempDir()
	instDir := t.TempDir()
	platform.ResetPathSingletonsForTest(exeDir)
	paths.ResetForTest(filepath.Join(exeDir, "XinSteamSwitcher"))
	return &flowTestEnv{t: t, exeDir: exeDir, instDir: instDir}
}
