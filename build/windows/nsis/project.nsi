;XinSteamSwitcher (XSS)

;--------------------------------
;Defaults (override via -D on makensis command line)

; Version and binary come from the build task (build/windows/Taskfile.yml),
; which reads the version from build/config.yml and passes the exe it just
; built. Hardcoded defaults here drifted from both, and the old default
; packaged whatever stale XinSteamSwitcher.7z happened to sit in bin\.
!ifndef VERSION
  !error "VERSION not defined: build via 'wails3 task windows:package' so the installer matches build/config.yml"
!endif
!ifndef DISPLAY_VERSION
  !error "DISPLAY_VERSION not defined: build via 'wails3 task windows:package'"
!endif
!define INFO_PRODUCTVERSION "${DISPLAY_VERSION}"

;--------------------------------
;Include Modern UI and helpers

  !include "wails_tools.nsh"
  !include "MUI2.nsh"
  !include "nsDialogs.nsh"
  !include "FileFunc.nsh"
  !include "x64.nsh"
  !include "WinVer.nsh"

;--------------------------------
;Variables

!define APP_NAME "XinSteamSwitcher"
; PRODUCT_EXECUTABLE comes from wails_tools.nsh
!define LNK_NAME "XinSteamSwitcher.lnk"
!define COMP_NAME "Xinu Co. Ltd"
!define COPYRIGHT "Copyright (c) 2026 Viko"
!define DESCRIPTION "XinSteamSwitcher Installer"
!define INSTALL_TYPE "SetShellVarContext current"
!define REG_ROOT "HKLM"
!define REG_APP_PATH "Software\Microsoft\Windows\CurrentVersion\App Paths\${PRODUCT_EXECUTABLE}"
!define UNINSTALL_EXE "Uninstall XinSteamSwitcher.exe"
!define UNINSTALL_LNK_NAME "Uninstall XinSteamSwitcher.lnk"
!define UNINST_PATH "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"

!define REG_START_MENU "Start Menu Folder"
!define SM_Folder "XinSteamSwitcher"

VIProductVersion  "${VERSION}"
VIAddVersionKey "ProductName"  "${APP_NAME}"
VIAddVersionKey "CompanyName"  "${COMP_NAME}"
VIAddVersionKey "LegalCopyright"  "${COPYRIGHT}"
VIAddVersionKey "FileDescription"  "${DESCRIPTION}"
VIAddVersionKey "FileVersion"  "${VERSION}"

;--------------------------------
;Version specific variables

; Architecture is part of the asset name: amd64 and arm64 installers
; used to ship under the identical name, so downloads/releases could
; not tell them apart (audit5 Low). The build task passes
; -DINSTALLER_ARCH=x64|arm64.
!ifndef INSTALLER_ARCH
  !define INSTALLER_ARCH "x64"
!endif
!define INSTALLER_NAME "XinSteamSwitcher Installer-${INSTALLER_ARCH}.exe"
!define INSTALL_DIR "$PROGRAMFILES64\XinSteamSwitcher"

;--------------------------------
;Build options
Unicode True
; Solid LZMA: SetCompress off shipped the exe uncompressed, roughly
; doubling the installer download for no benefit.
SetCompressor /SOLID lzma
Name "${APP_NAME}"
Caption "${APP_NAME}"
OutFile "${INSTALLER_NAME}"
BrandingText "${APP_NAME}"
XPStyle on
InstallDirRegKey "${REG_ROOT}" "${UNINST_PATH}" "InstallLocation"
InstallDir "${INSTALL_DIR}"

ManifestDPIAware true

;--------------------------------
;Interface Configuration

  !define MUI_ICON "..\icon.ico"
  !define MUI_UNICON "..\icon.ico"
  !define MUI_HEADERIMAGE
  !define MUI_HEADERIMAGE_BITMAP "img\HeaderImage.bmp"
  !define MUI_HEADERIMAGE_UNBITMAP "img\HeaderImage.bmp"
  !define MUI_HEADERIMAGE_BITMAP_STRETCH AspectFitHeight
  !define MUI_HEADERIMAGE_UNBITMAP_STRETCH AspectFitHeight
  !define MUI_ABORTWARNING

  !define MUI_WELCOMEFINISHPAGE_BITMAP "img\SideBanner.bmp"
  !define MUI_WELCOMEFINISHPAGE_BITMAP_NOSTRETCH
  !define MUI_UNWELCOMEFINISHPAGE_BITMAP "img\SideBanner.bmp"
  !define MUI_UNWELCOMEFINISHPAGE_BITMAP_NOSTRETCH

  !define MUI_BGCOLOR 1F212D
  !define MUI_TEXTCOLOR FFFFFF
  !define MUI_INSTFILESPAGE_COLORS "FFFFFF 1F212D"
  !define MUI_FINISHPAGE_LINK_COLOR FFAA00

