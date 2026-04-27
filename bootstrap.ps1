# =====================================================================
# bootstrap.ps1
# All-in-one initializer untuk repo wa-team-chat:
#   1. Validasi prasyarat (git, gh, go)
#   2. go mod tidy (download dependency + generate go.sum)
#   3. git init + commit pertama (README + .gitignore saja)
#   4. gh repo create (private) + push
#   5. Stage semua file Task 1, commit, push
#   6. (Opsional) Hapus folder lama di parent ../backend, ../README.md, ../.gitignore
#
# Usage (PowerShell):
#   cd C:\Users\ZS\Documents\GitHub\whatsapp-web\wa-team-chat
#   powershell -ExecutionPolicy Bypass -File .\bootstrap.ps1
# =====================================================================

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Pastikan working dir = lokasi script
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $scriptDir

function Write-Step($msg) {
    Write-Host "`n>>> $msg" -ForegroundColor Cyan
}

function Assert-Cmd($cmd, $hint) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        Write-Host "[FATAL] '$cmd' tidak ditemukan di PATH." -ForegroundColor Red
        Write-Host "        $hint" -ForegroundColor Yellow
        exit 1
    }
}

# ---------------------------------------------------------------------
# 1. Prasyarat
# ---------------------------------------------------------------------
Write-Step "1/6  Cek prasyarat (git, gh, go)"
Assert-Cmd 'git' 'Install Git: https://git-scm.com/download/win'
Assert-Cmd 'gh'  'Install GitHub CLI: winget install --id GitHub.cli'
Assert-Cmd 'go'  'Install Go 1.22+: https://go.dev/dl/'

# Cek gh login
$ghStatus = & gh auth status 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "[FATAL] gh CLI belum login. Jalankan: gh auth login" -ForegroundColor Red
    exit 1
}
Write-Host "[ok]  git, gh, go siap." -ForegroundColor Green

# ---------------------------------------------------------------------
# 2. go mod tidy
# ---------------------------------------------------------------------
Write-Step "2/6  go mod tidy (download dependency, generate go.sum)"
Push-Location "$scriptDir\backend"
try {
    & go mod tidy
    if ($LASTEXITCODE -ne 0) { throw "go mod tidy gagal." }
    Write-Host "[ok]  go.sum ter-generate." -ForegroundColor Green
} finally {
    Pop-Location
}

# ---------------------------------------------------------------------
# 3. Init git + commit pertama (README + .gitignore saja)
# ---------------------------------------------------------------------
Write-Step "3/6  Init git repo + commit awal"

if (Test-Path "$scriptDir\.git") {
    Write-Host "[skip] .git sudah ada — lewati git init." -ForegroundColor Yellow
} else {
    & git init -b main | Out-Null
    Write-Host "[ok]  git init -b main" -ForegroundColor Green
}

# Set identity local default kalau belum ada (biar commit gak gagal)
$userName = (& git config user.name) 2>$null
if (-not $userName) {
    $globalName = (& git config --global user.name) 2>$null
    if (-not $globalName) {
        Write-Host "[FATAL] git user.name belum di-set. Jalankan:" -ForegroundColor Red
        Write-Host "        git config --global user.name `"Nama Anda`"" -ForegroundColor Yellow
        Write-Host "        git config --global user.email `"email@example.com`"" -ForegroundColor Yellow
        exit 1
    }
}

# Cek apakah commit awal sudah ada
$hasCommits = $false
& git rev-parse --verify HEAD 2>$null | Out-Null
if ($LASTEXITCODE -eq 0) { $hasCommits = $true }

if (-not $hasCommits) {
    & git add README.md .gitignore | Out-Null
    & git commit -m "chore: init repo" | Out-Null
    Write-Host "[ok]  commit awal: 'chore: init repo'" -ForegroundColor Green
} else {
    Write-Host "[skip] commit awal sudah ada." -ForegroundColor Yellow
}

# ---------------------------------------------------------------------
# 4. gh repo create + push (kalau remote 'origin' belum ada)
# ---------------------------------------------------------------------
Write-Step "4/6  gh repo create wa-team-chat (private) + push"

$hasOrigin = $false
& git remote get-url origin 2>$null | Out-Null
if ($LASTEXITCODE -eq 0) { $hasOrigin = $true }

if (-not $hasOrigin) {
    & gh repo create wa-team-chat --private --source="$scriptDir" --remote=origin --push
    if ($LASTEXITCODE -ne 0) { throw "gh repo create gagal." }
    Write-Host "[ok]  repo private wa-team-chat dibuat & di-push." -ForegroundColor Green
} else {
    $originUrl = (& git remote get-url origin)
    Write-Host "[skip] remote origin sudah ada: $originUrl" -ForegroundColor Yellow
}

# ---------------------------------------------------------------------
# 5. Commit Task 1 + push
# ---------------------------------------------------------------------
Write-Step "5/6  Stage semua file Task 1, commit, push"

& git add . | Out-Null

# Cek apakah ada perubahan tertahan di staging
$staged = (& git diff --cached --name-only)
if (-not $staged) {
    Write-Host "[skip] tidak ada file baru untuk di-commit (mungkin sudah ter-commit sebelumnya)." -ForegroundColor Yellow
} else {
    & git commit -m "feat(task-1): backend init, db schema, jwt login" | Out-Null
    Write-Host "[ok]  commit: 'feat(task-1): backend init, db schema, jwt login'" -ForegroundColor Green
    & git push origin main
    if ($LASTEXITCODE -ne 0) { throw "git push gagal." }
    Write-Host "[ok]  push ke origin/main." -ForegroundColor Green
}

# ---------------------------------------------------------------------
# 6. Opsional: cleanup folder lama di parent
# ---------------------------------------------------------------------
Write-Step "6/6  Cleanup folder lama di parent (whatsapp-web/backend, README, gitignore)"

$parent = Split-Path -Parent $scriptDir
$oldBackend  = Join-Path $parent 'backend'
$oldReadme   = Join-Path $parent 'README.md'
$oldGitignore= Join-Path $parent '.gitignore'

$candidates = @($oldBackend, $oldReadme, $oldGitignore) | Where-Object { Test-Path $_ }

if ($candidates.Count -eq 0) {
    Write-Host "[skip] tidak ada file lama di parent." -ForegroundColor Yellow
} else {
    Write-Host "Akan dihapus:" -ForegroundColor Yellow
    $candidates | ForEach-Object { Write-Host "   - $_" }
    $confirm = Read-Host "Lanjutkan hapus? (y/N)"
    if ($confirm -eq 'y' -or $confirm -eq 'Y') {
        foreach ($p in $candidates) {
            if ((Get-Item $p) -is [System.IO.DirectoryInfo]) {
                Remove-Item -LiteralPath $p -Recurse -Force
            } else {
                Remove-Item -LiteralPath $p -Force
            }
            Write-Host "[ok]  hapus $p" -ForegroundColor Green
        }
    } else {
        Write-Host "[skip] cleanup dibatalkan oleh user." -ForegroundColor Yellow
    }
}

Write-Host "`n=====================================================" -ForegroundColor Green
Write-Host " SELESAI. Repo wa-team-chat siap di GitHub (private)." -ForegroundColor Green
Write-Host " Cek: gh repo view --web" -ForegroundColor Green
Write-Host "=====================================================" -ForegroundColor Green
