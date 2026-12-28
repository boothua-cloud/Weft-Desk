Unicode true

####
## 云栈（Weft）Windows 安装程序
##
## 安装向导是 nsDialogs 全自绘页面（brand\ui-*.bmp + 按钮图片）：不再使用 MUI 的
## 标准向导页，也没有 Welcome 大段说明文字。卸载向导仍用 MUI2（同样带品牌侧栏）。
## 参数沿用 wails 模板：ARG_WAILS_AMD64_BINARY / ARG_WAILS_ARM64_BINARY、
## WINTUN_AMD64_DLL / WINTUN_ARM64_DLL、INFO_PRODUCTVERSION、WAILS_INSTALL_SCOPE。
####
!define INFO_PROJECTNAME    "weft"
!define INFO_PRODUCTNAME    "Weft"
!define INFO_DISPLAYNAME    "云栈"
!define INFO_COMPANYNAME    "Joey"
!ifndef INFO_PRODUCTVERSION
!define INFO_PRODUCTVERSION "1.0.0"
!endif
!define INFO_COPYRIGHT      "(c) 2026 Joey"

!ifndef WAILS_INSTALL_SCOPE
    !define WAILS_INSTALL_SCOPE "user"
!endif
!define /redef REQUEST_EXECUTION_LEVEL "admin"

; 覆盖 wails_tools.nsh 里的英文提示（仅架构/系统不支持时弹出）
!define WAILS_WIN10_REQUIRED "云栈仅支持 Windows 10 及以上版本。"
!define WAILS_ARCHITECTURE_NOT_SUPPORTED "当前系统架构不受支持，云栈仅支持 64 位 Windows。"

!include "wails_tools.nsh"
!include "nsDialogs.nsh"
!include "LogicLib.nsh"

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_DISPLAYNAME} 安装程序"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_DISPLAYNAME}"

ManifestDPIAware true

Icon "${__FILEDIR__}\..\icon.ico"
UninstallIcon "${__FILEDIR__}\..\icon.ico"

; ---- 卸载向导：MUI2 + 品牌侧栏/页眉（安装向导不用 MUI 页面）----
!include "MUI2.nsh"
!define MUI_CUSTOMFUNCTION_ABORT "WeftOnAbort"
!define MUI_ICON "${__FILEDIR__}\..\icon.ico"
!define MUI_UNICON "${__FILEDIR__}\..\icon.ico"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "${__FILEDIR__}\brand\header.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "${__FILEDIR__}\brand\welcome.bmp"
!define MUI_UNWELCOMEPAGE_TITLE "卸载云栈"
!define MUI_UNWELCOMEPAGE_TEXT "将结束正在运行的程序，并删除云栈、开机自启任务、防火墙规则和本机数据。"
!define MUI_UNFINISHPAGE_TITLE "云栈已卸载"
!define MUI_UNFINISHPAGE_TEXT "程序、开机自启任务、防火墙规则和本机数据已清除。"
!define MUI_UNTEXT_UNINSTALLING_TITLE "正在卸载云栈"
!define MUI_UNTEXT_UNINSTALLING_SUBTITLE "正在删除程序文件和本机数据…"
!insertmacro MUI_UNPAGE_WELCOME
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "SimpChinese"

Name "${INFO_DISPLAYNAME}"
BrandingText "云栈 v${INFO_PRODUCTVERSION}"
OutFile "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
!endif

; 自绘界面尺寸，与 gen-brand.ps1 生成的位图一致
!define UI_W 520
!define UI_H 340

Page custom PageShow

Var Dialog
Var Bg
Var BtnInstall
Var BtnCancel
Var BtnLaunch
Var BtnFinish
Var WinW
Var WinH
Var TX
Var TY
Var Stage

Function .onInit
    !insertmacro wails.checkArchitecture
    ; 静默安装（应用内自动更新 /S）：不进界面，直接装完退出
    IfSilent silent_install
    Goto init_done
silent_install:
    Call DoInstall
    Quit
init_done:
FunctionEnd

