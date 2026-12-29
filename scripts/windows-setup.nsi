; Single per-user installer. Both programs come from the same desktop build.
Unicode true
RequestExecutionLevel user
ManifestSupportedOS all
ManifestDPIAware true
SetCompressor zlib
CRCCheck force
AllowSkipFiles off
!include LogicLib.nsh
!include WinVer.nsh
!include x64.nsh
!include nsDialogs.nsh
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\ThreadKite"
!define TARGET "$LOCALAPPDATA\Programs\ThreadKite"
!define RUNKEY "Software\Microsoft\Windows\CurrentVersion\Run"
Name "ThreadKite"
OutFile "${OUT}"
Icon "../web/public/favicon.ico"
UninstallIcon "../web/public/favicon.ico"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "ThreadKite"
VIAddVersionKey "FileDescription" "ThreadKite Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "ThreadKite contributors"
BrandingText "ThreadKite  ${VERSION}"
Page custom Welcome
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles
LoadLanguageFile "${NSISDIR}/Contrib/Language files/SimpChinese.nlf"
UninstallText "卸载当前用户的 ThreadKite 和开始菜单快捷方式。保留个人设置、项目和配对记录。若使用 Antigravity，请先在其中停用 ThreadKite 自动化。"
AutoCloseWindow true
Var Arch
Var Action
Var Stage
Var Previous
Var HeadFont

!macro Fail Reason
  MessageBox MB_OK|MB_ICONSTOP "${Reason}" /SD IDOK
  SetErrorLevel 1
  Abort
!macroend

!macro CheckClosed
  FindWindow $0 "ThreadKiteDesktop"
  ${If} $0 != 0
    !insertmacro Fail "请先保存工作，从系统托盘退出 ThreadKite 后再试。不会强制停止任务。"
  ${EndIf}
!macroend

; Replacing a whole directory must not move unrelated files out of view.
Function CheckContents
  FindFirst $0 $1 "$INSTDIR\*"
  ${While} $1 != ""
    ${If} $1 != "."
    ${AndIf} $1 != ".."
    ${AndIf} $1 != "ThreadKite.exe"
    ${AndIf} $1 != "ThreadKite-android.apk"
    ${AndIf} $1 != "LICENSE"
    ${AndIf} $1 != "THIRD_PARTY_NOTICES.txt"
    ${AndIf} $1 != "Uninstall.exe"
      FindClose $0
      !insertmacro Fail "安装目录中有其他文件，请先将 $1 移出 $INSTDIR 后重试。"
    ${EndIf}
    FindNext $0 $1
  ${EndWhile}
  FindClose $0
  ClearErrors
FunctionEnd

Function .onInit
  SetShellVarContext current
  SetRegView 64
  StrCpy $INSTDIR "${TARGET}"
  ${IfNot} ${AtLeastWin10}
    !insertmacro Fail "ThreadKite 需要 Windows 10 或更高版本。"
  ${EndIf}
  ${If} ${IsNativeARM64}
    StrCpy $Arch "ARM64"
  ${ElseIf} ${IsNativeAMD64}
    StrCpy $Arch "x64"
  ${Else}
    !insertmacro Fail "此安装包支持 Windows x64 和 ARM64。"
  ${EndIf}
  !insertmacro CheckClosed
  StrCpy $Action "安装"
  ${If} ${FileExists} "$INSTDIR\*.*"
    ReadRegStr $0 HKCU "${REGKEY}" "InstallLocation"
    ${If} $0 != $INSTDIR
      !insertmacro Fail "安装目录已存在，无法确认归属。请先检查 $INSTDIR。"
    ${EndIf}
    StrCpy $Action "更新"
  ${EndIf}
FunctionEnd

Function Welcome
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}
  ${NSD_CreateLabel} 4u 6u 290u 24u "$Action ThreadKite"
  Pop $0
  CreateFont $HeadFont "Microsoft YaHei UI" 15 600
  SendMessage $0 ${WM_SETFONT} $HeadFont 1
  ${NSD_CreateLabel} 4u 36u 290u 26u "已选择 Windows $Arch 版，仅为当前用户安装。完成后会在开始菜单创建快捷方式并打开客户端。"
  Pop $0
  ${NSD_CreateLabel} 4u 71u 290u 30u "需要 WebView2 和已登录的 Codex。首次使用时，选择要共享的项目，再用手机扫码配对。"
  Pop $0
  ${NSD_CreateLabel} 4u 111u 290u 28u "$INSTDIR"
  Pop $0
  GetDlgItem $0 $HWNDPARENT 1
  ${NSD_SetText} $0 "$Action并打开"
  nsDialogs::Show
FunctionEnd

