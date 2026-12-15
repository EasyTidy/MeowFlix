; MeowFlix Windows installer (NSIS 3, Unicode). Per-user, no admin.
;
; Build (from the staged release layout, i.e. the extracted release .zip):
;   makensis -DVERSION=v1.7.0.20261213 -DNUMVERSION=1.7.0.1213 -DARCH=amd64 \
;            -DSRCDIR=/path/to/stage -DOUTFILE=/path/to/meowflix_v1.7.0.20261213_windows_amd64_setup.exe \
;            packaging/windows/meowflix.nsi
;
; VERSION is the release tag. NUMVERSION is the four 16-bit numbers
; VIProductVersion takes: the three version parts plus MMDD (the full
; YYYYMMDD build date is too large for the last field).
;
; SRCDIR must contain: meowflix.exe, meowflix.example.yaml, meowflix.ico,
; README.md, CHANGELOG.md, 新手入门指南.md, Getting-Started-Windows.md,
; the *.bat shims and deploy/windows/ (the same
; layout as the release .zip, so the double-click .bat flow keeps working).
;
; Installs to %LOCALAPPDATA%\Programs\MeowFlix: the config lives next to the
; exe and the settings page writes it, which Program Files would forbid.
;
; This release renamed the product from MeowFlixEmby to MeowFlix. An existing
; per-user install is moved into the new folder (config/database included) and
; its shortcuts/registry entries are replaced. A custom install path is moved
; to the sibling MeowFlix folder when possible. The old Windows service cannot
; be replaced without elevation, so the installer points the user to the
; settings page; the new binary still recognizes the old service name.

Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!ifndef VERSION
  !define VERSION "v0.0.0"
!endif
!ifndef NUMVERSION
  !define NUMVERSION "0.0.0.0"
!endif
!ifndef ARCH
  !define ARCH "amd64"
!endif
!ifndef SRCDIR
  !error "pass -DSRCDIR=<staged release dir>"
!endif
!ifndef OUTFILE
  !define OUTFILE "meowflix_${VERSION}_windows_${ARCH}_setup.exe"
!endif

; Third-party notices / FFmpeg (GPLv3) licence, shown and installed with the app.
; makensis changes the working directory to this script's directory before
; compiling, so reference the file relative to that directory. Building with
; ${__FILEDIR__}/... would be resolved twice (Linux CI failed to open it).
!define NOTICES "THIRD_PARTY_NOTICES.txt"

!define APPNAME        "MeowFlix"
!define LEGACY_APPNAME "MeowFlixEmby"
!define PUBLISHER      "EasyTidy"
!define UNINST_KEY     "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APPNAME}"
!define LEGACY_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${LEGACY_APPNAME}"
!define RUN_KEY        "Software\Microsoft\Windows\CurrentVersion\Run"
!define SERVICE_KEY    "SYSTEM\CurrentControlSet\Services\${APPNAME}"
!define LEGACY_SERVICE_KEY "SYSTEM\CurrentControlSet\Services\${LEGACY_APPNAME}"

Var LEGACY_INSTDIR

Name "${APPNAME} ${VERSION}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\${APPNAME}"
InstallDirRegKey HKCU "Software\${APPNAME}" "InstallDir"
BrandingText "${APPNAME} ${VERSION} (${ARCH})"

VIProductVersion "${NUMVERSION}"
VIAddVersionKey /LANG=2052 "ProductName" "${APPNAME}"
VIAddVersionKey /LANG=2052 "CompanyName" "${PUBLISHER}"
VIAddVersionKey /LANG=2052 "FileDescription" "${APPNAME} 安装程序"
VIAddVersionKey /LANG=2052 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "LegalCopyright" "MIT License"

!include "MUI2.nsh"
!include "LogicLib.nsh"

!define MUI_ICON   "${SRCDIR}/meowflix.ico"
!define MUI_UNICON "${SRCDIR}/meowflix.ico"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_NODESC

