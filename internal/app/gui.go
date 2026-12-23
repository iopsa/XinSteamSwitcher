package app

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"XinSteamSwitcher/internal/buildmode"
	"XinSteamSwitcher/internal/cli"
	"XinSteamSwitcher/internal/controllerinput"
	"XinSteamSwitcher/internal/crashlog"
	"XinSteamSwitcher/internal/gamestats"
	"XinSteamSwitcher/internal/ipc"
	"XinSteamSwitcher/internal/logredact"
	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/screenprivacy"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/shortcuts"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/steam"
	"XinSteamSwitcher/internal/steamguard"
	"XinSteamSwitcher/internal/streamer"
	"XinSteamSwitcher/internal/tray"
	"XinSteamSwitcher/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type RunGUIParams struct {
	Parsed      cli.Parsed
	GuiSettings platform.AppSettings
	Services    []application.Service
	Dispatch    *Dispatch
	// GameStats is started (process monitor) once the GUI is up; nil skips it.
	GameStats       *gamestats.Service
	ControllerInput *controllerinput.Service
	LogWriter       io.Writer
	StartupToast    string
	EmbeddedAssets  fs.FS
	TrayIconPNG     []byte
	AppIconPNG      []byte
	Done            chan struct{}
}

func ResolvedLogLevel(p cli.Parsed) slog.Level {
	lvl := p.EffectiveSlogLevel()
	if buildmode.IsDebugBuild() && !p.LogLevelSet {
		lvl = slog.LevelDebug
	}
	return lvl
}

const (
	// The main window is a fixed size, not resizable: 955x660 CSS pixels
	// is header + two rows of slim account cards (148x240, centred in
	// five 175px columns, full-bleed photo over a name strip)
	// + the floating action bar, so further accounts scroll inside the
	// grid. The interface-scale applier multiplies it by the interface zoom
	// (capped so the scaled window fits the monitor's work area), so the
	// physical size adapts to every resolution from 480p to 4K while the
	// layout never changes. Automatic zoom presents it compact - 55% of
	// the former size, floored for readability at 1080p and below (see
	// desktopAutoZoom); a manual interface scale overrides that.
	mainWindowWidth  = 955
	mainWindowHeight = 660
	// Smallest the fixed size may clamp to on a tiny desktop.
	mainWindowMinWidth  = 720
	mainWindowMinHeight = 440
)

func mainWindowOptions(guiSettings platform.AppSettings, _ cli.Parsed) application.WebviewWindowOptions {
	winOpts := application.WebviewWindowOptions{
		Name:      "main",
		Title:     "XinSteamSwitcher",
		Width:     mainWindowWidth,
		Height:    mainWindowHeight,
		MinWidth:  mainWindowWidth,
		MinHeight: mainWindowHeight,
		MaxWidth:  mainWindowWidth,
		MaxHeight: mainWindowHeight,
		// Fixed size: no resize drag, no maximise. Game Mode below is the
		// one exception - it is fullscreen by definition.
		DisableResize:       true,
		MaximiseButtonState: application.ButtonDisabled,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(10, 10, 10),
		URL:              "/",
		Frameless:        true,
		EnableFileDrop:   true,
	}
	applyWindowSecurityPolicy(&winOpts, buildmode.IsDebugBuild())
	// Stamped at creation rather than after: a window that opens capturable and is
	// protected a frame later has already been recorded.
	screenprivacy.Apply(&winOpts)
	if guiSettings.StartProgramCentered {
		winOpts.InitialPosition = application.WindowCentered
	} else {
		winOpts.InitialPosition = application.WindowXY
		winOpts.X = 96
		winOpts.Y = 96
	}
	// After the placement branches so a remembered size survives either of them,
	// and a remembered position only overrides the fixed corner.
	applySavedWindowPlacement(&winOpts, platform.SavedWindowPlacement(guiSettings), guiSettings.StartProgramCentered)
	// Born hidden on desktop: the creation size is the unscaled 955x660, and
	// showing it before the interface scale is applied flashes the wrong
	// size (half size at 200%, hanging off a small screen at 75% auto).
	// The applier shows it once the scaled size is in, unless the launch
	// was meant for the tray. Game Mode below is fullscreen and exempt.
	winOpts.Hidden = true
	// Game Mode is one app on a screen with no window management, so a saved or
	// centred position means nothing there. Last, so it wins over the branches
	// above.
	if platform.InGamescopeSession() {
		winOpts.Hidden = false
		winOpts.StartState = application.WindowStateFullscreen
		winOpts.InitialPosition = application.WindowCentered
		winOpts.DisableResize = false
		winOpts.MinWidth, winOpts.MinHeight = mainWindowMinWidth, mainWindowMinHeight
		winOpts.MaxWidth, winOpts.MaxHeight = 0, 0
	}
	return winOpts
}

