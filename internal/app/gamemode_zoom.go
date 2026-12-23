package app

import (
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"XinSteamSwitcher/internal/platform"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// gameModeCSSWidth is the width the UI is scaled to present, in CSS pixels.
//
// The layout needs 720px; 960 keeps a margin above that while making everything
// roughly twice the size on a 1080p handheld, where a 1:1 UI is unusable.
const gameModeCSSWidth = 960

const (
	// A drag across monitors emits a move event per frame. Resizing mid-drag
	// fights the cursor (the grab offset moves under it), so the scale for
	// the new screen is only applied once the window has sat still.
	interfaceScaleMoveSettleDelay = 300 * time.Millisecond
	// The main window starts hidden so its first visible frame already has
	// the scaled size (see mainWindowOptions). If the frontend never reports
	// ready, this fallback applies the scale and shows it anyway rather than
	// leaving an invisible app.
	interfaceScaleReadyFallbackDelay = 1500 * time.Millisecond
)

// gameModeZoom scales the UI to the panel it is actually on: a flat 2x would
// leave a 1280-wide Steam Deck with 640 CSS pixels, below the width the layout
// needs. The cap keeps a large TV from magnifying the UI into uselessness.
func gameModeZoom(screenWidth int) float64 {
	if screenWidth <= 0 {
		return 1
	}
	return math.Max(1, math.Min(2, float64(screenWidth)/gameModeCSSWidth))
}

type scaleApplyReason int

const (
	scaleApplyInitial scaleApplyReason = iota
	scaleApplyManual
	scaleApplyMove
)

// interfaceScaleApplier owns every interface-scale application for one main
// window: the initial application when the frontend reports ready, manual
// changes from settings, and re-derivation after the window settles on a
// different monitor. All three are serialized on mu, and manual requests
// carry a generation so a stale queued request can never overwrite a newer
// scale that was applied first.
type interfaceScaleApplier struct {
	win      application.Window
	scale    func() float64
	centered func() bool
	// dispatch runs work on the UI thread. A field so tests can run it
	// inline or capture and reorder it.
	dispatch      func(func())
	settleDelay   time.Duration
	fallbackDelay time.Duration

	// mu serializes the window mutations of one application.
	mu sync.Mutex

	stateMu       sync.Mutex
	generation    uint64
	ready         bool
	closed        bool
	wantShow      bool
	shown         bool
	lastSignature string
	moveTimer     *time.Timer
	fallbackTimer *time.Timer
}

func newInterfaceScaleApplier(win application.Window, scale func() float64, centered func() bool, intendedVisible bool) *interfaceScaleApplier {
	return &interfaceScaleApplier{
		win:           win,
		scale:         scale,
		centered:      centered,
		wantShow:      intendedVisible,
		dispatch:      application.InvokeAsync,
		settleDelay:   interfaceScaleMoveSettleDelay,
		fallbackDelay: interfaceScaleReadyFallbackDelay,
	}
}

// attach wires the applier to the window. SetMinSize dispatches synchronously
// even before the native window exists, so the first application waits for
// the runtime: Run can start the UI loop and the window's screen is
// available for automatic scaling. The scale is read through the getter at
// apply time, so a reload never restores a stale startup preference after
// the user changes it.
func (a *interfaceScaleApplier) attach() {
	if a == nil || a.win == nil {
		return
	}
	a.win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		a.dispatch(a.applyInitial)
	})
	// Moving to a monitor with a different resolution or display scaling
	// re-applies the automatic zoom (and the work-area clamp). Resize is in
	// the set because an OS display-scaling change can resize the window
	// without moving it; our own resizes are filtered by the signature.
	for _, evt := range []events.WindowEventType{events.Common.WindowDidMove, events.Common.WindowDidResize} {
		a.win.OnWindowEvent(evt, func(*application.WindowEvent) {
			a.scheduleMoveApply()
		})
	}
	a.stateMu.Lock()
	a.fallbackTimer = time.AfterFunc(a.fallbackDelay, func() {
		a.dispatch(a.applyInitial)
	})
	a.stateMu.Unlock()
}