!define MUI_FINISHPAGE_RUN "$INSTDIR\meowflix.exe"
!define MUI_FINISHPAGE_RUN_TEXT "启动 MeowFlix 并打开设置"
!define MUI_FINISHPAGE_SHOWREADME ""
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED
!define MUI_FINISHPAGE_SHOWREADME_TEXT "打开安装目录"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION OpenInstallDir

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${NOTICES}"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

; ---------------------------------------------------------------------------
; A running meowflix.exe (console, autostart or service) locks the file.
; Offer to stop only the process started from this install directory; never
; kill other meowflix.exe copies.
; ---------------------------------------------------------------------------
!macro WaitUntilNotRunning UN
Function ${UN}WaitUntilNotRunning
  IfFileExists "$INSTDIR\meowflix.exe" 0 done
  retry:
    ClearErrors
    FileOpen $0 "$INSTDIR\meowflix.exe" a
    IfErrors locked
    FileClose $0
    Goto done
  locked:
    MessageBox MB_YESNO|MB_ICONQUESTION "MeowFlix 正在运行（$INSTDIR\meowflix.exe）。$\r$\n$\r$\n是否结束它并继续？$\r$\n（选「否」可以先自己从托盘菜单退出，然后重试）" IDYES kill
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "请先退出 MeowFlix，然后点「重试」。" IDRETRY retry
    Abort
  kill:
    ; Match on the full image path so other installations are left alone.
    nsExec::Exec `powershell.exe -NoProfile -NonInteractive -Command "Get-Process -Name meowflix -ErrorAction SilentlyContinue | Where-Object { $$_.Path -eq $$env:MF_EXE } | Stop-Process -Force"`
    Pop $0
    Sleep 1000
    ClearErrors
    FileOpen $0 "$INSTDIR\meowflix.exe" a
    IfErrors 0 +3
      MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "无法结束 MeowFlix。如果它以 Windows 服务运行，请先停止服务（需要管理员），然后点「重试」。" IDRETRY retry
      Abort
    FileClose $0
  done:
FunctionEnd
!macroend
!insertmacro WaitUntilNotRunning ""
!insertmacro WaitUntilNotRunning "un."

Function .onInit
  StrCpy $LEGACY_INSTDIR ""

  ; An install from before the rename: its registry key first, then the old
  ; default location. Only migrate while the directory page still points at
  ; the new default (a /D override is left alone).
  ReadRegStr $0 HKCU "Software\${LEGACY_APPNAME}" "InstallDir"
  StrCmp $0 "" 0 +2
    StrCpy $0 "$LOCALAPPDATA\Programs\${LEGACY_APPNAME}"
  IfFileExists "$0\meowflix.exe" 0 init_done
  StrCmp $INSTDIR "$LOCALAPPDATA\Programs\${APPNAME}" 0 init_done

  ; A custom old path keeps its parent: D:\Apps\MeowFlixEmby -> D:\Apps\MeowFlix.
  StrCpy $1 "$0" "" -12
  StrCmp $1 "${LEGACY_APPNAME}" 0 init_custom_leaf
    StrCpy $2 "$0" -13
    StrCpy $3 "$2\${APPNAME}"
    Goto init_have_new_path
  init_custom_leaf:
    ; The leaf is not the product name (e.g. D:\Apps\Meow): move it into the
    ; default new folder so the config still comes along.
    StrCpy $3 "$INSTDIR"
  init_have_new_path:
  IfFileExists "$3\meowflix.exe" init_done ; both installs exist: leave them alone
  StrCpy $LEGACY_INSTDIR "$0"
  StrCpy $INSTDIR "$3"

  init_done:
  ; nsExec children inherit the environment: pass the path without quoting it
  ; into the PowerShell command line.
  System::Call 'kernel32::SetEnvironmentVariable(t "MF_EXE", t "$INSTDIR\meowflix.exe")'
FunctionEnd

