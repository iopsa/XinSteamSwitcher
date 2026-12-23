<p align="center">
  <img src="docs/assets/banner.png" alt="XinSteamSwitcher (XSS)" width="720">
</p>

<h1 align="center">XinSteamSwitcher (XSS)</h1>

<p align="center">
  A Steam account switcher with a built-in Steam Guard authenticator.<br>
  Steam + Steam Guard only. Nothing else.
</p>

**XinSteamSwitcher (XSS)** does **Steam + Steam Guard only**, with its
own black-and-orange identity. Current version: **v0.1.1**.

Licensed under the **MIT License**. See [LICENSE](LICENSE).

## Features

- Switch between saved Steam accounts without re-entering passwords or
  two-factor codes. Switching swaps the files and registry values Steam
  itself uses to remember the last logged-in account.
- Log in as Online, Invisible, or Away, or in Offline mode.
- Built-in **Steam Guard** authenticator: encrypted vault, `.maFile` /
  Steam Desktop Authenticator compatibility, Guard codes, trade and market
  confirmations, QR login, and Steam browser sessions. Read the
  [Steam Guard backup and security guide](docs/steam-guard.md) before
  enabling it, and keep an offline backup of your vault.
- Account tags, avatars and miniprofiles, account desktop shortcuts, tray
  quick-switch, streamer mode, controller navigation, and dark/light
  themes — the default **Dark theme** is black with an orange accent.
- CLI and `xss://` protocol support.
- Optional Counter-Strike 2 account stats (Steam first, then the opt-in
  Leetify public API).
- Add XinSteamSwitcher itself to Steam's non-Steam game list for Big
  Picture / Game Mode.

## What is not included

XinSteamSwitcher is deliberately focused:

- **All other platforms** (Battle.net, Epic, Discord, EA, Riot, Ubisoft,
  and the rest), the generic account-switcher engine, the Battle.net
  authenticator, and Discord RPC.
- **Game library and game shortcuts** — XSS does not read your installed
  or owned games.
- **Telemetry**: no usage statistics, crash reports, or feedback are sent
  anywhere. Statistics and crash logs stay on your PC. There is no
  statistics endpoint, no install UUID, and no feedback form.
- **Auto-updater** and catalog auto-update, so this build can never update
  itself into the full multi-platform release.
- **Third-party telemetry endpoints.** XSS contacts no such servers. The
  remaining network features talk to Steam (profile/VAC/miniprofile data,
  Steam Guard) and, only if you opt in, Leetify for CS2 stats. Offline
  Mode blocks all of it.

## Installation (Windows)

Download from the Releases page of this repository:

- **Installer:** `XinSteamSwitcher Installer.exe` — run it and the app
  launches when done.
- **Portable:** `XinSteamSwitcher.exe` — no install needed, just run it.
  For portable user data, create a `XinSteamSwitcher` folder next to the
  exe, or set a custom data path in Settings.

Requirements and notes:

- Windows x64 with the **WebView2 Evergreen Runtime** (already present on
  most Windows 10/11 installs; the installer can fetch it if missing).
- Builds are currently **unsigned**, so Windows SmartScreen may warn on
  first run. Verify your download against `SHA256SUMS.txt` in the release
  if you want to be sure the file is intact.
- Linux and macOS builds are experimental and compile-checked only;
  native desktop testing is still needed. Steam session browser windows
  remain Windows-only.

## Data and migration from TcNo Account Switcher

User data lives in `%AppData%\XinSteamSwitcher` (or a `XinSteamSwitcher`
folder next to the exe for portable installs), with settings in
`XinSteamSwitcher.settings.json`.

If you used TcNo Account Switcher before, your existing data
(`%AppData%\TcNo Account Switcher`) is **copied** into the new folder on
first run — including the Steam Guard vault, whose format is unchanged —
and the legacy folder is never deleted automatically. Back up your old
data folder before the first run anyway; it costs nothing. Legacy
non-Steam vault records are left untouched in the vault and ignored.

## Building from source

You need Go 1.27.3 or newer, Node.js 24, pnpm 11.0.8, and Wails CLI
3.1.0. The frontend runtime, Go module, and release CLI are pinned
together.

```sh
# Windows build
wails3 task windows:build
```

Experimental Linux and macOS builds can use Wails' pure-Go backend
without a C compiler or a macOS SDK:

```sh
wails3 task linux:build WAILS_PUREGO=1 ARCH=amd64
wails3 task darwin:build WAILS_PUREGO=1 ARCH=arm64
```

Both targets support `amd64` and `arm64`. Linux needs GTK4 and
WebKitGTK 6.0 on the target machine; macOS requires version 13 or newer.

## Privacy

XinSteamSwitcher sends no usage statistics, crash reports, or feedback
to anyone. Local statistics (if enabled) and the local crash log
(`CrashDump.json`, written next to the exe) never leave your PC. Network
access is limited to Steam features you use and the opt-in CS2 stats
described above, and Offline Mode turns all of it off.

## Credits and license

Translations are credited to their contributors.

This project is licensed under the
[MIT License](LICENSE).
It is not affiliated with Valve or Steam. All trademarks belong to their
respective owners. Use at your own responsibility.

**Note:** Not created for cheating purposes. All it does is change
accounts.
