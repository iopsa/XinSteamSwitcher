package app

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type scaleStartupWindow struct {
	application.Window
	handlers                map[events.WindowEventType]func(*application.WindowEvent)
	screen                  *application.Screen
	bounds                  application.Rect
	minWidth, minHeight     int
	maxWidth, maxHeight     int
	width, height           int
	resizable               bool
	zoom                    float64
	minSizeCalls, zoomCalls int
	showCalls, hideCalls    int
	setBoundsCalls          int
	// Concurrency probe for the serialization test.
	probeMu       sync.Mutex
	probeInFlight int
	probeMax      int
	probeDelay    time.Duration
}

func (w *scaleStartupWindow) OnWindowEvent(event events.WindowEventType, handler func(*application.WindowEvent)) func() {
	if w.handlers == nil {
		w.handlers = map[events.WindowEventType]func(*application.WindowEvent){}
	}
	w.handlers[event] = handler
	return func() {}
}

func (w *scaleStartupWindow) emit(event events.WindowEventType) {
	if handler := w.handlers[event]; handler != nil {
		handler(nil)
	}
}

func (w *scaleStartupWindow) GetScreen() (*application.Screen, error) {
	if w.screen == nil {
		return nil, errors.New("no screen in test")
	}
	return w.screen, nil
}

func (w *scaleStartupWindow) Bounds() application.Rect { return w.bounds }

func (w *scaleStartupWindow) SetBounds(bounds application.Rect) {
	w.probeMu.Lock()
	w.probeInFlight++
	if w.probeInFlight > w.probeMax {
		w.probeMax = w.probeInFlight
	}
	delay := w.probeDelay
	w.probeMu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	w.probeMu.Lock()
	w.probeInFlight--
	w.probeMu.Unlock()
	w.bounds = bounds
	w.width, w.height = bounds.Width, bounds.Height
	w.setBoundsCalls++
}

func (w *scaleStartupWindow) Show() application.Window { w.showCalls++; return w }
func (w *scaleStartupWindow) Hide() application.Window { w.hideCalls++; return w }
func (w *scaleStartupWindow) Focus()                   {}

func (w *scaleStartupWindow) SetMinSize(width, height int) application.Window {
	w.minWidth, w.minHeight = width, height
	w.minSizeCalls++
	return w
}

func (w *scaleStartupWindow) SetMaxSize(width, height int) application.Window {
	w.maxWidth, w.maxHeight = width, height
	return w
}

func (w *scaleStartupWindow) SetSize(width, height int) application.Window {
	w.width, w.height = width, height
	return w
}

func (w *scaleStartupWindow) SetResizable(b bool) application.Window {
	w.resizable = b
	return w
}

func (w *scaleStartupWindow) SetZoom(zoom float64) application.Window {
	w.zoom = zoom
	w.zoomCalls++
	return w
}

// newTestApplier is an applier that runs dispatched work inline and never
// falls back on its own, so each test drives exactly the events it names.
func newTestApplier(win *scaleStartupWindow, scale func() float64, centered bool, intendedVisible bool) *interfaceScaleApplier {
	a := newInterfaceScaleApplier(win, scale, func() bool { return centered }, intendedVisible)
	a.dispatch = func(fn func()) { fn() }
	a.settleDelay = 10 * time.Millisecond
	a.fallbackDelay = time.Hour
	return a
}

func testScreen(id string, workArea application.Rect) *application.Screen {
	return &application.Screen{
		ID:          id,
		Size:        application.Size{Width: workArea.Width, Height: workArea.Height + 40},
		Bounds:      application.Rect{X: workArea.X, Y: workArea.Y, Width: workArea.Width, Height: workArea.Height + 40},
		WorkArea:    workArea,
		ScaleFactor: 1,
	}
}

