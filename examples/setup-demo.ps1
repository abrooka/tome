<#
.SYNOPSIS
Builds a throwaway TOME repository from the sample files in examples/demo.

.DESCRIPTION
Copies examples/demo into examples/.work/demo, initializes a local-mode
repository, and creates a short history with two extra branches and a few
uncommitted edits. Use it for manual testing, and for the documentation and
VS Code extension screenshots.

.PARAMETER Tome
Path to the tome executable. Defaults to "tome" on PATH.

.PARAMETER WorkDir
Directory that receives the demo work tree and the remote store. Defaults to
examples/.work.

.PARAMETER Force
Recreate the work directory when it already exists.

.EXAMPLE
go build -o tome ./cmd/tome
.\examples\setup-demo.ps1 -Tome .\tome.exe
code .\examples\.work\demo
#>
param(
    [string]$Tome = "tome",
    [string]$WorkDir,
    [switch]$Force
)

$ErrorActionPreference = "Stop"

$examplesDir = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not $WorkDir) {
    $WorkDir = Join-Path $examplesDir ".work"
}
$WorkDir = [System.IO.Path]::GetFullPath($WorkDir)
$demoDir = Join-Path $WorkDir "demo"
$remoteDir = Join-Path $WorkDir "demo-remote"

if (-not (Get-Command $Tome -ErrorAction SilentlyContinue)) {
    throw "tome not found: $Tome. Build it with 'go build -o tome ./cmd/tome' or pass -Tome <path>."
}

if (Test-Path $WorkDir) {
    if (-not $Force) {
        throw "Work directory already exists: $WorkDir. Pass -Force to recreate it."
    }
    Remove-Item -LiteralPath $WorkDir -Recurse -Force
}

New-Item -ItemType Directory -Path $demoDir -Force | Out-Null
Copy-Item -Path (Join-Path $examplesDir "demo\*") -Destination $demoDir -Recurse -Force

function Invoke-Tome([string[]]$TomeArgs) {
    & $Tome @TomeArgs
    if ($LASTEXITCODE -ne 0) {
        throw "tome $($TomeArgs -join ' ') failed with exit code $LASTEXITCODE"
    }
}

function Write-Text([string]$Path, [string]$Text) {
    [System.IO.File]::WriteAllText($Path, $Text, [System.Text.UTF8Encoding]::new($false))
}

Push-Location $demoDir
try {
    Invoke-Tome @("init", "--remote", $remoteDir)
    Invoke-Tome @("commit", "-m", "Import brand assets and design notes")
    $first = (Invoke-Tome @("log", "--json", "-n", "1") | ConvertFrom-Json).hash

    # Second commit on main: adjust the palette and the logo mark.
    Write-Text (Join-Path $demoDir "brand/palette.json") @'
{
  "name": "Northwind",
  "colors": {
    "ink": "#0f1c24",
    "cream": "#f4ead9",
    "accent": "#e4572e"
  }
}
'@
    Write-Text (Join-Path $demoDir "brand/logo.svg") @'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" width="120" height="120">
  <rect width="120" height="120" rx="24" fill="#12212b"/>
  <path d="M32 88V32h10l36 40V32h10v56H78L42 48v40z" fill="#f6eedf"/>
</svg>
'@
    Invoke-Tome @("commit", "-m", "Tune the palette and redraw the logo mark")
    $second = (Invoke-Tome @("log", "--json", "-n", "1") | ConvertFrom-Json).hash

    # Third commit on main: iterate on the hero scene.
    Write-Text (Join-Path $demoDir "scenes/hero.svg") @'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360" width="640" height="360">
  <rect width="640" height="360" fill="#f4ead9"/>
  <circle cx="170" cy="180" r="96" fill="#d1495b"/>
  <path d="M300 260V100h32l128 120V100h32v160h-32L332 140v120z" fill="#12212b"/>
</svg>
'@
    [System.IO.File]::AppendAllText((Join-Path $demoDir "notes/design-log.md"), @'

## 2026-12-02

Hero scene is in. The accent reads warmer on the cream background.
'@, [System.Text.UTF8Encoding]::new($false))
    Invoke-Tome @("commit", "-m", "Iterate on the hero scene")

    # Two extra branches for the graph view.
    Invoke-Tome @("branch", "concept", $second)
    Invoke-Tome @("branch", "archive", $first)

    Invoke-Tome @("switch", "concept")
    Write-Text (Join-Path $demoDir "brand/palette.json") @'
{
  "name": "Northwind",
  "colors": {
    "ink": "#0f1c24",
    "cream": "#f4ead9",
    "accent": "#c8853f"
  }
}
'@
    Write-Text (Join-Path $demoDir "scenes/concept.svg") @'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360" width="640" height="360">
  <rect width="640" height="360" fill="#f6eedf"/>
  <circle cx="170" cy="180" r="110" fill="#c8853f"/>
  <path d="M300 260V100h32l128 120V100h32v160h-32L332 140v120z" fill="#0f1c24"/>
</svg>
'@
    Invoke-Tome @("commit", "-m", "Explore a warmer concept palette")

    Write-Text (Join-Path $demoDir "brand/logo.svg") @'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" width="120" height="120">
  <rect width="120" height="120" rx="36" fill="#12212b"/>
  <path d="M32 88V32h10l36 40V32h10v56H78L42 48v40z" fill="#f6eedf"/>
</svg>
'@
    Invoke-Tome @("commit", "-m", "Try a rounder mark for the concept branch")

    # Back on main, leave a couple of edits uncommitted so the Source Control
    # view has something to show.
    Invoke-Tome @("switch", "main")
    Write-Text (Join-Path $demoDir "brand/palette.json") @'
{
  "name": "Northwind",
  "colors": {
    "ink": "#10202a",
    "cream": "#f4ead9",
    "accent": "#e4572e"
  }
}
'@
    Write-Text (Join-Path $demoDir "notes/review.md") @'
# Review notes

- Check the accent against the cream background at 50% zoom.
- Decide whether the concept branch keeps the rounder mark.
'@

    Write-Host ""
    Write-Host "Demo repository ready:"
    Write-Host "  work tree: $demoDir"
    Write-Host "  remote:    $remoteDir"
    Write-Host ""
    Write-Host "Branches: main (3 commits), concept (2 extra), archive (at the first commit)."
    Write-Host "Uncommitted: brand/palette.json modified, notes/review.md added."
    Write-Host ""
    Write-Host "Open it in VS Code:"
    Write-Host "  code `"$demoDir`""
}
finally {
    Pop-Location
}
