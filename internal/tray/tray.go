package tray

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"XinSteamSwitcher/internal/i18n"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/profileimage"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/swapgate"
	"XinSteamSwitcher/internal/winutil"

	"github.com/nfnt/resize"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
)

// Deps wires the tray to swap backends without import cycles.
type Deps struct {
	// SwapSteam is the only swap: Steam is the only platform.
	SwapSteam func(steamID64 string, personaState int) error
	// QuitAfterClose is called once the main window closes for good rather
	// than to the tray. Set where closing the last window does not end the app
	// by itself.
	QuitAfterClose func()
}

// MainWindow is the main window as the tray sees it. The window itself may be
// closed while the app sits in the tray, so the tray never holds it.
type MainWindow interface {
	// Show brings the main window to the front, rebuilding it if it was closed.
	Show()
}

// Manager owns the Wails system tray and menu rebuilds.
type Manager struct {
	app  *application.App
	win  MainWindow
	deps Deps

	// mu guards systray: Start creates it on the main thread while the
	// unlock hook, settings saves and the close hook reach RefreshMenu and
	// closeWithoutTray from other goroutines. Only the pointer is guarded;
	// menu rebuilds themselves are dispatched to the main thread.
	mu      sync.Mutex
	systray *application.SystemTray

	quitting atomic.Bool
	// destroyed is set before the systray is torn down, so a menu click or
	// refresh already queued on the main thread cannot touch it afterwards.
	destroyed atomic.Bool
	// swapMu guards swapping; swapWG lets a quit wait for a swap that is
	// still closing and relaunching Steam instead of killing the process
	// halfway through it.
	swapMu   sync.Mutex
	swapping bool
	swapWG   sync.WaitGroup
}

func (m *Manager) currentSystray() *application.SystemTray {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.systray
}

func (m *Manager) setSystray(st *application.SystemTray) {
	m.mu.Lock()
	m.systray = st
	m.mu.Unlock()
}

// takeSystray detaches the systray so a concurrent refresh cannot rebuild a
// menu on one that is being destroyed.
func (m *Manager) takeSystray() *application.SystemTray {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.systray
	m.systray = nil
	if st != nil {
		m.destroyed.Store(true)
	}
	return st
}

// NewManager constructs a tray manager (does not Run the tray yet).
func NewManager(app *application.App, win MainWindow, deps Deps) *Manager {
	return &Manager{app: app, win: win, deps: deps}
}

// SetQuitting marks the next close as a real shutdown (do not minimize to tray).
func (m *Manager) SetQuitting(v bool) {
	m.quitting.Store(v)
}

// IsQuitting reports whether a full application quit was requested.
func (m *Manager) IsQuitting() bool {
	return m.quitting.Load()
}

// beginSwap claims the single swap slot. It refuses once a quit is
// pending, so a click racing Exit cannot start a swap the quit is
// already waiting past.
func (m *Manager) beginSwap() bool {
	m.swapMu.Lock()
	defer m.swapMu.Unlock()
	if m.destroyed.Load() || m.IsQuitting() || m.swapping {
		return false
	}
	m.swapping = true
	m.swapWG.Add(1)
	return true
}

func (m *Manager) endSwap() {
	m.swapMu.Lock()
	m.swapping = false
	m.swapMu.Unlock()
	m.swapWG.Done()
}

// requestQuit quits the app, waiting for an in-flight tray swap first.
// Quitting mid-swap killed the process between closing Steam and
// relaunching it - or worse, mid-write of loginusers.vdf. The wait runs
// off the click handler so the main thread stays free for the swap's own
// dispatches back to it.
func (m *Manager) requestQuit() {
	m.swapMu.Lock()
	m.SetQuitting(true)
	inFlight := m.swapping
	m.swapMu.Unlock()
	// Not just a tray swap: a GUI or forwarded-CLI swap, or a LaunchPlatform
	// launch, is the same close/write/relaunch the quit must not cut across.
	inFlight = swapgate.BeginQuit() || inFlight
	if !inFlight {
		if m.app != nil {
			m.app.Quit()
		}
		return
	}
	go func() {
		m.swapWG.Wait()
		swapgate.Wait()
		if m.app != nil {
			application.InvokeAsync(m.app.Quit)
		}
	}()
}

