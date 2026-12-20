# Procy client update supervisor for Windows. Written by the update script and run once by a
# scheduled task as SYSTEM, so it survives the restart of the rport service.
#
# It installs the staged client, restarts the service and checks that the new client connects to the
# server. If it does not, it restores the previous rport.exe and rport.conf and restarts again, so a
# failed update never leaves the machine unreachable.
#
# Settings come from the JSON file given as -Settings:
#   Stage, InstallDir, ConfigFile, LogFile, FromVersion, ToVersion, Kind (exe|msi), Migrate (bool),
#   HealthTimeout, StableSecs, TaskName, Change (optional: what is changed, for the messages;
#   default "<FromVersion> to <ToVersion>"),
#   ProcyExe (where procy.exe is), ProcyWasThere and PathWasThere (it, and the folder in the PATH, were there
#   before), ProcyChange (what changes with procy, for the messages), ProcyJson, PairingUrl (procy.json is written
#   after a success)
# procy never decides over the client: <Stage>\new\procy.exe is installed only after the new client is healthy, and
# a failure is only reported. An MSI installs procy.exe with the client; after a rollback of the client, what was
# there before is put back.
# Result: <Stage>\status.json and <Stage>\update.log, plus Application event log entries (source rport-update).
param([string]$Settings)
$ErrorActionPreference = 'Continue'
$s = Get-Content -Raw -Path $Settings | ConvertFrom-Json
$stage = $s.Stage
$ulog = Join-Path $stage 'update.log'
$exe = Join-Path $s.InstallDir 'rport.exe'
$started = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$script:HealthError = ''
$change = "$( $s.FromVersion ) to $( $s.ToVersion )"
if ($s.Change)
{
    $change = $s.Change
}
$utf8 = New-Object System.Text.UTF8Encoding $False
$script:ProcyChange = [string]$s.ProcyChange
$script:ProcyNote = ''

# BEGIN procy helpers (the same in functions.ps1 and update_supervisor.ps1; a test keeps them equal)
# procy.exe, the Procy command, lives beside rport.exe; the install folder is in the machine PATH once.
# procy.json records the pairing URL and the procy.exe put there; it never holds a credential.

