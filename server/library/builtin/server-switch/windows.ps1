# Procy server switch: points the client at the server's connect URLs ([server] url), checks it reconnects
# and restores the previous rport.conf otherwise; result C:\Program Files\rport\update\status.json
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$url = '{{server_url}}/pairing/update'
$script = 'C:\Windows\Temp\rport-update-' + [Guid]::NewGuid().ToString('N') + '.ps1'

# True if trying again may help: after network errors and temporary server errors, not after 404, 429 or
# certificate errors.
function Test-TransientError($Exception) {
  $transient = $false
  for ($e = $Exception; $e; $e = $e.InnerException) {
    if ($e.Response -and $e.Response.StatusCode) {
      return @(408, 500, 502, 503, 504) -contains [int]$e.Response.StatusCode
    }
    if ($e -is [Security.Authentication.AuthenticationException]) {
      return $false
    }
    if ($e -is [Net.WebException]) {
      if ($e.Status -eq [Net.WebExceptionStatus]::TrustFailure) {
        return $false
      }
      $transient = $transient -or @('NameResolutionFailure', 'ProxyNameResolutionFailure', 'ConnectFailure',
        'ConnectionClosed', 'KeepAliveFailure', 'PipelineFailure', 'ReceiveFailure', 'SendFailure',
        'SecureChannelFailure', 'Timeout') -contains $e.Status.ToString()
    }
    $transient = $transient -or $e -is [Net.Sockets.SocketException] -or @('System.Net.Http.HttpRequestException',
      'System.Net.Http.HttpIOException', 'System.Threading.Tasks.TaskCanceledException') -contains $e.GetType().FullName
    # the connection broke during the transfer (other I/O errors, such as a full disk, have their own code)
    $transient = $transient -or ($e -is [IO.IOException] -and ('{0:X8}' -f $e.HResult) -eq '80131620')
  }
  return $transient
}

# Try for up to 75 seconds, well under the time limit of this script. The pauses grow and are random (from a
# new GUID, not from the clock), because many devices may run this in the same second.
$watch = [Diagnostics.Stopwatch]::StartNew()
$pause = 2
for ($try = 1; $true; $try++) {
  try {
    $left = [int][Math]::Max(5, [Math]::Min(30, 75 - $watch.Elapsed.TotalSeconds))
    $response = Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $script -TimeoutSec $left -PassThru
    # Windows PowerShell takes a transfer that broke off for a complete one
    $length = [string]$response.Headers['Content-Length']
    if ($length -and (Get-Item $script).Length -ne [long]$length) {
      throw [IO.IOException]"the connection broke off after $( (Get-Item $script).Length ) of $length bytes"
    }
    break
  } catch {
    if ($watch.Elapsed.TotalSeconds + $pause -ge 70 -or -not (Test-TransientError $_.Exception)) {
      Remove-Item $script -Force -ErrorAction SilentlyContinue
      throw "Could not fetch $url (try $try): $( $_.Exception.Message )"
    }
    $wait = $pause * (0.5 + [BitConverter]::ToUInt16([Guid]::NewGuid().ToByteArray(), 0) / 131070)
    Write-Output "Fetching the update script failed ($( $_.Exception.Message )); trying again in $( $wait.ToString('0.0') )s."
    Start-Sleep -Milliseconds ([int]($wait * 1000))
    $pause = [Math]::Min($pause * 2, 16)
  }
}
try {
  & $script -s
} finally {
  Remove-Item $script -Force -ErrorAction SilentlyContinue
}
exit $LASTEXITCODE