// RegisterCloseHook intercepts closing win to optionally hide it to the tray
// instead of destroying it. released reports whether this close is the app
// closing the window itself to free memory while it sits in the tray, which
// must go through. Called for every main window, since one closed in the tray is
// replaced by a new one.
func (m *Manager) RegisterCloseHook(win *application.WebviewWindow, released func() bool) {
	if win == nil {
		return
	}
	win.RegisterHook(events.Common.WindowClosing, func(ev *application.WindowEvent) {
		if m.IsQuitting() || (released != nil && released()) {
			return
		}
		closeForGood := func() {
			if m.closeWithoutTray() {
				// A swap or launch is in flight and closing the last window
				// would end the process under it. Hold the window (hidden)
				// until the quit closeWithoutTray queued can run.
				ev.Cancel()
				win.Hide()
			}
		}
		exeDir, err := platform.ResolveExeDir()
		if err != nil {
			closeForGood()
			return
		}
		s, err := platform.LoadAppSettings(exeDir)
		if err != nil {
			closeForGood()
			return
		}
		if !s.ExitToTray {
			closeForGood()
			return
		}
		ev.Cancel()
		win.Hide()
	})
}

// closeWithoutTray reports whether the caller must hold the window open:
// true when a swap or launch is in flight and this close would otherwise
// end the process under it, so the quit is queued behind the swap instead.
func (m *Manager) closeWithoutTray() bool {
	m.swapMu.Lock()
	m.SetQuitting(true)
	inFlight := m.swapping
	m.swapMu.Unlock()
	inFlight = swapgate.BeginQuit() || inFlight
	if st := m.takeSystray(); st != nil {
		st.Destroy()
	}
	if m.deps.QuitAfterClose != nil {
		quit := m.deps.QuitAfterClose
		if inFlight {
			// A swap is still closing/relaunching Steam; the quit waits
			// for it rather than killing it halfway. The window may close:
			// QuitAfterClose exists where that does not end the app.
			go func() {
				m.swapWG.Wait()
				swapgate.Wait()
				application.InvokeAsync(quit)
			}()
			return false
		}
		// Async, so the close this hook is part of finishes first.
		application.InvokeAsync(quit)
		return false
	}
	if inFlight && m.app != nil {
		// Closing the last window ends the app by itself here, so queue the
		// quit behind the swap and ask the hook to hold the window.
		go func() {
			m.swapWG.Wait()
			swapgate.Wait()
			application.InvokeAsync(m.app.Quit)
		}()
		return true
	}
	return false
}

// MaybeHideMainWindow hides the main window when MinimizeOnSwitch is enabled in app settings.
func MaybeHideMainWindow() {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil || !s.MinimizeOnSwitch {
		return
	}
	application.InvokeAsync(func() {
		app := application.Get()
		if app == nil {
			return
		}
		w := app.Window.Current()
		if w == nil {
			return
		}
		w.Hide()
	})
}

// fitTrayIcon renders iconPNG at the size this OS wants a tray icon to be.
//
// The shipped art is deliberately larger than any tray draws it, so every host
// scales down rather than up. Downscaling to SM_CXSMICON here with Lanczos
// beats letting GDI stretch it at fractional DPIs. Hosts that want the source
// untouched report no size and get the original bytes back.
func fitTrayIcon(iconPNG []byte) []byte {
	size := winutil.TrayIconSize()
	if size <= 0 || len(iconPNG) == 0 {
		return iconPNG
	}
	src, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		return iconPNG
	}
	b := src.Bounds()
	if b.Dx() == size && b.Dy() == size {
		return iconPNG
	}
	var out bytes.Buffer
	if err := png.Encode(&out, resize.Resize(uint(size), uint(size), src, resize.Lanczos3)); err != nil {
		return iconPNG
	}
	return out.Bytes()
}

// Start creates the systray, wires menu actions, and calls Run().
func (m *Manager) Start(iconPNG []byte) {
	if m.app == nil {
		return
	}
	st := m.app.SystemTray.New()
	m.setSystray(st)
	if len(iconPNG) > 0 {
		st.SetIcon(fitTrayIcon(iconPNG))
	}
	st.SetLabel("XinSteamSwitcher")
	m.rebuildMenuLocked()

	st.OnDoubleClick(func() {
		m.showHome()
	})

	m.app.OnShutdown(func() {
		if st := m.takeSystray(); st != nil {
			st.Destroy()
		}
	})

	st.Run()
}

