package gamestats

var embeddedGameStatsJSON []byte

// SetEmbeddedGameStatsJSON is called from internal/assets, which embeds the shipped catalog.
func SetEmbeddedGameStatsJSON(b []byte) {
	embeddedGameStatsJSON = append([]byte(nil), b...)
}
