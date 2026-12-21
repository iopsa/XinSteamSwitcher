package gamestats

import "sync"

// Service exposes Steam game-stats (CS2) collection to the UI. It is the
// Steam-only successor of the game-stats slice of the old generic
// BasicService; on-disk cache formats are unchanged.
type Service struct {
	gameStatsActiveMu       sync.RWMutex
	gameStatsActivePlatform string
}

func NewService() *Service { return &Service{} }
