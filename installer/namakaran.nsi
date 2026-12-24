; Installer for Namakaran. build.sh runs: makensis -DVERSION=2.2.0 -DFILES=<folder with the files> -DOUT=<setup exe> installer/namakaran.nsi
; Installs for one person, without administrator rights. The uninstaller never touches the person's files.
Unicode true
!ifdef TARGET
  Target ${TARGET}
!endif
!include MUI2.nsh
!include LogicLib.nsh
!include WinVer.nsh
!include x64.nsh
!include FileFunc.nsh

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\Namakaran"
!define OLD "Software\Microsoft\Windows\CurrentVersion\Uninstall\Beeruva" ; the earlier name of this app
!define RUN "Software\Microsoft\Windows\CurrentVersion\Run"
!define STARTUP "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"

Name "Namakaran"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Namakaran"
InstallDirRegKey HKCU "${UNINST}" "InstallLocation"
RequestExecutionLevel user
ManifestDPIAware true
SetCompressor zlib
AllowSkipFiles off
BrandingText "Namakaran ${VERSION}"
SetFont "Segoe UI" 9
ShowInstDetails nevershow
ShowUninstDetails nevershow

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Namakaran"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Namakaran setup"
VIAddVersionKey "CompanyName" "Teja Swaroop Reddy"
VIAddVersionKey "LegalCopyright" "Copyright 2026 Teja Swaroop Reddy"

Var Updating  ; 1 when an earlier version is being replaced
Var OnDesktop  ; checkbox, then its state
Var DropRecords  ; checkbox, then its state

; ---- pages ----
!define MUI_ICON "..\build\icon.ico"
!define MUI_UNICON "..\build\icon.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "side-96.bmp"

!define MUI_WELCOMEPAGE_TITLE "Install Namakaran"
!define MUI_WELCOMEPAGE_TEXT "Namakaran gives badly named photos, videos and documents a clear name. Everything stays on this computer.$\r$\n$\r$\nIt is installed for you only, so it does not ask for an administrator password.$\r$\n$\r$\nIf an older version is on this computer, also under its earlier name Beeruva, it is closed and replaced. Your folders and history are kept."
!define MUI_PAGE_CUSTOMFUNCTION_PRE SharpPicture
!define MUI_PAGE_CUSTOMFUNCTION_SHOW StartShow
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE StartLeave
!insertmacro MUI_PAGE_WELCOME

!define MUI_INSTFILESPAGE_FINISHHEADER_TEXT "Namakaran is installed"
!define MUI_INSTFILESPAGE_FINISHHEADER_SUBTEXT " "
!define MUI_INSTFILESPAGE_ABORTHEADER_TEXT "Namakaran was not installed"
!define MUI_INSTFILESPAGE_ABORTHEADER_SUBTEXT "Nothing was changed. You can run this setup again."
!insertmacro MUI_PAGE_INSTFILES

!define MUI_FINISHPAGE_TITLE "Namakaran is ready"
!define MUI_FINISHPAGE_TEXT "You will find Namakaran in the Start menu.$\r$\n$\r$\nWhen you close its window, it stays near the clock and names new files in the folders you chose."
!define MUI_FINISHPAGE_RUN "$INSTDIR\Namakaran.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Namakaran"
!define MUI_PAGE_CUSTOMFUNCTION_SHOW HideExtra
!insertmacro MUI_PAGE_FINISH

UninstPage custom un.Ask un.Asked
!define MUI_UNINSTFILESPAGE_FINISHHEADER_TEXT "Namakaran was removed"
!define MUI_UNINSTFILESPAGE_FINISHHEADER_SUBTEXT "Your files were not touched."
!define MUI_UNINSTFILESPAGE_ABORTHEADER_TEXT "Namakaran was not removed"
!define MUI_UNINSTFILESPAGE_ABORTHEADER_SUBTEXT "Nothing was changed. You can try again."
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

!macro Say text ; one plain line above the progress bar
  SetDetailsPrint textonly
  DetailPrint "${text}"
  SetDetailsPrint none
!macroend

; ---- shared: close the app and wait until its files can be replaced ----
!macro CloseApp un
Function ${un}CloseApp
  IfFileExists "$INSTDIR\Namakaran.exe" 0 done
  SetFileAttributes "$INSTDIR\Namakaran.exe" NORMAL
  ask:
  !insertmacro Say "Closing Namakaran"
  ExecWait '"$INSTDIR\Namakaran.exe" --quit'
  StrCpy $1 0
  try:
  ClearErrors
  FileOpen $0 "$INSTDIR\Namakaran.exe" a
  IfErrors locked
  FileClose $0
  Goto done
  locked:
  IntOp $1 $1 + 1
  IntCmp $1 40 0 wait ; ten seconds
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Namakaran is still running, so its files cannot be changed yet.$\r$\n$\r$\nRight-click the Namakaran icon near the clock and choose Quit. Then choose Retry." /SD IDCANCEL IDRETRY ask
  Abort "Namakaran is still running, so nothing was changed."
  wait:
  Sleep 250
  Goto try
  done:
FunctionEnd
!macroend
!insertmacro CloseApp ""
!insertmacro CloseApp "un."

; ---- install ----
Function .onInit
  System::Call 'kernel32::CreateMutex(p 0, i 0, t "NamakaranSetup") p .r1 ?e'
  Pop $0
  ${If} $0 = 183 ; already exists
    MessageBox MB_OK|MB_ICONINFORMATION "Namakaran setup is already open." /SD IDOK
    Abort
  ${EndIf}
  ${If} ${AtLeastWin10}
  ${AndIf} ${IsNativeAMD64}
  ${OrIf} ${AtLeastWin11}
    ; good: 64-bit Windows 10, or any Windows 11
  ${Else}
    MessageBox MB_OK|MB_ICONSTOP "Namakaran needs 64-bit Windows 10 or Windows 11. This computer has an older or a 32-bit Windows, so Namakaran cannot run here." /SD IDOK
    SetErrorLevel 3
    Quit
  ${EndIf}
  StrCpy $Updating 0
  ${If} ${FileExists} "$INSTDIR\Namakaran.exe"
  ${OrIf} ${FileExists} "$LOCALAPPDATA\Beeruva\index.db"
    StrCpy $Updating 1
  ${EndIf}
  StrCpy $OnDesktop 0
  ${If} ${FileExists} "$DESKTOP\Namakaran.lnk"
  ${OrIf} ${FileExists} "$DESKTOP\Beeruva.lnk"
    StrCpy $OnDesktop 1
  ${EndIf}
FunctionEnd

Function SharpPicture ; the side picture is drawn for 100%, 125% and 150% screens
  System::Call 'user32::GetDC(p 0) p .r0'
  System::Call 'gdi32::GetDeviceCaps(p r0, i 88) i .r1'
  System::Call 'user32::ReleaseDC(p 0, p r0)'
  ${If} $1 >= 144
    File "/oname=$PLUGINSDIR\modern-wizard.bmp" "side-144.bmp"
  ${ElseIf} $1 > 96
    File "/oname=$PLUGINSDIR\modern-wizard.bmp" "side-120.bmp"
  ${EndIf}
FunctionEnd

Function StartShow
  StrCpy $1 $OnDesktop
  ${NSD_CreateCheckbox} 120u 177u 195u 12u "Put a shortcut on the &desktop"
  Pop $OnDesktop
  SetCtlColors $OnDesktop "" "${MUI_BGCOLOR}"
  ${NSD_SetState} $OnDesktop $1
  GetDlgItem $0 $HWNDPARENT 1
  ${If} $Updating = 1
    SendMessage $mui.WelcomePage.Title ${WM_SETTEXT} 0 "STR:Update to Namakaran ${VERSION}"
    SendMessage $mui.WelcomePage.Text ${WM_SETTEXT} 0 "STR:This replaces the version on this computer with Namakaran ${VERSION}. Its earlier name was Beeruva. Your folders, history and files stay as they are.$\r$\n$\r$\nIf the app is open, it is closed first."
    SendMessage $0 ${WM_SETTEXT} 0 "STR:&Update"
  ${Else}
    SendMessage $0 ${WM_SETTEXT} 0 "STR:&Install"
  ${EndIf}
FunctionEnd

Function StartLeave
  ${NSD_GetState} $OnDesktop $OnDesktop
FunctionEnd

Function HideExtra
  GetDlgItem $0 $HWNDPARENT 2 ; Cancel
  ShowWindow $0 ${SW_HIDE}
  GetDlgItem $0 $HWNDPARENT 3 ; Back
  ShowWindow $0 ${SW_HIDE}
FunctionEnd

Section "Namakaran" Main
  SetOutPath "$INSTDIR"
  Call CloseApp
  !insertmacro Say "Copying files"
  File "${FILES}/Namakaran.exe"
  File "${FILES}/README.txt"
  File "${FILES}/THIRD_PARTY.txt"
  Delete "$INSTDIR\setup-ai.ps1" ; from version 1
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  !insertmacro Say "Replacing the older copy"
  ExecWait '"$INSTDIR\Namakaran.exe" --replace' ; closes a copy that runs from another folder and moves it to the Recycle Bin

  ; Beeruva is the earlier name of this app. Its records move when Namakaran starts for the first time.
  ReadRegStr $0 HKCU "${RUN}" "Beeruva"
  ${If} $0 != ""
    WriteRegStr HKCU "${RUN}" "Namakaran" '"$INSTDIR\Namakaran.exe" --background'
    DeleteRegValue HKCU "${RUN}" "Beeruva"
  ${EndIf}
  ReadRegStr $2 HKCU "${OLD}" "InstallLocation"
  ${If} $2 != ""
  ${AndIf} ${FileExists} "$2\Uninstall.exe"
    ExecWait '"$2\Uninstall.exe" /S _?=$2' ; keeps the records
    Delete "$2\Uninstall.exe"
    RMDir "$2"
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\Namakaran.lnk" "$INSTDIR\Namakaran.exe" "" "" "" "" "" "Clear names for your files"
  ${If} $OnDesktop = 1
    CreateShortcut "$DESKTOP\Namakaran.lnk" "$INSTDIR\Namakaran.exe" "" "" "" "" "" "Clear names for your files"
  ${Else}
    Delete "$DESKTOP\Namakaran.lnk"
  ${EndIf}

  ReadRegStr $0 HKCU "${RUN}" "Namakaran" ; it starts with Windows: make sure that is this copy
  ${If} $0 != ""
    WriteRegStr HKCU "${RUN}" "Namakaran" '"$INSTDIR\Namakaran.exe" --background'
  ${EndIf}

  WriteRegStr HKCU "${UNINST}" "DisplayName" "Namakaran"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Teja Swaroop Reddy"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\Namakaran.exe,0"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINST}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
  SectionGetSize ${Main} $0
  WriteRegDWORD HKCU "${UNINST}" "EstimatedSize" $0
  !insertmacro Say "Done"