;--------------------------------
; Custom checkboxes page
Var CheckLaunch
Var CheckLaunchState
Var CheckOfflineMode
Var CheckOfflineModeState
Var MarkerSafe
!define CUSTOM_PAGE_ID 101

Function PostInstallPageCreate
  !insertmacro MUI_HEADER_TEXT "Other Options" "Customize behaviour before install."

  nsDialogs::Create 1018
  Pop $0

  ${NSD_CreateLabel} 0 0 100% 24u "XinSteamSwitcher sends no usage statistics, crash reports, or feedback anywhere. Statistics and crash logs stay on this PC."
  Pop $1

  ${NSD_CreateCheckbox} 0 36u 100% 12u "Offline Mode"
  Pop $CheckOfflineMode
  ${NSD_SetState} $CheckOfflineMode ${BST_UNCHECKED}

  ${NSD_CreateCheckbox} 0 60u 100% 12u "Launch after install"
  Pop $CheckLaunch
  ${NSD_SetState} $CheckLaunch ${BST_CHECKED}

  nsDialogs::Show
FunctionEnd

Function PostInstallPageLeave
  ${NSD_GetState} $CheckOfflineMode $CheckOfflineModeState
  ${NSD_GetState} $CheckLaunch $CheckLaunchState
FunctionEnd

;--------------------------------
;Pages

  !insertmacro MUI_PAGE_WELCOME
  !insertmacro MUI_PAGE_DIRECTORY
  !insertmacro MUI_PAGE_COMPONENTS
  Page custom PostInstallPageCreate PostInstallPageLeave function
  !insertmacro MUI_PAGE_INSTFILES

  !define MUI_FINISHPAGE_NOAUTOCLOSE
  !define MUI_FINISHPAGE_LINK "https://github.com/iopsa/XinSteamSwitcher"
  !define MUI_FINISHPAGE_LINK_LOCATION "https://github.com/iopsa/XinSteamSwitcher"

Function Finish
  ${If} $CheckLaunchState <> 0
    ; Launch through Explorer so the app starts with the user's token,
    ; not this installer's elevated one: an elevated first run creates
    ; user-data files owned by Administrators and holds the singleton
    ; against the user's own later launches.
    Exec '"$WINDIR\explorer.exe" "$INSTDIR\${PRODUCT_EXECUTABLE}"'
  ${EndIf}
FunctionEnd

  !define MUI_PAGE_CUSTOMFUNCTION_LEAVE Finish
  !insertmacro MUI_PAGE_FINISH

  !insertmacro MUI_UNPAGE_CONFIRM
  !insertmacro MUI_UNPAGE_INSTFILES

  !define MUI_UNFINISHPAGE_NOAUTOCLOSE

;--------------------------------
;Languages

  !insertmacro MUI_LANGUAGE "English"

;--------------------------------
;.onInit - Architecture and OS check

; Refuse to install/uninstall over a running instance: overwriting or
; deleting a locked exe half-fails and leaves a broken mix of versions.
; Opening the exe for append fails while it is executing.
; A process whose image is this folder's exe (current or legacy name)
; blocks install/uninstall. Checking only in .onInit missed a folder
; changed on the directory page and an app started after the wizard
; opened, so sections re-check (audit6 Medium). The append-open test
; remains as fallback when PowerShell cannot answer; it alone also
; misread a read-only exe as "running".
!macro CheckAppNotRunningImpl Who
  System::Call 'Kernel32::SetEnvironmentVariable(t "XSS_CHECK_INSTDIR", t "$INSTDIR")'
  ExecWait `"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "try { $$p=Get-Process -Name XinSteamSwitcher,TcNo-Acc-Switcher -ErrorAction SilentlyContinue | Where-Object { $$_.Path -eq (Join-Path $$env:XSS_CHECK_INSTDIR '${PRODUCT_EXECUTABLE}') -or $$_.Path -eq (Join-Path $$env:XSS_CHECK_INSTDIR 'TcNo-Acc-Switcher.exe') }; if ($$p) { exit 2 }; exit 0 } catch { exit 1 }"` $0
  ${If} $0 == 2
    MessageBox MB_OK|MB_ICONEXCLAMATION "XinSteamSwitcher is currently running. Close it (including the tray icon) and run ${Who} again."
    Abort
  ${EndIf}
  ${If} $0 != 0
  ${AndIf} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ClearErrors
    FileOpen $0 "$INSTDIR\${PRODUCT_EXECUTABLE}" a
    ${If} ${Errors}
      MessageBox MB_OK|MB_ICONEXCLAMATION "XinSteamSwitcher is currently running. Close it (including the tray icon) and run ${Who} again."
      Abort
    ${EndIf}
    FileClose $0
  ${EndIf}
!macroend

Function CheckAppNotRunning
  !insertmacro CheckAppNotRunningImpl "this installer"
FunctionEnd

Function un.CheckAppNotRunning
  !insertmacro CheckAppNotRunningImpl "the uninstaller"
FunctionEnd

