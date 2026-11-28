<#
.SYNOPSIS
  Abre os CSVs de saída em janelas de tabela (Out-GridView), sem precisar de Excel.

.DESCRIPTION
  Cada CSV vira uma janela com filtro e ordenação por coluna. Requer o Windows
  PowerShell 5.1 (o "powershell" que já vem no Windows). No PowerShell 7 instale
  antes: Install-Module Microsoft.PowerShell.GraphicalTools

.EXAMPLE
  .\scripts\abrir-saidas.ps1
  .\scripts\abrir-saidas.ps1 -Pasta .\demo\saida -Arquivos itens_calculados, inconsistencias
#>
[CmdletBinding()]
param(
    [string]$Pasta = (Join-Path (Join-Path (Split-Path -Parent $PSScriptRoot) 'demo') 'saida'),
    [string[]]$Arquivos = @('itens_calculados', 'inconsistencias', 'resumo_por_cliente', 'resumo_por_classificacao', 'rejeitados')
)

$ErrorActionPreference = 'Stop'
if (-not (Get-Command Out-GridView -ErrorAction SilentlyContinue)) {
    throw 'Out-GridView não encontrado. Use o Windows PowerShell 5.1 ("powershell") ou instale Microsoft.PowerShell.GraphicalTools.'
}
if (-not (Test-Path $Pasta)) {
    throw "Pasta não encontrada: $Pasta. Rode antes .\scripts\demo.ps1 ou rtc-lote processar."
}

foreach ($nome in $Arquivos) {
    $csv = Join-Path $Pasta ($nome + '.csv')
    if (-not (Test-Path $csv)) { Write-Warning "Não achei $csv"; continue }
    $linhas = Import-Csv -Path $csv -Delimiter ';' -Encoding UTF8
    if (@($linhas).Count -eq 0) { Write-Host "$nome.csv está vazio." -ForegroundColor DarkGray; continue }
    $linhas | Out-GridView -Title $nome
}
Write-Host 'Janelas abertas. Use o campo "Filtrar" e clique nos cabeçalhos para ordenar.' -ForegroundColor Green