# The Path with Entry appended unless it is in it already (case, a trailing \ and %VARIABLES% don't matter).
function Join-PathEntry
{
    param([string]$Path, [string]$Entry)
    $want = $Entry.TrimEnd('\')
    foreach ($p in ($Path -split ';'))
    {
        $p = $p.Trim()
        if ($p -and (($p.TrimEnd('\') -ieq $want) -or ([Environment]::ExpandEnvironmentVariables($p).TrimEnd('\') -ieq $want)))
        {
            return $Path
        }
    }
    return ((@($Path.TrimEnd(';'), $Entry) | Where-Object { $_ }) -join ';')
}

# The Path without Entry.
function Remove-PathEntry
{
    param([string]$Path, [string]$Entry)
    $want = $Entry.TrimEnd('\')
    $kept = @($Path -split ';' | Where-Object {
        $_ -and -not (($_.Trim().TrimEnd('\') -ieq $want) -or ([Environment]::ExpandEnvironmentVariables($_.Trim()).TrimEnd('\') -ieq $want))
    })
    return ($kept -join ';')
}

# The Path with only the last of several entries for Entry. An MSI over a zip install adds its own spelling of the
# folder at the end, and takes exactly that one away on uninstall.
function Select-LastPathEntry
{
    param([string]$Path, [string]$Entry)
    $want = $Entry.TrimEnd('\')
    $kept = @()
    $found = $false
    $parts = @($Path -split ';')
    for ($i = $parts.Count - 1; $i -ge 0; $i--)
    {
        $p = $parts[$i].Trim()
        if ($p -and (($p.TrimEnd('\') -ieq $want) -or ([Environment]::ExpandEnvironmentVariables($p).TrimEnd('\') -ieq $want)))
        {
            if ($found)
            {
                continue
            }
            $found = $true
        }
        $kept = @($parts[$i]) + $kept
    }
    return ($kept -join ';')
}

# Change the machine Path (kept unexpanded: its %VARIABLES% stay). True if it changed.
function Update-MachinePath
{
    param([scriptblock]$Change)
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Control\Session Manager\Environment', $true)
    try
    {
        $path = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        $new = & $Change $path
        if ($new -ceq $path)
        {
            return $false
        }
        $key.SetValue('Path', $new, 'ExpandString')
    }
    finally
    {
        $key.Close()
    }
    # Setting a machine variable tells running programs that the environment changed.
    [Environment]::SetEnvironmentVariable('PROCY_PATH_CHANGED', '1', 'Machine')
    [Environment]::SetEnvironmentVariable('PROCY_PATH_CHANGED', $null, 'Machine')
    return $true
}

# Spelled as the MSI spells it ("...\RPort\"), so that an MSI installed over a zip install finds its entry there.
function Add-ProcyPath
{
    param([string]$Dir)
    $entry = $Dir -replace '\\rport\\?$', '\RPort\'
    return (Update-MachinePath { param($p) Join-PathEntry -Path $p -Entry $entry })
}

function Repair-ProcyPath
{
    param([string]$Dir)
    return (Update-MachinePath { param($p) Select-LastPathEntry -Path $p -Entry $Dir })
}

# True if the folder is in the machine Path.
function Test-ProcyPath
{
    param([string]$Dir)
    $path = [string][Environment]::GetEnvironmentVariable('Path', 'Machine')
    return ((Join-PathEntry -Path $path -Entry $Dir) -ceq $path)
}

function Remove-ProcyPath
{
    param([string]$Dir)
    return (Update-MachinePath { param($p) Remove-PathEntry -Path $p -Entry $Dir })
}

# Put Source at Dest. A procy.exe in use (for example "procy service logs -f") can't be replaced but can be
# renamed: it is moved aside and deleted next time. If anything fails, Dest is what it was.
function Install-ProcyExe
{
    param([string]$Source, [string]$Dest)
    $dir = Split-Path -Parent $Dest
    Get-ChildItem -LiteralPath $dir -Filter 'procy-old-*.exe' -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    $new = Join-Path $dir 'procy.new'
    $aside = Join-Path $dir ('procy-old-' + [Guid]::NewGuid() + '.exe')
    try
    {
        Copy-Item -LiteralPath $Source -Destination $new -Force -ErrorAction Stop
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $new -ErrorAction Stop).Hash -ne (Get-FileHash -Algorithm SHA256 -LiteralPath $Source -ErrorAction Stop).Hash)
        {
            throw "the copy of $Source is damaged"
        }
        if (Test-Path -LiteralPath $Dest)
        {
            Move-Item -LiteralPath $Dest -Destination $aside -ErrorAction Stop
        }
        try
        {
            Move-Item -LiteralPath $new -Destination $Dest -ErrorAction Stop
        }
        catch
        {
            if ((Test-Path -LiteralPath $aside) -and -not (Test-Path -LiteralPath $Dest))
            {
                Move-Item -LiteralPath $aside -Destination $Dest
            }
            throw
        }
    }
    finally
    {
        Remove-Item -LiteralPath $new -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $Dest)
        {
            Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue
        }
    }
}

# Remove procy.exe, or move it aside if it is in use.
function Remove-ProcyExe
{
    param([string]$Path)
    try
    {
        Remove-Item -LiteralPath $Path -Force -ErrorAction Stop
    }
    catch
    {
        Move-Item -LiteralPath $Path -Destination (Join-Path (Split-Path -Parent $Path) ('procy-old-' + [Guid]::NewGuid() + '.exe')) -ErrorAction Stop
    }
}

# procy.json: SYSTEM and Administrators write, Users read.
function Write-ProcyJson
{
    param([string]$Path, [string]$PairingUrl, [string]$ProcyBin, [string]$WrittenBy)
    $sha = ''
    if ($ProcyBin -and (Test-Path -LiteralPath $ProcyBin))
    {
        $sha = (Get-FileHash -Algorithm SHA256 -LiteralPath $ProcyBin).Hash.ToLowerInvariant()
    }
    else
    {
        $ProcyBin = ''
    }
    $o = [ordered]@{ v = 1; pairing_url = [string]$PairingUrl; procy_bin = $ProcyBin; procy_sha256 = $sha; written_by = $WrittenBy }
    $tmp = "$Path.tmp"
    [IO.File]::WriteAllText($tmp, ($o | ConvertTo-Json -Compress), (New-Object System.Text.UTF8Encoding $False))
    $acl = New-Object System.Security.AccessControl.FileSecurity
    $acl.SetAccessRuleProtection($true, $false)
    foreach ($sid in 'S-1-5-18', 'S-1-5-32-544')
    {
        $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule((New-Object System.Security.Principal.SecurityIdentifier $sid), 'FullControl', 'Allow')))
    }
    $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule((New-Object System.Security.Principal.SecurityIdentifier 'S-1-5-32-545'), 'ReadAndExecute', 'Allow')))
    Set-Acl -LiteralPath $tmp -AclObject $acl
    Move-Item -LiteralPath $tmp -Destination $Path -Force
}

# The version procy.exe prints, '' if it doesn't.
function Get-ProcyVersion
{
    param([string]$Path)
    try
    {
        $out = (& $Path version 2>$null) -join ' '
        if ($out -match '\d+\.\d+\.\d+[0-9A-Za-z.+~-]*')
        {
            return $Matches[0]
        }
    }
    catch
    {
    }
    return ''
}

# After a rollback of the client: make procy.exe at Dest what it was before. WasThere without a Backup means the
# backup failed: leave what is there. Returns what was done, '' for nothing.
function Restore-ProcyExe
{
    param([string]$Dest, [bool]$WasThere, [string]$Backup)
    if ($WasThere)
    {
        if (-not (Test-Path -LiteralPath $Backup))
        {
            return ''
        }
        if ((Test-Path -LiteralPath $Dest) -and
                (Get-FileHash -Algorithm SHA256 -LiteralPath $Dest).Hash -eq (Get-FileHash -Algorithm SHA256 -LiteralPath $Backup).Hash)
        {
            return ''
        }
        Install-ProcyExe -Source $Backup -Dest $Dest
        return 'procy.exe restored'
    }
    if (-not (Test-Path -LiteralPath $Dest))
    {
        return ''
    }
    Remove-ProcyExe -Path $Dest
    return "procy.exe removed: it wasn't there before the update"
}
# END procy helpers

# BEGIN file helpers
# The checksum of a file, without Get-FileHash: the client's files must not depend on a module being found.
function Get-Checksum([string]$Path)
{
    $sha = [Security.Cryptography.SHA256]::Create()
    $file = [IO.File]::OpenRead($Path)
    try
    {
        return [BitConverter]::ToString($sha.ComputeHash($file))
    }
    finally
    {
        $file.Close()
        $sha.Dispose()
    }
}

# Put a checked copy of Source at Dest: copied beside it as Temp, compared, then renamed over it. Dest keeps its
# access rights. If anything fails, this throws and Dest is what it was.
function Install-CheckedCopy([string]$Source, [string]$Dest, [string]$Temp)
{
    try
    {
        Copy-Item -LiteralPath $Source -Destination $Temp -Force -ErrorAction Stop
        if ((Get-Checksum $Temp) -ne (Get-Checksum $Source))
        {
            throw "the copy of $Source is damaged"
        }
        if (Test-Path -LiteralPath $Dest)
        {
            # not Move-Item -Force: it deletes Dest first, and the new file would have the folder's access rights
            [IO.File]::Replace($Temp, $Dest, [NullString]::Value, $true)
        }
        else
        {
            Move-Item -LiteralPath $Temp -Destination $Dest -ErrorAction Stop
        }
    }
    finally
    {
        Remove-Item -LiteralPath $Temp -Force -ErrorAction SilentlyContinue
    }
}
# END file helpers


function Write-UpdateLog([string]$Message, [string]$Level = 'Information')
{
    $line = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ') + " $Message"
    try
    {
        [IO.File]::AppendAllText($ulog, $line + "`r`n", $utf8)
    }
    catch
    {
        # a full disk: the update goes on without its log
    }
    try
    {
        if (-not [System.Diagnostics.EventLog]::SourceExists('rport-update'))
        {
            New-EventLog -LogName Application -Source 'rport-update'
        }
        Write-EventLog -LogName Application -Source 'rport-update' -EventId 1000 -EntryType $Level -Message $Message
    }
    catch
    {
    }
}

function Set-UpdateStatus([string]$State, [string]$Message)
{
    $finished = ''
    if ($State -ne 'running')
    {
        $finished = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    }
    $o = [ordered]@{
        status = $State; from = $s.FromVersion; to = $s.ToVersion
        started = $started; finished = $finished; message = $Message
    }
    $tmp = Join-Path $stage 'status.json.tmp'
    [IO.File]::WriteAllText($tmp, ($o | ConvertTo-Json -Compress), $utf8)
    Move-Item -Force $tmp (Join-Path $stage 'status.json')
}

function Get-LogSize
{
    if ($s.LogFile -and (Test-Path $s.LogFile))
    {
        return (Get-Item $s.LogFile).Length
    }
    return 0
}

# Text the client logged after byte offset $Offset (all of it if the log was rotated).
function Read-LogFrom([long]$Offset)
{
    if (-not ($s.LogFile -and (Test-Path $s.LogFile)))
    {
        return ''
    }
    $fs = [IO.File]::Open($s.LogFile, 'Open', 'Read', 'ReadWrite')
    try
    {
        if ($fs.Length -lt $Offset)
        {
            $Offset = 0
        }
        $null = $fs.Seek($Offset, 'Begin')
        $reader = New-Object IO.StreamReader($fs)
        return $reader.ReadToEnd()
    }
    finally
    {
        $fs.Close()
    }
}

function Test-ClientRunning
{
    $svc = Get-Service rport -ErrorAction SilentlyContinue
    return ($svc -and $svc.Status -eq 'Running')
}

# The service runs, connects within HealthTimeout and keeps running for StableSecs after that.
function Wait-Healthy([long]$Offset)
{
    for ($i = 0; $i -lt $s.HealthTimeout; $i++) {
        if ((Read-LogFrom $Offset) -match 'Connected to ')
        {
            Start-Sleep -Seconds $s.StableSecs
            if (Test-ClientRunning)
            {
                return $true
            }
            $script:HealthError = "the client connected but stopped within $( $s.StableSecs )s"
            return $false
        }
        Start-Sleep -Seconds 1
    }
    if (Test-ClientRunning)
    {
        $script:HealthError = "the client is running but did not connect to the server within $( $s.HealthTimeout )s"
    }
    else
    {
        $script:HealthError = "the client did not start or did not connect to the server within $( $s.HealthTimeout )s"
    }
    return $false
}

function Stop-Client
{
    Stop-Service rport -Force -ErrorAction SilentlyContinue
    for ($i = 0; $i -lt 30 -and (Get-Process rport -ErrorAction SilentlyContinue); $i++) {
        Start-Sleep -Seconds 1
    }
    Get-Process rport -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 1
}

function Start-Client
{
    try
    {
        Start-Service rport -ErrorAction Stop
    }
    catch
    {
        Write-UpdateLog "starting the rport service failed: $( $_.Exception.Message )" 'Warning'
    }
}

function Install-New
{
    if ($s.Kind -eq 'msi')
    {
        if ($s.Migrate)
        {
            & $exe --service uninstall | Out-Null
        }
        $msiLog = Join-Path $stage 'rport.msi-install.log'
        $p = Start-Process msiexec.exe -Wait -PassThru -ArgumentList "/i `"$( Join-Path $stage 'new\rport.msi' )`" /qn /norestart /log `"$msiLog`""
        return ($p.ExitCode -eq 0 -or $p.ExitCode -eq 3010)
    }
    Install-CheckedCopy -Source (Join-Path $stage 'new\rport.exe') -Dest $exe -Temp (Join-Path $s.InstallDir 'rport.new')
    return $true
}

# Put the staged procy.exe in place, after the client is healthy. Whatever goes wrong is reported; the update stays
# a success and the procy.exe that was there stays.
function Install-Procy
{
    $newProcy = Join-Path $stage 'new\procy.exe'
    try
    {
        if ($s.Kind -eq 'msi')
        {
            # the MSI brought procy.exe and its PATH entry; a zip install before it had one too
            if (Repair-ProcyPath -Dir $s.InstallDir)
            {
                Write-UpdateLog "$( $s.InstallDir ) was in the PATH twice; one entry kept"
            }
        }
        elseif ($s.ProcyExe -and (Test-Path -LiteralPath $newProcy))
        {
            Install-ProcyExe -Source $newProcy -Dest $s.ProcyExe
            Write-UpdateLog "procy.exe installed to $( $s.ProcyExe )"
            if (Add-ProcyPath -Dir $s.InstallDir)
            {
                Write-UpdateLog "$( $s.InstallDir ) added to the PATH"
            }
        }
    }
    catch
    {
        $script:ProcyChange = ''
        $script:ProcyNote = "; procy was not updated, see $ulog"
        Write-UpdateLog "setting up procy.exe failed: $( $_.Exception.Message ); the client is updated" 'Warning'
    }
}

# After a rollback of the client: an MSI changed procy.exe and the PATH too. A zip update hasn't touched them yet.
function Restore-Procy
{
    if ($s.Kind -ne 'msi' -or -not $s.ProcyExe)
    {
        return
    }
    try
    {
        $done = Restore-ProcyExe -Dest $s.ProcyExe -WasThere ([bool]$s.ProcyWasThere) -Backup (Join-Path $stage 'previous\procy.exe')
        if ($done)
        {
            Write-UpdateLog $done
        }
        if (-not $s.PathWasThere -and (Remove-ProcyPath -Dir $s.InstallDir))
        {
            Write-UpdateLog "$( $s.InstallDir ) removed from the PATH again"
        }
    }
    catch
    {
        Write-UpdateLog "restoring procy.exe failed: $( $_.Exception.Message )" 'Warning'
    }
}

# After a success: procy.json with this server's pairing URL and the procy.exe in place.
function Save-ProcyJson
{
    if (-not $s.ProcyJson)
    {
        return
    }
    try
    {
        Write-ProcyJson -Path $s.ProcyJson -PairingUrl $s.PairingUrl -ProcyBin (Join-Path $s.InstallDir 'procy.exe') -WrittenBy 'update'
    }
    catch
    {
        Write-UpdateLog "writing $( $s.ProcyJson ) failed: $( $_.Exception.Message )" 'Warning'
    }
}

# Make Path what its backup is. If it is already, or if that fails, it is left as it is.
function Restore-File([string]$Backup, [string]$Path)
{
    # more than once: a virus scanner may hold a file that was just written
    for ($i = 1; $i -le 3; $i++)
    {
        try
        {
            if (-not (Test-Path -LiteralPath $Backup) -or (Get-Item -LiteralPath $Backup).Length -eq 0)
            {
                throw 'no backup'
            }
            if ((Test-Path -LiteralPath $Path) -and (Get-Checksum $Path) -eq (Get-Checksum $Backup))
            {
                return
            }
            Install-CheckedCopy -Source $Backup -Dest $Path -Temp "$Path.rollback"
            return
        }
        catch
        {
            $failure = $_.Exception.Message
        }
        Start-Sleep -Seconds 1
    }
    Write-UpdateLog "restoring $Path failed: $failure; it was left as it is" 'Error'
}

function Restore-Previous
{
    Restore-File -Backup (Join-Path $stage 'previous\rport.exe') -Path $exe
    Restore-File -Backup (Join-Path $stage 'previous\rport.conf') -Path $s.ConfigFile
    if (-not (Get-Service rport -ErrorAction SilentlyContinue))
    {
        # An MSI migration removed the service; register the previous client again.
        & $exe --service install --config $s.ConfigFile | Out-Null
    }
}

function Complete([string]$State, [string]$Message, [int]$Code)
{
    Set-UpdateStatus $State $Message
    Unregister-ScheduledTask -TaskName $s.TaskName -Confirm:$false -ErrorAction SilentlyContinue
    exit $Code
}

Write-UpdateLog "update started: $change$( $script:ProcyChange ) ($( $s.Kind ))"
Set-UpdateStatus 'running' "updating $change$( $script:ProcyChange )"

# Give the client time to report the result of the command that started the update.
Write-UpdateLog "waiting 5s so the client can report the result of the update command"
Start-Sleep -Seconds 5
$offset = Get-LogSize
Stop-Client
$installed = $false
try
{
    $installed = Install-New
}
catch
{
    Write-UpdateLog "installing failed: $( $_.Exception.Message )" 'Error'
}
if (-not $installed)
{
    Restore-Previous
    Start-Client
    Restore-Procy
    Complete 'rolled_back' "installing $( $s.ToVersion ) failed; kept $( $s.FromVersion )" 1
}
Start-Client
if (Wait-Healthy $offset)
{
    Write-UpdateLog "update to $( $s.ToVersion ) succeeded: the client is connected"
    Install-Procy
    Save-ProcyJson
    Complete 'success' "updated $change$( $script:ProcyChange ); the client is connected$( $script:ProcyNote )" 0
}

$firstError = $script:HealthError
$recent = (Read-LogFrom $offset) -split "`n" | Select-Object -Last 20
Write-UpdateLog "update to $( $s.ToVersion ) failed: $firstError. Last client output:`r`n$( $recent -join "`n" )" 'Warning'
Write-UpdateLog "rolling back to $( $s.FromVersion )" 'Warning'
Stop-Client
Restore-Previous
$offset = Get-LogSize
Start-Client
if (Wait-Healthy $offset)
{
    Restore-Procy
    Write-UpdateLog "rollback to $( $s.FromVersion ) succeeded: the client is connected" 'Warning'
    Complete 'rolled_back' "$( $s.ToVersion ) failed ($firstError); rolled back to $( $s.FromVersion ), which is connected" 1
}
Restore-Procy
Write-UpdateLog "rollback to $( $s.FromVersion ) did not reconnect: $( $script:HealthError )" 'Error'
Complete 'rollback_failed' "$( $s.ToVersion ) failed ($firstError) and $( $s.FromVersion ) did not reconnect after the rollback: $( $script:HealthError )" 2
