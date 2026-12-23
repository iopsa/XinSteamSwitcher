package app

import (
	"errors"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type scaleStartupWindow struct {
	application.Window
	ready                   func(*application.WindowEvent)
	minWidth, minHeight     int
	maxWidth, maxHeight     int
	width, height           int
	resizable               bool
	zoom                    float64
	minSizeCalls, zoomCalls int
}

func (w *scaleStartupWindow) OnWindowEvent(event events.WindowEventType, handler func(*application.WindowEvent)) func() {
	if event == events.Common.WindowRuntimeReady {
		w.ready = handler
	}
	return func() {}
}

func (w *scaleStartupWindow) GetScreen() (*application.Screen, error) {
	return nil, errors.New("no screen in test")
}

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

func TestInitialInterfaceScaleWaitsForRuntime(t *testing.T) {
	for _, scale := range []float64{0.75, 1, 1.5, 2} {
		win := &scaleStartupWindow{}
		registerInitialInterfaceScale(win, func() float64 { return scale })
		if win.minSizeCalls != 0 || win.zoomCalls != 0 {
			t.Fatal("startup called window setters before the UI loop could run")
		}
		if win.ready == nil {
			t.Fatal("startup scaling is not waiting for the window runtime")
		}
		win.ready(nil)
		wantW, wantH := fixedMainWindowSize(scale, application.Rect{})
		if win.zoom != scale || win.width != wantW || win.height != wantH ||
			win.minWidth != wantW || win.maxWidth != wantW || win.resizable {
			t.Fatalf("scale %v: zoom=%v size=%dx%d min=%d max=%d resizable=%v", scale, win.zoom, win.width, win.height, win.minWidth, win.maxWidth, win.resizable)
		}
		win.ready(nil)
		if win.zoomCalls != 1 {
			t.Fatal("runtime reload reapplied the startup scale")
		}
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
		{0, false, 1920, 1080, 1}, {0, true, 1280, 800, 1280.0 / gameModeCSSWidth},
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
		{"640x480", 640, 480, 0.75},
		{"854x480", 854, 480, 0.75},
		{"1280x720", 1280, 720, 0.75},
		{"1366x768", 1366, 768, 0.75},
		{"1600x900", 1600, 900, 0.85},
		{"1920x1080 100%", 1920, 1080, 1},
		{"1920x1080 125% (1536x864 DIP)", 1536, 864, 0.8},
		{"1920x1080 150% (1280x720 DIP)", 1280, 720, 0.75},
		{"2560x1440 100%", 2560, 1440, 1.35},
		{"2560x1440 150% (1707x960 DIP)", 1707, 960, 0.9},
		{"3440x1440 ultrawide", 3440, 1440, 1.35},
		{"3840x2160 100%", 3840, 2160, 2},
		{"3840x2160 150% (2560x1440 DIP)", 2560, 1440, 1.35},
		{"3840x2160 200% (1920x1080 DIP)", 1920, 1080, 1},
		{"unknown screen", 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := desktopAutoZoom(tc.width, tc.height); got != tc.want {
				t.Fatalf("desktopAutoZoom(%d,%d) = %v, want %v", tc.width, tc.height, got, tc.want)
			}
		})
	}
}

func TestFixedMainWindowSizePerResolution(t *testing.T) {
	// Zoom is desktopAutoZoom for the screen; work area excludes taskbar.
	for _, tc := range []struct {
		name       string
		zoom       float64
		workArea   application.Rect
		wantWidth  int
		wantHeight int
	}{
		{"640x480", 0.75, application.Rect{Width: 640, Height: 440}, 640, 405},
		{"854x480", 0.75, application.Rect{Width: 854, Height: 440}, 716, 405},
		{"1280x720", 0.75, application.Rect{Width: 1280, Height: 680}, 716, 405},
		{"1920x1080", 1, application.Rect{Width: 1920, Height: 1040}, 955, 540},
		{"2560x1440", 1.35, application.Rect{Width: 2560, Height: 1400}, 1289, 729},
		{"3840x2160", 2, application.Rect{Width: 3840, Height: 2120}, 1910, 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			width, height := fixedMainWindowSize(tc.zoom, tc.workArea)
			if width != tc.wantWidth || height != tc.wantHeight {
				t.Fatalf("fixed = %dx%d, want %dx%d", width, height, tc.wantWidth, tc.wantHeight)
			}
		})
	}
}