Function .onInit
  ; 64-bit registry view everywhere (audit5 Medium): without it this
  ; 32-bit NSIS stub wrote HKLM entries under WOW6432Node while the
  ; 64-bit app and uninstaller read the native view.
  SetRegView 64
  ; InstallDirRegKey was read before .onInit under the default view;
  ; re-read it from the 64-bit view so upgrades find the real folder.
  ReadRegStr $0 HKLM "${UNINST_PATH}" "InstallLocation"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${EndIf}
  Call CheckAppNotRunning
  ; Architecture/OS gate from wails_tools.nsh: it accepts exactly the
  ; architectures a binary was packaged for (AMD64 and/or ARM64). The
  ; hand-rolled IsNativeAMD64 check here rejected every ARM64 install,
  ; including from an ARM64 installer.
  !insertmacro wails.checkArchitecture
FunctionEnd

;--------------------------------
;Legacy C# install cleanup
;
;The C# release (4.x and earlier) used this same folder and the same main exe
;name, so installing over it overwrites TcNo-Acc-Switcher.exe and strands
;~250 MB of .NET assemblies, PDBs and asset folders. Deletion is by explicit
;name: a "remove everything we didn't install" sweep would take a portable data
;folder or the user's own files with it.
;
;Keep in sync with internal/legacyinstall/manifest.go, which does the same job
;for installs that were already upgraded before this shipped.

;Renames $INSTDIR\<FileName> to <FileName>.old, replacing any earlier backup.
;Rename fails outright if the target exists, hence the Delete. The relative
;jump skips exactly the two instructions below it.
!macro SetAsideLegacyFile FileName
  ${If} ${FileExists} "$INSTDIR\${FileName}"
    Delete "$INSTDIR\${FileName}.old"
    Rename "$INSTDIR\${FileName}" "$INSTDIR\${FileName}.old"
    ${If} ${FileExists} "$INSTDIR\${FileName}"
      DetailPrint "Warning: ${FileName} could not be set aside; it may shadow the shipped catalog."
    ${EndIf}
  ${EndIf}
!macroend

Function CleanLegacyInstall
  ;C#-only markers. Nothing is deleted unless one of these is present.
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Server.exe" legacy_found 0
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Server.dll" legacy_found 0
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Globals.dll" legacy_found 0
  IfFileExists "$INSTDIR\_First_Run_Installer.exe" legacy_found 0
  Return

  legacy_found:
  SetDetailsPrint both
  DetailPrint "Removing files from the previous version..."
  SetDetailsPrint listonly

  ;TcNo-Acc-Switcher.exe is absent on purpose: the C# launcher shared the name
  ;and is replaced by the extract below.
  Delete "$INSTDIR\Additional Licenses.txt"
  Delete "$INSTDIR\CefSharp.Wpf.dll"
  Delete "$INSTDIR\Disclaimer.txt"
  Delete "$INSTDIR\DiscordRPC.dll"
  Delete "$INSTDIR\ExCSS.dll"
  Delete "$INSTDIR\Gameloop.Vdf.JsonConverter.dll"
  Delete "$INSTDIR\Gameloop.Vdf.dll"
  Delete "$INSTDIR\HtmlAgilityPack.dll"
  Delete "$INSTDIR\IconLib.dll"
  Delete "$INSTDIR\Magick.NET-Q8-AnyCPU.dll"
  Delete "$INSTDIR\Magick.NET.Core.dll"
  Delete "$INSTDIR\Microsoft.Extensions.DependencyInjection.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Localization.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Localization.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Logging.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Options.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Primitives.dll"
  Delete "$INSTDIR\Microsoft.IO.RecyclableMemoryStream.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Core.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Core.xml"
  Delete "$INSTDIR\Microsoft.Web.WebView2.WinForms.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.WinForms.xml"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Wpf.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Wpf.xml"
  Delete "$INSTDIR\Newtonsoft.Json.dll"
  Delete "$INSTDIR\Privacy Policy.txt"
  Delete "$INSTDIR\SevenZipExtractor.dll"
  Delete "$INSTDIR\SevenZipSharp.dll"
  Delete "$INSTDIR\SharpScss.dll"
  Delete "$INSTDIR\ShimSkiaSharp.dll"
  Delete "$INSTDIR\SkiaSharp.dll"
  Delete "$INSTDIR\SteamKit2.dll"
  Delete "$INSTDIR\Svg.Custom.dll"
  Delete "$INSTDIR\Svg.Model.dll"
  Delete "$INSTDIR\Svg.Skia.dll"
  Delete "$INSTDIR\System.IO.Hashing.dll"
  Delete "$INSTDIR\System.Management.dll"
  Delete "$INSTDIR\System.ServiceProcess.ServiceController.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Globals.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Globals.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.staticwebassets.endpoints.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.staticwebassets.runtime.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server_main.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray_main.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Updater.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher_main.exe"
  Delete "$INSTDIR\VCDiff.dll"
  Delete "$INSTDIR\YamlDotNet.dll"
  Delete "$INSTDIR\ZstdSharp.dll"
  Delete "$INSTDIR\_First_Run_Installer.exe"
  Delete "$INSTDIR\appsettings.Development.json"
  Delete "$INSTDIR\appsettings.json"
  Delete "$INSTDIR\protobuf-net.Core.dll"
  Delete "$INSTDIR\protobuf-net.dll"
  Delete "$INSTDIR\runas.dll"
  Delete "$INSTDIR\runas.exe"
  Delete "$INSTDIR\runas.runtimeconfig.json"
  Delete "$INSTDIR\securifybv.PropertyStore.dll"
  Delete "$INSTDIR\securifybv.ShellLink.dll"
  Delete "$INSTDIR\temp.dll"
  Delete "$INSTDIR\UpdateFinalizeLog.txt"

  ;The C# catalogs are set aside rather than deleted. Nothing imports them -
  ;they are frozen at the last C# release and would shadow the newer ones this
  ;build ships - but a user may have edited one, and .old leaves the old
  ;contents somewhere they can port changes across from by hand.
  !insertmacro SetAsideLegacyFile "Platforms.json"
  !insertmacro SetAsideLegacyFile "GameStats.json"

  RMDir /r "$INSTDIR\Platforms"
  RMDir /r "$INSTDIR\Resources"
  RMDir /r "$INSTDIR\inc"
  RMDir /r "$INSTDIR\originalwwwroot"
  RMDir /r "$INSTDIR\runtimes"
  RMDir /r "$INSTDIR\themes"
  RMDir /r "$INSTDIR\updater"
  RMDir /r "$INSTDIR\x64"
  RMDir /r "$INSTDIR\x86"

  ;The C# installer used a different uninstall key name, so without this the app
  ;is listed twice in Add/Remove Programs.
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\TcNo-Acc-Switcher"
  ;Pre-rename Go builds registered under the old display name; remove that
  ;entry too so Add/Remove Programs lists XinSteamSwitcher once. User data
  ;in %AppData%\TcNo Account Switcher is left for the app to migrate.
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\TcNo Account Switcher"

  SetDetailsPrint both