func TestInitialInterfaceScaleWaitsForRuntime(t *testing.T) {
	for _, scale := range []float64{0.75, 1, 1.5, 2} {
		win := &scaleStartupWindow{}
		applier := newTestApplier(win, func() float64 { return scale }, false, true)
		applier.attach()
		if win.minSizeCalls != 0 || win.zoomCalls != 0 || win.showCalls != 0 {
			t.Fatal("startup touched the window before the UI loop could run")
		}
		if win.handlers[events.Common.WindowRuntimeReady] == nil {
			t.Fatal("startup scaling is not waiting for the window runtime")
		}
		win.emit(events.Common.WindowRuntimeReady)
		wantW, wantH := fixedMainWindowSize(scale, application.Rect{})
		if win.zoom != scale || win.width != wantW || win.height != wantH ||
			win.minWidth != wantW || win.maxWidth != wantW || win.resizable {
			t.Fatalf("scale %v: zoom=%v size=%dx%d min=%d max=%d resizable=%v", scale, win.zoom, win.width, win.height, win.minWidth, win.maxWidth, win.resizable)
		}
		if win.showCalls != 1 {
			t.Fatalf("scale %v: window shown %d times after initial scale, want 1", scale, win.showCalls)
		}
		win.emit(events.Common.WindowRuntimeReady)
		if win.zoomCalls != 1 || win.showCalls != 1 {
			t.Fatal("runtime reload reapplied the startup scale")
		}
	}
}

// A tray launch applies the scale but stays hidden; a later show request is
// honoured immediately because the size is already final.
func TestInitialScaleTrayLaunchStaysHidden(t *testing.T) {
	win := &scaleStartupWindow{}
	applier := newTestApplier(win, func() float64 { return 1.5 }, false, false)
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	if win.showCalls != 0 {
		t.Fatal("tray launch showed the window")
	}
	applier.RequestShow()
	if win.showCalls != 1 {
		t.Fatalf("show after ready: %d shows, want 1", win.showCalls)
	}
}

// A show request during startup is deferred until the scaled size is in,
// and a hide in that window cancels it.
func TestShowAndHideBeforeReady(t *testing.T) {
	win := &scaleStartupWindow{}
	applier := newTestApplier(win, func() float64 { return 1 }, false, false)
	applier.attach()
	applier.RequestShow()
	if win.showCalls != 0 {
		t.Fatal("show before ready flashed the creation size")
	}
	win.emit(events.Common.WindowRuntimeReady)
	if win.showCalls != 1 {
		t.Fatalf("deferred show: %d shows, want 1", win.showCalls)
	}

	win2 := &scaleStartupWindow{}
	applier2 := newTestApplier(win2, func() float64 { return 1 }, false, true)
	applier2.attach()
	applier2.RequestHide()
	win2.emit(events.Common.WindowRuntimeReady)
	if win2.showCalls != 0 {
		t.Fatal("hide before ready was undone by the initial show")
	}
}

// If the frontend never reports ready, the fallback still applies the scale
// and shows the window instead of leaving an invisible app.
func TestInitialScaleFallbackShowsWindow(t *testing.T) {
	win := &scaleStartupWindow{}
	applier := newTestApplier(win, func() float64 { return 1.25 }, false, true)
	applier.fallbackDelay = 10 * time.Millisecond
	// Run the fallback's dispatched work on the test goroutine.
	dispatched := make(chan func(), 1)
	applier.dispatch = func(fn func()) { dispatched <- fn }
	applier.attach()
	select {
	case fn := <-dispatched:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("fallback never fired")
	}
	if !applier.Ready() || win.showCalls != 1 || win.zoom != 1.25 {
		t.Fatalf("fallback: ready=%v shows=%d zoom=%v", applier.Ready(), win.showCalls, win.zoom)
	}
	// A late runtime-ready must not reapply.
	win.emit(events.Common.WindowRuntimeReady)
	if len(dispatched) != 0 {
		(<-dispatched)()
	}
	if win.zoomCalls != 1 {
		t.Fatal("late runtime-ready reapplied after the fallback")
	}
}

func TestMainWindowZoomManualAndAutomatic(t *testing.T) {
	for _, tc := range []struct {
		scale    float64
		gameMode bool
		width    int
		height   int
		want     float64
	}{
		{0, false, 1920, 1080, desktopAutoZoomFloor}, {0, true, 1280, 800, 1280.0 / gameModeCSSWidth},
		{0, true, 0, 0, 2}, {0.75, false, 3840, 2160, 0.75}, {1.25, true, 1280, 800, 1.25},
		{1, false, 854, 480, 1},
	} {
		if got := mainWindowZoom(tc.scale, tc.gameMode, tc.width, tc.height); got != tc.want {
			t.Fatalf("manual=%v handheld=%t %dx%d: got %v want %v", tc.scale, tc.gameMode, tc.width, tc.height, got, tc.want)
		}
	}
}