; 把 NSIS 外层对话框的标题栏按钮区去掉，只留一个 520x340 的自绘内容区：
; 隐藏底部 Next/Cancel/Back、分隔线、branding 文字，把内层 nsDialogs 对话框放大，
; 再把外层窗口按客户区 520x340 调整大小并居中到工作区。
Function FitWindow
    GetDlgItem $0 $HWNDPARENT 1
    ShowWindow $0 0
    EnableWindow $0 0
    ; 隐藏的取消按钮不要禁用：X 关闭窗口时 NSIS 走取消流程，按钮被禁用会导致关不掉
    GetDlgItem $0 $HWNDPARENT 2
    ShowWindow $0 0
    GetDlgItem $0 $HWNDPARENT 3
    ShowWindow $0 0
    EnableWindow $0 0
    GetDlgItem $0 $HWNDPARENT 1028
    ShowWindow $0 0
    GetDlgItem $0 $HWNDPARENT 1018
    ShowWindow $0 0

    StrCpy $1 0
    hide_static:
        System::Call 'user32::FindWindowExW(p $HWNDPARENT, p r1, w "Static", p 0) p .r2'
        IntCmp $2 0 hide_done
        System::Call 'user32::ShowWindow(p r2, i 0)'
        StrCpy $1 $2
        Goto hide_static
    hide_done:

    System::Call 'user32::SetWindowPos(p $Dialog, p 0, i 0, i 0, i ${UI_W}, i ${UI_H}, i 0x14)'

    System::Call 'user32::GetWindowLongW(p $HWNDPARENT, i -16) i .r1'
    System::Call 'user32::GetWindowLongW(p $HWNDPARENT, i -20) i .r2'
    System::Call '*(i 0, i 0, i ${UI_W}, i ${UI_H}) p .s'
    Pop $3
    System::Call 'user32::AdjustWindowRectEx(p r3, i r1, i 0, i r2)'
    System::Call '*$3(i .r4, i .r5, i .r6, i .r7)'
    IntOp $WinW $6 - $4
    IntOp $WinH $7 - $5
    System::Free $3

    System::Call '*(i 0, i 0, i 0, i 0) p .s'
    Pop $3
    System::Call 'user32::SystemParametersInfoW(i 48, i 0, p r3, i 0)'
    System::Call '*$3(i .r4, i .r5, i .r6, i .r7)'
    System::Free $3
    IntOp $TX $4 + $6
    IntOp $TX $TX - $WinW
    IntOp $TX $TX / 2
    IntOp $TY $5 + $7
    IntOp $TY $TY - $WinH
    IntOp $TY $TY / 2

    System::Call 'user32::SetWindowTextW(p $HWNDPARENT, w "安装云栈")'
    System::Call 'user32::SetWindowPos(p $HWNDPARENT, p 0, i $TX, i $TY, i $WinW, i $WinH, i 0x14)'
FunctionEnd

Function Repaint
    System::Call 'user32::UpdateWindow(p $HWNDPARENT)'
    System::Call 'user32::RedrawWindow(p $HWNDPARENT, p 0, p 0, i 0x185)'
FunctionEnd

Function PageShow
    InitPluginsDir
    File /oname=$PLUGINSDIR\ui-welcome.bmp "brand\ui-welcome.bmp"
    File /oname=$PLUGINSDIR\ui-step1.bmp   "brand\ui-step1.bmp"
    File /oname=$PLUGINSDIR\ui-step2.bmp   "brand\ui-step2.bmp"
    File /oname=$PLUGINSDIR\ui-step3.bmp   "brand\ui-step3.bmp"
    File /oname=$PLUGINSDIR\ui-step4.bmp   "brand\ui-step4.bmp"
    File /oname=$PLUGINSDIR\ui-done.bmp    "brand\ui-done.bmp"
    File /oname=$PLUGINSDIR\btn-install.bmp "brand\btn-install.bmp"
    File /oname=$PLUGINSDIR\btn-cancel.bmp  "brand\btn-cancel.bmp"
    File /oname=$PLUGINSDIR\btn-launch.bmp  "brand\btn-launch.bmp"
    File /oname=$PLUGINSDIR\btn-finish.bmp  "brand\btn-finish.bmp"
    File /oname=$PLUGINSDIR\btn-install-down.bmp "brand\btn-install-down.bmp"
    File /oname=$PLUGINSDIR\btn-cancel-down.bmp  "brand\btn-cancel-down.bmp"
    File /oname=$PLUGINSDIR\btn-launch-down.bmp  "brand\btn-launch-down.bmp"
    File /oname=$PLUGINSDIR\btn-finish-down.bmp  "brand\btn-finish-down.bmp"

    nsDialogs::Create 1018
    Pop $Dialog
    ${If} $Dialog == error
        Abort
    ${EndIf}
    Call FitWindow

    ; 按钮先建、底图最后建：NSIS 对话框里后建的子窗口在下层，底图不会盖住按钮
    ${NSD_CreateBitmap} 172 226 176 44 ""
    Pop $BtnInstall
    ${NSD_SetImage} $BtnInstall "$PLUGINSDIR\btn-install.bmp" $0
    ${NSD_AddStyle} $BtnInstall ${SS_NOTIFY}
    ${NSD_OnClick} $BtnInstall OnInstallClick

    ${NSD_CreateBitmap} 218 280 84 28 ""
    Pop $BtnCancel
    ${NSD_SetImage} $BtnCancel "$PLUGINSDIR\btn-cancel.bmp" $0
    ${NSD_AddStyle} $BtnCancel ${SS_NOTIFY}
    ${NSD_OnClick} $BtnCancel OnCancelClick

    ${NSD_CreateBitmap} 165 226 190 44 ""
    Pop $BtnLaunch
    ${NSD_SetImage} $BtnLaunch "$PLUGINSDIR\btn-launch.bmp" $0
    ${NSD_AddStyle} $BtnLaunch ${SS_NOTIFY}
    ${NSD_OnClick} $BtnLaunch OnLaunchClick
    ShowWindow $BtnLaunch 0

    ${NSD_CreateBitmap} 218 282 84 28 ""
    Pop $BtnFinish
    ${NSD_SetImage} $BtnFinish "$PLUGINSDIR\btn-finish.bmp" $0
    ${NSD_AddStyle} $BtnFinish ${SS_NOTIFY}
    ${NSD_OnClick} $BtnFinish OnFinishClick
    ShowWindow $BtnFinish 0

    ${NSD_CreateBitmap} 0 0 ${UI_W} ${UI_H} ""
    Pop $Bg
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-welcome.bmp" $0

    nsDialogs::Show