FunctionEnd

; Jumps to the given label when a usable WebView2 Runtime is registered.
!macro CheckWebView2Runtime DoneLabel
  ReadRegStr $0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 != ""
  ${AndIf} $0 != "0.0.0.0"
    Goto ${DoneLabel}
  ${EndIf}
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 != ""
  ${AndIf} $0 != "0.0.0.0"
    Goto ${DoneLabel}
  ${EndIf}
  ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 != ""
  ${AndIf} $0 != "0.0.0.0"
    Goto ${DoneLabel}
  ${EndIf}
!macroend

; Delete $AppData\${SM_Folder}\<name> only when it is a plain file.
!macro DeleteMarkerIfPlain Name
  System::Call 'kernel32::GetFileAttributes(t "$AppData\${SM_Folder}\${Name}")i .r0'
  ${If} $0 != -1
    IntOp $1 $0 & 0x400
    ${If} $1 == 0
      Delete "$AppData\${SM_Folder}\${Name}"
    ${EndIf}
  ${EndIf}
!macroend

;--------------------------------
;Installer Sections

; Main files first: the shortcut sections used to run before it, so a
; WebView2 abort left orphan shortcuts pointing at an exe that was
; never installed.
Section "Main files" InstSec
  SectionIn RO
  SetRegView 64
  SetShellVarContext all
  ; The directory page may have changed $INSTDIR since .onInit, and
  ; the app may have started meanwhile.
  Call CheckAppNotRunning

  SetOutPath "$INSTDIR"

  ;--- WebView2 Runtime ---
  ; Before CleanLegacyInstall and before any app file is written, so
  ; aborting here leaves the previous install intact. Evergreen can be
  ; installed per-machine (64-bit or WOW6432Node view) or per-user;
  ; checking only the WOW6432Node key re-ran the bootstrapper over
  ; perfectly good per-user installs.
  !insertmacro CheckWebView2Runtime webview_done
  SetDetailsPrint both
  DetailPrint "Installing: WebView2 Runtime"
  SetDetailsPrint listonly

  InitPluginsDir
  CreateDirectory "$pluginsdir\webview2bootstrapper"
  SetOutPath "$pluginsdir\webview2bootstrapper"
  File "MicrosoftEdgeWebview2Setup.exe"
  ExecWait '"$pluginsdir\webview2bootstrapper\MicrosoftEdgeWebview2Setup.exe" /silent /install' $0
  SetOutPath "$INSTDIR"
  ; The bootstrapper's exit code alone is not proof either way (it
  ; reports failure for some already-installed states), so re-check the
  ; registration. Still absent means the app cannot start: abort
  ; instead of installing a broken app and reporting success.
  !insertmacro CheckWebView2Runtime webview_done
  MessageBox MB_OK|MB_ICONSTOP "The Microsoft Edge WebView2 Runtime could not be installed, and XinSteamSwitcher cannot start without it. Install the WebView2 Runtime from Microsoft, then run this installer again."
  Abort
  webview_done:

  Call CleanLegacyInstall

  ;--- Application binary (the exe the build task just produced) ---
  DetailPrint "Installing application files..."
  SetDetailsPrint listonly
  ClearErrors
  !insertmacro wails.files
  ; Never report success on a broken install (audit5 Medium): a failed
  ; extraction (locked/full/read-only target) used to fall through to
  ; registry entries and shortcuts pointing at a missing exe.
  IfErrors install_failed
  IfFileExists "$INSTDIR\${PRODUCT_EXECUTABLE}" install_files_ok
  install_failed:
    MessageBox MB_OK|MB_ICONSTOP "XinSteamSwitcher could not be installed: the application files could not be written to $INSTDIR. Close the app, check the folder is writable, and run the installer again."
    Abort
  install_files_ok:

  ; App Paths: the default value is the full exe path (that is what
  ; ShellExecute/Win+R resolve), Path is its folder. This used to store
  ; just $INSTDIR under HKCU, so the registration resolved to a folder.
  WriteRegStr HKLM "${REG_APP_PATH}" "" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  WriteRegStr HKLM "${REG_APP_PATH}" "Path" "$INSTDIR"

  ;Create uninstaller
  ClearErrors
  WriteUninstaller "$INSTDIR\${UNINSTALL_EXE}"
  IfErrors install_failed
  IfFileExists "$INSTDIR\${UNINSTALL_EXE}" uninstaller_ok
  Goto install_failed
  uninstaller_ok:
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayName" "XinSteamSwitcher"
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayVersion" "${DISPLAY_VERSION}"
  WriteRegStr HKLM "${UNINST_PATH}" "UninstallString" '"$INSTDIR\${UNINSTALL_EXE}"'
  WriteRegStr HKLM "${UNINST_PATH}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_PATH}" "Publisher" "${COMP_NAME}"
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayIcon" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  WriteRegDWORD HKLM "${UNINST_PATH}" "NoModify" "1"
  WriteRegDWORD HKLM "${UNINST_PATH}" "NoRepair" "1"

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKLM "${UNINST_PATH}" "EstimatedSize" "$0"

  ; No xss:// protocol registration here: it is opt-in in Settings
  ; (ProtocolEnabled, default off) and the app registers/unregisters it
  ; itself. Registering unconditionally in the installer left the scheme
  ; active for users who never enabled it, and turning it off in the app
  ; was undone by every reinstall.

  ; Preference marker goes to ProgramData (SetShellVarContext all is
  ; still in effect, so $AppData is C:\ProgramData): the installer is
  ; elevated and may be running as a different admin account than the
  ; user who will run the app, so a per-user marker landed in the
  ; admin's profile and the checkbox silently did nothing for the real
  ; user. The marker carries a timestamp token; the app records the
  ; token it applied, so a marker it cannot delete from ProgramData
  ; does not re-apply on every launch.
  ; Junction-squat gate (audit6 Medium): %ProgramData% is
  ; world-creatable, so a low-privilege user can pre-create
  ; $AppData\${SM_Folder} (or a marker file in it) as a junction/
  ; symlink to somewhere else and this elevated installer would
  ; delete/write through it. A reparse point anywhere in the marker
  ; path means: touch nothing there.
  StrCpy $MarkerSafe 1
  System::Call 'kernel32::GetFileAttributes(t "$AppData\${SM_Folder}")i .r0'
  ${If} $0 != -1
    IntOp $1 $0 & 0x400
    ${If} $1 != 0
      StrCpy $MarkerSafe 0
    ${EndIf}
  ${EndIf}
  ${If} $MarkerSafe == 1
    CreateDirectory "$AppData\${SM_Folder}"
    ; Legacy anonymous-stats markers from older installers: remove
    ; them, but only plain files - never through a planted link.
    !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.yes"
    !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.no"
    !insertmacro DeleteMarkerIfPlain "OfflineMode.yes"
    !insertmacro DeleteMarkerIfPlain "OfflineMode.no"
  ${Else}
    DetailPrint "Warning: $AppData\${SM_Folder} is a link, not a folder; the Offline Mode preference marker was not written."
  ${EndIf}
  ; Only a checked box writes a marker. Writing OfflineMode.no for an
  ; unchecked box reset offline mode on every upgrade for users who had
  ; enabled it in the app.
  ${If} $CheckOfflineModeState <> 0
  ${AndIf} $MarkerSafe == 1
    ${GetTime} "" "L" $0 $1 $2 $3 $4 $5 $6
    ClearErrors
    FileOpen $7 "$AppData\${SM_Folder}\OfflineMode.yes" w
    IfErrors offline_marker_failed
    FileWrite $7 "$2$1$0$4$5$6"
    FileClose $7
    Goto offline_marker_done
    offline_marker_failed:
      DetailPrint "Warning: the Offline Mode preference could not be saved; enable it in Settings after launch."
    offline_marker_done:
  ${EndIf}