func TestGameModeZoom(t *testing.T) {
	cases := []struct {
		name        string
		screenWidth int
		want        float64
	}{
		{name: "ROG Ally and most 1080p handhelds", screenWidth: 1920, want: 2},
		// A flat 2x here would leave 640 CSS pixels, under the 720 the layout needs.
		{name: "Steam Deck", screenWidth: 1280, want: 1280.0 / gameModeCSSWidth},
		{name: "4K television, capped", screenWidth: 3840, want: 2},
		{name: "small panel never shrinks the UI", screenWidth: 800, want: 1},
		{name: "unknown screen", screenWidth: 0, want: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := gameModeZoom(tc.screenWidth); got != tc.want {
				t.Fatalf("gameModeZoom(%d) = %v, want %v", tc.screenWidth, got, tc.want)
			}
		})
	}
}

func TestGameModeZoomNeverGoesBelowOne(t *testing.T) {
	for width := -100; width < 2000; width += 37 {
		if got := gameModeZoom(width); got < 1 {
			t.Fatalf("gameModeZoom(%d) = %v, want at least 1", width, got)
		}
	}
}

func TestClampedMainWindowMinSize(t *testing.T) {
	for _, tc := range []struct {
		name       string
		zoom       float64
		workArea   application.Rect
		wantWidth  int
		wantHeight int
	}{
		{"large desktop", 1, application.Rect{Width: 1920, Height: 1040}, mainWindowMinWidth, mainWindowMinHeight},
		{"854x480 desktop", 1, application.Rect{Width: 854, Height: 440}, mainWindowMinWidth, 440},
		{"640x480 desktop", 1, application.Rect{Width: 640, Height: 440}, 640, 440},
		{"scaled on small desktop", 2, application.Rect{Width: 640, Height: 440}, 640, 440},
		{"unknown work area", 1, application.Rect{}, mainWindowMinWidth, mainWindowMinHeight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			width, height := clampedMainWindowMinSize(tc.zoom, tc.workArea)
			if width != tc.wantWidth || height != tc.wantHeight {
				t.Fatalf("min = %dx%d, want %dx%d", width, height, tc.wantWidth, tc.wantHeight)
			}
		})
	}
}

func TestDesktopAutoZoomAllResolutions(t *testing.T) {
	// Width/height are effective DIP sizes: physical pixels divided by the
	// Windows display scaling, as Wails reports them.
	for _, tc := range []struct {
		name   string
		width  int
		height int
		want   float64
	}{
		// Compact size C: 55% of the former automatic zoom, floored at
		// desktopAutoZoomFloor where that would shrink past readability
		// (1080p and below, and scaled-down 2K/4K DIP sizes).
		{"640x480", 640, 480, desktopAutoZoomFloor},
		{"854x480", 854, 480, desktopAutoZoomFloor},
		{"1280x720", 1280, 720, desktopAutoZoomFloor},
		{"1366x768", 1366, 768, desktopAutoZoomFloor},
		{"1600x900", 1600, 900, desktopAutoZoomFloor},
		{"1920x1080 100%", 1920, 1080, desktopAutoZoomFloor},
		{"1920x1080 125% (1536x864 DIP)", 1536, 864, desktopAutoZoomFloor},
		{"1920x1080 150% (1280x720 DIP)", 1280, 720, desktopAutoZoomFloor},
		{"2560x1440 100%", 2560, 1440, 1.35 * desktopAutoWindowScale},
		{"2560x1440 150% (1707x960 DIP)", 1707, 960, desktopAutoZoomFloor},
		{"3440x1440 ultrawide", 3440, 1440, 1.35 * desktopAutoWindowScale},
		{"3840x2160 100%", 3840, 2160, 2 * desktopAutoWindowScale},
		{"3840x2160 150% (2560x1440 DIP)", 2560, 1440, 1.35 * desktopAutoWindowScale},
		{"3840x2160 200% (1920x1080 DIP)", 1920, 1080, desktopAutoZoomFloor},
		{"unknown screen", 0, 0, desktopAutoZoomFloor},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := desktopAutoZoom(tc.width, tc.height); got != tc.want {
				t.Fatalf("desktopAutoZoom(%d,%d) = %v, want %v", tc.width, tc.height, got, tc.want)
			}
		})
	}
}

