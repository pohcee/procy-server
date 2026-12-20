Write-Output "Install upgrade sequence msi test"
Write-Output "---------------------------------"
$ErrorActionPreference = 'Stop'
. .github/scripts/test/msi-lib.ps1

# The released MSI devices have today, by version, its checksum checked (.github/scripts/test/released-msi.txt)
$released = (Get-Content .github/scripts/test/released-msi.txt | Where-Object { $_ -notmatch '^\s*(#|$)' } | Select-Object -First 1) -split '\s+'
$oldVersion = $released[0]
$oldMsi = "rport_$($oldVersion)_windows_x86_64.msi"
Write-Output "  - download the released MSI $oldVersion"
Invoke-WebRequest -UseBasicParsing -OutFile $oldMsi "https://github.com/pohcee/procy-server/releases/download/$oldVersion/$oldMsi"
$sum = (Get-FileHash -Algorithm SHA256 $oldMsi).Hash
if ($sum -ne $released[1]) {
    Write-Error "$oldMsi has the checksum $sum, expected $($released[1])"
}

Write-Output "  - install rport $oldVersion"
Install-Msi $oldMsi msi-install-released.log
if (Test-Path "$InstallDir\procy.exe") {
    Write-Error "the released MSI already has procy.exe: is released-msi.txt current?"
}

Write-Output "  - a rport.conf of the user's, and the service started"
$conf = (Get-Content -Raw "$InstallDir\rport.example.conf") `
    -replace '(?m)^\s*server = .*$', '  server = "127.0.0.1:9"' `
    -replace '(?m)^\s*log_file = .*$', "  log_file = '$InstallDir\rport.log'"
$conf += "`n# Hello, I was edited by the user in version $oldVersion`n"
Set-Content -Path "$InstallDir\rport.conf" -Value $conf
$confBefore = (Get-FileHash "$InstallDir\rport.conf").Hash
Start-Service rport -ErrorAction SilentlyContinue
Start-Sleep 5
$before = Get-RportService
$before | Format-List

Write-Output "  - upgrade to this build (major upgrade)"
Install-Msi rport-client.msi msi-install-upgrade.log
Assert-NoSsh msi-install-upgrade.log

Write-Output "  - rport.conf is the user's, unchanged"
if ((Get-FileHash "$InstallDir\rport.conf").Hash -ne $confBefore) {
    Write-Error "rport.conf changed in the upgrade"
}

Write-Output "  - the service has the same account, arguments and start mode"
$after = Get-RportService
$after | Format-List
foreach ($k in 'StartName', 'PathName', 'StartMode') {
    if ($before.$k -ne $after.$k) {
        Write-Error "service $($k): $($before.$k) before, $($after.$k) after the upgrade"
    }
}
if ($before.State -eq 'Running') {
    # A major upgrade removes the old product and its service, then installs the new one; like every MSI so far it
    # doesn't start the service (Start=auto starts it at boot). It must start with the user's config.
    if ($after.State -ne 'Running') {
        Write-Output "  - the service is $($after.State) after the upgrade, as with earlier MSIs; starting it"
        Start-Service rport
        Start-Sleep 5
    }
    if ((Get-RportService).State -ne 'Running') {
        Write-Error "the service doesn't run after the upgrade"
    }
} else {
    Write-Output "  - (the service didn't run with the test config before the upgrade: state not compared)"
}

Write-Output "  - procy.exe added, the machine PATH has the folder once"
if (-not (Test-Path "$InstallDir\procy.exe")) {
    Write-Error "procy.exe not installed by the upgrade"
}
Assert-PathEntries 1
Assert-ProcyInNewShell

Write-Output "  - the same version again keeps one PATH entry"
.github/scripts/msi-build.ps1 -SignMsi:$false -msiFileName:rport-client-same.msi
Install-Msi rport-client-same.msi msi-install-same.log
Assert-PathEntries 1
if ((Get-FileHash "$InstallDir\rport.conf").Hash -ne $confBefore) {
    Write-Error "rport.conf changed in the reinstall"
}

Write-Output "  - uninstall removes procy.exe and the PATH entry, leaves rport.conf"
Stop-Service rport -ErrorAction SilentlyContinue
Uninstall-Msi rport-client-same.msi msi-uninstall-same.log
if (Test-Path "$InstallDir\procy.exe") {
    Write-Error "procy.exe left after uninstall"
}
if (Test-Path "$InstallDir\rport.exe") {
    Write-Error "rport.exe left after uninstall"
}
Assert-PathEntries 0
if (-not (Test-Path "$InstallDir\rport.conf")) {
    Write-Error "uninstall removed the user's rport.conf"
}
if (Get-Service -Name rport -ErrorAction SilentlyContinue) {
    Write-Error "the service is left after uninstall"
}
Write-Output "  - all good"
