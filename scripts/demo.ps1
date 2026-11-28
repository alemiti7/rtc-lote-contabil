<#
.SYNOPSIS
  Demonstração completa no PowerShell: gera dados fictícios (CSV), envia à
  Calculadora RTC e mostra os CSVs gerados.

.DESCRIPTION
  1. Localiza (ou compila) o rtc-lote.exe.
  2. Gera clientes.csv e itens.csv fictícios em .\demo\dados.
  3. Verifica se a calculadora responde em -Url. Se não responder, sobe o
     SIMULADOR de demonstração (não oficial) em segundo plano.
  4. Processa o lote e grava os CSVs em .\demo\saida.
  5. Lê os CSVs de saída com Import-Csv e imprime relatórios.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\scripts\demo.ps1

.EXAMPLE
  .\scripts\demo.ps1 -Url http://localhost:8080/api -Competencia 2026-10 -Documentos 20
#>
[CmdletBinding()]
param(
    [string]$Url = 'http://localhost:8080/api',
    [string]$Competencia = '2026-10',
    [int]$Documentos = 12,
    [switch]$ForcarSimulador
)

$ErrorActionPreference = 'Stop'
$raiz = Split-Path -Parent $PSScriptRoot
Set-Location $raiz

# Acentos corretos no console e nos arquivos lidos
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$pt = [System.Globalization.CultureInfo]::GetCultureInfo('pt-BR')

function Titulo($t) { Write-Host ''; Write-Host "== $t" -ForegroundColor Cyan }

# O Windows PowerShell 5.1 transforma a saída de erro de programas nativos em erro
# do script quando $ErrorActionPreference = 'Stop'; por isso a checagem silenciosa
# da calculadora roda com 'Continue'.
function Test-Calculadora([string]$exe, [string]$url) {
    $anterior = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & $exe verificar -url $url *> $null
        return ($LASTEXITCODE -eq 0)
    }
    finally { $ErrorActionPreference = $anterior }
}

# ---------------------------------------------------------------- 1. executável
# $IsWindows não existe no Windows PowerShell 5.1 (que só roda no Windows).
$ehWindows = ($PSVersionTable.PSVersion.Major -lt 6) -or $IsWindows
$nomeExe = if ($ehWindows) { 'rtc-lote.exe' } else { 'rtc-lote' }
$exe = Join-Path (Join-Path $raiz 'bin') $nomeExe
if (-not (Test-Path $exe)) {
    if (Get-Command go -ErrorAction SilentlyContinue) {
        Titulo "Compilando $nomeExe (Go encontrado)"
        New-Item -ItemType Directory -Force -Path (Join-Path $raiz 'bin') | Out-Null
        & go build -o $exe ./cmd/rtc-lote
        if ($LASTEXITCODE -ne 0) { throw 'Falha ao compilar.' }
    } else {
        throw "Não encontrei bin/rtc-lote.exe e o Go não está instalado. Baixe o .exe em GitHub > Releases (ou Actions > Artifacts) e coloque em bin\, ou instale o Go: https://go.dev/dl/"
    }
}

# ---------------------------------------------------------------- 2. dados fictícios
$dados = Join-Path (Join-Path $raiz 'demo') 'dados'
$saida = Join-Path (Join-Path $raiz 'demo') 'saida'
Titulo 'Gerando dados fictícios'
& $exe gerar-dados -saida $dados -documentos $Documentos -competencia $Competencia
if ($LASTEXITCODE -ne 0) { throw 'Falha ao gerar dados.' }

Write-Host ''
Write-Host 'Primeiras linhas de itens.csv:' -ForegroundColor DarkGray
Import-Csv -Path (Join-Path $dados 'itens.csv') -Delimiter ';' -Encoding UTF8 |
    Select-Object -First 5 cnpj_cliente, documento, data_fato_gerador, ncm, nbs, cst, cclasstrib, valor_base |
    Format-Table -AutoSize

# ---------------------------------------------------------------- 3. calculadora
$simulador = $null
try {
    Titulo "Verificando a calculadora em $Url"
    $ok = $false
    if (-not $ForcarSimulador) {
        $ok = Test-Calculadora $exe $Url
    }
    if (-not $ok) {
        $porta = ([Uri]$Url).Port
        Write-Host "Calculadora oficial não encontrada. Subindo o SIMULADOR de demonstração na porta $porta (valores sem validade fiscal)." -ForegroundColor Yellow
        $procParams = @{ FilePath = $exe; ArgumentList = @('mock', '-porta', $porta); PassThru = $true }
        if ($ehWindows) { $procParams.WindowStyle = 'Hidden' }
        $simulador = Start-Process @procParams
        $pronto = $false
        for ($i = 0; $i -lt 20 -and -not $pronto; $i++) {
            Start-Sleep -Milliseconds 300
            $pronto = Test-Calculadora $exe $Url
        }
        if (-not $pronto) { throw "O simulador não respondeu em $Url (a porta $porta está em uso?)." }
    }

    # ------------------------------------------------------------ 4. processar
    Titulo 'Processando o lote'
    & $exe processar -clientes (Join-Path $dados 'clientes.csv') -itens (Join-Path $dados 'itens.csv') -saida $saida -url $Url
    if ($LASTEXITCODE -ne 0) { throw 'Falha no processamento.' }
}
finally {
    if ($simulador -and -not $simulador.HasExited) { Stop-Process -Id $simulador.Id -Force }
}

# ---------------------------------------------------------------- 5. ler as saídas
function Para-Decimal($s) { [decimal]::Parse($s, $pt) }   # "1.234,56" -> decimal

Titulo 'Resumo por cliente (resumo_por_cliente.csv)'
$resumo = Import-Csv -Path (Join-Path $saida 'resumo_por_cliente.csv') -Delimiter ';' -Encoding UTF8
$resumo | Format-Table razao_social, competencia, documentos, itens_calculados, itens_com_inconsistencia, base_calculo, v_cbs, v_ibs, carga_total, aliquota_efetiva_pct -AutoSize

$totalCarga = ($resumo | ForEach-Object { Para-Decimal $_.carga_total } | Measure-Object -Sum).Sum
Write-Host ("Carga total (CBS + IBS) do lote: R$ {0}" -f $totalCarga.ToString('N2', $pt))

Titulo 'Por tratamento tributário (resumo_por_classificacao.csv)'
Import-Csv -Path (Join-Path $saida 'resumo_por_classificacao.csv') -Delimiter ';' -Encoding UTF8 |
    Format-Table -AutoSize

Titulo 'Inconsistências para o analista corrigir (inconsistencias.csv)'
Import-Csv -Path (Join-Path $saida 'inconsistencias.csv') -Delimiter ';' -Encoding UTF8 |
    Select-Object razao_social, documento, item, ncm, cclasstrib, codigo, titulo |
    Format-Table -AutoSize

Titulo 'Linhas rejeitadas na entrada (rejeitados.csv)'
Import-Csv -Path (Join-Path $saida 'rejeitados.csv') -Delimiter ';' -Encoding UTF8 |
    Format-Table linha, motivo -AutoSize -Wrap

Titulo 'Arquivos gerados'
Get-ChildItem $saida | Select-Object Name, @{n = 'KB'; e = { [math]::Round($_.Length / 1KB, 1) } } | Format-Table -AutoSize
Write-Host ("Abra no Excel: " + (Join-Path $saida 'itens_calculados.csv')) -ForegroundColor Green
