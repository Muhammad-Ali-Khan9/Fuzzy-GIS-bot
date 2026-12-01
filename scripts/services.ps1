param(
    [Parameter(Mandatory = $true)]
    [ValidateSet("api", "web", "airflow", "ollama", "stop")]
    [string]$Action
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$run = Join-Path $root ".run"
New-Item -ItemType Directory -Force -Path $run | Out-Null

function Test-Running([string]$name) {
    $pidFile = Join-Path $run "$name.pid"
    if (-not (Test-Path $pidFile)) {
        return $false
    }
    $procId = Get-Content $pidFile | Select-Object -First 1
    if (-not $procId) {
        return $false
    }
    return $null -ne (Get-Process -Id $procId -ErrorAction SilentlyContinue)
}

function Start-Logged([string]$name, [string]$workdir, [string]$command) {
    if (Test-Running $name) {
        $procId = Get-Content (Join-Path $run "$name.pid") | Select-Object -First 1
        Write-Host "$name already running ($procId)"
        return
    }
    $outLog = Join-Path $run "$name.out.log"
    $errLog = Join-Path $run "$name.err.log"
    $process = Start-Process -FilePath "cmd.exe" `
        -ArgumentList "/c", $command `
        -WorkingDirectory $workdir `
        -RedirectStandardOutput $outLog `
        -RedirectStandardError $errLog `
        -WindowStyle Hidden `
        -PassThru
    Set-Content -Path (Join-Path $run "$name.pid") -Value $process.Id
    Write-Host "$name started ($($process.Id))"
}

function Stop-Logged([string]$name) {
    $pidFile = Join-Path $run "$name.pid"
    if (-not (Test-Path $pidFile)) {
        return
    }
    $procId = Get-Content $pidFile | Select-Object -First 1
    if ($procId) {
        & taskkill.exe /PID $procId /T /F 2>$null | Out-Null
    }
    Remove-Item $pidFile -ErrorAction SilentlyContinue
    Write-Host "$name stopped"
}

switch ($Action) {
    "api" {
        Start-Logged "api" (Join-Path $root "server") "go run ./cmd"
    }
    "web" {
        $web = Join-Path $root "web"
        if (-not (Test-Path (Join-Path $web "node_modules"))) {
            Push-Location $web
            npm install
            Pop-Location
        }
        Start-Logged "web" $web "npm run dev"
    }
    "airflow" {
        $existing = docker ps -aq -f "name=^agri-airflow$"
        if ($existing) {
            docker start agri-airflow | Out-Null
            Write-Host "airflow started"
        } else {
            docker compose up -d airflow
            Write-Host "airflow created"
        }
    }
    "ollama" {
        $existing = docker ps -aq -f "name=^ollama$"
        if ($existing) {
            docker start ollama | Out-Null
            Write-Host "ollama started"
        } else {
            docker compose up -d ollama
            Write-Host "ollama created"
        }
    }
    "stop" {
        Stop-Logged "web"
        Stop-Logged "api"
    }
}