// releasesMainWindowInTray is whether the main window is closed after sitting in
// the tray, to end its WebView2 processes; see mainWindowTrayRelease. Windows
// only: it is the platform measured, and the one whose apps quit on their last
// window closing only by option.
const releasesMainWindowInTray = runtime.GOOS == "windows"

// rebuiltMainWindowOptions is mainWindowOptions for a main window rebuilt after
// being closed in the tray: from the settings as they are now, so it opens where
// it was last left. It stays hidden in the options like a cold start; the
// applier shows it at its scaled size, since something is showing it.
func rebuiltMainWindowOptions(startup platform.AppSettings, parsed cli.Parsed) application.WebviewWindowOptions {
	parsed.StartInTray = false
	return mainWindowOptions(currentGUISettings(startup), parsed)
}

// currentGUISettings reads the settings from disk, falling back to those read at
// startup.
func currentGUISettings(startup platform.AppSettings) platform.AppSettings {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return startup
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return startup
	}
	return s
}

func applyWindowSecurityPolicy(options *application.WebviewWindowOptions, development bool) {
	if options == nil {
		return
	}
	options.DevToolsEnabled = development
	options.DefaultContextMenuDisabled = !development
	if options.KeyBindings == nil {
		options.KeyBindings = make(map[string]func(application.Window))
	}
	if development {
		options.KeyBindings["Ctrl+Shift+I"] = func(window application.Window) { window.OpenDevTools() }
	} else {
		delete(options.KeyBindings, "Ctrl+Shift+I")
	}
	options.Permissions = map[application.PermissionType]application.Permission{
		application.PermissionCamera:        application.PermissionDeny,
		application.PermissionMicrophone:    application.PermissionDeny,
		application.PermissionGeolocation:   application.PermissionDeny,
		application.PermissionNotifications: application.PermissionDeny,
		application.PermissionClipboardRead: application.PermissionDeny,
	}
}