// RefreshMenu rebuilds the tray menu from disk (call after MRU updates).
func (m *Manager) RefreshMenu() {
	if m.destroyed.Load() || m.currentSystray() == nil {
		return
	}
	// Async, never Sync: callers include the tray click handler and a swap
	// the tray started, both of which may already be on the main thread,
	// where InvokeSync waits for a pump that is waiting for it.
	application.InvokeAsync(m.rebuildMenuLocked)
}

// rebuildMenuLocked runs on the main thread (Start, or RefreshMenu's
// InvokeAsync). It captures the systray once and re-checks it before
// SetMenu, so a close racing the rebuild cannot leave it writing to a
// destroyed tray.
func (m *Manager) rebuildMenuLocked() {
	systray := m.currentSystray()
	if systray == nil || m.destroyed.Load() {
		return
	}
	menu := application.NewMenu()
	tr := m.trayTranslator()

	if security.AppLocked() {
		menu.Add(trayText(tr, "Tray_Unlock", nil, "Unlock")).OnClick(func(_ *application.Context) {
			m.showHome()
		})
		menu.Add(trayText(tr, "Tray_Exit", nil, "Exit")).OnClick(func(_ *application.Context) {
			m.requestQuit()
		})
		if m.currentSystray() == systray && !m.destroyed.Load() {
			systray.SetMenu(menu)
		}
		return
	}

	menu.Add("XinSteamSwitcher").OnClick(func(_ *application.Context) {
		m.showHome()
	})

	users, err := LoadUsers()
	if err != nil {
		slog.Default().Warn("tray: load users", slog.Any("err", err))
		users = map[string][]TrayUser{}
	}
	keys := make([]string, 0, len(users))
	for k := range users {
		keys = append(keys, k)
	}
	// stable submenu order
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if strings.ToLower(keys[i]) > strings.ToLower(keys[j]) {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}

	for _, plat := range keys {
		list := users[plat]
		if len(list) == 0 {
			continue
		}
		sub := menu.AddSubmenu(plat)
		for _, u := range list {
			u := u
			plat := plat
			vars := map[string]string{"account": u.Name}
			item := sub.Add(trayText(tr, "Tray_Switch", vars, "Switch to: {account}"))
			if b := menuBitmapForAccount(plat, u.Arg); len(b) > 0 {
				item.SetBitmap(b)
			}
			item.OnClick(func(_ *application.Context) {
				// The click runs on the main thread and a swap takes seconds
				// (close Steam, write, relaunch, verify) and itself dispatches
				// tray/window work back to the main thread. Running it inline
				// froze the UI and deadlocked on those dispatches.
				if !m.beginSwap() {
					return
				}
				go func() {
					defer m.endSwap()
					if err := m.handleAccountClick(plat, u.Arg); err != nil {
						slog.Default().Warn("tray switch failed", slog.Any("err", err))
						platform.NotifyNative("xss-tray-switch-failed", "XinSteamSwitcher", err.Error(), map[string]interface{}{
							"type":     "tray-switch-failed",
							"platform": plat,
						})
					}
					m.RefreshMenu()
				}()
			})
		}
	}

	menu.AddSeparator()
	menu.Add(trayText(tr, "Tray_Exit", nil, "Exit")).OnClick(func(_ *application.Context) {
		m.requestQuit()
	})

	if m.currentSystray() == systray && !m.destroyed.Load() {
		systray.SetMenu(menu)
	}
}

// trayText keeps native tray menus readable when localization resources are
// unavailable, while preserving translated labels whenever they resolve.
func trayText(tr func(string, map[string]string) string, key string, vars map[string]string, fallback string) string {
	translated := strings.TrimSpace(tr(key, vars))
	if translated != "" && translated != key {
		return translated
	}
	for name, value := range vars {
		fallback = strings.ReplaceAll(fallback, "{"+name+"}", value)
	}
	return fallback
}

