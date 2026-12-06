param([int]$Port = 8081)

$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
$env:GOCACHE = 'D:\GoCache\build'
$env:GOMODCACHE = 'D:\GoCache\mod'
$env:GOTMPDIR = 'D:\GoCache\tmp'
New-Item -ItemType Directory -Force $env:GOTMPDIR | Out-Null
$env:PORT = [string]$Port
$env:STORAGE = 'mysql'
$env:DIAGNOSIS_PROVIDER = 'deepseek'
$env:MYSQL_USER = 'root'
$env:MYSQL_ADDR = '127.0.0.1:3306'
$env:MYSQL_DATABASE = 'aiops_copilot'

try {
    if (-not (Test-Path Env:MYSQL_PASSWORD)) {
        $password = Read-Host 'MySQL root password' -AsSecureString
        try {
            $env:MYSQL_PASSWORD = [System.Net.NetworkCredential]::new('root', $password).Password
        } finally {
            $password.Dispose()
        }
    }
    if ([string]::IsNullOrWhiteSpace($env:DEEPSEEK_API_KEY)) {
        $key = Read-Host 'DeepSeek API Key' -AsSecureString
        try {
            $env:DEEPSEEK_API_KEY = [System.Net.NetworkCredential]::new('', $key).Password
        } finally {
            $key.Dispose()
        }
    }
    go run ./cmd/server
} finally {
    Remove-Item Env:MYSQL_PASSWORD -ErrorAction SilentlyContinue
    Remove-Item Env:DEEPSEEK_API_KEY -ErrorAction SilentlyContinue
}
