# Arquitetura e decisões

## Fluxo

1. **Leitura** (`lote.LerClientes`, `lote.LerItens`): detecta separador e codificação (UTF-8, BOM ou Windows-1252),
   normaliza cabeçalhos e valida linha a linha. Cada rejeição guarda arquivo, número da linha, motivo e conteúdo original.
2. **Validação cruzada** (`lote.Validar`): cliente cadastrado e no escopo, item duplicado, datas diferentes no mesmo
   documento. Devolve itens ordenados por (CNPJ, documento, item).
3. **Montagem**: um documento (CNPJ + número) vira uma `rtc.Operacao`. O `id` é o SHA-256 de `cnpj|documento`
   truncado em 32 hex, então reprocessar o mesmo documento envia o mesmo identificador.
4. **Chamada** (`lote.Processar`): *worker pool* com `-paralelo` goroutines; os resultados ficam num vetor indexado
   pela posição do documento, e a consolidação é sequencial. A saída é, portanto, **determinística** mesmo com concorrência.
5. **Consolidação**: cada `Objeto` da resposta vira `LinhaItem` (calculado) ou `Inconsistencia` (erros do item, operação
   recusada, falha de rede, alíquotas ausentes). Totais por operação são conferidos com a soma dos itens (tolerância de
   1 centavo por item) e o resultado vai para `execucao.json`.
6. **Escrita** (`lote.EscreverSaidas`): CSVs com BOM, `;`, CRLF; texto vindo do cliente é neutralizado contra injeção de fórmula.

## Decisões

| Decisão | Motivo |
|---|---|
| Go, só biblioteca padrão | Um `.exe` único para Windows, sem runtime; fácil de compilar e distribuir. |
| Centavos em `int64` (`rtc.Centavos`), conversão com `big.Rat` | Somar tributos em `float64` acumula erro; arredondamento explícito (metade para cima). |
| Valores em `json.Number` no pedido | Envia `100.00` como número JSON, sem passar por `float64`. |
| `Dec` aceita texto ou número | A calculadora devolve decimais como texto; tolerância a mudanças de versão. |
| Rejeitar em vez de arredondar | `valor_base` com 3 casas é erro de cadastro, não algo para corrigir em silêncio. |
| Endpoint de observabilidade | Um item ruim não derruba a nota inteira; o analista recebe a lista de correções. |
| Novas tentativas só em rede/5xx/429 | Erros 4xx (422) são de negócio; repetir não resolve. |
| Simulador marca `X-Motor` | O processador avisa e grava em `execucao.json` quando os valores não têm validade fiscal. |
| CNPJ alfanumérico | Em vigor desde julho de 2026; o dígito verificador usa `código ASCII − 48` por caractere. |
| Resumos calculados a partir dos itens | A tabela por cliente e por tratamento é sempre coerente com o detalhe. |

## Simulador (`internal/mock`)

Reproduz o formato de `POST /calculadora/observabilidade/regime-geral` para um conjunto pequeno de `cClassTrib`
(`000001`, `200003`, `200005`, `200028`, `200030`, `200035`, `410001`). Os vínculos NCM/NBS × cClassTrib
(`vinculos_gen.go`) e os percentuais de redução foram extraídos das tabelas `flyway/sql` do repositório oficial (vigência 2026).
O teste `TestCalculo2027ReproduzExemploOficial` confere que o simulador reproduz os números do exemplo da documentação
oficial (educação, base 1.200,00, redução de 60%: CBS 42,24 e IBS 0,24 + 0,24).

Códigos de erro: `REG-xxx` são os da calculadora oficial; `MOCK-xxx` existem só no simulador.