func TestFixedMainWindowSizePerResolution(t *testing.T) {
	// Automatic zoom for the screen, capped to the work area (which
	// excludes the taskbar) exactly as planInterfaceScale derives it.
	// Compact size C: 55% of the former size, floored at 621x429 where
	// 55% would shrink past readability. The 429px floor height still
	// fits the 440px-tall 480p work areas below.
	for _, tc := range []struct {
		name       string
		screenW    int
		screenH    int
		workArea   application.Rect
		wantWidth  int
		wantHeight int
	}{
		{"640x480", 640, 480, application.Rect{Width: 640, Height: 440}, 621, 429},
		{"854x480", 854, 480, application.Rect{Width: 854, Height: 440}, 621, 429},
		{"1280x720", 1280, 720, application.Rect{Width: 1280, Height: 680}, 621, 429},
		{"1920x1080", 1920, 1080, application.Rect{Width: 1920, Height: 1040}, 621, 429},
		{"2560x1440", 2560, 1440, application.Rect{Width: 2560, Height: 1400}, 709, 490},
		{"3840x2160", 3840, 2160, application.Rect{Width: 3840, Height: 2120}, 1051, 726},
	} {
		t.Run(tc.name, func(t *testing.T) {
			zoom := capZoomToWorkArea(desktopAutoZoom(tc.screenW, tc.screenH), tc.workArea)
			width, height := fixedMainWindowSize(zoom, tc.workArea)
			if width != tc.wantWidth || height != tc.wantHeight {
				t.Fatalf("fixed = %dx%d, want %dx%d", width, height, tc.wantWidth, tc.wantHeight)
			}
			if width > tc.workArea.Width || height > tc.workArea.Height {
				t.Fatalf("fixed %dx%d exceeds work area %+v", width, height, tc.workArea)
			}
		})
	}
}

// A manual scale too large for the screen is capped to the largest zoom
// whose fixed window fits the work area, so the CSS viewport stays
// 955x660 instead of shrinking under the layout.
func TestManualScaleCappedToWorkArea(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scale    float64
		workArea application.Rect
		wantZoom float64
	}{
		{"200% on 1280x720", 2, application.Rect{Width: 1280, Height: 680}, 680.0 / mainWindowHeight},
		{"200% on 1920x1080", 2, application.Rect{Width: 1920, Height: 1040}, 1040.0 / mainWindowHeight},
		{"150% fits 1920x1080", 1.5, application.Rect{Width: 1920, Height: 1040}, 1.5},
		{"75% on 640x480", 0.75, application.Rect{Width: 640, Height: 440}, 440.0 / mainWindowHeight},
		{"unknown work area", 2, application.Rect{}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := capZoomToWorkArea(tc.scale, tc.workArea); got != tc.wantZoom {
				t.Fatalf("capZoomToWorkArea(%v, %+v) = %v, want %v", tc.scale, tc.workArea, got, tc.wantZoom)
			}
			win := &scaleStartupWindow{screen: testScreen("s", tc.workArea)}
			if tc.workArea.Width == 0 {
				win.screen = nil
			}
			plan := planInterfaceScale(win, tc.scale)
			if plan.zoom != tc.wantZoom {
				t.Fatalf("plan zoom = %v, want %v", plan.zoom, tc.wantZoom)
			}
			if tc.workArea.Width > 0 && (plan.width > tc.workArea.Width || plan.height > tc.workArea.Height) {
				t.Fatalf("plan size %dx%d exceeds work area %+v", plan.width, plan.height, tc.workArea)
			}
			if tc.workArea.Width > 0 {
				if cssW := float64(plan.width) / plan.zoom; cssW < mainWindowWidth-1 || cssW > mainWindowWidth+1 {
					t.Fatalf("CSS width = %v, want ~%d", cssW, mainWindowWidth)
				}
				if cssH := float64(plan.height) / plan.zoom; cssH < mainWindowHeight-1 || cssH > mainWindowHeight+1 {
					t.Fatalf("CSS height = %v, want ~%d", cssH, mainWindowHeight)
				}
			}
		})
	}
}

