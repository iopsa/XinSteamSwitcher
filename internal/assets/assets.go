// Package assets holds the JSON catalogs shipped inside the binary: the
// Steam platform descriptor per OS and the game-stats definitions. The
// runtime copies in the user's data folder keep the same file names; only
// the repository copies live here.
package assets

import (
	"runtime"

	"XinSteamSwitcher/internal/gamestats"
	"XinSteamSwitcher/internal/platform"

	_ "embed"
)

//go:embed GameStats.json
var gameStatsJSON []byte

//go:embed Platforms.json
var windowsPlatformsJSON []byte

//go:embed Platforms.linux.json
var linuxPlatformsJSON []byte

//go:embed Platforms.mac.json
var macPlatformsJSON []byte

func init() {
	gamestats.SetEmbeddedGameStatsJSON(gameStatsJSON)
	platform.SetEmbeddedPlatformsJSON(platformsForOS(runtime.GOOS))
}

// platformsForOS must agree with platform.PlatformsFileName: that names
// the file on disk, this decides what seeds it.
func platformsForOS(goos string) []byte {
	switch goos {
	case "windows":
		return windowsPlatformsJSON
	case "darwin":
		return macPlatformsJSON
	default:
		return linuxPlatformsJSON
	}
}
