$release = If ($t)
{
    "unstable"
}
Else
{
    "stable"
}
$myLocation = (Get-Location).path
$installDir = "$( $Env:Programfiles )\rport"
$dataDir = "$( $installDir )\data"

# Check if the Procy client is already installed
if (Test-Path $installDir)
{
    Write-Output "Procy client is already installed."
    Write-Output "Download and execute the update script."
    Write-Output "Try the following:"
    $updateUrl = "$( $RportPairingUrl )/update"
    Write-Output ('cd $env:temp
Enable-ModernTls
$url="{0}"
Invoke-WebRequest -Uri $url -OutFile "rport-update.ps1"
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1
rm .\rport-update.ps1 -Force
' -f $updateUrl)
    exit
}

# One test of the connection to the server: '' if it is reachable, otherwise the reason. Any HTTP answer below
# 500 will do. Without one, a TCP connection will: the client may get through where Windows can't (for example
# TLS 1.3 on an older Windows, or a certificate Windows doesn't know).
function Test-ServerConnection
{
    Param([string]$Url)
    try
    {
        $null = Invoke-WebRequest -UseBasicParsing -Uri $Url -Method Head -TimeoutSec 5
        return ''
    }
    catch
    {
        $reason = $_.Exception.Message
        if ($_.Exception.Response -and $_.Exception.Response.StatusCode)
        {
            if ([int]$_.Exception.Response.StatusCode -lt 500)
            {
                return ''
            }
            return $reason
        }
    }
    $tcp = New-Object System.Net.Sockets.TcpClient
    try
    {
        $uri = [Uri]$Url
        $connecting = $tcp.BeginConnect($uri.DnsSafeHost, $uri.Port, $null, $null)
        if ($connecting.AsyncWaitHandle.WaitOne(5000) -and $tcp.Connected)
        {
            return ''
        }
    }
    catch
    {
        $reason = $_.Exception.Message
    }
    finally
    {
        $tcp.Close()
    }
    return $reason
}

# Test the connection to the Procy server first
Enable-ModernTls
for ($try = 1; $try -le 4; $try++)
{
    $connectionError = Test-ServerConnection -Url $connect_url
    if (-not $connectionError)
    {
        break
    }
    if ($try -lt 4)
    {
        Write-Output ": No connection to $( $connect_url ) yet ($connectionError); trying again."
        Start-Sleep -Seconds (2 * $try)
    }
}
if ($connectionError)
{
    $host.UI.WriteErrorLine("# Testing connection to $( $connect_url ) has failed.")
    $host.UI.WriteErrorLine($connectionError)
    $host.UI.WriteErrorLine("# Check the internet connection, firewall rules and proxies, then run this installer again.")
    exit 1
}
Write-Output "* Testing connection to $( $connect_url ) has succeeded."

# Somebody waits for the installer: spend less time on failed downloads than an update does.
$RetrySeconds = 45
# Download the package from the downloads site
$downloadFile = Invoke-Download -pkgUrl $pkgUrl
Write-Information "* Download finished and stored to $( $downloadFile )."
# Install
if ($downloadFile -match '\.zip$')
{
    Write-Output "* Installing from ZIP ..."
    # Create a directory
    mkdir $installDir| Out-Null
    mkdir $dataDir| Out-Null
    # Extract the ZIP file
    Expand-Zip -Path $downloadFile -DestinationPath $installDir
    # Create an uninstaller script
    New-Uninstaller
    $InstallMethod = 'zip'
}
elseif ($downloadFile -match '\.msi$')
{
    # Install the MSI
    Write-Output "* Installing MSI ..."
    $msiLog = "$( $downloadFile )-install.log"
    Start-Process msiexec.exe -Wait -ArgumentList "/i $( $downloadFile ) /qn /quiet /log $( $msiLog )"
    Write-Output "* MSI installed. Log saved to $( $msiLog )"
    $InstallMethod = 'msi'
}
else
{
    Write-Error "Unrecognized file extension for $( $downloadFile )"
}
Write-Output "* Procy client installed via $InstallMethod"
$targetVersion = (& "$( $installDir )/rport.exe" --version) -replace "version ", ""
Write-Output "* Procy client version $targetVersion installed."
$configFile = "$( $installDir )\rport.conf"

# Create a config file from the example
$configContent = Get-Content "$( $installDir )\rport.example.conf" -Encoding utf8
Write-Output "* Creating new configuration file $( $configFile )."
# Put variables into the config
$logFile = "$( $installDir )\rport.log"
$configContent = $configContent -replace '^(\s*)server = .*', "`$1server = `"$( $connect_url )`""
$configContent = $configContent -replace '.*auth = .*', "  auth = `"$( $client_id ):$( $password )`""
$configContent = $configContent -replace '#fingerprint = .*', "fingerprint = `"$( $fingerprint )`""
$configContent = $configContent -replace 'log_file = .*', "log_file = '$( $logFile )'"
$configContent = $configContent -replace '#data_dir = .*', "data_dir = '$( $dataDir )'"
# Set the system UUID
# For the time beeing creating the ID from the PowerShell is more reliable
$HostUUID = Get-HostUUID
$configContent = $configContent -replace '#id = .*', "id = `"$( $HostUUID )`""
$configContent = $configContent -replace 'use_system_id = true', 'use_system_id = false'
if ($x)
{
    # Enable commands and scripts
    $configContent = $configContent -replace '#allow = .*', "allow = ['.*']"
    $configContent = $configContent -replace '#deny = .*', "deny = []"
    $configContent = $configContent -replace '\[remote-scripts\]', "$&`n  enabled = true"
}
else
{
    # Disbale commands
    $configContent = Set-TomlVar -ConfigContent $configContent -Block "remote-commands" -Key "enabled" -Value "false"
}
# Enable/Disable file reception
$configContent = Enable-FileReception -ConfigContent $configContent -Switch $r
$attributes = @{
    'tags' = @()
    'labels' = @{}
}
# Get the location of the server
$geoUrl = "http://ip-api.com/json/?fields=status,country,city"
try
{
    $geoData = Invoke-RestMethod -Uri $geoUrl -TimeoutSec 5
    if ("success" -eq $geoData.status)
    {
        # Add geo data as tags
        $attributes.labels.country = $geoData.country
        $attributes.labels.city = $geoData.city
    }
}
catch
{
    Write-Output ": Fetching geodata failed. Skipping"
}

if ($g)
{
    # Add a custom tag
    $attributes.tags += $g
}
$configContent = Set-TomlVar -ConfigContent $configContent `
  -Block "client" `
  -Key "attributes_file_path" `
  -Value "'C:\Program Files\rport\client_attributes.json'"
[IO.File]::WriteAllLines("C:\Program Files\rport\client_attributes.json", ($attributes|ConvertTo-Json))
$configContent = Enable-Network-Monitoring -ConfigContent $configContent
$configContent = Enable-InterpreterAlias -ConfigContent $configContent

# Finally, write the config to a file
$Utf8NoBomEncoding = New-Object System.Text.UTF8Encoding $False
[IO.File]::WriteAllLines($configFile, $configContent, $Utf8NoBomEncoding)

# procy.exe came with the client; a zip install puts the folder in the machine PATH (the MSI does that itself).
try
{
    $procyExe = "$( $installDir )\procy.exe"
    if ((Test-Path $procyExe) -and $InstallMethod -eq 'zip' -and (Add-ProcyPath -Dir $installDir))
    {
        Write-Output "* $( $installDir ) added to the PATH: procy is available in new terminals."
    }
    Write-ProcyJson -Path "$( $installDir )\procy.json" -PairingUrl $RportPairingUrl -ProcyBin $procyExe -WrittenBy 'install'
}
catch
{
    Write-Output ": Setting up procy failed: $( $_.Exception.Message ). The Procy client is installed."
}

if ($d)
{
    # in debug mode, exit here if
    Write-Output "Configuration written to $( $configFile )."
    Write-Output "==================================================================================="
    Get-Content $configFile -Raw
    Write-Output "==================================================================================="
    Write-Output "Exit! Service not installed."
    exit 0
}

if (-not(Get-Service rport -erroraction 'silentlycontinue'))
{
    # Register the service
    Write-Output ""
    Write-Output "* Registering the Procy client as a Windows service."
    & "$( $installDir )\rport.exe" --service install --config $configFile
    # Set the service startup and recovery actions
    Optimize-ServiceStartup
}
else
{
    Stop-Service -Name rport
}
Start-Service -Name rport
Get-Service rport

if ($i)
{
    try
    {
        Install-Tacoscript
    }
    catch
    {
        Write-Output ": Installation of Tacoscript failed"
        Write-Output $_
    }
}
# Clean Up
Remove-Item $downloadFile
if ($msiLog -And (Test-Path $msiLog))
{
    Remove-Item $msiLog -Force
}

function Finish
{
    Get-Log
    Set-Location $myLocation
    Write-Output "#
#
#  Installation of the Procy client finished.
#
#  This client is now connected to $( $connect_url )
#
#  Look at $( $configFile ) and explore all options.
#  Logs are written to $( $installDir )/rport.log.
#
#

Thanks for using
   ____                   _____  _____           _
  / __ \                 |  __ \|  __ \         | |
 | |  | |_ __   ___ _ __ | |__) | |__) |__  _ __| |_
 | |  | | '_ \ / _ \ '_ \|  _  /|  ___/ _ \| '__| __|
 | |__| | |_) |  __/ | | | | \ \| |  | (_) | |  | |_
  \____/| .__/ \___|_| |_|_|  \_\_|   \___/|_|   \__|
        | |
        |_|
"
}

function Fail
{
    Get-Log
    Write-Output "
#
# -------------!!   ERROR  !!-------------
#
# Installation of the Procy client finished with errors.
#

Try the following to investigate:
1) sc query rport

2) open C:\Program Files\rport\rport.log

"
}

if ($Null -eq (get-process "rport" -ea SilentlyContinue))
{
    Fail
}
else
{
    Finish
}