Function .onVerifyInstDir
  System::Call 'kernel32::SetEnvironmentVariable(t "MF_EXE", t "$INSTDIR\meowflix.exe")'
FunctionEnd

Function un.onInit
  System::Call 'kernel32::SetEnvironmentVariable(t "MF_EXE", t "$INSTDIR\meowflix.exe")'
FunctionEnd

Function OpenInstallDir
  ExecShell "open" "$INSTDIR"
FunctionEnd

; Remove every ui-<version>/ directory. The updater keeps one per version so a
; running shell never blocks an upgrade; the uninstaller drops them all.
Function un.RemoveShellDirs
  ; Re-run FindFirst after each deletion: mutating the directory during
  ; FindNext can end the enumeration early and leave an old ui-<version>
  ; behind. The counter turns an undeletable directory into a stop instead of
  ; an endless loop.
  StrCpy $2 0
  again:
    IntOp $2 $2 + 1
    IntCmp $2 50 done
    FindFirst $0 $1 "$INSTDIR\ui-*"
    StrCmp $1 "" close
    StrCmp $1 "." close
    StrCmp $1 ".." close
    ; Only directories: a stray file named ui-* is not ours to delete here.
    IfFileExists "$INSTDIR\$1\*.*" 0 close
    RMDir /r "$INSTDIR\$1"
  close:
    FindClose $0
    Goto again
  done:
    FindClose $0
FunctionEnd