// After a zoom resize the whole window is pulled into the work area, so the
// close button (top-right) and action bar stay reachable; a centred window
// is re-centred instead of keeping its old top-left.
func TestApplyScaleClampsAndCentresPosition(t *testing.T) {
	workArea := application.Rect{X: 1920, Y: 0, Width: 1920, Height: 1040}
	win := &scaleStartupWindow{
		screen: testScreen("right", workArea),
		bounds: application.Rect{X: 3300, Y: 700, Width: 955, Height: 660},
	}
	applier := newTestApplier(win, func() float64 { return 1 }, false, true)
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	applier.RequestManual(1.5)
	if win.bounds.X+win.bounds.Width > workArea.X+workArea.Width ||
		win.bounds.Y+win.bounds.Height > workArea.Y+workArea.Height ||
		win.bounds.X < workArea.X || win.bounds.Y < workArea.Y {
		t.Fatalf("bounds %+v not fully inside work area %+v", win.bounds, workArea)
	}

	win2 := &scaleStartupWindow{
		screen: testScreen("right", workArea),
		bounds: application.Rect{X: 1920, Y: 0, Width: 955, Height: 660},
	}
	applier2 := newTestApplier(win2, func() float64 { return 1 }, true, true)
	applier2.attach()
	win2.emit(events.Common.WindowRuntimeReady)
	want := centeredRect(application.Rect{Width: 955, Height: 660}, workArea)
	if win2.bounds != want {
		t.Fatalf("centred initial bounds = %+v, want %+v", win2.bounds, want)
	}
	applier2.RequestManual(0.75)
	want = centeredRect(application.Rect{Width: win2.width, Height: win2.height}, workArea)
	if win2.bounds != want {
		t.Fatalf("centred after zoom-out = %+v, want %+v", win2.bounds, want)
	}
}

func TestClampRectToWorkArea(t *testing.T) {
	workArea := application.Rect{X: 100, Y: 50, Width: 1000, Height: 800}
	for _, tc := range []struct {
		name string
		rect application.Rect
		want application.Rect
	}{
		{"inside", application.Rect{X: 200, Y: 200, Width: 400, Height: 300}, application.Rect{X: 200, Y: 200, Width: 400, Height: 300}},
		{"off right/bottom", application.Rect{X: 900, Y: 700, Width: 400, Height: 300}, application.Rect{X: 700, Y: 550, Width: 400, Height: 300}},
		{"off left/top", application.Rect{X: -500, Y: -500, Width: 400, Height: 300}, application.Rect{X: 100, Y: 50, Width: 400, Height: 300}},
		{"larger than work area", application.Rect{X: 300, Y: 300, Width: 2000, Height: 1600}, application.Rect{X: 100, Y: 50, Width: 2000, Height: 1600}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clampRectToWorkArea(tc.rect, workArea); got != tc.want {
				t.Fatalf("clampRectToWorkArea(%+v) = %+v, want %+v", tc.rect, got, tc.want)
			}
		})
	}
}

// Queued manual requests that run out of order must not revert the window:
// the generation taken at request time drops the stale one.
func TestManualScaleGenerationGuard(t *testing.T) {
	win := &scaleStartupWindow{}
	applier := newTestApplier(win, func() float64 { return 1 }, false, true)
	var queued []func()
	applier.dispatch = func(fn func()) { queued = append(queued, fn) }
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	queued[0]()
	queued = nil
	applier.RequestManual(1.5)
	applier.RequestManual(0.75)
	if len(queued) != 2 {
		t.Fatalf("queued %d applications, want 2", len(queued))
	}
	queued[1]()
	queued[0]()
	if win.zoom != 0.75 {
		t.Fatalf("zoom = %v, want the newer 0.75", win.zoom)
	}
}

