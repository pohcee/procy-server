# Helpers for msi-test.ps1 and msi-test-install-upgrade.ps1 (Windows runner, as administrator).

$InstallDir = 'C:\Program Files\RPort'
$PinnedProcy = (Get-Content -Raw opt/procy/VERSION).Trim()

# Install-Msi MSI LOG: msiexec /i, quiet; fails on an error exit code or a downgrade refusal
function Install-Msi([string]$Msi, [string]$Log) {
    $p = Start-Process msiexec.exe -Wait -PassThru -ArgumentList "/i `"$Msi`" /qn /log `"$Log`""
    if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
        Get-Content $Log -ErrorAction SilentlyContinue | Select-Object -Last 40
        Write-Error "msiexec /i $Msi failed with $($p.ExitCode)"
    }
    if (Select-String -Path $Log -Pattern "The same or a newer version of this product is already installed" -SimpleMatch -Quiet) {
        Write-Error "$Msi was refused: the same or a newer version is installed"
    }
}

function Uninstall-Msi([string]$Msi, [string]$Log) {
    $p = Start-Process msiexec.exe -Wait -PassThru -ArgumentList "/x `"$Msi`" /qn /log `"$Log`""
    if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
        Write-Error "msiexec /x $Msi failed with $($p.ExitCode)"
    }
}

# The machine PATH entries that are the install folder (case and a trailing \ don't matter)
function Get-PathEntries {
    @([Environment]::GetEnvironmentVariable('Path', 'Machine') -split ';' |
        Where-Object { $_ -and ($_.TrimEnd('\') -ieq $InstallDir) })
}

function Assert-PathEntries([int]$Want) {
    $got = Get-PathEntries
    if ($got.Count -ne $Want) {
        Write-Error "The machine PATH has $InstallDir $($got.Count) times, expected $Want"
    }
}

# A new shell (PATH read from the registry, as a new window gets it) finds procy, the installed one, at the pin
function Assert-ProcyInNewShell {
    $cmd = '$env:Path = [Environment]::GetEnvironmentVariable(''Path'',''Machine'') + '';'' + ' +
        '[Environment]::GetEnvironmentVariable(''Path'',''User''); (Get-Command procy).Source; procy version'
    $out = & powershell.exe -NoProfile -Command $cmd 2>&1 | Out-String
    Write-Output $out
    if ($out -notlike "*$InstallDir\procy.exe*") {
        Write-Error "A new shell doesn't find $InstallDir\procy.exe: $out"
    }
    if ($out -notlike "*$PinnedProcy*") {
        Write-Error "procy version doesn't print the pinned $PinnedProcy"
    }
}

# Nothing in the MSI or its log installs or mentions SSH
function Assert-NoSsh([string]$Log) {
    if (Select-String -Path $Log -Pattern 'openssh', 'ssh\.exe', 'sshd' -Quiet) {
        Write-Error "$Log mentions SSH"
    }
    if (Select-String -Path opt/resource/*.wxs, opt/resource/*.wxl -Pattern 'ssh' -Quiet) {
        Write-Error "The MSI sources mention SSH"
    }
}

function Get-RportService {
    Get-CimInstance Win32_Service -Filter "Name='rport'" | Select-Object Name, StartName, PathName, StartMode, State
}