FunctionEnd

Function OnInstallClick
    Pop $0
    ${NSD_SetImage} $BtnInstall "$PLUGINSDIR\btn-install-down.bmp" $0
    Call Repaint
    Sleep 120
    StrCpy $Stage 1
    Call Step1
    ShowWindow $BtnInstall 0
    ShowWindow $BtnCancel 0
    Call DoInstall
FunctionEnd

; 在 nsDialogs 按钮回调里不能直接 Quit，也不能给外层向导发 WM_COMMAND / WM_CLOSE：
; 自定义页正跑在 nsDialogs::Show 的消息循环里，Quit 只置退出标志不返回，窗口会卡死；
; 发 WM_COMMAND 只会让向导进入「退出中」状态，之后点完成、取消、右上角 × 都没反应。
; 必须模拟点 NSIS 自己的向导按钮（BM_CLICK）：1=下一步/完成，2=取消。
; 注意 $HWNDPARENT 的取消按钮只能隐藏、不能禁用，否则 X 关窗也会失效。
; 退出确认：点右上角 X、按 Esc 或点取消时触发（安装完成后点 X 直接关，不再问）。
Function WeftOnAbort
    ${If} $Stage == 2
        Return
    ${EndIf}
    MessageBox MB_YESNO|MB_ICONEXCLAMATION "确定要退出安装吗？" IDYES weft_abort_yes
    Abort
    weft_abort_yes:
FunctionEnd

Function PressWizardButton
    Pop $2
    GetDlgItem $1 $HWNDPARENT $2
    EnableWindow $1 1
    SendMessage $1 0x00F5 0 0
FunctionEnd

Function OnCancelClick
    Pop $0
    ${NSD_SetImage} $BtnCancel "$PLUGINSDIR\btn-cancel-down.bmp" $0
    Call Repaint
    Sleep 120
    Push 2
    Call PressWizardButton
    ; 用户在确认框里选了「否」：恢复按钮正常态
    ${NSD_SetImage} $BtnCancel "$PLUGINSDIR\btn-cancel.bmp" $0
    Call Repaint
FunctionEnd

Function OnFinishClick
    Pop $0
    ${NSD_SetImage} $BtnFinish "$PLUGINSDIR\btn-finish-down.bmp" $0
    Call Repaint
    Sleep 120
    Push 1
    Call PressWizardButton
FunctionEnd

Function OnLaunchClick
    Pop $0
    ${NSD_SetImage} $BtnLaunch "$PLUGINSDIR\btn-launch-down.bmp" $0
    Call Repaint
    Sleep 120
    ; 安装器是管理员身份，直接 Exec 会开出管理员实例；交 explorer 以当前用户身份打开
    Exec 'explorer.exe "$INSTDIR\${PRODUCT_EXECUTABLE}"'
    Push 1
    Call PressWizardButton
FunctionEnd

