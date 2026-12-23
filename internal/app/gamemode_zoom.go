package app

import (
	"log/slog"
	"math"
	"sync"

	"XinSteamSwitcher/internal/platform"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// gameModeCSSWidth is the width the UI is scaled to present, in CSS pixels.
//
// The layout needs 720px; 960 keeps a margin above that while making everything
// roughly twice the size on a 1080p handheld, where a 1:1 UI is unusable.
const gameModeCSSWidth = 960

// gameModeZoom scales the UI to the panel it is actually on: a flat 2x would
// leave a 1280-wide Steam Deck with 640 CSS pixels, below the width the layout
// needs. The cap keeps a large TV from magnifying the UI into uselessness.
func gameModeZoom(screenWidth int) float64 {
	if screenWidth <= 0 {
		return 1
	}
	return math.Max(1, math.Min(2, float64(screenWidth)/gameModeCSSWidth))
}

// SetMinSize dispatches synchronously even before the native window exists.
// Wait for the runtime so Run can start the UI loop and the window's screen is
// available for automatic handheld scaling. Reloads must not restore a stale
// startup preference after the user changes it.
func registerInitialInterfaceScale(win application.Window, scale float64) {
	var once sync.Once
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		once.Do(func() { applyInterfaceScale(win, scale) })
	})
}

// Explicit scale applies to the main window. Automatic keeps handheld scaling.
func applyInterfaceScale(win application.Window, scale float64) {
	if win == nil {
		return
	}
	gameMode := platform.InGamescopeSession()
	width := 0
	var workArea application.Rect
	if screen, err := win.GetScreen(); err == nil && screen != nil {
		width = screen.Size.Width
		workArea = screen.WorkArea
	} else if scale == 0 && gameMode {
		slog.Warn("game mode: could not read the screen, scaling to 2x", "err", err)
	}
	zoom := mainWindowZoom(scale, gameMode, width)
	minWidth, minHeight := clampedMainWindowMinSize(zoom, workArea)
	win.SetMinSize(minWidth, minHeight)
	win.SetZoom(zoom)
}

// clampedMainWindowMinSize scales the minimum with the interface zoom but
// never lets it exceed the monitor's work area: on a 640x480 desktop the
// window must be allowed to shrink to the screen instead of hanging off it.
func clampedMainWindowMinSize(zoom float64, workArea application.Rect) (int, int) {
	width := int(math.Round(mainWindowMinWidth * zoom))
	height := int(math.Round(mainWindowMinHeight * zoom))
	if workArea.Width > 0 {
		width = min(width, workArea.Width)
	}
	if workArea.Height > 0 {
		height = min(height, workArea.Height)
	}
	return max(width, 1), max(height, 1)
}

func mainWindowZoom(scale float64, gameMode bool, screenWidth int) float64 {
	if scale != 0 {
		return scale
	}
	if !gameMode {
		return 1
	}
	if screenWidth <= 0 {
		return 2
	}
	return gameModeZoom(screenWidth)
}