func RunGUI(params RunGUIParams) {
	parsed := params.Parsed
	if path := parsed.GoroutineLeakProfile; path != "" {
		defer func() {
			if err := writeGoroutineLeakProfile(path); err != nil {
				slog.Warn("goroutine leak report failed", "error", err)
			}
		}()
	}
	guiSettings := params.GuiSettings
	disp := params.Dispatch

	if parsed.Kind == cli.KindOpenPage {
		platform.SetStartupNavigateHint(parsed.RouteJSONForOpenPage())
	}

	syncProtocolRegistration()

	if err := stats.IncrementLaunchCount(); err != nil {
		log.Printf("stats launch count: %v", err)
	}
	// Before the window exists, so a broadcaster that is already running has been
	// adopted by the time the first account list paints.
	platform.InitStreamerMode(guiSettings)
	screenprivacy.SetEnabled(guiSettings.HideFromScreenshots)
	defer streamer.Shutdown()

	wailsLvl := ResolvedLogLevel(parsed)
	if !parsed.LogLevelSet && wailsLvl < slog.LevelInfo {
		wailsLvl = slog.LevelInfo
	}
	wailsLogger := slog.New(logredact.NewHandler(slog.NewTextHandler(params.LogWriter, &slog.HandlerOptions{Level: wailsLvl})))
	notifier := notifications.New()
	platform.SetNativeNotifier(notifier)
	services := append([]application.Service{}, params.Services...)
	services = append(services, application.NewService(notifier))

	lifecycle := newSecurityLifecycle(func() error {
		err := security.Lock()
		if errors.Is(err, security.ErrPasswordNotSet) {
			return nil
		}
		return err
	})
	var wailsApp *application.App
	forwardedCLI := newForwardedCLIGate(func(argv []string) {
		handleForwardedCLI(wailsApp, disp, argv)
	})
	appOpts := application.Options{
		Name:        appName,
		Description: "A Superfast open-source account switcher",
		LogLevel:    wailsLvl,
		Logger:      wailsLogger,
		Services:    services,
		Assets: application.AssetOptions{
			Handler: newCompositeAssetHandler(params.EmbeddedAssets),
		},
		// No Wails SingleInstance: its second-instance argv channel is
		// unauthenticated, so any same-session process could feed the
		// GUI plaintext argv (swap/logout) and flood it, bypassing the
		// authenticated IPC handshake entirely. The app's own
		// singleton + internal/ipc forwarding already handle second
		// launches (audit5 High5).
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// GTK4 dropped gtk_window_set_icon, so Icon only reaches the about box and
		// GTK3 builds. What gives the window an icon on a Linux desktop is a
		// .desktop file matched by StartupWMClass; see appName.
		Icon: params.AppIconPNG,
		Linux: application.LinuxOptions{
			ProgramName: linuxProgramName,
		},
	}
	// The main window is closed while it sits in the tray; that must not count
	// as the app's last window closing.
	appOpts.Windows.DisableQuitOnLastWindowClosed = releasesMainWindowInTray
	configurePlatformSecurityLifecycle(&appOpts, lifecycle)
	if runtime.GOOS == "windows" {
		if cacheDir, err := paths.WebViewCacheDir(); err != nil {
			log.Printf("webview cache dir: %v", err)
		} else if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			log.Printf("webview cache dir: %v", err)
		} else {
			configureWindowsWebViewCache(&appOpts, cacheDir)
		}
	}

	wailsApp = application.New(appOpts)
	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		forwardedCLI.Ready()
	})
	registerSecurityLifecycle(wailsApp, lifecycle)
	if err := platform.SyncAutostartPreference(wailsApp, guiSettings.StartTrayWithWindows, guiSettings.AlwaysRunAsAdmin); err != nil {
		wailsApp.Logger.Warn("autostart sync", "error", err)
	}

	if toast := strings.TrimSpace(params.StartupToast); toast != "" {
		EmitToast("success", toast, "", 6000)
	}
	var ipcStop func()
	wailsApp.OnShutdown(func() {
		if ipcStop != nil {
			ipcStop()
		}
		if params.Done != nil {
			close(params.Done)
		}
	})

	ipcStop, err := ipc.StartGUIServer(forwardedCLI.Submit)
	if err != nil {
		log.Printf("ipc server: %v", err)
	}

	winOpts := mainWindowOptions(guiSettings, parsed)
	// The interface scale can change while the app runs; a window rebuilt after
	// being closed in the tray takes the current one.
	var interfaceScaleMu sync.Mutex
	interfaceScale := guiSettings.InterfaceScale
	var trayMgr *tray.Manager
	var host *mainWindowHost
	// The current window's applier. A rebuilt window replaces it; the scale
	// handler and the host's show/hide gates always talk to the live one.
	var applierMu sync.Mutex
	var applier *interfaceScaleApplier
	currentApplier := func() *interfaceScaleApplier {
		applierMu.Lock()
		defer applierMu.Unlock()
		return applier
	}
	host = newMainWindowHost(wailsApp, func() application.WebviewWindowOptions {
		return rebuiltMainWindowOptions(guiSettings, parsed)
	}, func(win *application.WebviewWindow, visible bool) {
		if !platform.InGamescopeSession() {
			registerWindowPlacement(wailsApp, win, disp.PlatformSvc, platform.SavedWindowPlacement(currentGUISettings(guiSettings)))
		}
		next := newInterfaceScaleApplier(win, func() float64 {
			interfaceScaleMu.Lock()
			defer interfaceScaleMu.Unlock()
			return interfaceScale
		}, func() bool {
			return currentGUISettings(guiSettings).StartProgramCentered
		}, visible)
		applierMu.Lock()
		applier = next
		applierMu.Unlock()
		next.attach()
		screenprivacy.Follow(win)
		// Hidden until the applier shows it at its scaled size; the show
		// event turns the poll on. Game Mode is visible from creation.
		registerControllerInputGating(win, params.ControllerInput, visible && platform.InGamescopeSession())
		win.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
			files := event.Context().DroppedFiles()
			if len(files) == 0 {
				return
			}
			details := event.Context().DropTargetDetails()
			wailsApp.Event.Emit(shortcuts.FilesDroppedEvent, shortcuts.FilesDroppedPayload{
				Files: files,
				Target: shortcuts.FileDropTargetDetails{
					ElementID: details.ElementID,
					ClassList: append([]string(nil), details.ClassList...),
					X:         details.X,
					Y:         details.Y,
				},
			})
		})
		trayMgr.RegisterCloseHook(win, func() bool { return host.Releasing(win) })
	})
	mainWindows = host

	trayDeps := tray.Deps{
		SwapSteam: func(steamID64 string, personaState int) error {
			return disp.SteamSvc.SwapToSteamAccount(steamID64, personaState, nil)
		},
	}
	if releasesMainWindowInTray {
		// Closing the main window in the tray must not end the app, so closing
		// it for good has to quit explicitly.
		trayDeps.QuitAfterClose = wailsApp.Quit
	}
	trayMgr = tray.NewManager(wailsApp, host, trayDeps)
	host.canRelease = func() bool { return releasesMainWindowInTray && !trayMgr.IsQuitting() }
	// A show request that lands before the initial scale is in is deferred
	// to the applier instead of flashing the creation size; a hide in that
	// window cancels the applier's intent to show.
	host.canShow = func() bool {
		a := currentApplier()
		return a == nil || a.Ready()
	}
	host.onShowDeferred = func() {
		if a := currentApplier(); a != nil {
			a.RequestShow()
		}
	}
	host.onHide = func() {
		if a := currentApplier(); a != nil {
			a.RequestHide()
		}
	}
	host.onRelease = func() {
		if a := currentApplier(); a != nil {
			a.Close()
		}
	}
	host.start(winOpts, !parsed.StartInTray)

	platform.SetInterfaceScaleHandler(func(scale float64) {
		interfaceScaleMu.Lock()
		interfaceScale = scale
		interfaceScaleMu.Unlock()
		// No applier while the window is closed in the tray: the rebuilt
		// window's applier reads the scale through its getter.
		if a := currentApplier(); a != nil {
			a.RequestManual(scale)
		}
	})
	defer platform.SetInterfaceScaleHandler(nil)
	registerNotificationResponseHandler(wailsApp, host, notifier)
	tray.SetMenuRefresh(trayMgr.RefreshMenu)
	if !security.AppLocked() {
		steam.SyncTrayKnownAccounts()
	}
	trayMgr.Start(params.TrayIconPNG)

	gamestats.SetLiveAccountIDResolver(func(platformKey string) (string, error) {
		if strings.EqualFold(strings.TrimSpace(platformKey), steam.PlatformKey) {
			return steam.CurrentLiveSteamID64()
		}
		return "", fmt.Errorf("unsupported platform %q: only Steam is supported", strings.TrimSpace(platformKey))
	})
	// Lets the CS2 stats chain prefer the ranks the Steam Guard sweep already
	// read from Valve, falling through to the public APIs for accounts it has
	// nothing for. Registered here for the same reason as the resolver above:
	// internal/gamestats cannot import internal/steamguard.
	steamguard.RegisterCS2RankCollector()
	if params.GameStats != nil {
		params.GameStats.StartGameStatsProcessMonitor()
	}
	go runIdleHeapRelease(wailsApp.Context())
	// Suspends the account list's animated avatar frames while a game is holding
	// the screen. Event-driven, so an idle machine pays nothing for it.
	platform.StartScreenCoverWatch()

	ctx := wailsApp.Context()
	go func() {
		defer crashlog.Capture()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			current := platform.CurrentWindowsAccentColor()
			if current != "" && current != last {
				last = current
				_ = wailsApp.Event.Emit(platform.WindowsAccentChangedEvent, current)
			}
		}
	}()

	err = wailsApp.Run()
	if err != nil {
		slog.Error("app run", "err", err)
	}
}

