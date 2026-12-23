package main

import (
	"embed"
	"fmt"
	"log"
	"log/slog"
	"os"

	"XinSteamSwitcher/internal/accounttags"
	"XinSteamSwitcher/internal/actionlog"
	"XinSteamSwitcher/internal/app"
	"XinSteamSwitcher/internal/appclient"
	"XinSteamSwitcher/internal/cli"
	"XinSteamSwitcher/internal/controllerinput"
	"XinSteamSwitcher/internal/crashlog"
	"XinSteamSwitcher/internal/filelog"
	"XinSteamSwitcher/internal/filesystemservice"
	"XinSteamSwitcher/internal/gamestats"
	"XinSteamSwitcher/internal/gzipfs"
	"XinSteamSwitcher/internal/ipc"
	"XinSteamSwitcher/internal/legacyinstall"
	"XinSteamSwitcher/internal/logredact"
	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/serverpicker"
	"XinSteamSwitcher/internal/shortcuts"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/steam"
	"XinSteamSwitcher/internal/steambrowser"
	"XinSteamSwitcher/internal/steamguard"
	"XinSteamSwitcher/internal/streamer"
	"XinSteamSwitcher/internal/tray"
	"XinSteamSwitcher/internal/winutil"

	_ "XinSteamSwitcher/internal/assets"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var frontendDist embed.FS

// The production build stores most of frontend/dist gzipped; the wrapper hides
// that from every consumer, so both the asset server and the platform art
// lookup take this rather than the raw embed.
var frontendAssets = gzipfs.New(frontendDist)

//go:embed build/trayicon.png
var trayIconPNG []byte

var (
	platformSvc    = &platform.PlatformService{}
	accountTagsSvc = accounttags.NewService()
	gameStatsSvc   = gamestats.NewService()
	steamSvc       = steam.NewSteamService()
	steamGuardSvc  = steamguard.NewService()
	// The browser windows draw their session from the vault, so the Steam Guard
	// service is their session source. Its data path is resolved at startup,
	// where a failure can be reported.
	steamBrowserSvc *steambrowser.Service
	controllerSvc   = controllerinput.NewService()
	securitySvc     = security.NewService()
	serverPickerSvc = serverpicker.NewService()
)

func init() {
	winutil.SetEmbeddedFrontendFS(frontendAssets)

	application.RegisterEvent[string]("navigate")

	application.RegisterEvent[app.ToastPayload]("toast")
	application.RegisterEvent[string](controllerinput.EventName)
	application.RegisterEvent[steam.AccountPatch](steam.AccountUpdatedEvent)
	application.RegisterEvent[gamestats.GameStatsUpdatedPatch](gamestats.GameStatsUpdatedEvent)
	application.RegisterEvent[string](platform.ActionBarStatusEvent)
	application.RegisterEvent[shortcuts.FilesDroppedPayload](shortcuts.FilesDroppedEvent)
	application.RegisterEvent[bool](platform.ScreenCoveredEvent)
	application.RegisterEvent[bool](platform.GameRunningEvent)
	application.RegisterEvent[platform.UserDataMoveProgressPayload](platform.UserDataMoveProgressEvent)
	application.RegisterEvent[serverpicker.PingResult](serverpicker.PingEvent)
	application.RegisterEvent[string](serverpicker.PingDoneEvent)
	application.RegisterEvent[steambrowser.ViewState](steambrowser.StateEvent)
	application.RegisterEvent[streamer.State](platform.StreamerModeChangedEvent)
	application.RegisterEvent[string](platform.WindowsAccentChangedEvent)
	application.RegisterEvent[steamguard.SensitiveViewGrant](steamguard.SensitiveViewGrantEvent)
	application.RegisterEvent[steamguard.ConfirmationsGrant](steamguard.ConfirmationsGrantEvent)
	application.RegisterEvent[steamguard.LoginAgainRequest](steamguard.LoginAgainRequestEvent)
	application.RegisterEvent[any](steamguard.ConfirmationsContextEvent)
	application.RegisterEvent[any](steamguard.SensitiveViewRevokedEvent)

	// Steam Guard enrollment adds accounts to the Steam account store from a
	// package that holds no SteamService; this is how it asks for their avatars.
	steam.RegisterProfileRefreshTrigger(steamSvc.StartSteamProfileRefresh)
	// An account restored from a Steam Guard vault is known only by SteamID64
	// until the vault is asked for its login name.
	steamguard.RegisterAccountNameResolver(steamGuardSvc)
	// Forgetting an account has to take its Steam Guard record with it, or the
	// account list rebuilds a nameless row from the Steam Guard index.
	steamguard.RegisterForgetHandler(steamGuardSvc)

	platform.SetSteamLaunchHooks(steam.SaveFolderFromConfirmedExe, steam.ResolveSteamExePath)
	gamestats.SetLiveAccountIDResolver(func(platformKey string) (string, error) {
		return steam.CurrentLiveSteamID64()
	})
	platform.SetSteamReset(steam.ResetToDefaults)
	platform.SetControllerSupportChangedHook(controllerSvc.SetEnabled)
	platform.SetPlatformLaunchers(func() error { return steam.LaunchSteamOnly(nil) })
	platform.SetPlatformLaunchAs(func(forceAdmin bool) error { return steam.LaunchSteamOnlyAs(forceAdmin, nil) })
	security.SetStatusChangedHook(func() {
		if !security.AppLocked() {
			steam.SyncTrayKnownAccounts()
		}
		tray.RefreshMenuIfSet()
	})
	app.RegisterStartupAccountCounts()
}

func main() {
	restartArgs, err := winutil.WaitForRestartParent(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "restart handoff:", err)
		os.Exit(1)
	}
	os.Args = append(os.Args[:1], restartArgs...)

	// Help must work even when settings/user data are broken: it is what
	// a user reaches for in exactly that state, so answer it before any
	// data-path initialisation can fail.
	for _, arg := range os.Args[1:] {
		switch arg {
		case "-h", "--help", "help", "/?":
			fmt.Print(cli.HelpText())
			os.Exit(0)
		}
	}

	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "exe dir:", err)
		os.Exit(1)
	}

	// Singleton before InitDataPaths on every path: a second launch used
	// to run the full data-path initialisation first - legacy
	// migrations, installer-marker consumption, settings saves, vault
	// transient cleanup - racing the running instance it was about to
	// forward its argv to and exit. That leak survived on the fallback
	// path (argv the catalog-free early parse cannot classify, e.g. a
	// custom catalog alias) and on list commands, which initialised
	// fully before anyone checked for a running GUI. Now the singleton
	// is always tried first: list commands and the legacy-cleanup
	// helper, which must run alongside a GUI, proceed read-only when
	// one is running; everything else forwards its argv and exits.
	// Unclassified argv forwards too - the GUI parses it with the
	// platform index, which is where a custom alias resolves anyway.
	early, earlyErr := cli.Parse(os.Args[1:], nil)
	alongside := earlyErr == nil && (early.IsListCommand() || early.Kind == cli.KindCleanLegacyInstall)
	runningAlongside := acquireSingletonOrForward(early, alongside)

	if runningAlongside {
		if err := platform.InitDataPathsReadOnly(exeDir); err != nil {
			fmt.Fprintln(os.Stderr, "init data paths:", err)
			os.Exit(1)
		}
	} else {
		if err := platform.InitDataPaths(exeDir); err != nil {
			fmt.Fprintln(os.Stderr, "init data paths:", err)
			os.Exit(1)
		}
		// Only the singleton holder may clear vault staging/tmp: a list
		// command or second launch doing it deletes the running GUI's
		// in-flight state.
		security.CleanupTransientState()
	}

	idx, idxErr := cli.LoadPlatformIndex()
	idxPtr := idx
	if idxErr != nil {
		log.Printf("cli platforms index: %v", idxErr)
		idxPtr = nil
	}

	parsed, err := cli.Parse(os.Args[1:], idxPtr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	lvl := app.ResolvedLogLevel(parsed)
	// The on-disk log is single-writer (rotation renames the file); a
	// process running alongside the GUI logs to stderr only.
	var logSink *filelog.Writer
	var logSinkErr error
	if !runningAlongside {
		logSink, logSinkErr = app.OpenLogSink()
	}
	if logSink != nil {
		defer logSink.Close()
	}
	slog.SetDefault(slog.New(logredact.NewHandler(slog.NewTextHandler(app.LogWriter(logSink), &slog.HandlerOptions{Level: lvl}))))
	if logSinkErr != nil {
		slog.Warn("on-disk log unavailable; logging to stderr only", "err", logSinkErr)
	}
	actionlog.Init()

	startupSettings, _ := loadStartupSettings()
	syncOfflineModeFromSettings(startupSettings)
	stats.SetStatsCollectionEnabled(startupSettings.StatsEnabled)

	defer crashlog.CaptureFatal()

	if parsed.Kind == cli.KindHelp || parsed.Help {
		fmt.Print(cli.HelpText())
		os.Exit(0)
	}

	disp := &app.Dispatch{
		SteamSvc:    steamSvc,
		PlatformSvc: platformSvc,
	}

	if parsed.IsListCommand() {
		winutil.AttachParentConsole()
		if err := disp.RunList(parsed, idx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	if parsed.Kind == cli.KindCleanLegacyInstall {
		winutil.AttachParentConsole()
		os.Exit(legacyinstall.RunCleanupCommand(exeDir))
	}

	// "Always run as admin" hands over to an elevated copy here, after the
	// single-instance check, so a launch that only forwards a command to a
	// running instance does not raise a second UAC prompt to do it.
	if app.ShouldElevateAtStartup(parsed, startupSettings) {
		if err := winutil.RestartElevated(os.Args[1:]); err != nil {
			// Declined at the UAC prompt, or blocked by policy. Carry on
			// unelevated rather than leaving a preference the user cannot reach
			// to turn off. Failed restarts leave the single-instance lock held.
			slog.Warn("always run as admin: continuing unelevated", "err", err)
		}
	}

	platform.RunUserDataMoveCleanup(exeDir, parsed.UserDataMoveFrom, parsed.UserDataMoveTo)

	// Before any Steam Guard window is created, so both the modal's sensitive
	// views and the confirmations window see the same answer.
	steamguard.ResolveCapturePolicy(parsed.AllowSteamGuardCapture)

	if parsed.NeedsHeadlessMutex() {
		winutil.AttachParentConsole()
		if herr := disp.RunHeadless(parsed); herr != nil {
			fmt.Fprintln(os.Stderr, herr)
			os.Exit(1)
		}
		os.Exit(0)
	}

	legacyinstall.StartupCleanup(exeDir)

	services := serviceList()
	if err := app.ValidateServices(services); err != nil {
		panic(err)
	}

	app.RunGUI(app.RunGUIParams{
		Parsed:          parsed,
		GuiSettings:     startupSettings,
		Services:        services,
		Dispatch:        disp,
		ControllerInput: controllerSvc,
		GameStats:       gameStatsSvc,
		LogWriter:       app.LogWriter(logSink),
		StartupToast:    parsed.StartupToast,
		EmbeddedAssets:  frontendAssets,
		TrayIconPNG:     trayIconPNG,
		AppIconPNG:      trayIconPNG,
	})
}

// acquireSingletonOrForward takes the single-instance lock, or forwards
// argv to the running instance and exits. The exception is alongside
// work (list commands, the legacy-cleanup helper): when an instance is
// already running it returns true instead of forwarding, and the caller
// proceeds read-only. Otherwise it never returns without the lock held;
// the release is registered for restart handoffs and process exit (the
// OS releases the mutex/flock either way).
func acquireSingletonOrForward(parsed cli.Parsed, alongside bool) (runningAlongside bool) {
	// Before anything can ask whether this process is the helper, and before the
	// breakaway, which must not move a helper that is already outside the tree.
	if parsed.GameModeSwitch {
		steam.MarkSwitchHelper()
	}

	// Before the singleton, because the replacement needs to be the one holding
	// it, and after the CLI commands above, which are short-lived and never
	// close Steam.
	if !alongside {
		if brokeAway, berr := steam.BreakAwayFromSteamLaunch(); brokeAway {
			os.Exit(0)
		} else if berr != nil {
			slog.Warn("still inside Steam's process tree; closing Steam will close the switcher with it", "err", berr)
		}
	}

	releaseSingleton, running, err := winutil.TryAcquireSingleton()
	if err != nil {
		// No console is attached on the GUI path, so slog is the only way these
		// two reach the user at all: they are the "it just does not start" and
		// "it vanished" reports, and both used to exit without a trace.
		slog.Error("startup aborted: could not acquire the single-instance lock", "err", err)
		os.Exit(1)
	}
	if running {
		if alongside {
			return true
		}
		if ferr := ipc.ForwardArgs(os.Args[1:]); ferr != nil {
			slog.Error("another instance is running and forwarding the command to it failed", "err", ferr)
			os.Exit(1)
		}
		os.Exit(0)
	}
	winutil.RegisterSingletonReleaser(releaseSingleton)
	return false
}

func serviceList() []application.Service {
	// Built here rather than in the var block because the data path can fail, and
	// a failure is worth logging rather than swallowing. Without it the service
	// still registers and reports itself unavailable, so the UI hides the entry
	// points instead of offering something that cannot work.
	browserDataPath, err := paths.AccountBrowserDir()
	if err != nil {
		log.Printf("account browser data path: %v", err)
	}
	steamBrowserSvc = steambrowser.NewService(steamguard.NewBrowserSessionSource(steamGuardSvc), browserDataPath, true)
	// Every lock revokes Steam Guard leases; the session windows have to
	// come down with them or they stay signed in behind the lock screen.
	steamguard.RegisterSessionBrowserCloser(steamGuardSvc, steamBrowserSvc.CloseAll)

	return []application.Service{
		application.NewService(&filesystemservice.Service{}),
		application.NewService(platformSvc),
		application.NewService(steamSvc),
		application.NewService(steamGuardSvc),
		application.NewService(controllerSvc),
		application.NewService(accountTagsSvc),
		application.NewService(gameStatsSvc),
		application.NewService(securitySvc),
		application.NewService(shortcuts.NewService()),
		application.NewService(steamBrowserSvc),
		application.NewService(serverPickerSvc),
	}
}

func loadStartupSettings() (platform.AppSettings, error) {
	d, err := platform.ResolveExeDir()
	if err != nil {
		return platform.AppSettings{}, err
	}
	return platform.LoadAppSettings(d)
}

func syncOfflineModeFromSettings(s platform.AppSettings) {
	appclient.SetOfflineMode(s.OfflineMode)
}
