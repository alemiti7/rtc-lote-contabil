<#
.SYNOPSIS
  Compila bin\rtc-lote.exe (requer Go 1.22 ou superior).
#>
param([string]$Versao = 'dev')

$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)
New-Item -ItemType Directory -Force -Path bin | Out-Null

# Aspas em -ldflags: o PowerShell separa argumentos com espaço e ponto.
& go test ./...
if ($LASTEXITCODE -ne 0) { throw 'Testes falharam.' }
& go build -ldflags "-s -w -X main.versao=$Versao" -o bin/rtc-lote.exe ./cmd/rtc-lote
if ($LASTEXITCODE -ne 0) { throw 'Falha ao compilar.' }
& ./bin/rtc-lote.exe versao