// Ready reports whether the initial scale has been applied, i.e. whether
// showing the window now would show it at its final size.
func (a *interfaceScaleApplier) Ready() bool {
	if a == nil {
		return true
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	return a.ready
}

// Close retires the applier when its window is actually closed (released
// from the tray), so pending timers and queued requests cannot mutate a
// dead window. A close-to-tray that the tray hook cancels is not a close
// and must not call this.
func (a *interfaceScaleApplier) Close() {
	if a == nil {
		return
	}
	a.stateMu.Lock()
	a.closed = true
	if a.moveTimer != nil {
		a.moveTimer.Stop()
		a.moveTimer = nil
	}
	if a.fallbackTimer != nil {
		a.fallbackTimer.Stop()
		a.fallbackTimer = nil
	}
	a.stateMu.Unlock()
}

func (a *interfaceScaleApplier) isClosed() bool {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	return a.closed
}

// RequestShow shows the window as soon as its initial scale is in. Before
// that it only records the intent, so a show request that arrives during
// startup cannot flash the unscaled size.
func (a *interfaceScaleApplier) RequestShow() {
	if a == nil || a.isClosed() {
		return
	}
	a.stateMu.Lock()
	a.wantShow = true
	ready := a.ready
	a.stateMu.Unlock()
	if ready {
		a.dispatch(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.win.Show()
			a.win.Focus()
			a.stateMu.Lock()
			a.shown = true
			a.stateMu.Unlock()
		})
	}
}

// RequestHide records that the window should stay hidden even if the
// initial application has not happened yet.
func (a *interfaceScaleApplier) RequestHide() {
	if a == nil {
		return
	}
	a.stateMu.Lock()
	a.wantShow = false
	a.shown = false
	a.stateMu.Unlock()
}

// RequestManual queues a settings-driven scale change. The generation is
// taken here, in request order, so if the queued applications ever run out
// of order the older one is dropped instead of reverting the window.
func (a *interfaceScaleApplier) RequestManual(scale float64) {
	if a == nil {
		return
	}
	a.stateMu.Lock()
	a.generation++
	generation := a.generation
	a.stateMu.Unlock()
	a.dispatch(func() { a.applyManual(generation, scale) })
}

func (a *interfaceScaleApplier) applyManual(generation uint64, scale float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.isClosed() {
		return
	}
	a.stateMu.Lock()
	stale := generation != a.generation
	a.stateMu.Unlock()
	if stale {
		return
	}
	a.applyLocked(scale, scaleApplyManual)
	// A settings change can only come from a loaded frontend, so the
	// initial application is moot from here on.
	a.markReadyLocked()
}

func (a *interfaceScaleApplier) applyInitial() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.isClosed() {
		return
	}
	a.stateMu.Lock()
	already := a.ready
	a.stateMu.Unlock()
	if already {
		return
	}
	a.applyLocked(a.scale(), scaleApplyInitial)
	a.markReadyLocked()
}

// markReadyLocked records the initial application and shows the window if
// it was meant to be visible. Caller holds mu, so the show cannot race a
// resize that is still in flight.
func (a *interfaceScaleApplier) markReadyLocked() {
	a.stateMu.Lock()
	a.ready = true
	if a.fallbackTimer != nil {
		a.fallbackTimer.Stop()
		a.fallbackTimer = nil
	}
	show := a.wantShow && !a.shown
	if show {
		a.shown = true
	}
	a.stateMu.Unlock()
	if show {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *interfaceScaleApplier) scheduleMoveApply() {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.closed || !a.ready {
		// The initial application reads the final screen anyway.
		return
	}
	if a.moveTimer == nil {
		a.moveTimer = time.AfterFunc(a.settleDelay, func() {
			a.dispatch(a.applyMove)
		})
		return
	}
	a.moveTimer.Reset(a.settleDelay)
}

func (a *interfaceScaleApplier) applyMove() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.isClosed() {
		return
	}
	a.stateMu.Lock()
	ready := a.ready
	a.stateMu.Unlock()
	if !ready {
		return
	}
	// The getter, not a captured value: a manual change that landed while
	// the drag settled is the scale this screen gets too.
	a.applyLocked(a.scale(), scaleApplyMove)
}