func (m *Manager) trayTranslator() func(string, map[string]string) string {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return func(key string, vars map[string]string) string {
			return i18n.T("", "en-US", key, vars)
		}
	}
	return func(key string, vars map[string]string) string {
		return i18n.T(exeDir, "en-US", key, vars)
	}
}

func (m *Manager) showHome() {
	if m.destroyed.Load() {
		return
	}
	if m.win != nil {
		m.win.Show()
	}
	if m.app != nil {
		_ = m.app.Event.Emit("navigate", `{"page":"home"}`)
	}
}

func (m *Manager) handleAccountClick(platformKey, arg string) error {
	if m.destroyed.Load() {
		return fmt.Errorf("tray is shut down")
	}
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(platformKey), "Steam") {
		return fmt.Errorf("unsupported platform %q: only Steam is supported", strings.TrimSpace(platformKey))
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return fmt.Errorf("empty tray arg")
	}
	id, ok := steamIDFromTrayArg(arg)
	if !ok {
		return fmt.Errorf("unsupported tray arg %q: only Steam (+s:<steamId64>) is supported", arg)
	}
	if m.deps.SwapSteam == nil {
		return fmt.Errorf("steam swap not wired")
	}
	return m.deps.SwapSteam(id, -1)
}

// steamIDFromTrayArg extracts the SteamID64 from a +s:/+steam:/+valve: tray arg.
func steamIDFromTrayArg(arg string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(arg), "+")
	if !ok {
		return "", false
	}
	prefix, id, ok := strings.Cut(rest, ":")
	if !ok {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(prefix)) {
	case "s", "steam", "valve":
	default:
		return "", false
	}
	id = strings.TrimSpace(id)
	// A persona-state suffix (+s:<id>:<state>) is not part of the id.
	if before, _, found := strings.Cut(id, ":"); found {
		id = strings.TrimSpace(before)
	}
	return id, id != ""
}

var (
	menuBitmapCacheMu sync.RWMutex
	menuBitmapCache   = map[string][]byte{}
)

func cacheKey(platformKey, arg string) string {
	return platformKey + "|" + arg
}

func menuBitmapForAccount(platformKey, arg string) []byte {
	if runtime.GOOS != "windows" {
		return nil
	}
	key := cacheKey(platformKey, arg)
	menuBitmapCacheMu.RLock()
	if cached, ok := menuBitmapCache[key]; ok {
		menuBitmapCacheMu.RUnlock()
		return append([]byte(nil), cached...)
	}
	menuBitmapCacheMu.RUnlock()

	uid := trayUniqueFromArg(arg)
	if uid == "" {
		return nil
	}
	for _, imageID := range trayImageCandidateIDs(uid) {
		if imageID != uid && profileimage.HasManualProfileMarker(platformKey, uid) {
			continue
		}
		p, ok := profileimage.CachedFilePath(platformKey, imageID)
		if !ok {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.Size() > 512*1024 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		out := cachedImageBytesAsMenuPNG(b)
		if len(out) == 0 {
			continue
		}
		menuBitmapCacheMu.Lock()
		menuBitmapCache[key] = append([]byte(nil), out...)
		menuBitmapCacheMu.Unlock()
		return out
	}
	return nil
}

func trayImageCandidateIDs(uid string) []string {
	return []string{uid, uid + "_static"}
}

func cachedImageBytesAsMenuPNG(b []byte) []byte {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	img = scaleDownForTrayMenu(img, 32)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	out := buf.Bytes()
	if len(out) > 512*1024 {
		return nil
	}
	return out
}

func scaleDownForTrayMenu(img image.Image, maxSide int) image.Image {
	if maxSide <= 0 || img == nil {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return img
	}
	var nw, nh uint
	if w >= h {
		nw = uint(maxSide)
		nh = uint(int64(h) * int64(maxSide) / int64(w))
		if nh < 1 {
			nh = 1
		}
	} else {
		nh = uint(maxSide)
		nw = uint(int64(w) * int64(maxSide) / int64(h))
		if nw < 1 {
			nw = 1
		}
	}
	return resize.Resize(nw, nh, img, resize.Lanczos2)
}

func trayUniqueFromArg(arg string) string {
	id, _ := steamIDFromTrayArg(arg)
	return id
}