SectionEnd

Section "Start Menu shortcuts" Shortcuts_StartMenu
  SetRegView 64
  SetShellVarContext all
  CreateDirectory "$SMPROGRAMS\${SM_Folder}"
  CreateShortcut "$SMPROGRAMS\${SM_Folder}\${LNK_NAME}" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  CreateShortcut "$SMPROGRAMS\${SM_Folder}\${UNINSTALL_LNK_NAME}" "$INSTDIR\${UNINSTALL_EXE}"
  IfFileExists "$SMPROGRAMS\${SM_Folder}\${LNK_NAME}" +2
    DetailPrint "Warning: the Start Menu shortcut could not be created."
SectionEnd

Section "Desktop shortcut" Shortcuts_Desktop
  SetRegView 64
  SetShellVarContext all
  CreateShortCut "$DESKTOP\${LNK_NAME}" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  IfFileExists "$DESKTOP\${LNK_NAME}" +2
    DetailPrint "Warning: the Desktop shortcut could not be created."
SectionEnd

;--------------------------------
;Descriptions

  LangString DESC_InstSec ${LANG_ENGLISH} "All the program files"
  LangString DESC_Shortcuts_StartMenu ${LANG_ENGLISH} "Launch & Uninstall shortcuts, placed into your Start Menu."
  LangString DESC_Shortcuts_Desktop ${LANG_ENGLISH} "Shortcut to launch the program, placed onto your Desktop."

  !insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
    !insertmacro MUI_DESCRIPTION_TEXT ${InstSec} $(DESC_InstSec)
    !insertmacro MUI_DESCRIPTION_TEXT ${Shortcuts_StartMenu} $(DESC_Shortcuts_StartMenu)
    !insertmacro MUI_DESCRIPTION_TEXT ${Shortcuts_Desktop} $(DESC_Shortcuts_Desktop)
  !insertmacro MUI_FUNCTION_DESCRIPTION_END

