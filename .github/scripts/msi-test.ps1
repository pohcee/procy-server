Write-Output "Installing and Uninstalling rport..."
Write-Output "------------------------------------"
$ErrorActionPreference = 'Stop'
. .github/scripts/test/msi-lib.ps1

Get-ChildItem *.msi
Install-Msi rport-client.msi msi-install.log
Get-ChildItem *.log

$files = Get-ChildItem $InstallDir|Select-Object -Property Name

if (-not($files.name.Contains('rport.example.conf')))
{
    Write-Error "rport.example.conf not installed"
}

if (-not($files.name.Contains('rport.exe')))
{
    Write-Error "rport.exe not installed"
}

if (-not(Get-Service -Name rport -ErrorAction SilentlyContinue))
{
    Write-Error "Service rport not installed"
}

Write-Output "  - procy.exe is installed and in the machine PATH once"
if (-not($files.name.Contains('procy.exe')))
{
    Write-Error "procy.exe not installed"
}
Assert-PathEntries 1
Assert-ProcyInNewShell

Write-Output "  - nothing installs or mentions OpenSSH"
Assert-NoSsh msi-install.log

Uninstall-Msi rport-client.msi msi-uninstall.log

if (Test-Path $InstallDir)
{
    Write-Error "Folder was not removed after MSI uninstallation"
}
Assert-PathEntries 0
Write-Output "  - all good"
