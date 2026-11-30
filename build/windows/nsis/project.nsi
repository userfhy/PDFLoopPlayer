Unicode true

; Prefer a smaller installer over fast compilation.
SetCompressor /SOLID lzma
SetCompressorDictSize 32

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows you to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
## 
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the wails_tools.nsh file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "my-project" # Default "PDFLoopPlayer"
## !define INFO_COMPANYNAME    "My Company" # Default "My Company"
## !define INFO_PRODUCTNAME    "My Product Name" # Default "My Product"
## !define INFO_PRODUCTVERSION "1.0.0"     # Default "0.1.0"
## !define INFO_COPYRIGHT      "(c) Now, My Company" # Default "© 2026, My Company"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
## Pass -DWAILS_INSTALL_SCOPE=machine for an all-users installer.
####
## Include the wails tools
####
# Keep the same identity as existing releases, independent of the version.
!ifndef UNINST_KEY_NAME
    !define UNINST_KEY_NAME "userfhyPDFLoopPlayer"
!endif
!ifndef WAILS_INSTALL_SCOPE
    !define WAILS_INSTALL_SCOPE "user"
!endif
!include "wails_tools.nsh"

!if "${WAILS_INSTALL_SCOPE}" == "user"
    !define INSTALL_REG_ROOT HKCU
    !define OTHER_INSTALL_REG_ROOT HKLM
    !define OTHER_INSTALL_SCOPE "all users"
!else
    !define INSTALL_REG_ROOT HKLM
    !define OTHER_INSTALL_REG_ROOT HKCU
    !define OTHER_INSTALL_SCOPE "the current user"
!endif

Var PreviousInstallDir

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
# !define MUI_WELCOMEFINISHPAGE_BITMAP "resources\leftimage.bmp" #Include this to add a bitmap on the left side of the Welcome Page. Must be a size of 164x314
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.

!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
# !insertmacro MUI_PAGE_LICENSE "resources\eula.txt" # Adds a EULA page to the installer
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipDirectoryOnUpgrade
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!insertmacro MUI_UNPAGE_INSTFILES # Uninstalling page

!insertmacro MUI_LANGUAGE "English" # Set the Language of the installer

## The following two statements can be used to sign the installer and the uninstaller. The path to the binaries are provided in %1
#!uninstfinalize 'signtool --file "%1"'
#!finalize 'signtool --file "%1"'

Name "${INFO_PRODUCTNAME}"
!ifndef INSTALLER_OUTPUT
    !define INSTALLER_OUTPUT "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
!endif
OutFile "${INSTALLER_OUTPUT}"
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
!endif
ShowInstDetails show # This will always show the installation details.

; Older packages recorded the executable path in DisplayIcon, but had no InstallLocation.
!macro FindInstalledDirectory ROOT RESULT
    ReadRegStr ${RESULT} ${ROOT} "${UNINST_KEY}" "InstallLocation"
    ${If} ${RESULT} == ""
        ReadRegStr ${RESULT} ${ROOT} "${UNINST_KEY}" "DisplayIcon"
        ${GetParent} "${RESULT}" ${RESULT}
    ${EndIf}
    ${If} ${RESULT} != ""
        ${IfNot} ${FileExists} "${RESULT}\${PRODUCT_EXECUTABLE}"
        ${AndIfNot} ${FileExists} "${RESULT}\uninstall.exe"
            StrCpy ${RESULT} ""
        ${EndIf}
    ${EndIf}
!macroend

Function .onInit
    !insertmacro wails.checkArchitecture
    SetRegView 64
    !insertmacro FindInstalledDirectory ${OTHER_INSTALL_REG_ROOT} $0
    ${If} $0 != ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "PDFLoopPlayer is already installed for ${OTHER_INSTALL_SCOPE} at:$\r$\n$0$\r$\nUse an installer for the same scope, or uninstall that copy in Windows Settings first." /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}

    !insertmacro FindInstalledDirectory ${INSTALL_REG_ROOT} $PreviousInstallDir
    ${If} $PreviousInstallDir != ""
        StrCpy $INSTDIR $PreviousInstallDir
    ${EndIf}
FunctionEnd

Function SkipDirectoryOnUpgrade
    ${If} $PreviousInstallDir != ""
        Abort
    ${EndIf}
FunctionEnd

Section
    !insertmacro wails.setShellContext

    !insertmacro wails.webview2runtime

    ; Enforce the registered path even for silent upgrades.
    ${If} $PreviousInstallDir != ""
        StrCpy $INSTDIR $PreviousInstallDir
    ${EndIf}
    ClearErrors
    SetOutPath "$INSTDIR"
    SetOverwrite on
    !insertmacro wails.files
    ${If} ${Errors}
        MessageBox MB_OK|MB_ICONSTOP "Could not replace the program files. Quit PDFLoopPlayer from the system tray and try again." /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols
    
    !insertmacro wails.writeUninstaller
    WriteRegStr ${INSTALL_REG_ROOT} "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    ; Do not remove any user data or unrelated files in a custom directory.
    ClearErrors
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${If} ${Errors}
        MessageBox MB_OK|MB_ICONSTOP "Quit PDFLoopPlayer from the system tray before uninstalling." /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller
    RMDir "$INSTDIR"
SectionEnd
