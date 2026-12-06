<#
.SYNOPSIS
Opens the TOME demo work tree in an isolated VS Code instance for screenshots.

.DESCRIPTION
Builds the tome CLI, packages the Tome Graph extension, and starts VS Code with
a private user data dir and extensions dir. The instance uses the English UI and
loads only the Tome Graph extension; the built-in Git and GitHub extensions are
disabled so the Source Control view shows Tome on its own.

Generated state lives in examples/.screenshots, which Git ignores.

.PARAMETER CodeExe
Path to Code.exe. By default it is derived from the code CLI or a common
install location.

.PARAMETER RefreshDemo
Rebuild examples/.work/demo even when it already exists.

.EXAMPLE
.\examples\screenshots\launch.ps1
.\examples\screenshots\launch.ps1 -RefreshDemo
#>
param(
    [string]$CodeExe,
    [switch]$RefreshDemo
)

$ErrorActionPreference = "Stop"

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$examplesDir = Split-Path -Parent $scriptDir
$repoRoot = Split-Path -Parent $examplesDir

$stateDir = Join-Path $examplesDir ".screenshots"
$binDir = Join-Path $stateDir "bin"
$dataDir = Join-Path $stateDir "profile\data"
$extDir = Join-Path $stateDir "profile\extensions"
$cacheDir = Join-Path $stateDir "cache"

$demoDir = Join-Path $examplesDir ".work\demo"
$extSource = Join-Path $repoRoot "integrations\vscode"
$workspaceFile = Join-Path $scriptDir "tome-shots.code-workspace"
$tomeExe = Join-Path $binDir "tome.exe"
$vsix = Join-Path $cacheDir "tome-graph.vsix"

function Resolve-CodeExe([string]$Explicit) {
    if ($Explicit) {
        if (-not (Test-Path $Explicit)) {
            throw "Code.exe not found: $Explicit"
        }
        return (Resolve-Path $Explicit).Path
    }
    $command = Get-Command code -ErrorAction SilentlyContinue
    if ($command) {
        if ($command.Source -like "*.exe") {
            return $command.Source
        }
        if ($command.Source -like "*.cmd") {
            $candidate = Join-Path (Split-Path (Split-Path $command.Source)) "Code.exe"
            if (Test-Path $candidate) {
                return $candidate
            }
        }
    }
    foreach ($candidate in @(
        (Join-Path $env:LOCALAPPDATA "Programs\Microsoft VS Code\Code.exe"),
        (Join-Path $env:ProgramFiles "Microsoft VS Code\Code.exe")
    )) {
        if (Test-Path $candidate) {
            return $candidate
        }
    }
    throw "Code.exe not found. Pass -CodeExe <path>."
}

$codeExe = Resolve-CodeExe $CodeExe

# Recreate the profile on every run so the window always starts from the same
# state: English UI, no previous tabs, no auxiliary bar and only this extension.
$profileDir = Join-Path $stateDir "profile"
if (Test-Path $profileDir) {
    try {
        Remove-Item -LiteralPath $profileDir -Recurse -Force
    } catch {
        throw "Cannot reset $profileDir. Close the screenshot VS Code window and retry."
    }
}
New-Item -ItemType Directory -Path $binDir, $dataDir, $extDir, $cacheDir -Force | Out-Null

Write-Host "Building tome CLI..."
Push-Location $repoRoot
try {
    & go build -o $tomeExe ./cmd/tome
    if ($LASTEXITCODE -ne 0) {
        throw "go build failed"
    }
} finally {
    Pop-Location
}

if ($RefreshDemo -or -not (Test-Path (Join-Path $demoDir ".tome\config.toml"))) {
    Write-Host "Creating the demo repository..."
    $previousUsername = $env:USERNAME
    $env:USERNAME = "Alex Chen"
    try {
        & (Join-Path $examplesDir "setup-demo.ps1") -Tome $tomeExe -Force
    } finally {
        if ($null -eq $previousUsername) {
            Remove-Item Env:\USERNAME -ErrorAction SilentlyContinue
        } else {
            $env:USERNAME = $previousUsername
        }
    }
}

# The extension reads "tome" from PATH. The launched VS Code process and its
# extension host inherit this PATH.
$env:PATH = "$binDir;$env:PATH"

Write-Host "Packaging the Tome Graph extension..."
Push-Location $extSource
try {
    if (-not (Test-Path (Join-Path $extSource "node_modules"))) {
        & npm install
        if ($LASTEXITCODE -ne 0) {
            throw "npm install failed"
        }
    }
    & npm run compile
    if ($LASTEXITCODE -ne 0) {
        throw "npm run compile failed"
    }
    & npx --yes @vscode/vsce package --out $vsix
    if ($LASTEXITCODE -ne 0) {
        throw "vsce package failed"
    }
} finally {
    Pop-Location
}

Write-Host "Unpacking the extension into the isolated profile..."
Add-Type -AssemblyName System.IO.Compression.FileSystem

$package = Get-Content (Join-Path $extSource "package.json") -Raw | ConvertFrom-Json
$extensionDir = Join-Path $extDir "$($package.publisher).$($package.name)-$($package.version)"

New-Item -ItemType Directory -Path $extensionDir -Force | Out-Null

$unpackDir = Join-Path $cacheDir "unpacked"
if (Test-Path $unpackDir) {
    Remove-Item -LiteralPath $unpackDir -Recurse -Force
}
[System.IO.Compression.ZipFile]::ExtractToDirectory($vsix, $unpackDir)
Copy-Item -Path (Join-Path $unpackDir "extension\*") -Destination $extensionDir -Recurse -Force

$arguments = @(
    "--user-data-dir `"$dataDir`"",
    "--extensions-dir `"$extDir`"",
    "--locale=en",
    "--disable-workspace-trust",
    "--disable-extension vscode.git",
    "--disable-extension vscode.github",
    "--disable-extension vscode.github-authentication",
    "--disable-extension GitHub.copilot-chat",
    "--disable-extension TypeScriptTeam.jsts-chat-features",
    "--new-window",
    "`"$workspaceFile`""
) -join " "

Start-Process -FilePath $codeExe -ArgumentList $arguments | Out-Null

Write-Host ""
Write-Host "Screenshot instance launched."
Write-Host "  workspace: $workspaceFile"
Write-Host "  profile:   $(Join-Path $stateDir 'profile')"
Write-Host ""
Write-Host "Open the graph from the Tome status bar item, or run"
Write-Host "  Tome: Show Repository Graph"
Write-Host "in the Command Palette."
