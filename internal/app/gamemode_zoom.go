package app

import (
	"fmt"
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
// available for automatic scaling. Reloads must not restore a stale startup
// preference after the user changes it, so the scale is read through the
// getter every time. Moving the window to a monitor with a different
// resolution or display scaling re-applies the automatic zoom (and the
// work-area clamp on the minimum size).
func registerInitialInterfaceScale(win application.Window, scale func() float64) {
	var once sync.Once
	var mu sync.Mutex
	lastScreen := ""
	apply := func() {
		mu.Lock()
		defer mu.Unlock()
		key := ""
		if screen, err := win.GetScreen(); err == nil && screen != nil {
			key = screen.ID + "/" + itoa(screen.Size.Width) + "x" + itoa(screen.Size.Height)
		}
		if key != "" && key == lastScreen {
			return
		}
		lastScreen = key
		applyInterfaceScale(win, scale())
	}
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		once.Do(apply)
	})
	win.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
		apply()
	})
}

func itoa(value int) string {
	return fmt.Sprintf("%d", value)
}

// Explicit scale applies to the main window. Automatic adapts to the screen:
// handheld Game Mode scaling, and on desktop a zoom derived from the
// effective (DIP) resolution so every display presents roughly a 1080p UI.
func applyInterfaceScale(win application.Window, scale float64) {
	if win == nil {
		return
	}
	gameMode := platform.InGamescopeSession()
	width, height := 0, 0
	var workArea application.Rect
	if screen, err := win.GetScreen(); err == nil && screen != nil {
		// Size is in DIP: physical pixels divided by the Windows display
		// scaling, so 4K at 150% reports 2560x1440 here.
		width, height = screen.Size.Width, screen.Size.Height
		workArea = screen.WorkArea
	} else if scale == 0 && gameMode {
		slog.Warn("game mode: could not read the screen, scaling to 2x", "err", err)
	}
	zoom := mainWindowZoom(scale, gameMode, width, height)
	if gameMode {
		minWidth, minHeight := clampedMainWindowMinSize(zoom, workArea)
		win.SetMinSize(minWidth, minHeight)
		win.SetZoom(zoom)
		return
	}
	// Fixed size, adaptive to the screen: the 955x540 CSS layout scaled by
	// the interface zoom, clamped to the work area so a 480p desktop gets
	// a window that fits instead of hanging off the taskbar. Min = max =
	// size plus DisableResize keeps it paten; moving to another monitor
	// re-derives it for that screen.
	fixedWidth, fixedHeight := fixedMainWindowSize(zoom, workArea)
	win.SetMinSize(1, 1)
	win.SetMaxSize(0, 0)
	win.SetSize(fixedWidth, fixedHeight)
	win.SetMinSize(fixedWidth, fixedHeight)
	win.SetMaxSize(fixedWidth, fixedHeight)
	win.SetResizable(false)
	win.SetZoom(zoom)
}

// fixedMainWindowSize is the paten window size in DIP for a zoom: the CSS
// layout size scaled, never larger than the work area.
func fixedMainWindowSize(zoom float64, workArea application.Rect) (int, int) {
	width := int(math.Round(mainWindowWidth * zoom))
	height := int(math.Round(mainWindowHeight * zoom))
	if workArea.Width > 0 {
		width = min(width, workArea.Width)
	}
	if workArea.Height > 0 {
		height = min(height, workArea.Height)
	}
	return max(width, 1), max(height, 1)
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

func mainWindowZoom(scale float64, gameMode bool, screenWidth, screenHeight int) float64 {
	if scale != 0 {
		return scale
	}
	if gameMode {
		if screenWidth <= 0 {
			return 2
		}
		return gameModeZoom(screenWidth)
	}
	return desktopAutoZoom(screenWidth, screenHeight)
}

// desktopAutoZoom adapts the UI to any desktop resolution. The effective
// (DIP) size already accounts for Windows display scaling, so the zoom only
// has to bring the presented size back toward 1920x1080: small desktops
// shrink toward 0.75 so more fits, 2K/4K at 100% grow so the UI is not tiny,
// and a 4K panel at 150% (2560x1440 DIP) lands near the same physical size
// as 4K at 100%. Rounded to 0.05 steps to avoid odd fractional zooms.
func desktopAutoZoom(screenWidth, screenHeight int) float64 {
	if screenWidth <= 0 || screenHeight <= 0 {
		return 1
	}
	zoom := math.Min(float64(screenWidth)/1920, float64(screenHeight)/1080)
	zoom = math.Max(0.75, math.Min(2, zoom))
	return math.Round(zoom*20) / 20
}
