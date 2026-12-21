package main

import (
	"XinSteamSwitcher/internal/gamestats"

	_ "embed"
)

//go:embed GameStats.json
var embeddedGameStatsJSON []byte

func init() {
	gamestats.SetEmbeddedGameStatsJSON(embeddedGameStatsJSON)
}
