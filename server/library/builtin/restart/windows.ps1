# Procy restart (Windows): restarts the machine 1 minute after this script reports, so the result gets back.
# A machine that runs the Procy server (rportd service) is not restarted unless $Force is $true.
# Result: C:\ProgramData\Procy\restart\last.json
$Force = $false
$ErrorActionPreference = 'Stop'
$stateDir = Join-Path $env:ProgramData 'Procy\restart'

function Write-Result([string]$State, [string]$Message) {
  New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
  $o = [ordered]@{ status = $State; at = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ'); message = $Message }
  [IO.File]::WriteAllText((Join-Path $stateDir 'last.json'), ($o | ConvertTo-Json -Compress), (New-Object System.Text.UTF8Encoding $False))
  Write-Output "RESULT: $State - $Message"
}

try {
  $server = Get-Service rportd -ErrorAction SilentlyContinue
  if (-not $Force -and $server -and $server.Status -eq 'Running') {
    Write-Result 'failed' "this machine runs the Procy server (rportd); restart it by hand, or set `$Force = `$true"
    exit 1
  }
  & shutdown.exe /r /t 60 /d p:0:0 /c 'Procy: restarting' | Out-Null
  # 1190: a restart is already scheduled, which is just as good.
  if ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 1190) {
    Write-Result 'failed' "scheduling the restart failed (shutdown.exe exit $LASTEXITCODE)"
    exit 1
  }
  Write-Result 'success' "restarting $env:COMPUTERNAME in 1 minute"
  exit 0
} catch {
  Write-Result 'failed' "restart error: $( $_.Exception.Message )"
  exit 1
}
