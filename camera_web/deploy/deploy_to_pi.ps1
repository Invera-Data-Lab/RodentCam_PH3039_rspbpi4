<#
.SYNOPSIS
    Cross-compiles rodentcam-web for Raspberry Pi 4 (linux/arm64) on Windows
    and deploys it over SSH to your Raspberry Pi.

.EXAMPLE
    .\deploy_to_pi.ps1 rodentcam@192.168.137.50
    .\deploy_to_pi.ps1 rodentcam@raspbpi4.local
    .\deploy_to_pi.ps1 rodentcam@192.168.1.21 -SimNumber "+94768728494"
#>
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$Target,

    [Parameter(Mandatory = $false)]
    [string]$SimNumber = "+94768728494"
)

$ErrorActionPreference = "Stop"

foreach ($tool in @("go", "ssh", "scp")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Write-Error "Required tool '$tool' not found in PATH. Install Go (https://go.dev/dl/) and Windows OpenSSH Client first."
        exit 1
    }
}

if ($Target -notmatch "^[^@]+@.+$") {
    Write-Error "Target must be in the format <user>@<pi-ip-or-hostname>, e.g. rodentcam@192.168.137.50"
    exit 1
}

$PiUser = $Target.Split("@")[0]
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$AppDir = Resolve-Path (Join-Path $ScriptDir "..")
$BinDir = Join-Path $AppDir "bin"
$OutBin = Join-Path $BinDir "rodentcam-web"

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

Write-Host "[1/3] Cross-compiling rodentcam-web for Raspberry Pi 4 (linux/arm64)..." -ForegroundColor Cyan
Push-Location $AppDir
try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = "linux"
    $env:GOARCH = "arm64"
    go build -trimpath -ldflags="-s -w" -o $OutBin .
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
}
finally {
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Pop-Location
}

$sizeMB = [math]::Round((Get-Item $OutBin).Length / 1MB, 2)
Write-Host "      Built $OutBin ($sizeMB MB)" -ForegroundColor Green

Write-Host "[2/3] Copying binary & configs to ${Target}:/tmp/rodentcam-deploy..." -ForegroundColor Cyan
ssh $Target "mkdir -p /tmp/rodentcam-deploy"
if ($LASTEXITCODE -ne 0) { throw "SSH connection to $Target failed. Verify the Pi IP and password." }

scp `
    $OutBin `
    (Join-Path $ScriptDir "mediamtx.yml") `
    (Join-Path $ScriptDir "mediamtx.service") `
    (Join-Path $ScriptDir "rodentcam-web.service") `
    (Join-Path $ScriptDir "install_on_pi.sh") `
    "${Target}:/tmp/rodentcam-deploy/"
if ($LASTEXITCODE -ne 0) { throw "scp upload failed" }

Write-Host "[3/3] Running installer on Raspberry Pi 4 (enter Pi password if prompted)..." -ForegroundColor Cyan
# Strip any Windows CRLF endings safely on the Pi before executing
$remoteCmd = "sed -i 's/\r$//' /tmp/rodentcam-deploy/install_on_pi.sh /tmp/rodentcam-deploy/*.service /tmp/rodentcam-deploy/*.yml && " +
    "sed -i 's/-sim-number [^ ]*/-sim-number $SimNumber/' /tmp/rodentcam-deploy/rodentcam-web.service && " +
    "chmod +x /tmp/rodentcam-deploy/install_on_pi.sh && " +
    "sudo /tmp/rodentcam-deploy/install_on_pi.sh '$PiUser'"

ssh -t $Target $remoteCmd
if ($LASTEXITCODE -ne 0) { throw "Remote installer failed" }