func handleForwardedCLI(app *application.App, disp *Dispatch, argv []string) {
	if app == nil || disp == nil {
		return
	}
	idx, idxErr := cli.LoadPlatformIndex()
	idxPtr := idx
	if idxErr != nil {
		idxPtr = nil
	}
	p, parseErr := cli.Parse(argv, idxPtr)
	if parseErr != nil {
		application.InvokeAsync(func() {
			EmitToast("error", "CLI", parseErr.Error(), 0)
		})
		return
	}
	application.InvokeAsync(func() {
		dispatchCLIInGUI(app, p, disp)
	})
}

// registerControllerInputGating keeps the gamepad poll off while the window is
// in the tray, minimised, or sitting behind whatever the user is actually
// using - in each case nothing can act on what the poll reads.
//
// The starting state comes from the window options rather than win.IsVisible():
// that call dispatches to the main thread, which is not pumping until Run().
// WindowFocus is in the resume set as a backstop — whichever route brought the
// window back, one the user is interacting with is on screen.
func registerControllerInputGating(win *application.WebviewWindow, svc *controllerinput.Service, initiallyVisible bool) {
	if win == nil || svc == nil {
		return
	}
	svc.SetWindowVisible(initiallyVisible)
	for _, gone := range []events.WindowEventType{
		events.Common.WindowHide,
		events.Common.WindowMinimise,
	} {
		win.OnWindowEvent(gone, func(*application.WindowEvent) { svc.SetWindowVisible(false) })
	}
	for _, back := range []events.WindowEventType{
		events.Common.WindowShow,
		events.Common.WindowUnMinimise,
		events.Common.WindowRestore,
		events.Common.WindowMaximise,
		events.Common.WindowFocus,
	} {
		win.OnWindowEvent(back, func(*application.WindowEvent) { svc.SetWindowVisible(true) })
	}
	win.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { svc.SetWindowFocused(false) })
	win.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) { svc.SetWindowFocused(true) })
}

