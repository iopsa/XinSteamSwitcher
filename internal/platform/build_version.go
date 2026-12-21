package platform

import (
	buildinfo "XinSteamSwitcher/build"
)

func appVersionFromBuildConfig() string {
	return buildinfo.Version()
}