; ---------------------------------------------------------------------------
; Sections
; ---------------------------------------------------------------------------
Section "MeowFlix（必需）" SecMain
  SectionIn RO

  ; Rename migration: stop the old install, move the whole folder (config and
  ; database included), and drop the old shortcuts/registry/autostart entries.
  ${If} $LEGACY_INSTDIR != ""
    Push $INSTDIR
    StrCpy $INSTDIR $LEGACY_INSTDIR
    System::Call 'kernel32::SetEnvironmentVariable(t "MF_EXE", t "$INSTDIR\meowflix.exe")'
    Call WaitUntilNotRunning

    ; A settings window keeps meowflix_ui.exe open; close only the shell that
    ; belongs to the old install directory.
    System::Call 'kernel32::SetEnvironmentVariable(t "MF_OLD_DIR", t "$LEGACY_INSTDIR")'
    nsExec::Exec `powershell.exe -NoProfile -NonInteractive -Command "Get-Process -Name meowflix_ui -ErrorAction SilentlyContinue | Where-Object { $$_.Path -like ($$env:MF_OLD_DIR + '\ui-*\meowflix_ui.exe') } | Stop-Process -Force"`
    Pop $0
    Pop $INSTDIR
    System::Call 'kernel32::SetEnvironmentVariable(t "MF_EXE", t "$INSTDIR\meowflix.exe")'

    RMDir "$INSTDIR" ; succeeds only when the new folder is empty
    ClearErrors
    Rename "$LEGACY_INSTDIR" "$INSTDIR"
    IfErrors 0 migrate_moved
      MessageBox MB_OK|MB_ICONSTOP "无法把旧安装目录移动到：$\r$\n$INSTDIR$\r$\n$\r$\n请先完全退出 MeowFlix（包括设置窗口），或手动把旧目录改名后重试。"
      Abort
    migrate_moved:

    DeleteRegKey HKCU "Software\${LEGACY_APPNAME}"
    DeleteRegKey HKCU "${LEGACY_UNINST_KEY}"
    Delete "$DESKTOP\${LEGACY_APPNAME}.lnk"
    Delete "$SMPROGRAMS\${LEGACY_APPNAME}\${LEGACY_APPNAME}.lnk"
    Delete "$SMPROGRAMS\${LEGACY_APPNAME}\新手入门指南.lnk"
    Delete "$SMPROGRAMS\${LEGACY_APPNAME}\卸载 ${LEGACY_APPNAME}.lnk"
    RMDir "$SMPROGRAMS\${LEGACY_APPNAME}"
    DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_APPNAME}"
    Delete "$LOCALAPPDATA\${LEGACY_APPNAME}\meowflix-autostart.vbs"
    Delete "$LOCALAPPDATA\${LEGACY_APPNAME}\meowflix.ico"

    ; Move the per-user data folder too, when the new one is not in use yet.
    IfFileExists "$LOCALAPPDATA\${APPNAME}\*.*" migrate_data_done
      IfFileExists "$LOCALAPPDATA\${LEGACY_APPNAME}\*.*" 0 migrate_data_done
        Rename "$LOCALAPPDATA\${LEGACY_APPNAME}" "$LOCALAPPDATA\${APPNAME}"
    migrate_data_done:

    ; Replacing a Windows service needs administrator rights.
    ReadRegStr $0 HKLM "${LEGACY_SERVICE_KEY}" "ImagePath"
    StrCmp $0 "" migrate_done
      MessageBox MB_OK|MB_ICONINFORMATION "检测到旧版 Windows 服务「${LEGACY_APPNAME}」。$\r$\n安装完成后，请在设置页的「运行方式」里先卸载旧服务，再安装新服务（需要管理员权限）。"
    migrate_done:
  ${EndIf}

  Call WaitUntilNotRunning

  SetOutPath "$INSTDIR"
  File "${SRCDIR}/meowflix.exe"
  File "${SRCDIR}/meowflix.example.yaml"
  File "${SRCDIR}/meowflix.ico"
  File "${SRCDIR}/README.md"
  File "${SRCDIR}/CHANGELOG.md"
  File "${SRCDIR}/新手入门指南.md"
  File "${SRCDIR}/Getting-Started-Windows.md"
  File "${NOTICES}"
  File "${SRCDIR}/*.bat"
  SetOutPath "$INSTDIR\deploy\windows"
  File "${SRCDIR}/deploy/windows/*.bat"
  File "${SRCDIR}/deploy/windows/*.ps1"
  ; Flutter shell: one versioned directory (ui-<tag>/), replaced by the
  ; updater. VERSION is the release tag, the same value used for the
  ; directory name in the archive.
  SetOutPath "$INSTDIR\ui-${VERSION}"
  File /r "${SRCDIR}/ui-${VERSION}/*.*"
  SetOutPath "$INSTDIR"
  ; meowflix.yaml is never shipped, so an existing config is never touched.
  ; Remove the updater's leftover backup of a previous version, if any.
  Delete "$INSTDIR\meowflix.exe.old"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "Software\${APPNAME}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\meowflix.ico"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "URLInfoAbout" "https://github.com/EasyTidy/MeowFlix"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" 20480

  ; Start menu: meowflix.exe with no arguments opens the settings page and
  ; starts MeowFlix first if it is not running.
  CreateDirectory "$SMPROGRAMS\${APPNAME}"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\${APPNAME}.lnk" "$INSTDIR\meowflix.exe" "" "$INSTDIR\meowflix.ico" 0
  CreateShortcut "$SMPROGRAMS\${APPNAME}\新手入门指南.lnk" "$INSTDIR\新手入门指南.md"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\卸载 ${APPNAME}.lnk" "$INSTDIR\uninstall.exe"
SectionEnd

Section "桌面快捷方式" SecDesktop
  ; Same name as the shortcut the settings page creates, so they replace
  ; each other instead of piling up.
  CreateShortcut "$DESKTOP\${APPNAME}.lnk" "$INSTDIR\meowflix.exe" "" "$INSTDIR\meowflix.ico" 0
SectionEnd