func registerNotificationResponseHandler(app *application.App, win tray.MainWindow, notifier *notifications.NotificationService) {
	if notifier == nil {
		return
	}
	notifier.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			if app != nil {
				app.Logger.Warn("notification response", "error", result.Error)
			}
			return
		}
		if win != nil {
			win.Show()
		}
	})
}

func dispatchCLIInGUI(app *application.App, p cli.Parsed, disp *Dispatch) {
	// Runs on the main thread (forwarded CLI is InvokeAsync'd here), so
	// nothing below may InvokeSync or block: a swap takes seconds and
	// itself dispatches tray/window work back to this thread.
	if p.StartInTray {
		application.InvokeAsync(func() {
			if mainWindows != nil {
				mainWindows.Hide()
				return
			}
			w := app.Window.Current()
			if w != nil {
				_ = w.Hide()
			}
		})
	}
	switch p.Kind {
	case cli.KindSwapSteam:
		go func() {
			if err := disp.SteamSvc.SwapToSteamAccount(p.SteamID64, p.PersonaState, p.PassthroughLaunchArgs); err != nil {
				EmitToast("error", "Steam", err.Error(), 0)
			}
		}()
	case cli.KindLogout:
		go func() {
			if err := disp.RunLogout(p); err != nil {
				EmitToast("error", "i18n:CLI_Logout", err.Error(), 0)
			}
		}()
	case cli.KindOpenPage:
		j := p.RouteJSONForOpenPage()
		if mainWindows != nil && mainWindows.Closed() {
			// A rebuilt window's page has not loaded yet, so an event now would
			// go nowhere; it reads the route as it starts, like a cold launch.
			platform.SetStartupNavigateHint(j)
			mainWindows.Show()
			return
		}
		showMainWindow(app)
		if j != "" {
			app.Event.Emit("navigate", j)
		}
	default:
		showMainWindow(app)
		_ = app.Event.Emit("navigate", `{"page":"home"}`)
	}
}

// mainWindows is the main window's host once RunGUI has made one.
var mainWindows *mainWindowHost

// showMainWindow brings the main window to the front, rebuilding it if it was
// closed in the tray.
func showMainWindow(app *application.App) {
	if mainWindows != nil {
		mainWindows.Show()
		return
	}
	application.InvokeAsync(func() {
		w := app.Window.Current()
		if w != nil {
			w.Show().Focus()
		}
	})
}

func syncProtocolRegistration() {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		log.Printf("protocol sync: load settings: %v", err)
		return
	}
	self, err := os.Executable()
	if err != nil {
		log.Printf("protocol sync: executable: %v", err)
		return
	}
	if !s.ProtocolEnabled {
		if err := winutil.UnregisterProtocol(filepath.Clean(self)); err != nil {
			log.Printf("protocol sync: unregister: %v", err)
		}
		return
	}
	if err := winutil.RegisterProtocolIfMissingOrOwned(filepath.Clean(self)); err != nil {
		log.Printf("protocol sync: register: %v", err)
	}
}

// linuxProgramName is what g_set_prgname reports. It names the process to the
// session, but it is NOT what a Wayland compositor matches on: Wails builds a
// GtkApplication whose id wins as the app_id. See appName.
const linuxProgramName = "xinsteamswitcher"

// appName is the name Wails shows and, lowercased with non-alphanumerics turned
// to underscores, the tail of the "org.wails.<name>" GtkApplication id it
// derives. That id is the Wayland app_id, so renaming the app renames the thing
// build/linux/desktop has to declare as StartupWMClass to keep its icon.
const appName = "XinSteamSwitcher"