; Never remove projects, profiles, pairing databases or unknown files.
!macro RemoveApp Dir
  Delete "${Dir}\ThreadKite.exe"
  Delete "${Dir}\ThreadKite-android.apk"
  Delete "${Dir}\LICENSE"
  Delete "${Dir}\THIRD_PARTY_NOTICES.txt"
  Delete "${Dir}\Uninstall.exe"
  RMDir "${Dir}"
!macroend

Section
  !insertmacro CheckClosed
  ${If} $Action == "更新"
    Call CheckContents
  ${EndIf}
  CreateDirectory "$LOCALAPPDATA\Programs"
  ClearErrors
  GetTempFileName $Stage "$LOCALAPPDATA\Programs"
  IfErrors failed
  Delete "$Stage"
  CreateDirectory "$Stage"
  IfErrors failed
  SetOutPath "$Stage"
  IfErrors failed
  ${If} $Arch == "ARM64"
    File "/oname=ThreadKite.exe" "${ARM64}/ThreadKite.exe"
    File "/oname=THIRD_PARTY_NOTICES.txt" "${ARM64}/THIRD_PARTY_NOTICES.txt"
  ${Else}
    File "/oname=ThreadKite.exe" "${AMD64}/ThreadKite.exe"
    File "/oname=THIRD_PARTY_NOTICES.txt" "${AMD64}/THIRD_PARTY_NOTICES.txt"
  ${EndIf}
  File "/oname=LICENSE" "${AMD64}/LICENSE"
  !ifdef APK
    File "/oname=ThreadKite-android.apk" "${APK}"
  !endif
  WriteUninstaller "$Stage\Uninstall.exe"
  IfErrors failed
  SetOutPath "$LOCALAPPDATA\Programs"
  ; Only swap after extraction. A locked old version stays in place.
  ${If} $Action == "更新"
    GetTempFileName $Previous "$LOCALAPPDATA\Programs"
    IfErrors failed
    Delete "$Previous"
    Rename "$INSTDIR" "$Previous"
    IfErrors failed
  ${EndIf}
  Rename "$Stage" "$INSTDIR"
  IfErrors rollback
  SetOutPath "$INSTDIR"
  WriteRegStr HKCU "${REGKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${REGKEY}" "DisplayName" "ThreadKite"
  WriteRegStr HKCU "${REGKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${REGKEY}" "DisplayIcon" "$INSTDIR\ThreadKite.exe"
  WriteRegStr HKCU "${REGKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${REGKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${REGKEY}" "NoRepair" 1
  CreateShortcut "$SMPROGRAMS\ThreadKite.lnk" "$INSTDIR\ThreadKite.exe"
  IfErrors registrationFailed
  ${If} $Previous != ""
    !insertmacro RemoveApp "$Previous"
  ${EndIf}
  IfSilent done
  ClearErrors
  Exec '"$INSTDIR\ThreadKite.exe"'
  ${If} ${Errors}
    !insertmacro Fail "已安装，请从开始菜单打开 ThreadKite。"
  ${EndIf}
  Goto done
registrationFailed:
  !insertmacro Fail "程序已保存至 $INSTDIR，未能完成开始菜单或卸载注册。请检查当前用户权限后重试。"
rollback:
  ${If} $Previous != ""
    Rename "$Previous" "$INSTDIR"
  ${EndIf}
failed:
  SetOutPath "$TEMP"
  ${If} $Stage != ""
    !insertmacro RemoveApp "$Stage"
  ${EndIf}
  !insertmacro Fail "未能完成安装。请检查剩余空间，并退出正在使用此目录的程序后重试。"
done:
SectionEnd

Function un.onInit
  SetShellVarContext current
  SetRegView 64
  ReadRegStr $0 HKCU "${REGKEY}" "InstallLocation"
  ${If} $INSTDIR != "${TARGET}"
  ${OrIf} $0 != $INSTDIR
    !insertmacro Fail "找不到当前用户的安装记录，未删除文件。"
  ${EndIf}
  !insertmacro CheckClosed
FunctionEnd

Section "Uninstall"
  !insertmacro CheckClosed
  SetOutPath "$TEMP"
  ClearErrors
  Delete "$INSTDIR\ThreadKite.exe"
  ${If} ${Errors}
    !insertmacro Fail "请先退出 ThreadKite 和相关任务，再卸载。"
  ${EndIf}
  ReadRegStr $0 HKCU "${RUNKEY}" "ThreadKite"
  ${If} $0 == '"$INSTDIR\ThreadKite.exe" -tray'
    DeleteRegValue HKCU "${RUNKEY}" "ThreadKite"
  ${EndIf}
  Delete "$SMPROGRAMS\ThreadKite.lnk"
  DeleteRegKey HKCU "${REGKEY}"
  !insertmacro RemoveApp "$INSTDIR"
SectionEnd