// interfaceScalePlan is one derived application: the zoom and fixed size for
// the window's current screen, computed before anything is mutated so a
// move that changes nothing can be recognised and skipped.
type interfaceScalePlan struct {
	gameMode  bool
	zoom      float64
	width     int
	height    int
	workArea  application.Rect
	screenKey string
}

func (p interfaceScalePlan) signature(scale float64) string {
	return fmt.Sprintf("%s|%g|%g|%dx%d", p.screenKey, scale, p.zoom, p.width, p.height)
}

func planInterfaceScale(win application.Window, scale float64) interfaceScalePlan {
	gameMode := platform.InGamescopeSession()
	width, height := 0, 0
	var workArea application.Rect
	screenKey := ""
	if screen, err := win.GetScreen(); err == nil && screen != nil {
		// Size is in DIP: physical pixels divided by the Windows display
		// scaling, so 4K at 150% reports 2560x1440 here.
		width, height = screen.Size.Width, screen.Size.Height
		workArea = screen.WorkArea
		// Work area and scale factor are part of the identity: two monitors
		// can share a resolution yet differ in taskbar or DPI, and a DPI
		// change on one monitor must re-derive the size.
		screenKey = fmt.Sprintf("%s|%+v|%+v|%g|%dx%d",
			screen.ID, screen.Bounds, screen.WorkArea, screen.ScaleFactor, width, height)
	} else if scale == 0 && gameMode {
		slog.Warn("game mode: could not read the screen, scaling to 2x", "err", err)
	}
	zoom := mainWindowZoom(scale, gameMode, width, height)
	if gameMode {
		minWidth, minHeight := clampedMainWindowMinSize(zoom, workArea)
		return interfaceScalePlan{
			gameMode: true, zoom: zoom, width: minWidth, height: minHeight,
			workArea: workArea, screenKey: screenKey,
		}
	}
	// A manual scale larger than the screen can present is capped to the
	// largest zoom whose fixed window still fits the work area, so the CSS
	// viewport stays the 955x660 the layout is built for instead of
	// shrinking under it and overflowing the pill and grid.
	zoom = capZoomToWorkArea(zoom, workArea)
	fixedWidth, fixedHeight := fixedMainWindowSize(zoom, workArea)
	return interfaceScalePlan{
		zoom: zoom, width: fixedWidth, height: fixedHeight,
		workArea: workArea, screenKey: screenKey,
	}
}

// applyLocked executes one application. Caller holds mu.
func (a *interfaceScaleApplier) applyLocked(scale float64, reason scaleApplyReason) {
	plan := planInterfaceScale(a.win, scale)
	signature := plan.signature(scale)
	a.stateMu.Lock()
	unchanged := signature == a.lastSignature
	a.stateMu.Unlock()
	if reason == scaleApplyMove && unchanged {
		// Same screen, same scale, same size: a drag within one monitor, or
		// the move/resize events our own SetBounds just emitted. Touching
		// the position here would fight the user's drag.
		return
	}
	if plan.gameMode {
		a.win.SetMinSize(plan.width, plan.height)
		a.win.SetZoom(plan.zoom)
	} else {
		// Fixed size, adaptive to the screen: the 955x660 CSS layout scaled
		// by the interface zoom, clamped to the work area so a 480p desktop
		// gets a window that fits instead of hanging off the taskbar.
		// Min = max = size plus DisableResize keeps it paten; moving to
		// another monitor re-derives it for that screen.
		bounds := a.win.Bounds()
		rect := application.Rect{X: bounds.X, Y: bounds.Y, Width: plan.width, Height: plan.height}
		if plan.workArea.Width > 0 && plan.workArea.Height > 0 {
			switch {
			case reason != scaleApplyMove && a.centered != nil && a.centered():
				// Centred stays centred across a zoom change, including the
				// initial resize from the creation size.
				rect = centeredRect(rect, plan.workArea)
			case reason != scaleApplyMove || bounds.Width != plan.width || bounds.Height != plan.height:
				// The resize moved the right/bottom edges, so pull the whole
				// window back into the work area: the close button and the
				// action bar stay reachable. A same-size move is the user's
				// own drag and is left where they put it.
				rect = clampRectToWorkArea(rect, plan.workArea)
			}
		}
		a.win.SetMinSize(1, 1)
		a.win.SetMaxSize(0, 0)
		a.win.SetBounds(rect)
		a.win.SetMinSize(plan.width, plan.height)
		a.win.SetMaxSize(plan.width, plan.height)
		a.win.SetResizable(false)
		a.win.SetZoom(plan.zoom)
	}
	a.stateMu.Lock()
	a.lastSignature = signature
	a.stateMu.Unlock()
}