; ---- 进度画面切换（静默安装时全部跳过）----
Function Step1
    IfSilent step1_done
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-step1.bmp" $0
    Call Repaint
    step1_done:
FunctionEnd

Function Step2
    IfSilent step2_done
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-step2.bmp" $0
    Call Repaint
    step2_done:
FunctionEnd

Function Step3
    IfSilent step3_done
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-step3.bmp" $0
    Call Repaint
    step3_done:
FunctionEnd

Function Step4
    IfSilent step4_done
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-step4.bmp" $0
    Call Repaint
    step4_done:
FunctionEnd

Function ShowDone
    StrCpy $Stage 2
    IfSilent done_silent
    ${NSD_SetImage} $Bg "$PLUGINSDIR\ui-done.bmp" $0
    ShowWindow $BtnLaunch 1
    ShowWindow $BtnFinish 1
    Call Repaint
    done_silent:
FunctionEnd

; 没装 WebView2 运行时才悄悄补装（沿用 Wails 模板的判断与 /silent 参数）
Function EnsureWebView2
    SetRegView 64
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${If} $0 != ""
        Return
    ${EndIf}
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${If} $0 != ""
        Return
    ${EndIf}
    InitPluginsDir
    SetOutPath $PLUGINSDIR
    File "MicrosoftEdgeWebview2Setup.exe"
    DetailPrint "正在安装 WebView2 运行时…"
    ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install'
FunctionEnd

; 在 Windows 防火墙预置入站白名单：同步默认端口 4160、文件互传 4161、ICMPv4 Echo。
; 规则名与程序运行时 internal/desktop/firewall_windows.go 的 ensureInbound /
; ensureICMPInbound 完全一致（WeftInbound-<端口> / WeftInbound-ICMPv4），卸载时
; --uninstall-cleanup 按这个前缀统一删除。安装器本身是管理员，这里先加好，用户
; 装完第一次连就不用先挨一次「对方连不上本机」；用户在设置里改了同步端口，
; 运行时的 ensureInbound 仍会按新端口补规则。
; 先删后加：升级重装不会攒出同名重复规则；规则本来不存在时 delete 的退出码忽略。
Function EnsureFirewall
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name=WeftInbound-4160'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name=WeftInbound-4160 dir=in action=allow protocol=TCP localport=4160 profile=any enable=yes'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name=WeftInbound-4161'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name=WeftInbound-4161 dir=in action=allow protocol=TCP localport=4161 profile=any enable=yes'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name=WeftInbound-ICMPv4'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name=WeftInbound-ICMPv4 dir=in action=allow protocol=icmpv4:8,any profile=any enable=yes'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name=WeftInbound-4163'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name=WeftInbound-4163 dir=in action=allow protocol=TCP localport=4163 profile=any enable=yes'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name=WeftInbound-4162-udp'
    Pop $0
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name=WeftInbound-4162-udp dir=in action=allow protocol=UDP localport=4162 profile=any enable=yes'
    Pop $0
FunctionEnd

