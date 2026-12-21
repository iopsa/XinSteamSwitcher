package gamestats

import "strings"

type liveAccountIDResolver func(platformKey string) (string, error)

var resolveLiveAccountID liveAccountIDResolver

// SetLiveAccountIDResolver configures how the current signed-in account is resolved per platform (avoids a gamestats<->steam import cycle).
func SetLiveAccountIDResolver(fn liveAccountIDResolver) {
	resolveLiveAccountID = fn
}

func currentLiveAccountID(b *Service, platformKey string) string {
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return ""
	}
	if resolveLiveAccountID != nil {
		if id, err := resolveLiveAccountID(platformKey); err == nil {
			return strings.TrimSpace(id)
		}
	}
	return ""
}
