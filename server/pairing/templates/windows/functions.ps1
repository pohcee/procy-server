$InformationPreference = "continue"
$ErrorActionPreference = "Stop"
$PSDefaultParameterValues = @{ '*:Encoding' = 'utf8' }
trap
{
    "
#
# -------------!!   ERROR  !!-------------
#
# Installation or update of the Procy client finished with errors.
#

Error in line $( $_.InvocationInfo.ScriptLineNumber )
    $_

Try the following to investigate:
1) sc query rport

2) open C:\Program Files\rport\rport.log

"
    Set-Location $myLocation
    exit 1
}

$InstallerLogFile = $false
if (-not(Get-Command Write-Information -erroraction silentlycontinue))
{
    $InstallerLogFile = (Get-Location).path + "\rport-installer.log"
    if (Test-Path $InstallerLogFile)
    {
        Remove-Item $InstallerLogFile
    }
    Write-Output "# Compatibility mode for PowerShell $( $PSVersionTable.PSVersion ) activated"
    Write-Output "# All information stream messages are redirected to $( $InstallerLogFile )"
    function Write-Information
    {
        [Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidOverwritingBuiltInCmdlets', '', Justification = 'Applies only to old PS Versions')]
        Param(
            [parameter(Mandatory = $false)]
            [String] $MessageData = ""
        )
        Add-Content -Path $InstallerLogFile -Value $MessageData
    }
}

# Allow TLS 1.2 and, where Windows supports it, TLS 1.3: rportd accepts only TLS 1.3 by default.
function Enable-ModernTls
{
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    try
    {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls13
    }
    catch
    {
        # Tls13 is unknown to older .NET versions.
    }
}

function Get-Log
{
    if (Test-Path $InstallerLogFile)
    {
        Write-Output ""
        Write-Output "= The following information has been logged:"
        Get-Content $InstallerLogFile
        Remove-Item $InstallerLogFile -Force
    }
}

# Extract a ZIP file
function Expand-Zip
{
    Param(
        [parameter(Mandatory = $true)]
        [String] $Path,
        [parameter(Mandatory = $true)]
        [String] $DestinationPath
    )
    if (Get-Command Expand-Archive -errorAction SilentlyContinue)
    {
        Expand-Archive -Path $Path -DestinationPath $DestinationPath -force
    }
    else
    {
        # Use a fallback for old powershells < 5
        Remove-Item (-join ($DestinationPath, "\*")) -force -Recurse
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [System.IO.Compression.ZipFile]::ExtractToDirectory($Path, $DestinationPath)
    }
}

function Add-ToConfig
{
    [OutputType([String])]
    Param(
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [parameter(Mandatory = $true)]
        [String] $Block,
        [parameter(Mandatory = $true)]
        [String] $Line
    )
    <#
    .SYNOPSIS
        Add a line to a block of a the rport toml configuration.
    #>
    if ($configContent -NotMatch "\[$block\]")
    {
        # Append the block if missing
        $configContent = "$configContent`n`n[$block]"
    }
    Write-Information "* Adding `"$Line`" to [$Block]"
    $configContent = $configContent -replace "\[$Block\]", "$&`n  $Line"
    $configContent
}

function Find-Interpreter
{
    <#
    .SYNOPSIS
        Find common script interpreters installed on the system
    #>
    $interpreters = @{
    }
    if (Test-Path -Path 'C:\Program Files\PowerShell\7\pwsh.exe')
    {
        $interpreters.add('powershell7', 'C:\Program Files\PowerShell\7\pwsh.exe')
    }
    if (Test-Path -Path 'C:\Program Files\Git\bin\bash.exe')
    {
        $interpreters.add('bash', 'C:\Program Files\Git\bin\bash.exe')
    }
    $interpreters
}

function Enable-FileReception
{
    [OutputType([String])]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [Parameter(Mandatory)]
        [Boolean]$Switch
    )

    if ($Switch)
    {
        try
        {
            $ConfigContent = Set-TomlVar -ConfigContent $ConfigContent "file-reception" -Key "enabled" -value "true"
            Write-Information "* File reception has been enabled."
        }
        catch
        {
            Write-Information ": Enabling file-reception failed."
            Write-Information ": Check the settings of [file-reception] manually and change to your needs."
        }

    }
    else
    {
        try
        {
            $ConfigContent = Set-TomlVar -ConfigContent $ConfigContent "file-reception" -Key "enabled" -value "false"
            Write-Information "* File reception has been disabled."
        }
        catch
        {
            Write-Information ": Disabling file-reception failed."
            Write-Information ": Check the settings of [file-reception] manually and change to your needs."
        }

    }


    $ConfigContent
    return
}

