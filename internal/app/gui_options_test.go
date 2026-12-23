package app

import (
	"testing"

	"XinSteamSwitcher/internal/buildmode"
	"XinSteamSwitcher/internal/cli"
	"XinSteamSwitcher/internal/platform"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestMainWindowOptionsApplyBuildBrowserPolicy(t *testing.T) {
	opts := mainWindowOptions(platform.AppSettings{}, cli.Parsed{})
	development := buildmode.IsDebugBuild()

	if opts.DevToolsEnabled != development {
		t.Fatalf("DevToolsEnabled = %v, want %v", opts.DevToolsEnabled, development)
	}
	if opts.DefaultContextMenuDisabled == development {
		t.Fatalf("DefaultContextMenuDisabled = %v for development=%v", opts.DefaultContextMenuDisabled, development)
	}
	if got := opts.KeyBindings["Ctrl+Shift+I"] != nil; got != development {
		t.Fatalf("Ctrl+Shift+I present = %v, want %v", got, development)
	}
	if opts.KeyBindings["F11"] != nil {
		t.Fatal("F11 fullscreen must stay off: the window is fixed-size")
	}
}

func TestApplyWindowSecurityPolicyForRelease(t *testing.T) {
	opts := application.WebviewWindowOptions{
		DevToolsEnabled:            true,
		DefaultContextMenuDisabled: false,
		KeyBindings: map[string]func(application.Window){
			"Ctrl+Shift+I": func(application.Window) {},
			"F11":          func(application.Window) {},
		},
	}

	applyWindowSecurityPolicy(&opts, false)

	if opts.DevToolsEnabled {
		t.Fatal("DevToolsEnabled = true for release")
	}
	if !opts.DefaultContextMenuDisabled {
		t.Fatal("DefaultContextMenuDisabled = false for release")
	}
	if opts.KeyBindings["Ctrl+Shift+I"] != nil {
		t.Fatal("release key bindings expose DevTools")
	}
	if opts.KeyBindings["F11"] == nil {
		t.Fatal("release policy removed non-Debug key binding")
	}
	for _, permission := range []application.PermissionType{
		application.PermissionCamera,
		application.PermissionMicrophone,
		application.PermissionGeolocation,
		application.PermissionNotifications,
		application.PermissionClipboardRead,
	} {
		if opts.Permissions[permission] != application.PermissionDeny {
			t.Fatalf("permission %v is not denied", permission)
		}
	}
}

func TestMainWindowOptionsPreserveStartupPlacement(t *testing.T) {
	centered := mainWindowOptions(platform.AppSettings{StartProgramCentered: true}, cli.Parsed{})
	if centered.InitialPosition != application.WindowCentered {
		t.Fatalf("centered InitialPosition = %v", centered.InitialPosition)
	}

	// Desktop windows are born hidden whatever the launch intent: the
	// applier shows them once the scaled size is in, so the creation size
	// never flashes. Tray intent travels through the host instead.
	for _, parsed := range []cli.Parsed{{}, {StartInTray: true}} {
		if opts := mainWindowOptions(platform.AppSettings{}, parsed); !opts.Hidden {
			t.Fatalf("Hidden = false for %+v, want true until the scale is applied", parsed)
		}
	}
}

// A window rebuilt after being closed in the tray is rebuilt because something
// is showing it, even in an app that was started in the tray. The options
// still start hidden; the applier shows it at its scaled size.
func TestRebuiltMainWindowOptionsStartHiddenUntilScaled(t *testing.T) {
	opts := rebuiltMainWindowOptions(platform.AppSettings{}, cli.Parsed{StartInTray: true})
	if !opts.Hidden {
		t.Fatal("rebuilt main window would flash its creation size")
	}
	if opts.Name != "main" {
		t.Fatalf("rebuilt main window is named %q; Steam Guard finds it as \"main\"", opts.Name)
	}
}
