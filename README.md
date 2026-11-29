# rtc-lote-contabil

Processamento **em lote** de notas fiscais para escritórios de contabilidade usando a
[Calculadora de Tributos da Reforma Tributária do Consumo](https://github.com/ReceitaFederal/calculadora-rtc-regime-regular)
(CBS, IBS e Imposto Seletivo, regime geral) publicada pela Receita Federal.

Você entrega dois CSVs (clientes e itens de notas); o programa agrupa os itens por documento,
chama a calculadora, e devolve CSVs prontos para o Excel: itens calculados, **inconsistências com
orientação de correção**, resumo por cliente e por tratamento tributário, e um registro da execução.

> **Demonstração parcial.** Mostra como a calculadora oficial pode ser integrada a uma rotina de
> fechamento. Não substitui a análise do contador: a escolha do `cClassTrib` de cada item continua
> sendo decisão do contribuinte, e o resultado depende da versão da calculadora em uso.

## Aviso sobre o simulador

O projeto inclui um **simulador local** (`rtc-lote mock`) para você rodar a demonstração sem instalar
Java. Ele **não é a calculadora oficial**: cobre poucos `cClassTrib`, usa as alíquotas de referência de
2026 (CBS 0,9% e IBS 0,1%) e não tem validade fiscal. Sempre que o simulador está em uso, o programa avisa no
console e grava isso em `execucao.json`. Para valores reais, aponte `-url` para a calculadora oficial
([como subir](docs/calculadora-oficial.md)).

## O que o projeto faz e o que demonstra

**Faz:** recebe os itens das notas dos clientes em CSV, valida, agrupa por nota, envia à calculadora da
Receita e devolve CSVs com o CBS/IBS de cada item, a lista de pendências para o analista corrigir e totais por
cliente e por tratamento tributário.

**Demonstra:**
- a integração de um processo de fechamento com a calculadora oficial (API REST), com tratamento de erro **por item**;
- validação de cadastro antes do envio (CNPJ numérico e alfanumérico, NCM/NBS, datas, valores) com rastreio da linha rejeitada;
- como transformar a resposta técnica em informação útil ao contador: pendências com orientação, carga por cliente, conferência de totais;
- um fluxo inteiro em arquivos CSV, executável e consumível no PowerShell do Windows.

**Não faz:** não calcula tributo por conta própria, não decide a classificação fiscal dos produtos e ainda não cobre
Imposto Seletivo, créditos nem XML (veja [Aperfeiçoamentos sugeridos](#aperfeiçoamentos-sugeridos)).

### Diagrama

```mermaid
flowchart LR
    subgraph ENTRADA["Entrada (CSV)"]
        C[clientes.csv]
        I[itens.csv]
        A["aliquotas.csv<br/>(opcional, 2027+)"]
    end

    subgraph NUCLEO["rtc-lote (Go)"]
        V["Leitura e validação<br/>CNPJ, NCM/NBS, datas, valores"]
        G["Agrupa itens<br/>por nota fiscal"]
        P["Chamadas em paralelo<br/>retry em rede/5xx"]
        K["Consolida por item<br/>e confere totais"]
    end

    subgraph CALC["Calculadora RTC"]
        OF["Oficial da Receita<br/>localhost:8080/api"]
        MK["Simulador local<br/>(só demonstração)"]
    end

    subgraph SAIDA["Saída (CSV + JSON)"]
        S1[itens_calculados.csv]
        S2["inconsistencias.csv<br/>+ sugestão de correção"]
        S3[resumo_por_cliente.csv]
        S4[resumo_por_classificacao.csv]
        S5["rejeitados.csv<br/>+ motivo e linha"]
        S6[execucao.json]
    end

    C --> V
    I --> V
    A --> P
    V -->|linhas inválidas| S5
    V --> G --> P
    P -->|POST /observabilidade/regime-geral| OF
    P -.->|alternativa| MK
    OF --> K
    MK --> K
    K --> S1
    K --> S2
    K --> S3
    K --> S4
    K --> S6

    S1 --> PS["PowerShell<br/>Import-Csv · Out-GridView"]
    S2 --> PS
    S3 --> PS
```

## Demonstração rápida (Windows PowerShell)

Pré-requisito: o `rtc-lote.exe` em `bin\` (baixe em *Releases*/artefatos do CI) **ou** o [Go](https://go.dev/dl/) 1.22+ instalado, que o script usa para compilar.

```powershell
git clone https://github.com/alemiti7/rtc-lote-contabil.git
cd rtc-lote-contabil
powershell -ExecutionPolicy Bypass -File .\scripts\demo.ps1
```

O script: gera dados fictícios em `demo\dados` → confere se a calculadora responde em
`http://localhost:8080/api` (se não, sobe o simulador em segundo plano) → processa o lote em
`demo\saida` → lê os CSVs com `Import-Csv` e imprime os relatórios. Veja uma execução pronta em
[`exemplo/`](exemplo/).

Resultado resumido da execução de exemplo (simulador, competência 2026-10):

| | |
|---|---|
| Clientes / documentos enviados | 7 / 72 |
| Itens calculados / com inconsistência | 196 / 9 |
| Linhas rejeitadas na entrada | 5 |
| CBS / IBS | R$ 5.531,28 / R$ 614,65 |

### O que o teste no PowerShell faz

O `demo.ps1` é o teste ponta a ponta e leva poucos segundos:

| Etapa | O que acontece | O que você deve ver |
|---|---|---|
| 1. Executável | Usa `bin\rtc-lote.exe`; se não existir e houver Go, compila | nada, ou "Compilando…" |
| 2. Dados | Gera 7 clientes, 73 notas e 206 itens fictícios em `demo\dados` | `7 clientes, 73 documentos, 206 itens (9 com erro fiscal proposital, 4 linhas de cadastro inválidas)` |
| 3. Calculadora | Testa `http://localhost:8080/api`; se não responder, sobe o **simulador** em segundo plano | aviso amarelo de simulador |
| 4. Processamento | Valida, agrupa por nota, envia em paralelo e grava os CSVs em `demo\saida` | **196 itens calculados, 9 inconsistentes, 5 linhas rejeitadas**; CBS R$ 5.531,28 e IBS R$ 614,65 |
| 5. Relatórios | Lê os CSVs de saída com `Import-Csv` e imprime tabelas | resumo por cliente, por tratamento, inconsistências e rejeições |
| 6. Limpeza | Encerra o simulador | nenhum processo sobra |

Os números acima são os da semente padrão (`-semente 42`, competência `2026-10`). Os 9 itens inconsistentes e as 5 linhas
rejeitadas são **plantados de propósito** para mostrar a triagem funcionando; se aparecerem, o teste passou.

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\demo.ps1
```

### Abrindo as planilhas no próprio PowerShell (sem Excel)

O `Out-GridView`, que já vem no Windows PowerShell 5.1, abre qualquer CSV numa janela com filtro e ordenação:

```powershell
# uma planilha
Import-Csv .\demo\saida\itens_calculados.csv -Delimiter ';' -Encoding UTF8 | Out-GridView -Title 'Itens calculados'

# todas as saídas de uma vez (uma janela por arquivo)
.\scripts\abrir-saidas.ps1
```

Na janela: digite no campo **Filtrar** (por exemplo `200035` ou o nome do cliente), use **Adicionar critérios** para filtros por coluna
e clique no cabeçalho para ordenar. Selecione linhas e use Ctrl+C para colar em outro programa.
Para abrir no Excel ou LibreOffice, se tiver: `start .\demo\saida\itens_calculados.csv`.

Somar valores direto no PowerShell (os CSVs usam vírgula decimal):

```powershell
$pt = [Globalization.CultureInfo]::GetCultureInfo('pt-BR')
Import-Csv .\demo\saida\resumo_por_cliente.csv -Delimiter ';' -Encoding UTF8 |
    ForEach-Object { [decimal]::Parse($_.carga_total, $pt) } | Measure-Object -Sum
```

### Passo a passo manual

```powershell
$exe = ".\bin\rtc-lote.exe"

# 1) dados fictícios
& $exe gerar-dados -saida demo\dados -competencia 2026-10

# 2) (opcional) simulador, em outra janela do PowerShell
& $exe mock -porta 8080

# 3) processar
& $exe processar -clientes demo\dados\clientes.csv -itens demo\dados\itens.csv -saida demo\saida

# 4) consumir a saída no próprio PowerShell
Import-Csv demo\saida\resumo_por_cliente.csv -Delimiter ';' -Encoding UTF8 |
    Format-Table razao_social, itens_calculados, itens_com_inconsistencia, carga_total
```

## Como funciona

O fluxo completo está no [diagrama](#diagrama) acima. Os pontos principais:

- **Validação antes de enviar:** CNPJ (inclusive o **alfanumérico**, em vigor desde julho de 2026), data,
  NCM (8 dígitos) / NBS (9), CST (3), cClassTrib (6), valores com no máximo 2 casas, cliente cadastrado,
  duplicidade de item e datas divergentes no mesmo documento. Linhas ruins vão para `rejeitados.csv`
  com o motivo, sem derrubar o lote.
- **Endpoint com observabilidade:** um item inválido não impede o cálculo dos demais; cada item volta com seu
  `estadoItem` (`CALCULADO`, `CALCULO_SIMULADO`, `INCONSISTENCIA_ENTRADA`, …) e seus erros.
- **Clientes do Simples Nacional** ficam fora do escopo desta calculadora (a Receita publica outra, a
  `calculadora-rtc-simples-nacional`) e são listados em `rejeitados.csv`.
- **Dinheiro em centavos inteiros**, sem `float`, e conferência da soma dos itens com o total devolvido pela calculadora.
- Chamadas em paralelo (`-paralelo`), com novas tentativas em falhas de rede/5xx e **saída determinística**.

## Formatos dos arquivos

Separador `;`, UTF-8 (com ou sem BOM; arquivos do Excel em Windows-1252 também são aceitos). Números com
vírgula ou ponto decimal. A ordem das colunas não importa.

**`clientes.csv`**

| coluna | exemplo |
|---|---|
| `cnpj` | `90.000.001/0001-29` (ou alfanumérico `1A.2B3.C4D/0001-79`) |
| `razao_social` | `Mercearia Boa Safra Ltda` |
| `regime` | `Lucro Presumido`, `Lucro Real` (`Simples Nacional` é rejeitado) |
| `municipio_ibge` | `3550308` |
| `uf` | `SP` |

**`itens.csv`** — uma linha por item de nota

| coluna | obrigatória | exemplo |
|---|---|---|
| `cnpj_cliente` | sim | `90.000.001/0001-29` |
| `documento` | sim | `NF-2610-0001` |
| `data_fato_gerador` | sim | `2026-10-04` ou `04/10/2026` |
| `item` | sim | `1` |
| `ncm` ou `nbs` | uma das duas | `10063021` (mercadoria) · `113022100` (serviço) |
| `cst` | sim | `200` |
| `cclasstrib` | sim | `200003` |
| `valor_base` | sim | `1.234,50` |
| `quantidade`, `unidade` | não | `20`, `KG` |
| `descricao` | não | `Arroz polido tipo 1` |

**`aliquotas.csv`** (opcional, `-aliquotas`) — `ano;cbs;ibs_estadual;ibs_municipal`, em percentual. A calculadora
**exige** as alíquotas nominais a partir de 2027 e as **proíbe** antes disso; em 2026 usa as de referência.

**Saídas** (em `-saida`, padrão `saida\`): `itens_calculados.csv`, `inconsistencias.csv`,
`resumo_por_cliente.csv`, `resumo_por_classificacao.csv`, `rejeitados.csv` e `execucao.json`. Saem com BOM
UTF-8, `;` e vírgula decimal (padrão do Excel em português; use `-numero ponto` para o outro formato).
`-memoria` acrescenta a memória de cálculo da CBS devolvida pela calculadora para cada item.

## Comandos

```
rtc-lote gerar-dados  [-saida dados] [-clientes 6] [-documentos 12] [-semente 42] [-competencia 2026-10]
                      [-erros 0.04] [-linhas-invalidas 4]
rtc-lote processar    -clientes clientes.csv -itens itens.csv [-saida saida] [-url http://localhost:8080/api]
                      [-aliquotas aliquotas.csv] [-paralelo 4] [-numero virgula|ponto] [-memoria] [-estrito]
rtc-lote verificar    [-url http://localhost:8080/api]
rtc-lote mock         [-porta 8080]
rtc-lote versao
```

Códigos de saída: `0` ok · `1` erro · `2` uso incorreto · `3` itens com inconsistência (apenas com `-estrito`).

## Dados fictícios

`gerar-dados` cria 6 clientes de regime regular + 1 do Simples Nacional, com CNPJs e razões sociais
inventados (um deles alfanumérico). Os produtos usam combinações NCM/NBS × CST × cClassTrib conferidas
nas tabelas oficiais de 2026 (cesta básica, higiene, dispositivos médicos, educação, serviços etc.).
A mesma `-semente` gera sempre os mesmos arquivos. De propósito, entram:

- itens com classificação errada (o motor aponta `REG-011 NCM não vinculada`, reproduzindo o exemplo da documentação da Receita);
- linhas de cadastro inválidas (NCM com 7 dígitos, CNPJ inválido, data inexistente, valor negativo) → `rejeitados.csv`;
- um cliente do Simples Nacional → fora do escopo.

## Estado de validação e limitações

- Os formatos de entrada e saída foram conferidos com o **código-fonte** do repositório oficial
  (release 1.7.3) e com a sua documentação; os testes incluem um recorte de resposta oficial como fixture.
- Os testes automatizados rodam contra o **simulador**. Antes de usar em produção, rode o `processar`
  apontando para a calculadora oficial e compare (veja [Validação contra o motor oficial](#validação-contra-o-motor-oficial)).
- Os dados de demonstração são de **2026** (CBS 0,9% e IBS 0,1%). Competências de 2027+ funcionam com `-aliquotas`,
  mas as tabelas oficiais têm versões de `cClassTrib` com vigência a partir de 2027, então os produtos do
  gerador precisam ser revistos para esse ano. As alíquotas de `aliquotas-2027-exemplo.csv` são as do exemplo
  da documentação, **não** são alíquotas oficiais.
- Ainda não há entrada de Imposto Seletivo (o total devolvido é lido e somado, se existir), nem
  créditos, compra governamental ou geração/validação de XML.
- A data do fato gerador é enviada às 12:00 (-03:00).

## Validação contra o motor oficial

Executado em **29/11/2026** contra a calculadora oficial da Receita Federal
([ReceitaFederal/calculadora-rtc-regime-regular](https://github.com/ReceitaFederal/calculadora-rtc-regime-regular)),
**versão 1.7.3**, rodando localmente com **Java 25** em `http://localhost:8080/api`.

Resultado da demonstração:

| Indicador | Valor |
|---|---|
| Itens calculados | 196 |
| Itens inconsistentes | 9 |
| Linhas rejeitadas | 5 |
| CBS total | 5.531,28 |
| IBS total | 614,65 |
| Operações conferidas | 71 |
| Operações divergentes | 0 |

Como reproduzir:

1. Suba a calculadora oficial localmente (perfil offline), em `http://localhost:8080/api`.
2. Confira a conexão com o motor:
   ```powershell
   rtc-lote verificar
   ```
3. Rode a demonstração:
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\scripts\demo.ps1
   ```

## Estrutura

```
cmd/rtc-lote/        CLI (gerar-dados, processar, verificar, mock)
internal/rtc/        tipos e cliente HTTP da calculadora (retry, RFC 7807)
internal/lote/       leitura/validação dos CSVs, pipeline em paralelo, resumos e escrita dos CSVs
internal/ficticio/   gerador determinístico de dados fictícios
internal/mock/       simulador parcial da calculadora (somente demonstração)
scripts/             demo.ps1, abrir-saidas.ps1 e compilar.ps1
docs/                calculadora oficial, arquitetura
exemplo/             entrada e saída de uma execução (simulador)
```

## Desenvolvimento

```powershell
go test ./...            # unitários + integração contra o simulador
.\scripts\compilar.ps1   # testes + bin\rtc-lote.exe
```

Sem dependências externas (só a biblioteca padrão do Go).

## Aperfeiçoamentos sugeridos

Em ordem aproximada de valor para um escritório:

| # | Aperfeiçoamento | Por quê | Esforço |
|---|---|---|---|
| 1 | **Rodar contra a calculadora oficial** e registrar as diferenças em relação ao simulador | Valida os valores reais; hoje só o formato foi conferido | baixo |
| 2 | **Relatório HTML** (`resumo.html`) com tabelas por cliente, gráfico de carga por tratamento e lista de pendências, num único arquivo para abrir no navegador ou enviar ao cliente | Dispensa planilha; fácil de compartilhar e imprimir | médio |
| 3 | **Planilha `.xlsx`** com uma aba por cliente, filtros e totais | Formato que o escritório já usa | médio |
| 4 | **Modo servidor HTTP** (`rtc-lote servir`): upload do CSV, retorno do resultado, fila e histórico em SQLite | Vira um backend de verdade, integrável a outros sistemas | alto |
| 5 | **Comparativo carga atual × nova** (PIS/Cofins/ICMS/ISS × CBS/IBS) por cliente | É a pergunta que o cliente faz na prática | alto |
| 6 | **Imposto Seletivo**, `gComponentesBC` e compra governamental na entrada | Cobre mais operações do regime geral | médio |
| 7 | **Geração e validação de XML** (`/xml/generate`, `/xml/validate`) dos grupos de tributação | Necessário para emissão de documentos fiscais | médio |
| 8 | **Simples Nacional** via `calculadora-rtc-simples-nacional` | Hoje esses clientes são rejeitados | médio |
| 9 | **Importar XML de NF-e/NFS-e** em vez de CSV | Elimina digitação e erros de cadastro | alto |
| 10 | **Cache de consultas** (NCM × cClassTrib) e pré-validação local antes de chamar a calculadora | Menos chamadas e erros detectados mais cedo | médio |
| 11 | **Executável assinado** e instalador | Evita o aviso do SmartScreen | médio |
| 12 | **Testes de regressão contra a calculadora oficial** no CI (Java 25 + banco gerado) | Detecta mudança de versão da Receita | alto |

## Licença

MIT. Este projeto **não é** da Receita Federal nem do Serpro. Veja [NOTICE.md](NOTICE.md) para os
materiais de terceiros (também sob MIT).
