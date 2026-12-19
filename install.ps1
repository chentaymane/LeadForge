$ErrorActionPreference = "Stop"

$App = "leadforge"
$Module = "github.com/chentaymane/LeadForge"
$InstallDir = $env:LEADFORGE_INSTALL_DIR
$ModifyPath = $true

for ($i = 0; $i -lt $args.Count; $i++) {
    switch ($args[$i]) {
        "--dir" {
            if ($i + 1 -ge $args.Count) { throw "--dir requires a folder" }
            $i++
            $InstallDir = $args[$i]
        }
        { $_ -like "--dir=*" } { $InstallDir = $_.Substring(6) }
        "--no-modify-path" { $ModifyPath = $false }
        { $_ -eq "-h" -or $_ -eq "--help" } {
            Write-Host @"
LeadForge installer (Windows PowerShell)

USAGE
  .\install.ps1 [--dir <folder>] [--no-modify-path]

OPTIONS
  --dir <folder>      Install folder (default: %LOCALAPPDATA%\Programs\LeadForge)
  --no-modify-path    Don't add the install folder to your user PATH
  -h, --help          Show this help
"@
            exit 0
        }
        default { throw "unknown option: $($args[$i])" }
    }
}

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "Go 1.26.10+ is required to build LeadForge. Install it from https://go.dev/dl/ and re-run."
}

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$Tmp = Join-Path ([IO.Path]::GetTempPath()) ("leadforge-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $Tmp | Out-Null
$PreviousGoBin = $env:GOBIN

try {
    $Bin = Join-Path $Tmp "leadforge.exe"
    if ((Test-Path (Join-Path $ScriptDir "go.mod")) -and (Test-Path (Join-Path $ScriptDir "main.go"))) {
        Write-Host "Building LeadForge from source..."
        Push-Location $ScriptDir
        try {
            go build -trimpath -ldflags "-s -w" -o $Bin .
            if ($LASTEXITCODE -ne 0) { throw "LeadForge build failed." }
        } finally { Pop-Location }
        $RootBin = Join-Path $ScriptDir "leadforge.exe"
        Copy-Item -Force $Bin $RootBin
        Write-Host "Updated project binary: $RootBin"
    } else {
        Write-Host "Installing LeadForge via go install..."
        $env:GOBIN = $Tmp
        $Version = $env:LEADFORGE_VERSION
        if (-not $Version) { $Version = "master" }
        go install "$Module@$Version"
        if ($LASTEXITCODE -ne 0) { throw "LeadForge install build failed." }
    }
    if (-not (Test-Path $Bin)) { throw "Build failed: no binary was produced." }

    if (-not $InstallDir) {
        $base = $env:LOCALAPPDATA
        if (-not $base) { $base = Join-Path $HOME "AppData\Local" }
        $InstallDir = Join-Path $base "Programs\LeadForge"
    }
    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir "leadforge.exe"
    Copy-Item -Force $Bin $Target
    Write-Host "Installed LeadForge to $Target"

    if ($ModifyPath) {
        $parts = @($env:Path -split ";" | Where-Object { $_ })
        if ($parts -notcontains $InstallDir) {
            $env:Path = ($parts + $InstallDir) -join ";"
        }
        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        if (-not $userPath) { $userPath = "" }
        $userParts = @($userPath -split ";" | Where-Object { $_ })
        $already = $false
        foreach ($p in $userParts) {
            if ($p.TrimEnd('\') -ieq $InstallDir.TrimEnd('\')) { $already = $true }
        }
        if (-not $already) {
            $newPath = (@($userParts) + $InstallDir) -join ";"
            [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
            Write-Host "Added $InstallDir to your user PATH."
        }
        Write-Host "Open a new terminal, then run from any folder: leadforge --version"
    } else {
        Write-Host "Run: $Target --version"
    }
} finally {
    $env:GOBIN = $PreviousGoBin
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