function Enable-InterpreterAlias
{
    <#
    .SYNOPSIS
        Push interpreters to the rport.conf
    #>
    [OutputType([Object[]])]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent
    )

    Write-Information "* Looking for script interpreters."
    $interpreters = Find-Interpreter
    Write-Information "* $( $interpreters.count ) script interpreters found."
    if ($interpreters.count -eq 0)
    {
        $ConfigContent
        return
    }
    $interpreters.keys|ForEach-Object {
        $key = $_
        $value = $interpreters[$_]
        if (Test-TomlKeyExist -ConfigContent $ConfigContent -Block "interpreter-aliases" -Key $key)
        {
            Write-Information ": $key already present in configuration."
        }
        else
        {
            $ConfigContent = Add-ToConfig -ConfigContent $configContent -Block "interpreter-aliases" -Line "$( $key ) = '$( $value )'"
        }
    }
    $configContent
}

# Install or update Tacoscript from the downloads site configured on the pairing service.
# Skipped with a notice when no Tacoscript package is published there.
function Install-Tacoscript
{
    $tacoDir = "C:\Program Files\tacoscript"
    $tacoBin = $tacoDir + '\bin\tacoscript.exe'
    if (-not $RportDownloadBase)
    {
        Write-Output "* No downloads URL configured. Skipping Tacoscript."
        return
    }
    $url = "$( $RportDownloadBase )/tacoscript/$( $release )/tacoscript_windows_x86_64.zip"
    $Temp = [System.Environment]::GetEnvironmentVariable('TEMP', 'Machine')
    $file = $Temp + "\tacoscript.zip"
    Enable-ModernTls
    try
    {
        Save-Url -Url $url -Path $file
    }
    catch
    {
        Write-Output "* Tacoscript is not available from $( $url ) ($( $_.Exception.Message )). Skipping."
        return
    }
    $isUpdate = Test-Path -Path $tacoBin
    New-Item -ItemType Directory -Force -Path "$( $tacoDir )\bin"|Out-Null
    Expand-Zip -Path $file -DestinationPath $tacoDir
    Move-Item "$( $tacoDir )\tacoscript.exe" "$( $tacoDir )\bin\" -Force
    Remove-Item $file -Force
    if (-not $isUpdate)
    {
        $ENV:PATH = "$ENV:PATH;$( $tacoDir )\bin"
        [Environment]::SetEnvironmentVariable(
                "Path",
                [Environment]::GetEnvironmentVariable("Path", [EnvironmentVariableTarget]::Machine) + ";$( $tacoDir )\bin",
                [EnvironmentVariableTarget]::Machine
        )
    }
    Write-Output "* Tacoscript installed to '$( $tacoDir )' $( (& $tacoBin --version) -match "Version" )"
}


function Test-TomlKeyExist
{
    [OutputType([Boolean])]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [Parameter(Mandatory)]
        [String]$Block,
        [Parameter(Mandatory)]
        [String]$Key
    )
    if (-not$ConfigContent -match [Regex]::Escape("^[$( $Block )]"))
    {
        $ConfigContent
        Write-Error "Block [$( $Block )] not found in config content"
        $false
        return
    }
    $inBlock = $false
    foreach ($Line in $ConfigContent -split "`n")
    {
        if ($Line -match "^\[$( $Block )\]")
        {
            $inBlock = $true
        }
        elseif ($Line -match "^\[.*\]")
        {
            $inBlock = $false
        }
        if ($inBlock -and ($line -match "$key = ") -and ($line -notmatch "#.*$key ="))
        {
            $true
            return
        }
    }
    $false
    return
}

