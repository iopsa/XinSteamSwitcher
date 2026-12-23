package platform

var embeddedPlatformsJSON []byte

// SetEmbeddedPlatformsJSON is called from internal/assets, which embeds the shipped catalog.
func SetEmbeddedPlatformsJSON(b []byte) {
	embeddedPlatformsJSON = append([]byte(nil), b...)
}