// centeredRect centres rect in the work area.
func centeredRect(rect, workArea application.Rect) application.Rect {
	rect.X = workArea.X + (workArea.Width-rect.Width)/2
	rect.Y = workArea.Y + (workArea.Height-rect.Height)/2
	return rect
}

// clampRectToWorkArea pulls rect fully inside the work area, moving it as
// little as possible. A rect larger than the work area is pinned to its
// top-left, keeping the title bar and close button reachable.
func clampRectToWorkArea(rect, workArea application.Rect) application.Rect {
	rect.X = clampInt(rect.X, workArea.X, workArea.X+workArea.Width-rect.Width)
	rect.Y = clampInt(rect.Y, workArea.Y, workArea.Y+workArea.Height-rect.Height)
	return rect
}

// capZoomToWorkArea caps a zoom so the fixed window it produces fits the
// work area. Unknown work area leaves the zoom alone.
func capZoomToWorkArea(zoom float64, workArea application.Rect) float64 {
	if workArea.Width <= 0 || workArea.Height <= 0 {
		return zoom
	}
	fit := math.Min(float64(workArea.Width)/mainWindowWidth, float64(workArea.Height)/mainWindowHeight)
	if fit > 0 && zoom > fit {
		return fit
	}
	return zoom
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

const (
	// desktopAutoWindowScale is the compact fixed-window size the user
	// picked (preview C): 55% of the former automatic size at every
	// resolution, so 2K presents 709x490 instead of 1289x891 and 4K
	// 1051x726 instead of 1910x1320. The 955x660 CSS layout, five-column
	// grid and action-bar pill scale together under the zoom, so their
	// proportions never change. A manual interface scale still overrides
	// this outright for anyone who wants the window larger.
	desktopAutoWindowScale = 0.55
	// desktopAutoZoomFloor keeps the compact size readable where 55%
	// would shrink it past use: at 1080p and below the raw factor lands
	// at 525x363 or smaller (394x272 at 480p), with account names and
	// the pill under 9px. The floor presents 621x429 there instead,
	// which still fits an 854x480 work area (854x440) and a 640x480
	// one (640x440): the taller slim-card window clears the taskbar
	// by 11px at the floor zoom.
	desktopAutoZoomFloor = 0.65
)

// desktopAutoZoom adapts the UI to any desktop resolution. The effective
// (DIP) size already accounts for Windows display scaling, so the base zoom
// only has to bring the presented size back toward 1920x1080: small
// desktops shrink toward 0.75 so more fits, 2K/4K at 100% grow so the UI
// is not tiny, and a 4K panel at 150% (2560x1440 DIP) lands near the same
// physical size as 4K at 100%. The base is rounded to 0.05 steps, then the
// compact-window factor and readability floor above are applied.
func desktopAutoZoom(screenWidth, screenHeight int) float64 {
	if screenWidth <= 0 || screenHeight <= 0 {
		return desktopAutoZoomFloor
	}
	zoom := math.Min(float64(screenWidth)/1920, float64(screenHeight)/1080)
	zoom = math.Max(0.75, math.Min(2, zoom))
	zoom = math.Round(zoom*20) / 20
	// Rounded to 4 decimals so 1.35*0.55 presents as exactly 0.7425
	// (709x490 at 2K) instead of a binary-float tail.
	zoom = math.Round(zoom*desktopAutoWindowScale*10000) / 10000
	return math.Max(desktopAutoZoomFloor, zoom)
}