function Set-TomlVar
{
    [OutputType([String])]
    [CmdletBinding(SupportsShouldProcess)]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [Parameter(Mandatory)]
        [String]$Block,
        [Parameter(Mandatory)]
        [String]$Key,
        [Parameter(Mandatory)]
        [String]$Value
    )
    if (-not$ConfigContent -match [Regex]::Escape("^[$( $Block )]"))
    {
        Write-Error "Block [$( $Block )] not found in config content"
        $configContent
        return
    }
    $inBlock = $false
    $new = ""
    $ok = $false
    foreach ($Line in $configContent -split "`n")
    {
        if ($Line -match "^\[$( $Block )\]")
        {
            $inBlock = $true
        }
        elseif ($Line -match "^\[.*\]")
        {
            $inBlock = $false
        }
        if ($inBlock -and ($line -match "^([#, ])*$key = "))
        {
            $new = $new + "  $key = $value`n"
            $ok = $true
            $inBlock = $false
        }
        else
        {
            $new = $new + $line + "`n"
        }
    }
    if (-not$ok)
    {
        $e = @()
        $e += ": Key '$( $Key )' not found in config section [$( $Block )]."
        $e += ": Please add manually '$( $Key ) = `"$( $Value )`"'"
        Write-Error ($e -join "`n")
        return
    }
    if ( $PSCmdlet.ShouldProcess($ConfigContent))
    {
        Write-Debug $new
    }
    $new
    return
}

function Add-Netcard
{
    [OutputType([Object[]])]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [Parameter(Mandatory)]
        [CimInstance[]]$Interface,
        [Parameter(Mandatory)]
        [ValidateSet('net_lan', 'net_wan')]
        [String]$InterfaceType
    )
    if ($Interface.Length -gt 1)
    {
        Write-Information ""
        Write-Information "-----------------------::CAUTION::-----------------------"
        Write-Information ": You have more than one connected $( $InterfaceType ) card."
        Write-Information ": Just the first one will be activated for the monitoring."
        Write-Information ": Review the configuration file and adjust to your needs manually once the installation has finished."
        Write-Information ""
    }
    $InterfaceAlias = $Interface[0].InterfaceAlias
    $linkSpeed = ((Get-Netadapter|Where-Object Name -eq $InterfaceAlias)[0].LinkSpeed) -replace " Gbps", "000" -replace " Mbps", ""
    $linkSpeed = [math]::floor($linkSpeed);
    if (Test-TomlKeyExist -ConfigContent $ConfigContent -Block "monitoring" -Key $InterfaceType)
    {
        Write-Information "* Monitoring for $InterfaceType '$InterfaceAlias' already activated. Skipping."
        $ConfigContent
        return
    }
    try
    {
        $ConfigContent = Set-TomlVar -ConfigContent $ConfigContent -Block "monitoring" -Key $InterfaceType -Value "['$InterfaceAlias', '$linkSpeed']"
        Write-Information "* Monitoring for $InterfaceType '$InterfaceAlias' activated."
    }
    catch
    {
        Write-Information ": Monitoring for $InterfaceType '$InterfaceAlias' NOT activated."
        Write-Information $_
    }
    $ConfigContent
}

function Select-EnabledNetCard
{
    [OutputType([Object[]])]
    param (
        [Parameter(Position = 1, ValueFromPipeline = $true)]
        [object[]]$NetAdapters
    )
    process
    {
        $filtered = @()
        foreach ($NetAdapter in $NetAdapters)
        {
            try
            {
                if ("Up" -eq (Get-NetAdapter -Name $NetAdapter.InterfaceAlias).Status)
                {
                    $filtered += $NetAdapter
                }
            }
            catch
            {
                Write-Information ": Failed to get status of $( $NetAdapter.InterfaceAlias ). Net Adapter ignored."
            }

        }
        $filtered
        return
    }
}