;--------------------------------
;Uninstaller Section

; Delete a Run value only when its command points at this install's exe
; (quoted or unquoted, -tray or not). Another copy (portable) that
; registered autostart for itself keeps its entry.
!macro DeleteRunValueIfOurs ValueName ExeName
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${ValueName}"
  ${If} $0 == '"$INSTDIR\${ExeName}" -tray'
  ${OrIf} $0 == '"$INSTDIR\${ExeName}"'
  ${OrIf} $0 == '$INSTDIR\${ExeName} -tray'
  ${OrIf} $0 == '$INSTDIR\${ExeName}'
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${ValueName}"
  ${EndIf}
!macroend

; Delete a protocol registration only when it points at this install.
!macro DeleteProtocolIfOurs Root Scheme ExeName
  ReadRegStr $0 ${Root} "Software\Classes\${Scheme}\shell\open\command" ""
  ${If} $0 == '"$INSTDIR\${ExeName}" "%1"'
  ${OrIf} $0 == '$INSTDIR\${ExeName} "%1"'
    DeleteRegKey ${Root} "Software\Classes\${Scheme}"
  ${EndIf}
!macroend

Function un.onInit
  SetRegView 64
  ; Ownership: this uninstaller only removes the install the registry
  ; says it belongs to (audit6 Medium). A copied/moved uninstaller
  ; run from another folder used to delete same-named files there
  ; and strip the real install's registration.
  ReadRegStr $0 HKLM "${UNINST_PATH}" "InstallLocation"
  ReadRegStr $1 HKLM "${UNINST_PATH}" "UninstallString"
  ${If} $0 != "$INSTDIR"
  ${OrIf} $1 != '"$INSTDIR\${UNINSTALL_EXE}"'
    MessageBox MB_OK|MB_ICONSTOP "This uninstaller does not belong to the XinSteamSwitcher install in $INSTDIR, so nothing was removed. Run the uninstaller from the installed folder, or reinstall XinSteamSwitcher and uninstall again."
    Abort
  ${EndIf}
  Call un.CheckAppNotRunning
FunctionEnd