; 安装本体：界面点击「立即安装」和 /S 静默升级都走这里
Function DoInstall
    InitPluginsDir
    SetShellVarContext current
    SetRegView 64

    Call Step1
    ; 结束旧版（含登录任务拉起的内核副本），等它释放 exe / dll 句柄
    nsExec::ExecToLog 'taskkill /F /T /IM weft-helper.exe'
    Pop $0
    nsExec::ExecToLog 'taskkill /F /T /IM ${PRODUCT_EXECUTABLE}'
    Pop $0
    Sleep 350
    nsExec::ExecToLog 'taskkill /F /T /IM weft-helper.exe'
    Pop $0
    nsExec::ExecToLog 'taskkill /F /T /IM ${PRODUCT_EXECUTABLE}'
    Pop $0
    Sleep 250

    Call EnsureWebView2

    Call Step2
    SetOutPath $INSTDIR
    !ifdef ARG_WAILS_ARM64_BINARY
        ${If} ${IsNativeARM64}
            File /oname=${PRODUCT_EXECUTABLE} "${ARG_WAILS_ARM64_BINARY}"
        ${Else}
            File /oname=${PRODUCT_EXECUTABLE} "${ARG_WAILS_AMD64_BINARY}"
        ${EndIf}
    !else
        File /oname=${PRODUCT_EXECUTABLE} "${ARG_WAILS_AMD64_BINARY}"
    !endif
    !ifdef WINTUN_ARM64_DLL
        ${If} ${IsNativeARM64}
            File /oname=wintun.dll "${WINTUN_ARM64_DLL}"
        ${Else}
            File /oname=wintun.dll "${WINTUN_AMD64_DLL}"
        ${EndIf}
    !else
        File /oname=wintun.dll "${WINTUN_AMD64_DLL}"
    !endif

    Call Step3
    ; 快捷方式：旧的英文名先删，免得桌面上出现两个指向同一程序的图标
    Delete "$SMPROGRAMS\${INFO_DISPLAYNAME}.lnk"
    Delete "$DESKTOP\${INFO_DISPLAYNAME}.lnk"
    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
    CreateShortcut "$SMPROGRAMS\${INFO_DISPLAYNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_DISPLAYNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    WriteUninstaller "$INSTDIR\uninstall.exe"
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${INFO_COMPANYNAME}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${INFO_DISPLAYNAME}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${INFO_PRODUCTVERSION}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" "$\"$INSTDIR\uninstall.exe$\""
    WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" "$\"$INSTDIR\uninstall.exe$\" /S"
    ; weft:// 链接交给本应用打开（当前用户注册，不需要管理员）
    WriteRegStr HKCU "Software\Classes\weft" "" "URL:Weft Protocol"
    WriteRegStr HKCU "Software\Classes\weft" "URL Protocol" ""
    WriteRegStr HKCU "Software\Classes\weft\DefaultIcon" "" "$INSTDIR\${PRODUCT_EXECUTABLE},0"
    WriteRegStr HKCU "Software\Classes\weft\shell\open\command" "" "$\"$INSTDIR\${PRODUCT_EXECUTABLE}$\" $\"%1$\""
    ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
    IntFmt $0 "0x%08X" $0
    WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" "$0"

    Call Step4
    Call EnsureFirewall
    ; 安装阶段一次完成内核配置：复制内核副本 + wintun.dll 到 ProgramData、注册登录自启任务。
    ; 安装器此时已是管理员，之后每次打开都由任务接管管理员实例，不再弹 UAC。
    nsExec::ExecToStack '"$INSTDIR\${PRODUCT_EXECUTABLE}" --install-helper --quiet'
    Pop $0
    Pop $1
    StrCmp $0 "0" helper_ok
    IfSilent helper_ok
    MessageBox MB_ICONEXCLAMATION|MB_OK "开机自启配置失败（退出码 $0），首次连接时会再请求一次管理员权限。"
    helper_ok:
    Call ShowDone
FunctionEnd

; 保留一个空安装段，否则 NSIS 不生成安装/卸载器数据
Section
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    ; 先结束正在运行的旧实例（登录任务拉起的内核副本在 ProgramData 里跑）
    nsExec::ExecToLog 'taskkill /F /IM weft-helper.exe'
    Pop $0
    nsExec::ExecToLog 'taskkill /F /IM ${PRODUCT_EXECUTABLE}'
    Pop $0
    Sleep 500

    ; 管理员级清理交回程序自己做：注销登录任务、删 ProgramData 内核副本与
    ; wintun.dll、删 WeftInbound-* / weft.exe 防火墙规则、删 WebView 数据目录。
    ; 必须赶在 $INSTDIR 被删之前调用，此时 exe 还在。
    nsExec::ExecToLog '"$INSTDIR\${PRODUCT_EXECUTABLE}" --uninstall-cleanup --quiet'
    Pop $0

    ; 当前用户的数据与快捷方式（程序 per-user 安装，数据都在当前用户目录）
    SetShellVarContext current
    RMDir /r "$APPDATA\Weft"
    RMDir /r "$APPDATA\weft-helper.exe"
    RMDir /r "$APPDATA\weft.exe"
    Delete "$APPDATA\weft-helper.exe"
    Delete "$APPDATA\weft.exe"
    RMDir /r "$LOCALAPPDATA\Weft"
    Delete "$SMPROGRAMS\${INFO_DISPLAYNAME}.lnk"
    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_DISPLAYNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    ; 老版本（管理员安装）的快捷方式可能建在全用户目录，一并删掉
    SetShellVarContext all
    Delete "$SMPROGRAMS\${INFO_DISPLAYNAME}.lnk"
    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_DISPLAYNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    ; ProgramData\Weft 兜底再删一次（--uninstall-cleanup 正常已经删掉）
    ReadEnvStr $0 "PROGRAMDATA"
    StrCmp $0 "" no_programdata
    RMDir /r "$0\Weft"
    no_programdata:

    DeleteRegKey HKCU "Software\Classes\weft"
    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller

    RMDir /r /REBOOTOK $INSTDIR
SectionEnd