function Enable-Network-Monitoring
{
    [OutputType([Object[]])]
    param (
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent
    )
    if ($ConfigContent -match "^\s*net_[lw]an")
    {
        Write-Information "* Network Monitoring already enabled."
        $ConfigContent
        return
    }
    try
    {
        $netLan = (Get-NetIPAddress|Where-Object IPAddress -Match "^(10|192.168|172.16)"|Select-EnabledNetCard)
        $netWan = (Get-NetIPAddress|Where-Object AddressFamily -eq "IPv4"|Where-Object IPAddress -NotMatch "^(10|192.168|172.16|127.|169.254.)"|Select-EnabledNetCard)
    }
    catch
    {
        Write-Information ": Getting list of Network adapters with 'Get-NetIPAddress' failed. Notwork monitoring not activated."
        $ConfigContent
        return
    }

    if (-Not$netLan -and -Not$netWan)
    {
        Write-Information "* No Lan cards detected. Check manually with 'Get-NetAdapter'"
        $ConfigContent
        return
    }
    if ($netLan)
    {
        $ConfigContent = Add-Netcard -ConfigContent $ConfigContent -Interface $netLan -InterfaceType 'net_lan'
    }
    if ($netWan)
    {
        $ConfigContent = Add-Netcard -ConfigContent $ConfigContent -Interface $netWan -InterfaceType 'net_wan'
    }
    $ConfigContent
}

function Get-HostUUID
{
    try
    {
        (Get-CimInstance -Class Win32_ComputerSystemProduct).UUID
        return
    }
    catch
    {
        Write-Information ": Reading system UUID with 'Get-CimInstance -Class Win32_ComputerSystemProduct' failed."
        Write-Information ": Falling back to a md5 hash of the computer name."
        $hash = [System.Security.Cryptography.HashAlgorithm]::Create("md5").ComputeHash(
                [System.Text.Encoding]::UTF8.GetBytes($( $env:computername )))
        [System.BitConverter]::ToString($hash).Replace("-", "")
        return
    }
}

# Set the start type of the service
function Optimize-ServiceStartup
{
    param()
    #@formatter:off
    & sc.exe config rport start= delayed-auto
    & sc.exe failure rport reset= 0 actions= restart/5000
    #@formatter:on
}

function Invoke-Download
{
    Param(
        [Parameter()]
        [string]$gt = "0",
        [string]$pkgUrl
    )
    $Headers = @{ }
    if ($pkgUrl -and (Test-Path -PathType Leaf $pkgUrl))
    {
        # A local package (e.g. to test an update): copy it instead of downloading.
        $ext = [IO.Path]::GetExtension($pkgUrl).ToLower()
        if ($ext -ne '.zip' -and $ext -ne '.msi')
        {
            throw "PkgUrl $( $pkgUrl ) must be a .zip or .msi file."
        }
        $downloadFile = "C:\Windows\temp\rport_Windows_x86_64$ext"
        Copy-Item $pkgUrl $downloadFile -Force
        return $downloadFile
    }
    if ($pkgUrl)
    {
        # Download from a custom URL given by global switch
        if ($pkgUrl -match ("^http.*windows_x86_64.zip"))
        {
            $downloadFile = "C:\Windows\temp\rport_Windows_x86_64.zip"
        }
        elseif ($pkgUrl -match ("^http.*windows_x86_64.msi"))
        {
            $downloadFile = "C:\Windows\temp\rport_Windows_x86_64.msi"
        }
        else
        {
            Write-Error "PkgUrl $( $pkgUrl ) is not a valid download URL of the Procy client."
        }
        $url = $pkgUrl
        if ($env:RPORT_INSTALLER_DL_USERNAME -and $env:RPORT_INSTALLER_DL_PASSWORD)
        {
            $pair = "$( $env:RPORT_INSTALLER_DL_USERNAME ):$( $env:RPORT_INSTALLER_DL_PASSWORD )"
            $encodedCreds = [System.Convert]::ToBase64String([System.Text.Encoding]::ASCII.GetBytes($pair))
            $basicAuthValue = "Basic $encodedCreds"
            $Headers = @{
                Authorization = $basicAuthValue
            }
            Write-Information "* Downloading using HTTP basic auth"
        }
    }
    else
    {
        # Packages only come from the downloads site configured on the pairing service.
        if (-not $RportDownloadBase)
        {
            throw "No downloads URL configured (RportDownloadBase). Get this script from your pairing service."
        }
        $downloadFile = "C:\Windows\temp\rport_Windows_x86_64.zip"
        $base = "$( $RportDownloadBase )/rport/$( $release )"
        $url = "$( $base )/rport_windows_x86_64.zip"
        if ($gt -ne "0")
        {
            # Updating: only download when the published version is newer.
            $latest = (Get-UrlText "$( $base )/VERSION").Trim()
            if (-not (Test-NewerVersion -Latest $latest -Current $gt))
            {
                if (Test-Path $downloadFile -PathType leaf)
                {
                    Remove-Item $downloadFile -Force
                }
                New-Item -ItemType File -Path $downloadFile | Out-Null
                return $downloadFile
            }
        }
        $verify = $true
    }

    if (Test-Path $downloadFile -PathType leaf)
    {
        Remove-Item $downloadFile -Force
    }
    Write-Information "* Downloading  $( $url )."
    $ProgressPreference = 'SilentlyContinue'
    Enable-ModernTls
    Save-Url -Url $url -Path $downloadFile -Headers $Headers
    if ($verify)
    {
        Confirm-Checksum -Path $downloadFile -Name 'rport_windows_x86_64.zip' -SumsUrl "$( $base )/SHA256SUMS"
    }
    return $downloadFile
}