// Concurrent applications are serialized: the window setters of one
// application never interleave with another's.
func TestScaleAppliesAreSerialized(t *testing.T) {
	win := &scaleStartupWindow{probeDelay: 5 * time.Millisecond}
	applier := newTestApplier(win, func() float64 { return 1 }, false, true)
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			applier.applyMove()
			applier.applyInitial()
		}()
	}
	wg.Wait()
	win.probeMu.Lock()
	defer win.probeMu.Unlock()
	if win.probeMax != 1 {
		t.Fatalf("max concurrent applications = %d, want 1", win.probeMax)
	}
}

// Dragging to another monitor applies that screen's scale only after the
// drag settles, clamps the resized window into the new work area, and does
// not re-centre a centred window the user deliberately dragged away. A
// same-screen drag changes nothing and is left alone.
func TestMoveToAnotherMonitorSettlesThenApplies(t *testing.T) {
	big := application.Rect{X: 0, Y: 0, Width: 2560, Height: 1400}
	small := application.Rect{X: 2560, Y: 0, Width: 1280, Height: 680}
	win := &scaleStartupWindow{
		screen: testScreen("big", big),
		bounds: application.Rect{X: 800, Y: 400, Width: 955, Height: 660},
	}
	scale := 0.0
	applier := newTestApplier(win, func() float64 { return scale }, true, true)
	dispatched := make(chan func(), 4)
	applier.dispatch = func(fn func()) { dispatched <- fn }
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	(<-dispatched)()
	bigZoom := win.zoom
	if want := 1.35 * desktopAutoWindowScale; bigZoom != want {
		t.Fatalf("automatic zoom on big screen = %v, want %v (compact size C)", bigZoom, want)
	}
	if win.bounds.Width != 709 || win.bounds.Height != 490 {
		t.Fatalf("compact size on 2K = %dx%d, want 709x490", win.bounds.Width, win.bounds.Height)
	}
	callsAfterReady := win.setBoundsCalls

	win.bounds.X, win.bounds.Y = 100, 100
	win.emit(events.Common.WindowDidMove)
	select {
	case fn := <-dispatched:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("move application never dispatched")
	}
	if win.setBoundsCalls != callsAfterReady || win.bounds.X != 100 {
		t.Fatalf("same-screen drag touched the window: bounds %+v calls %d", win.bounds, win.setBoundsCalls)
	}

	win.screen = testScreen("small", small)
	win.bounds.X, win.bounds.Y = 3400, 300
	win.emit(events.Common.WindowDidMove)
	win.emit(events.Common.WindowDidMove)
	if win.zoom != bigZoom {
		t.Fatal("scale changed mid-drag")
	}
	select {
	case fn := <-dispatched:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("scale never re-derived for the new monitor")
	}
	if win.zoom == bigZoom {
		t.Fatal("scale never re-derived for the new monitor")
	}
	if win.bounds.X < small.X || win.bounds.X+win.bounds.Width > small.X+small.Width ||
		win.bounds.Y < small.Y || win.bounds.Y+win.bounds.Height > small.Y+small.Height {
		t.Fatalf("bounds %+v not fully inside small work area %+v", win.bounds, small)
	}
	centred := centeredRect(application.Rect{Width: win.width, Height: win.height}, small)
	if win.bounds == centred {
		t.Fatal("dragged window was re-centred on the new monitor")
	}
}

// A released window's applier is retired: queued requests and timers must
// not mutate the dead window.
func TestApplierCloseRetiresIt(t *testing.T) {
	win := &scaleStartupWindow{}
	applier := newTestApplier(win, func() float64 { return 1 }, false, true)
	applier.attach()
	win.emit(events.Common.WindowRuntimeReady)
	calls := win.setBoundsCalls
	applier.Close()
	applier.RequestManual(2)
	win.emit(events.Common.WindowDidMove)
	applier.applyMove()
	applier.RequestShow()
	if win.setBoundsCalls != calls || win.zoom != 1 {
		t.Fatalf("closed applier mutated the window: bounds calls %d zoom %v", win.setBoundsCalls, win.zoom)
	}
}