; ---------------------------------------------------------------------------
; Uninstaller
; ---------------------------------------------------------------------------
Section "Uninstall"
  ReadRegStr $1 HKLM "${SERVICE_KEY}" "ImagePath"
  ReadRegStr $2 HKLM "${LEGACY_SERVICE_KEY}" "ImagePath"
  ${If} $1 != ""
    MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "检测到已安装 Windows 服务「${APPNAME}」，卸载程序无法移除它（需要管理员权限）。$\r$\n$\r$\n请先在设置页的「运行方式」中卸载服务，或以管理员身份运行：$\r$\n  meowflix.exe -service uninstall$\r$\n$\r$\n仍要继续卸载其余文件吗？" IDOK +2
    Abort
  ${EndIf}
  ${If} $2 != ""
    MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "检测到旧版 Windows 服务「${LEGACY_APPNAME}」，卸载程序无法移除它（需要管理员权限）。$\r$\n$\r$\n请先在设置页的「运行方式」中卸载服务，或以管理员身份运行：$\r$\n  meowflix.exe -service uninstall$\r$\n$\r$\n仍要继续卸载其余文件吗？" IDOK +2
    Abort
  ${EndIf}

  Call un.WaitUntilNotRunning

  ; Login autostart (setup-autostart.ps1 / settings page) and its launcher.
  DeleteRegValue HKCU "${RUN_KEY}" "${APPNAME}"
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_APPNAME}"
  Delete "$LOCALAPPDATA\${APPNAME}\meowflix-autostart.vbs"
  Delete "$LOCALAPPDATA\${LEGACY_APPNAME}\meowflix-autostart.vbs"
  Delete "$LOCALAPPDATA\${APPNAME}\meowflix.ico"
  Delete "$LOCALAPPDATA\${LEGACY_APPNAME}\meowflix.ico"
  RMDir "$LOCALAPPDATA\${APPNAME}"
  RMDir "$LOCALAPPDATA\${LEGACY_APPNAME}"

  Delete "$DESKTOP\${APPNAME}.lnk"
  Delete "$DESKTOP\${LEGACY_APPNAME}.lnk"
  Delete "$SMPROGRAMS\${APPNAME}\${APPNAME}.lnk"
  Delete "$SMPROGRAMS\${APPNAME}\新手入门指南.lnk"
  Delete "$SMPROGRAMS\${APPNAME}\卸载 ${APPNAME}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_APPNAME}\${LEGACY_APPNAME}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_APPNAME}\新手入门指南.lnk"
  Delete "$SMPROGRAMS\${LEGACY_APPNAME}\卸载 ${LEGACY_APPNAME}.lnk"
  RMDir "$SMPROGRAMS\${APPNAME}"
  RMDir "$SMPROGRAMS\${LEGACY_APPNAME}"

  Delete "$INSTDIR\meowflix.exe"
  Delete "$INSTDIR\meowflix.exe.old"
  Delete "$INSTDIR\meowflix.exe.new"
  Delete "$INSTDIR\meowflix.example.yaml"
  Delete "$INSTDIR\meowflix.ico"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\CHANGELOG.md"
  Delete "$INSTDIR\新手入门指南.md"
  Delete "$INSTDIR\Getting-Started-Windows.md"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\*.bat"
  Call un.RemoveShellDirs
  ; Downloaded ffprobe (optional, third-party) lives in the app data folder.
  RMDir /r "$LOCALAPPDATA\${APPNAME}\ffprobe"
  RMDir /r "$LOCALAPPDATA\${LEGACY_APPNAME}\ffprobe"
  Delete "$INSTDIR\.meowflix-instance.json"
  RMDir /r "$INSTDIR\deploy"
  Delete "$INSTDIR\uninstall.exe"

  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY}"
  DeleteRegKey HKCU "Software\${APPNAME}"
  DeleteRegKey HKCU "Software\${LEGACY_APPNAME}"

  ; meowflix.yaml, logs and .meowflix-device-id are user data: keep them.
  RMDir "$INSTDIR"
  IfFileExists "$INSTDIR\*.*" 0 +2
    MessageBox MB_OK|MB_ICONINFORMATION "已保留你的配置文件、日志和设备 ID：$\r$\n$INSTDIR$\r$\n$\r$\n不再需要时可以手动删除这个文件夹。"
SectionEnd