# True if trying again may help: after network errors and temporary server errors, but not after 404, 429
# (asking again makes that worse) or certificate errors.
function Test-TransientError
{
    Param([Exception]$Exception)
    $transient = $false
    for ($e = $Exception; $e; $e = $e.InnerException)
    {
        if ($e.Response -and $e.Response.StatusCode)
        {
            return @(408, 500, 502, 503, 504) -contains [int]$e.Response.StatusCode
        }
        if ($e -is [System.Security.Authentication.AuthenticationException])
        {
            return $false
        }
        if ($e -is [System.Net.WebException])
        {
            if ($e.Status -eq [System.Net.WebExceptionStatus]::TrustFailure)
            {
                return $false
            }
            $transient = $transient -or @('NameResolutionFailure', 'ProxyNameResolutionFailure', 'ConnectFailure',
                'ConnectionClosed', 'KeepAliveFailure', 'PipelineFailure', 'ReceiveFailure', 'SendFailure',
                'SecureChannelFailure', 'Timeout') -contains $e.Status.ToString()
        }
        # PowerShell 7 has its own exceptions for connection errors and timeouts.
        $transient = $transient -or $e -is [System.Net.Sockets.SocketException] -or
                @('System.Net.Http.HttpRequestException', 'System.Net.Http.HttpIOException',
                'System.Threading.Tasks.TaskCanceledException') -contains $e.GetType().FullName
        # The connection broke during the transfer (other I/O errors, such as a full disk, have their own code).
        $transient = $transient -or ($e -is [System.IO.IOException] -and ('{0:X8}' -f $e.HResult) -eq '80131620')
    }
    return $transient
}

# Runs $Action (a download) and tries again after network errors and temporary server errors, with growing
# random pauses, because many devices may run this in the same second. Failed tries and pauses may take
# $RetrySeconds in one run of the script, all downloads together; after that, the next failure is final.
# Returns what $Action returns and nothing else: messages go to the information stream.
$RetrySeconds = 100
$script:retryLostSeconds = 0
function Invoke-WithRetry
{
    Param([scriptblock]$Action, [string]$What)
    $pause = 2
    for ($try = 1; $true; $try++)
    {
        $watch = [System.Diagnostics.Stopwatch]::StartNew()
        try
        {
            return (& $Action)
        }
        catch
        {
            $script:retryLostSeconds += $watch.Elapsed.TotalSeconds
            if ($try -ge 8 -or ($script:retryLostSeconds + $pause) -ge $RetrySeconds -or -not (Test-TransientError $_.Exception))
            {
                throw
            }
            # Half to all of $pause. The random part comes from a new GUID, not from the clock.
            $random = [BitConverter]::ToUInt16([Guid]::NewGuid().ToByteArray(), 0) / 65535
            $wait = $pause * (0.5 + $random / 2)
            Write-Information ": $What failed ($( $_.Exception.Message )); trying again in $( $wait.ToString('0.0') )s."
            Start-Sleep -Milliseconds ([int]($wait * 1000))
            $script:retryLostSeconds += $wait
            $pause = [Math]::Min($pause * 2, 16)
        }
    }
}

