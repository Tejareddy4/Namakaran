# Optional: adds a small AI model to Beeruva, so unusual documents get better names.
# This is the only step that uses the internet. It downloads about 550 MB once.
# Run:  powershell -ExecutionPolicy Bypass -File setup-ai.ps1
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'   # makes downloads much faster on older PowerShell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$dir    = Join-Path $env:LOCALAPPDATA 'Beeruva\ai'
$tag    = 'b12939'
$engine = "https://github.com/ggml-org/llama.cpp/releases/download/$tag/llama-$tag-bin-win-cpu-x64.zip"
$engSha = '68A6B1FA1C3ED2EE6E0944FB2B377B6F751C6F6942D45D12BA186773332978BE'
$name   = 'Qwen3.5-0.8B-Q4_K_M.gguf'
$model  = "https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF/resolve/6ab461498e2023f6e3c1baea90a8f0fe38ab64d0/$name"
$sha    = 'BD258782E35F7F458F8ACED1ADC053E6E92E89BC735BA3BE89D38A06121DC517'

if ((Test-Path (Join-Path $env:LOCALAPPDATA 'Sardu')) -and -not (Test-Path (Join-Path $env:LOCALAPPDATA 'Beeruva'))) {
    throw 'Open Beeruva once first, so it can carry over your Sardu settings. Then run this again.'
}
New-Item -ItemType Directory -Force -Path $dir | Out-Null

if (-not (Test-Path (Join-Path $dir 'llama-server.exe'))) {
    Write-Host 'Downloading the AI engine...'
    $zip = Join-Path $env:TEMP 'beeruva-engine.zip'
    $tmp = Join-Path $env:TEMP 'beeruva-engine'
    Invoke-WebRequest -UseBasicParsing -Uri $engine -OutFile $zip
    if ((Get-FileHash -Algorithm SHA256 $zip).Hash -ne $engSha) {
        Remove-Item -Force $zip
        throw 'The AI engine did not download correctly. Please run this again.'
    }
    if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
    Expand-Archive -Path $zip -DestinationPath $tmp
    $exe = Get-ChildItem -Recurse -Path $tmp -Filter 'llama-server.exe' | Select-Object -First 1
    if (-not $exe) { throw 'The download did not contain llama-server.exe.' }
    Copy-Item -Path (Join-Path $exe.DirectoryName '*') -Destination $dir -Recurse -Force
    Remove-Item -Force $zip; Remove-Item -Recurse -Force $tmp
}

$file = Join-Path $dir $name
if (-not (Test-Path $file)) {
    Write-Host 'Downloading the AI model (533 MB). This can take a while...'
    $part = "$file.part"
    Invoke-WebRequest -UseBasicParsing -Uri $model -OutFile $part
    if ((Get-FileHash -Algorithm SHA256 $part).Hash -ne $sha) {
        Remove-Item -Force $part
        throw 'The model file did not download correctly. Please run this again.'
    }
    Move-Item $part $file
}
Write-Host ''
Write-Host 'Done. Open Beeruva, go to Settings, then Local AI, and pick the model.'
