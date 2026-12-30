; Askify Desktop Windows 用户级安装向导脚本（NSIS 3 + Modern UI 2）
; 特性：
; - 开启 SetCompressor /SOLID lzma 固实压缩，安装包体积显著小于 ZIP(Deflate)；
; - 用户级安装（RequestExecutionLevel user），默认目录 $LOCALAPPDATA\Askify，
;   免 UAC 提权且确保内置自更新器可直接原位替换 Askify.exe；
; - 安装、覆盖升级与卸载前自动检测运行中的 Askify.exe，弹窗提示退出旧进程；
; - 自动创建开始菜单快捷方式、可选桌面快捷方式与 Windows「应用和功能」卸载登记。

Unicode True
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "0.1.0"
!endif
!ifndef STAGE_DIR
  !error "STAGE_DIR must be defined via -DSTAGE_DIR=..."
!endif
!ifndef ICON_FILE
  !error "ICON_FILE must be defined via -DICON_FILE=..."
!endif
!ifndef OUT_FILE
  !error "OUT_FILE must be defined via -DOUT_FILE=..."
!endif

!define APP_NAME "Askify"
!define APP_PUBLISHER "Askify"
!define APP_EXE "Askify.exe"
!define APP_REG_KEY "Software\Askify\Desktop"
!define APP_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\AskifyDesktop"
!define APP_RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$LOCALAPPDATA\${APP_NAME}"
InstallDirRegKey HKCU "${APP_REG_KEY}" "InstallDir"
RequestExecutionLevel user
ShowInstDetails show
ShowUninstDetails show

!define MUI_ABORTWARNING
!define MUI_ICON "${ICON_FILE}"
!define MUI_UNICON "${ICON_FILE}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即启动 ${APP_NAME}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

!macro CHECK_AND_CLOSE_RUNNING_APP UN_PREFIX
  nsExec::ExecToStack 'cmd.exe /C tasklist /FI "IMAGENAME eq ${APP_EXE}" /NH | find /I "${APP_EXE}"'
  Pop $0
  Pop $1
  ${If} $0 == 0
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_TOPMOST "检测到 ${APP_NAME} 正在后台运行。$\r$\n$\r$\n继续操作前需要先退出旧进程，是否立即关闭并继续？" IDYES close_confirmed_${UN_PREFIX}
    Abort
  close_confirmed_${UN_PREFIX}:
    nsExec::ExecToLog 'taskkill /IM "${APP_EXE}" /F'
    Sleep 600
    nsExec::ExecToStack 'cmd.exe /C tasklist /FI "IMAGENAME eq ${APP_EXE}" /NH | find /I "${APP_EXE}"'
    Pop $0
    Pop $1
    ${If} $0 == 0
      MessageBox MB_OK|MB_ICONEXCLAMATION|MB_TOPMOST "未能自动关闭正在运行的 ${APP_NAME}（可能正以管理员权限运行）。$\r$\n请先手动右键托盘退出旧进程后重试。"
      Abort
    ${EndIf}
  ${EndIf}
!macroend

Function .onInit
  !insertmacro CHECK_AND_CLOSE_RUNNING_APP "inst"
FunctionEnd

Function un.onInit
  !insertmacro CHECK_AND_CLOSE_RUNNING_APP "uninst"
FunctionEnd

Section "${APP_NAME} 主程序（必需）" SecMain
  SectionIn RO
  SetOutPath "$INSTDIR"

  File "${STAGE_DIR}/${APP_EXE}"
  File "/oname=appicon.ico" "${ICON_FILE}"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; 开始菜单快捷方式
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\appicon.ico" 0
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\卸载 ${APP_NAME}.lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\appicon.ico" 0

  ; 登记安装目录与 Windows「应用和功能」卸载信息（HKCU，用户级无需管理员）
  WriteRegStr HKCU "${APP_REG_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "DisplayIcon" "$INSTDIR\appicon.ico"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${APP_UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${APP_UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${APP_UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${APP_UNINST_KEY}" "NoRepair" 1

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${APP_UNINST_KEY}" "EstimatedSize" "$0"
SectionEnd

Section "创建桌面快捷方式" SecDesktop
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\appicon.ico" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "安装 ${APP_NAME} 桌面工作台与开始菜单快捷方式。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "在当前用户桌面创建 ${APP_NAME} 快捷方式。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\卸载 ${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\appicon.ico"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  ; 清理开机自启项与卸载注册表项（保留用户个人配置与本地数据目录）
  DeleteRegValue HKCU "${APP_RUN_KEY}" "${APP_NAME}"
  DeleteRegValue HKCU "${APP_RUN_KEY}" "askify-desktop"
  DeleteRegKey HKCU "${APP_UNINST_KEY}"
  DeleteRegKey HKCU "${APP_REG_KEY}"
SectionEnd
