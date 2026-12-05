param(
    [Parameter(Mandatory = $true)]
    [ValidateSet("api", "web", "airflow", "ollama", "models", "stop")]
    [string]$Action
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$run = Join-Path $root ".run"
New-Item -ItemType Directory -Force -Path $run | Out-Null

function Get-DotEnvValue([string]$name, [string]$fallback) {
    $envFile = Join-Path $root ".env"
    if (-not (Test-Path $envFile)) {
        return $fallback
    }
    foreach ($line in Get-Content $envFile) {
        $trim = $line.Trim()
        if (-not $trim -or $trim.StartsWith("#")) {
            continue
        }
        $parts = $trim.Split("=", 2)
        if ($parts.Count -eq 2 -and $parts[0].Trim() -eq $name) {
            $value = $parts[1].Trim().Trim('"').Trim("'")
            if ($value) {
                return $value
            }
        }
    }
    return $fallback
}

function Get-ConfiguredModels {
    $defaultChat = Get-DotEnvValue "OLLAMA_LLM_MODEL" "llama3.2:3b"
    $chatList = Get-DotEnvValue "OLLAMA_LLM_MODELS" "llama3.2:3b,qwen3:4b,phi4-mini,gemma4:e4b"
    $embed = Get-DotEnvValue "OLLAMA_EMBED_MODEL" "nomic-embed-text"
    $models = @()
    foreach ($part in ($chatList -split ",")) {
        $name = $part.Trim()
        if ($name -and ($models -notcontains $name)) {
            $models += $name
        }
    }
    if ($defaultChat -and ($models -notcontains $defaultChat)) {
        $models = @($defaultChat) + $models
    }
    if ($embed -and ($models -notcontains $embed)) {
        $models += $embed
    }
    return $models
}

function Wait-OllamaReady([int]$timeoutSec = 60) {
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    while ((Get-Date) -lt $deadline) {
        try {
            $response = Invoke-WebRequest -Uri "http://127.0.0.1:11434/api/tags" -UseBasicParsing -TimeoutSec 3
            if ($response.StatusCode -ge 200 -and $response.StatusCode -lt 300) {
                return
            }
        } catch {
            Start-Sleep -Seconds 1
        }
    }
    throw "Ollama did not become ready on http://127.0.0.1:11434 within ${timeoutSec}s"
}

function Ensure-OllamaModels {
    Wait-OllamaReady
    $models = Get-ConfiguredModels
    Write-Host "Pulling Ollama models: $($models -join ', ')"
    foreach ($model in $models) {
        Write-Host "  ollama pull $model"
        & docker exec ollama ollama pull $model
        if ($LASTEXITCODE -ne 0) {
            throw "Failed to pull model $model (exit $LASTEXITCODE)"
        }
    }
    Write-Host "Ollama models ready"
}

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
        $alive = Get-Process -Id $procId -ErrorAction SilentlyContinue
        if ($alive) {
            & taskkill.exe /PID $procId /T /F 2>$null | Out-Null
        }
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
        Ensure-OllamaModels
    }
    "models" {
        $running = docker ps -q -f "name=^ollama$"
        if (-not $running) {
            $existing = docker ps -aq -f "name=^ollama$"
            if ($existing) {
                docker start ollama | Out-Null
            } else {
                docker compose up -d ollama
            }
            Write-Host "ollama started for model pull"
        }
        Ensure-OllamaModels
    }
    "stop" {
        Stop-Logged "web"
        Stop-Logged "api"
    }
}