# Fails when less than the announced length was received: Windows PowerShell takes a transfer that broke off for a
# complete one.
function Confirm-Length
{
    Param($Response, [long]$Received)
    $length = [string]$Response.Headers['Content-Length']
    if ($length -and $Received -ne [long]$length)
    {
        throw [System.IO.IOException]"the connection broke off after $Received of $length bytes"
    }
}

# Download a URL to a file.
function Save-Url
{
    Param([string]$Url, [string]$Path, [hashtable]$Headers = @{ })
    $ProgressPreference = 'SilentlyContinue'
    $null = Invoke-WithRetry -What "Download of $Url" -Action {
        $response = Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Path -Headers $Headers -TimeoutSec 30 -PassThru
        Confirm-Length -Response $response -Received (Get-Item $Path).Length
    }
}

# Text content of a URL (Windows PowerShell may return bytes for text responses).
function Get-UrlText
{
    Param([string]$Url)
    Enable-ModernTls
    return Invoke-WithRetry -What "Download of $Url" -Action {
        $response = Invoke-WebRequest -UseBasicParsing -Uri $Url -TimeoutSec 30
        Confirm-Length -Response $response -Received $response.RawContentLength
        $content = $response.Content
        if ($content -is [byte[]])
        {
            $content = [System.Text.Encoding]::UTF8.GetString($content)
        }
        [string]$content
    }
}

# True if version $Latest is newer than $Current.
function Test-NewerVersion
{
    Param([string]$Latest, [string]$Current)
    try
    {
        return ([version]$Latest) -gt ([version]$Current)
    }
    catch
    {
        return $Latest -ne $Current
    }
}

# Stop unless the file matches its entry in the published SHA256SUMS.
function Confirm-Checksum
{
    Param([string]$Path, [string]$Name, [string]$SumsUrl)
    $expected = $null
    try
    {
        $sums = Get-UrlText $SumsUrl
    }
    catch
    {
        Remove-Item $Path -Force
        if ($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 404)
        {
            throw "No checksum published for $Name`: there is no $SumsUrl."
        }
        throw "Could not fetch $SumsUrl to check $Name`: $( $_.Exception.Message )"
    }
    foreach ($line in ($sums -split "`n"))
    {
        $parts = $line.Trim() -split '\s+'
        if ($parts.Count -ge 2 -and ($parts[1] -eq $Name -or $parts[1] -eq "*$Name"))
        {
            $expected = $parts[0].ToLower()
        }
    }
    if (-not $expected)
    {
        throw "No checksum published for $Name."
    }
    $actual = (Get-FileHash -Algorithm SHA256 -Path $Path).Hash.ToLower()
    if ($actual -ne $expected)
    {
        Remove-Item $Path -Force
        throw "Checksum mismatch for $Name (expected $expected, got $actual)."
    }
    Write-Output "* Checksum of $Name verified." | Out-Host
}

# Create an uninstaller script for rport
function New-Uninstaller
{
    [CmdletBinding(SupportsShouldProcess)]
    param()

    Set-Content -Path "$( $installDir )\uninstall.bat" -Value '
ECHO off
net session > NUL
IF %ERRORLEVEL% EQU 0 (
    ECHO You are Administrator. Fine ...
) ELSE (
    ECHO You are NOT Administrator. Exiting...
    PING -n 5 127.0.0.1 > NUL 2>&1
    EXIT /B 1
)
echo Removing the Procy client now
ping -n 5 127.0.0.1 > NUL
sc stop rport
"%PROGRAMFILES%"\rport\rport.exe --service uninstall -c "%PROGRAMFILES%"\rport\rport.conf
powershell -NoProfile -ExecutionPolicy Bypass -Command "$k = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey(''SYSTEM\CurrentControlSet\Control\Session Manager\Environment'', $true); $d = $env:ProgramFiles + ''\rport''; $p = [string]$k.GetValue(''Path'', '''', ''DoNotExpandEnvironmentNames''); $n = @($p -split '';'' | Where-Object { $_ -and $_.Trim().TrimEnd(''\'') -ine $d }) -join '';''; if ($n -and $n -cne $p) { $k.SetValue(''Path'', $n, ''ExpandString'') }"
cd C:\
rmdir /S /Q "%PROGRAMFILES%"\rport\
echo Procy client removed
ping -n 2 127.0.0.1 > NUL
'
    Write-Output "* Uninstaller created in $( $installDir )\uninstall.bat."
}

