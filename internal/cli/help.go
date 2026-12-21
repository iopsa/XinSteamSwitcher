package cli

// HelpText returns CLI usage for console / --help.
func HelpText() string {
	return `XinSteamSwitcher — CLI (Steam only)

Swap (Steam):        +s:<steamId64>[:<personaState>]
                     +steam:<steamId64> and +valve:<steamId64> also work
                     xss://s:<steamId64>[:<personaState>]
                     Other platforms are not supported; +<platform>:<id>
                     for anything but Steam is rejected.

Extra argv for the Steam exe after swap/launch from CLI or shortcuts:
                     +s:<id> -dev -x
                     (any token that is not a XinSteamSwitcher flag, +swap, logout, or a GUI page name)

Open GUI to page:    Steam
                     --page=Steam   (same; useful after restart-as-admin)
                     --page=settings, --page=steam/serverpicker

Logout:              logout
                     logout:Steam

List:                --list-platforms   (lists Steam, the only platform)
                     --list-accounts
                     --list-accounts=Steam
                     --json        JSON instead of plain text (use with list flags only)

Other:               -h, --help    Show this help
                     -v, --verbose Debug logging (same as --log-level=debug)
                     --log-level=  Logging: debug, info, warn, error (app + Wails; default info)
                     --goroutine-leak-profile=<absolute filename>
                                   Write a Go goroutine leak report after the GUI exits.
                                   The output file must not already exist.
                     -tray, --tray Start with the main window hidden (tray / background)
                     --allow-steamguard-capture
                                   Let Steam Guard windows be screenshotted or recorded.
                                   They are hidden from screen capture otherwise, which
                                   keeps codes and trades out of screen shares.
                                   XSS_ALLOW_STEAMGUARD_CAPTURE=1 does the same, for
                                   'wails3 dev', which cannot forward arguments.

Second instance forwards arguments to the running GUI via a named pipe (Windows).
`
}