SectionEnd

Function .onInstSuccess ; the app updates itself with /S /OPEN, or /S /BACK when nobody asked
  ${If} ${Silent}
    ${GetParameters} $0
    ClearErrors
    ${GetOptions} $0 "/OPEN" $1
    ${IfNot} ${Errors}
      Exec '"$INSTDIR\Namakaran.exe"'
    ${EndIf}
    ClearErrors
    ${GetOptions} $0 "/BACK" $1
    ${IfNot} ${Errors}
      Exec '"$INSTDIR\Namakaran.exe" --background'
    ${EndIf}
    ClearErrors
  ${EndIf}
FunctionEnd

; ---- uninstall ----
Function un.onInit
  StrCpy $DropRecords 0
FunctionEnd

Function un.Ask
  !insertmacro MUI_HEADER_TEXT "Remove Namakaran" "Your files stay where they are."
  nsDialogs::Create 1018
  Pop $0
  ${NSD_CreateLabel} 0 0 100% 28u "This removes the Namakaran app from this computer. Your files stay exactly where they are, with the names they have now."
  Pop $0
  ${NSD_CreateCheckbox} 0 38u 100% 12u "Also &remove Namakaran's own records"
  Pop $DropRecords
  ${NSD_CreateLabel} 12u 52u 280u 40u "That means its settings, its list of your files, the history that can undo renames, and the AI model if you added one. Leave this empty if you may install Namakaran again."
  Pop $0
  GetDlgItem $0 $HWNDPARENT 1
  SendMessage $0 ${WM_SETTEXT} 0 "STR:&Remove"
  nsDialogs::Show
FunctionEnd

Function un.Asked
  ${NSD_GetState} $DropRecords $DropRecords
FunctionEnd

Section "Uninstall"
  SetOutPath "$TEMP"
  Call un.CloseApp
  !insertmacro Say "Removing the app"
  Delete "$INSTDIR\Namakaran.exe"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\THIRD_PARTY.txt"
  Delete "$INSTDIR\setup-ai.ps1"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Namakaran.lnk"
  Delete "$DESKTOP\Namakaran.lnk"
  DeleteRegValue HKCU "${RUN}" "Namakaran"
  DeleteRegValue HKCU "${STARTUP}" "Namakaran"
  DeleteRegKey HKCU "${UNINST}"

  ; Only files that Namakaran or version 1 made, by name. A folder goes only when nothing else is left in it.
  ${If} $DropRecords = 1
    StrCpy $0 "$LOCALAPPDATA\Namakaran"
    Delete "$0\index.db"
    Delete "$0\index.db-wal"
    Delete "$0\index.db-shm"
    Delete "$0\damaged-*.db"
    Delete "$0\activity.log"
    Delete "$0\activity-old.log"
    Delete "$0\crash.txt"
    Delete "$0\crash-last.txt"
    Delete "$0\running.json"
    Delete "$0\scans\page-*.png"
    Delete "$0\scans\test-*.png"
    Delete "$0\scans\reader.ps1"
    RMDir "$0\scans"
    Delete "$0\ai\llama*.exe"
    Delete "$0\ai\*.dll"
    Delete "$0\ai\LICENSE*"
    Delete "$0\ai\Qwen3.5-0.8B-Q4_K_M.gguf"
    Delete "$0\ai\Qwen3.5-0.8B-Q4_K_M.gguf.part"
    Delete "$0\ai\Qwen3.5-0.8B-mmproj-F16.gguf"
    Delete "$0\ai\Qwen3.5-0.8B-mmproj-F16.gguf.part"
    Delete "$0\ai\engine-b13689.zip.part"
    RMDir /r "$0\ai\engine-b13689"
    RMDir "$0\ai"
    Delete "$0\look.ps1"
    Delete "$0\preview.jpg"
    Delete "$0\update\Namakaran-Setup.exe"
    Delete "$0\update\Namakaran-Setup.exe.part"
    RMDir "$0\update"
    RMDir "$0"
  ${EndIf}
  !insertmacro Say "Done"
SectionEnd