function New-PSScriptFile
{
    [CmdletBinding(SupportsShouldProcess)]
    param
    (
        [Parameter(Mandatory = $true)]
        [string] $Path,
        [Parameter(Mandatory = $true)]
        [string] $ScriptBlock
    )
    $ScriptBlock.Split("`n") | ForEach-Object {
        if ($_)
        {
            $_.Trim() | Out-File -FilePath $Path -Append
        }
    }
    $null = $Path
}

function Get-MSIVersionInfo
{
    param (
        [parameter(Mandatory = $true)]
        [ValidateNotNullOrEmpty()]
        [System.IO.FileInfo] $path
    )
    if (!(Test-Path $path.FullName))
    {
        throw "File '{0}' does not exist" -f $path.FullName
    }
    try
    {
        $WindowsInstaller = New-Object -com WindowsInstaller.Installer
        $Database = $WindowsInstaller.GetType().InvokeMember("OpenDatabase", "InvokeMethod", $Null, $WindowsInstaller, @($path.FullName, 0))
        $Query = "SELECT Value FROM Property WHERE Property = 'ProductVersion'"
        $View = $database.GetType().InvokeMember("OpenView", "InvokeMethod", $Null, $Database, ($Query))
        $View.GetType().InvokeMember("Execute", "InvokeMethod", $Null, $View, $Null) | Out-Null
        $Record = $View.GetType().InvokeMember("Fetch", "InvokeMethod", $Null, $View, $Null)
        $Version = $Record.GetType().InvokeMember("StringData", "GetProperty", $Null, $Record, 1)
        return $Version
    }
    catch
    {
        throw "Failed to get MSI file version: {0}." -f $_
    }
}
function Set-ClientServers
{
    <#
    .SYNOPSIS
        Point [client] at a new server: replaces the live "server" line and every live "fallback_servers"
        key (also one over several lines) in the [client] section; nothing else changes. Throws if [client]
        has no live "server" line.
    #>
    Param(
        [Parameter(Mandatory)]
        [Object[]]$ConfigContent,
        [Parameter(Mandatory)]
        [String]$Server,
        [String[]]$Fallback = @()
    )
    foreach ($v in @($Server) + @($Fallback))
    {
        if (-not $v -or $v -match '["''\\]')
        {
            throw "Invalid server address: $v"
        }
    }
    $strRe = '"[^"]*"|''[^'']*'''
    $list = (@($Fallback) | Where-Object { $_ } | ForEach-Object { '"' + $_ + '"' }) -join ', '
    $out = New-Object System.Collections.Generic.List[string]
    $section = ''
    $skip = $false
    $done = $false
    foreach ($line in $ConfigContent)
    {
        $l = [string]$line
        if ($skip)
        {
            if (($l -replace $strRe, '') -match '\]')
            {
                $skip = $false
            }
            continue
        }
        if ($l -match '^\s*\[\s*([^\]=]*?)\s*\]\s*(#.*)?$')
        {
            $section = $Matches[1]
        }
        if ($section -eq 'client' -and $l -match '^\s*fallback_servers\s*=')
        {
            $rest = ($l -replace '^[^=]*=', '') -replace $strRe, ''
            if ($rest -notmatch '\]')
            {
                $skip = $true
            }
            continue
        }
        if ($section -eq 'client' -and -not $done -and $l -match '^\s*server\s*=')
        {
            $out.Add("  server = `"$Server`"")
            $out.Add("  fallback_servers = [$list]")
            $done = $true
            continue
        }
        $out.Add($l)
    }
    if (-not $done)
    {
        throw "No server setting found in the [client] section of rport.conf"
    }
    $out.ToArray()
}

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