Section "Uninstall"
  SetRegView 64
  SetShellVarContext all
  Call un.CheckAppNotRunning

  ; Remove only files this installer/app is known to have placed here.
  ; RMDir /r "$INSTDIR" also deleted anything else the user kept in the
  ; folder, including a portable XinSteamSwitcher data folder with the
  ; Steam Guard vault in it.
  Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
  ; Delete results are checked (audit6 Medium): a locked/read-only
  ; exe used to survive while the registry entry and shortcuts were
  ; stripped anyway, leaving a broken install nothing could remove.
  ${If} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
    MessageBox MB_OK|MB_ICONSTOP "XinSteamSwitcher could not be removed: $INSTDIR\${PRODUCT_EXECUTABLE} could not be deleted. Close the app, check the folder is writable, and run the uninstaller again. Nothing else was removed."
    Abort
  ${EndIf}
  Delete "$INSTDIR\${UNINSTALL_EXE}"
  ${If} ${FileExists} "$INSTDIR\${UNINSTALL_EXE}"
    DetailPrint "Warning: the uninstaller file could not be deleted and was left in $INSTDIR."
  ${EndIf}
  Delete "$INSTDIR\CrashDump.json"
  Delete "$INSTDIR\Platforms.json.old"
  Delete "$INSTDIR\GameStats.json.old"
  ; Portable data beside the exe is user data, kept like the AppData
  ; copy below - and kept whole: the settings file and move marker that
  ; belong to it stay too, instead of being deleted out from under a
  ; data folder that remains. Without portable data they are this
  ; install's leftovers and go. (The per-user bootstrap folder, which
  ; points at a custom data location, is likewise kept with the data.)
  ${If} ${FileExists} "$INSTDIR\${SM_Folder}\*.*"
  ${OrIf} ${FileExists} "$INSTDIR\XinSteamSwitcher.settings.json"
    DetailPrint "Portable user data in $INSTDIR\${SM_Folder} was kept."
  ${Else}
    Delete "$INSTDIR\userdata-move.pending.json"
    Delete "$INSTDIR\XinSteamSwitcher.settings.json"
    RMDir "$INSTDIR"
  ${EndIf}

  ; User data in %AppData%\XinSteamSwitcher is deliberately kept: it
  ; holds accounts and the Steam Guard vault, and uninstalling the app
  ; must not destroy them. Only the installer's own one-shot markers
  ; (per-user and the all-users copies older installers wrote) go.
  !insertmacro DeleteMarkerIfPlain "OfflineMode.yes"
  !insertmacro DeleteMarkerIfPlain "OfflineMode.no"
  !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.yes"
  !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.no"
  RMDir "$AppData\${SM_Folder}"
  SetShellVarContext current
  !insertmacro DeleteMarkerIfPlain "OfflineMode.yes"
  !insertmacro DeleteMarkerIfPlain "OfflineMode.no"
  !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.yes"
  !insertmacro DeleteMarkerIfPlain "SendAnonymousStats.no"
  ; Autostart entries (Run values, current and legacy names) would
  ; otherwise keep launching a deleted exe at every sign-in - but only
  ; delete the ones pointing at this install; a portable copy's entry
  ; is not this uninstaller's to remove.
  !insertmacro DeleteRunValueIfOurs "XinSteamSwitcher" "${PRODUCT_EXECUTABLE}"
  !insertmacro DeleteRunValueIfOurs "id.xinu.xinsteamswitcher" "${PRODUCT_EXECUTABLE}"
  !insertmacro DeleteRunValueIfOurs "TcNoAccSwitcher" "TcNo-Acc-Switcher.exe"
  !insertmacro DeleteRunValueIfOurs "co.tcno.acc-switcher" "TcNo-Acc-Switcher.exe"
  ; The app's own home desktop shortcut lives in the per-user Desktop.
  ; Delete it only when it targets this install (checked via
  ; WScript.Shell, NSIS cannot read .lnk targets natively).
  ; Paths travel via the environment, never interpolated into the
  ; PowerShell command: an apostrophe in $INSTDIR/$DESKTOP (e.g.
  ; C:\Users\O'Brien) broke the single-quoted strings and could
  ; inject into the command (audit5 Low).
  System::Call 'Kernel32::SetEnvironmentVariable(t "XSS_UNINSTALL_DESKTOP", t "$DESKTOP")'
  System::Call 'Kernel32::SetEnvironmentVariable(t "XSS_UNINSTALL_INSTDIR", t "$INSTDIR")'
  ExecWait `"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "try { $$sh=New-Object -ComObject WScript.Shell; foreach ($$lnk in @((Join-Path $$env:XSS_UNINSTALL_DESKTOP '${LNK_NAME}'),(Join-Path $$env:XSS_UNINSTALL_DESKTOP 'TcNo Account Switcher.lnk'))) { if (Test-Path -LiteralPath $$lnk) { $$t=$$sh.CreateShortcut($$lnk).TargetPath; if ($$t -eq (Join-Path $$env:XSS_UNINSTALL_INSTDIR '${PRODUCT_EXECUTABLE}') -or $$t -eq (Join-Path $$env:XSS_UNINSTALL_INSTDIR 'TcNo-Acc-Switcher.exe')) { Remove-Item -LiteralPath $$lnk -Force } } } } catch { exit 1 }"` $0
  ${If} $0 != 0
    DetailPrint "Warning: the per-user Desktop shortcut could not be checked for removal."
  ${EndIf}
  SetShellVarContext all

  ; Elevated-start scheduled tasks (per-account names under our
  ; folder): delete only tasks whose action runs this install's exe.
  ; The folders are shared by every copy and every account on the
  ; machine; unregistering everything in them took out other copies'
  ; (and other users') autostart with this uninstall.
  ExecWait `"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "try { Get-ScheduledTask -TaskPath '\XinSteamSwitcher\' -ErrorAction SilentlyContinue | Where-Object { ($$_.Actions | ForEach-Object { $$_.Execute }) -contains (Join-Path $$env:XSS_UNINSTALL_INSTDIR '${PRODUCT_EXECUTABLE}') } | Unregister-ScheduledTask -Confirm:$$false } catch { exit 1 }"` $0
  ${If} $0 != 0
    DetailPrint "Warning: the elevated-start scheduled task could not be checked for removal."
  ${EndIf}
  ExecWait `"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "try { Get-ScheduledTask -TaskPath '\TcNo Account Switcher\' -ErrorAction SilentlyContinue | Where-Object { (($$_.Actions | ForEach-Object { $$_.Execute }) -contains (Join-Path $$env:XSS_UNINSTALL_INSTDIR 'TcNo-Acc-Switcher.exe')) -or (($$_.Actions | ForEach-Object { $$_.Execute }) -contains (Join-Path $$env:XSS_UNINSTALL_INSTDIR '${PRODUCT_EXECUTABLE}')) } | Unregister-ScheduledTask -Confirm:$$false } catch { exit 1 }"` $0

  ;Remove start shortcuts
  Delete "$SMPROGRAMS\${SM_Folder}\${LNK_NAME}"
  Delete "$SMPROGRAMS\${SM_Folder}\${UNINSTALL_LNK_NAME}"
  ${If} ${FileExists} "$SMPROGRAMS\${SM_Folder}\${LNK_NAME}"
    DetailPrint "Warning: the Start Menu shortcut could not be deleted."
  ${EndIf}
  RMDir "$SMPROGRAMS\${SM_Folder}"
  ;Remove desktop shortcut (all-users Desktop; only when it targets
  ;this install, same check as the per-user one above)
  System::Call 'Kernel32::SetEnvironmentVariable(t "XSS_UNINSTALL_DESKTOP", t "$DESKTOP")'
  ExecWait `"$WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "try { $$sh=New-Object -ComObject WScript.Shell; $$lnk=Join-Path $$env:XSS_UNINSTALL_DESKTOP '${LNK_NAME}'; if (Test-Path -LiteralPath $$lnk) { if ($$sh.CreateShortcut($$lnk).TargetPath -eq (Join-Path $$env:XSS_UNINSTALL_INSTDIR '${PRODUCT_EXECUTABLE}')) { Remove-Item -LiteralPath $$lnk -Force } } } catch { exit 1 }"` $0
  ${If} $0 != 0
    DetailPrint "Warning: the Desktop shortcut could not be checked for removal."
  ${EndIf}
  ;Remove uninstaller entry
  ReadRegStr $0 HKLM "${REG_APP_PATH}" ""
  ${If} $0 == "$INSTDIR\${PRODUCT_EXECUTABLE}"
    DeleteRegKey HKLM "${REG_APP_PATH}"
  ${EndIf}
  ; Legacy registration written by older installers (folder path, HKCU).
  ReadRegStr $0 HKCU "${REG_APP_PATH}" ""
  ${If} $0 == "$INSTDIR"
    DeleteRegKey HKCU "${REG_APP_PATH}"
  ${EndIf}
  DeleteRegKey HKLM "${UNINST_PATH}"
  ReadRegStr $0 HKLM "${UNINST_PATH}" "DisplayName"
  ${If} $0 != ""
    DetailPrint "Warning: the Add/Remove Programs entry could not be deleted."
  ${EndIf}
  ;Remove protocol entries only when they point at this install, so a
  ;portable copy that registered xss:// for itself keeps working.
  ReadRegStr $0 HKCU "Software\Classes\xss\shell\open\command" ""
  ${If} $0 == '"$INSTDIR\${PRODUCT_EXECUTABLE}" "%1"'
    DeleteRegKey HKCU "Software\Classes\xss"
  ${EndIf}
  !insertmacro DeleteProtocolIfOurs HKCU "tcno" "TcNo-Acc-Switcher.exe"
  ; Legacy machine-wide entries from old elevated installs, under the
  ; same ownership rule (HKCR has no Software\Classes prefix).
  ReadRegStr $0 HKCR "xss\shell\open\command" ""
  ${If} $0 == '"$INSTDIR\${PRODUCT_EXECUTABLE}" "%1"'
    DeleteRegKey HKCR "xss"
  ${EndIf}
  ReadRegStr $0 HKCR "tcno\shell\open\command" ""
  ${If} $0 == '"$INSTDIR\TcNo-Acc-Switcher.exe" "%1"'
  ${OrIf} $0 == '"$INSTDIR\${PRODUCT_EXECUTABLE}" "%1"'
    DeleteRegKey HKCR "tcno"
  ${EndIf}
SectionEnd
