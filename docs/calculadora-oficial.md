# Subindo a calculadora oficial (Windows)

O `rtc-lote` conversa com a API REST da calculadora da Receita Federal. Os passos abaixo seguem o README do
repositório oficial ([ReceitaFederal/calculadora-rtc-regime-regular](https://github.com/ReceitaFederal/calculadora-rtc-regime-regular)),
versão 1.7.3 na data em que isto foi escrito. **Confira sempre o README atual**: a Receita publica
atualizações e a empresa precisa mantê-la em dia.

## Requisitos

- Java 25 ou superior (`java -version`)
- Git
- Internet na primeira execução (o `mvnw.cmd` baixa o Maven)

## Passos

```powershell
git clone https://github.com/ReceitaFederal/calculadora-rtc-regime-regular.git
cd calculadora-rtc-regime-regular

# 1) gerar o banco SQLite (obrigatório; sem ele o perfil "offline" não inicia)
New-Item -ItemType Directory -Force calculadora\db | Out-Null
.\mvnw.cmd flyway:migrate "-Dflyway.configFiles=flyway\flyway-pro.conf" --batch-mode --errors

# 2) iniciar (porta 8080, base http://localhost:8080/api)
.\mvnw.cmd spring-boot:run "-Dspring-boot.run.profiles=offline"
```

> **PowerShell:** coloque os argumentos `-D...` entre aspas, como acima. Sem as aspas, o PowerShell quebra o
> argumento no primeiro ponto e o Maven recebe algo diferente do esperado.

Documentação interativa: <http://localhost:8080/api/swagger-ui.html>.

## Testando a calculadora e o `rtc-lote`

```powershell
# uma requisição direta
$body = '{"id":"1","versao":"1.0.0","dhFatoGerador":"2026-06-01T12:00:00-03:00","municipio":3550308,"uf":"SP","itens":[{"numero":1,"ncm":"84713012","cst":"000","cClassTrib":"000001","baseCalculo":100.00,"quantidade":1,"unidade":"UN"}]}'
Invoke-RestMethod -Method Post -ContentType 'application/json' -Body $body `
    -Uri http://localhost:8080/api/calculadora/observabilidade/regime-geral | ConvertTo-Json -Depth 10

# o rtc-lote reconhece o motor oficial (não imprime o aviso de simulador)
.\bin\rtc-lote.exe verificar -url http://localhost:8080/api
.\bin\rtc-lote.exe processar -clientes exemplo\entrada\clientes.csv -itens exemplo\entrada\itens.csv -saida demo\saida-oficial
```

Compare `demo\saida-oficial` com `exemplo\saida`: diferenças esperadas são os códigos de erro (`MOCK-xxx` só existem
no simulador) e a memória de cálculo. Se algum valor de CBS/IBS divergir para um `cClassTrib` que o simulador cobre, o
motor oficial é quem manda; abra uma *issue* aqui.

## Regras que o motor aplica (resumo da documentação oficial)

- **2026:** usa alíquotas de referência já cadastradas (CBS 0,9% e IBS 0,1%) e **não aceita** `aliquotasNominais`.
- **2027 em diante:** `aliquotasNominais` é **obrigatório**; a consulta de alíquotas de referência retorna 404.
  Use `-aliquotas`. Os cálculos saem como `CALCULO_SIMULADO` e o cabeçalho `x-warning-dados-simulados` informa o motivo.
- `POST /regime-geral` rejeita a **operação inteira** (HTTP 422) no primeiro erro; `POST /observabilidade/regime-geral`
  responde 200 e traz o estado de cada item. O `rtc-lote` usa o segundo.
- Os totais da resposta somam apenas os itens calculados.
