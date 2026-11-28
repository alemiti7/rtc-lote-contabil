// Package ficticio gera dados 100% fictícios (empresas, notas e itens) para
// demonstrar o processamento em lote. Nada aqui representa pessoas ou empresas
// reais. A saída é determinística para uma mesma semente.
package ficticio

import (
	"encoding/csv"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	"github.com/alemiti7/rtc-lote-contabil/internal/lote"
)

// Opcoes controla a geração.
type Opcoes struct {
	Clientes        int     // 1 a 7 (padrão 6 de regime regular + 1 do Simples quando >= 7)
	DocsPorCliente  int     // notas por cliente (padrão 12)
	Semente         int64   // semente do gerador (padrão 42)
	Competencia     string  // AAAA-MM (padrão 2026-10)
	TaxaErros       float64 // fração de itens com classificação incompatível (padrão 0.04)
	LinhasInvalidas int     // linhas "sujas" para demonstrar rejeitados.csv (padrão 4)
}

// Resumo informa o que foi gerado.
type Resumo struct {
	Clientes, Documentos, Itens, ItensComErroFiscal, LinhasInvalidas int
}

type empresa struct {
	razao, regime string
	municipio     int64
	uf            string
	base          string // 12 primeiros caracteres do CNPJ
	perfil        []string
}

// Os CNPJs são inventados; o último é alfanumérico (formato em vigor desde
// julho de 2026) para mostrar que o validador o aceita.
var empresas = []empresa{
	{"Mercearia Boa Safra Ltda", "Lucro Presumido", 3550308, "SP", "900000010001", []string{"alimento", "higiene", "bonificacao"}},
	{"Tech Sul Informática S.A.", "Lucro Real", 4314902, "RS", "900000020001", []string{"eletronico", "software", "consultoria"}},
	{"Clínica Vida Plena Ltda", "Lucro Presumido", 3509502, "SP", "900000030001", []string{"saude", "higiene", "educacao"}},
	{"Confecções Aurora Ltda", "Lucro Real", 3106200, "MG", "900000040001", []string{"vestuario", "bebida", "bonificacao"}},
	{"Escola Novo Saber Ltda", "Lucro Presumido", 4106902, "PR", "900000050001", []string{"educacao", "alimento", "eletronico"}},
	{"Contábil Horizonte Serviços Ltda", "Lucro Presumido", 3304557, "RJ", "1A2B3C4D0001", []string{"contabilidade", "consultoria", "software"}},
	{"Padaria Estrela do Sul ME", "Simples Nacional", 3548500, "SP", "900000070001", []string{"alimento", "higiene"}},
}

type produto struct {
	desc, ncm, nbs, cst, cclass, un string
	precoMin, precoMax              int // centavos por unidade
	qMin, qMax                      int
}

// Combinações conferidas com as tabelas oficiais de 2026 (ver README).
var catalogo = map[string][]produto{
	"alimento": {
		{"Arroz polido tipo 1", "10063021", "", "200", "200003", "KG", 450, 750, 5, 60},
		{"Leite UHT integral 1L", "04011010", "", "200", "200003", "LT", 420, 680, 12, 120},
	},
	"higiene": {
		{"Papel higiênico folha dupla", "48181000", "", "200", "200035", "UN", 180, 350, 10, 200},
		{"Creme dental 90g", "33061000", "", "200", "200035", "UN", 300, 900, 6, 120},
		{"Sabão em barra 200g", "34011190", "", "200", "200035", "UN", 200, 600, 12, 150},
		{"Escova dental adulto", "96032100", "", "200", "200035", "UN", 400, 1500, 6, 80},
	},
	"saude": {
		{"Cimento ósseo cirúrgico", "30064020", "", "200", "200030", "UN", 18000, 42000, 1, 10},
	},
	"eletronico": {
		{"Notebook 14 polegadas", "84713012", "", "000", "000001", "UN", 320000, 690000, 1, 5},
	},
	"vestuario": {
		{"Camiseta de algodão", "61091000", "", "000", "000001", "UN", 1800, 4500, 10, 100},
		{"Calça de algodão", "62034200", "", "000", "000001", "UN", 6000, 14000, 5, 50},
	},
	"bebida": {
		{"Cerveja de malte long neck", "22030000", "", "000", "000001", "LT", 600, 1400, 12, 120},
	},
	"bonificacao": {
		{"Chá preto (bonificação)", "09024000", "", "410", "410001", "UN", 500, 1200, 1, 20},
	},
	"software": {
		{"Licença de uso de software", "", "111032200", "000", "000001", "UN", 80000, 450000, 1, 1},
	},
	"contabilidade": {
		{"Serviços de contabilidade", "", "113022100", "000", "000001", "UN", 90000, 350000, 1, 1},
		{"Serviços de folha de pagamento", "", "113022300", "000", "000001", "UN", 40000, 180000, 1, 1},
	},
	"consultoria": {
		{"Consultoria tributária para PJ", "", "113031000", "000", "000001", "UN", 150000, 800000, 1, 1},
	},
	"educacao": {
		{"Mensalidade escolar", "", "122011200", "200", "200028", "UN", 45000, 190000, 1, 30},
	},
}

// Erros fiscais plausíveis: o motor deve apontá-los e o escritório corrigir.
// O primeiro reproduz o exemplo da documentação oficial da Receita.
var errosFiscais = []produto{
	{"Carne bovina (cClassTrib de higiene)", "02013000", "", "200", "200035", "KG", 2500, 4500, 2, 30},
	{"Notebook com cClassTrib inexistente", "84713012", "", "000", "999999", "UN", 320000, 690000, 1, 2},
}

func cnpjDe(e empresa) string {
	return e.base + lote.DVCNPJ(e.base)
}

// Gerar escreve clientes.csv e itens.csv em dir.
func Gerar(dir string, o Opcoes) (Resumo, error) {
	if o.Clientes <= 0 {
		o.Clientes = 6
	}
	if o.Clientes > len(empresas) {
		o.Clientes = len(empresas)
	}
	if o.DocsPorCliente <= 0 {
		o.DocsPorCliente = 12
	}
	if o.Semente == 0 {
		o.Semente = 42
	}
	if o.Competencia == "" {
		o.Competencia = "2026-10"
	}
	if o.TaxaErros < 0 {
		o.TaxaErros = 0
	}
	ref, err := time.Parse("2006-01", o.Competencia)
	if err != nil {
		return Resumo{}, fmt.Errorf("competência inválida %q (use AAAA-MM)", o.Competencia)
	}
	rng := rand.New(rand.NewSource(o.Semente))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Resumo{}, err
	}

	var rs Resumo
	var clientes [][]string
	var itens [][]string
	diasNoMes := time.Date(ref.Year(), ref.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()

	for ci := 0; ci < o.Clientes; ci++ {
		e := empresas[ci]
		cnpj := lote.FormatarCNPJ(cnpjDe(e))
		clientes = append(clientes, []string{cnpj, e.razao, e.regime, fmt.Sprint(e.municipio), e.uf})
		rs.Clientes++
		for d := 1; d <= o.DocsPorCliente; d++ {
			doc := fmt.Sprintf("NF-%d%02d-%04d", ref.Year()%100, int(ref.Month()), ci*1000+d)
			data := time.Date(ref.Year(), ref.Month(), 1+rng.Intn(diasNoMes), 0, 0, 0, 0, time.UTC)
			n := 1 + rng.Intn(5)
			for i := 1; i <= n; i++ {
				var p produto
				erro := false
				if rng.Float64() < o.TaxaErros {
					p = errosFiscais[rng.Intn(len(errosFiscais))]
					erro = true
				} else {
					cat := catalogo[e.perfil[rng.Intn(len(e.perfil))]]
					p = cat[rng.Intn(len(cat))]
				}
				qtd := p.qMin
				if p.qMax > p.qMin {
					qtd += rng.Intn(p.qMax - p.qMin + 1)
				}
				unit := p.precoMin + rng.Intn(p.precoMax-p.precoMin+1)
				total := int64(unit) * int64(qtd)
				itens = append(itens, []string{cnpj, doc, data.Format("2006-01-02"), fmt.Sprint(i), p.ncm, p.nbs,
					p.desc, p.cst, p.cclass, brl(total), fmt.Sprint(qtd), p.un})
				rs.Itens++
				if erro {
					rs.ItensComErroFiscal++
				}
			}
			rs.Documentos++
		}
	}

	// Linhas com problemas de cadastro, para mostrar a triagem em rejeitados.csv.
	sujas := [][]string{
		{lote.FormatarCNPJ(cnpjDe(empresas[0])), "NF-SUJA-0001", ref.Format("2006-01") + "-10", "1", "1006302", "", "NCM com 7 dígitos", "200", "200003", "100,00", "1", "KG"},
		{"11.111.111/0001-11", "NF-SUJA-0002", ref.Format("2006-01") + "-11", "1", "84713012", "", "CNPJ inválido", "000", "000001", "100,00", "1", "UN"},
		{lote.FormatarCNPJ(cnpjDe(empresas[0])), "NF-SUJA-0003", "31/02/" + fmt.Sprint(ref.Year()), "1", "84713012", "", "Data inexistente", "000", "000001", "100,00", "1", "UN"},
		{lote.FormatarCNPJ(cnpjDe(empresas[0])), "NF-SUJA-0004", ref.Format("2006-01") + "-12", "1", "84713012", "", "Valor negativo", "000", "000001", "-50,00", "1", "UN"},
	}
	if o.LinhasInvalidas >= 0 && o.LinhasInvalidas < len(sujas) {
		sujas = sujas[:o.LinhasInvalidas]
	}
	itens = append(itens, sujas...)
	rs.LinhasInvalidas = len(sujas)

	// Um cliente do Simples Nacional entra sempre para mostrar o tratamento de escopo.
	if o.Clientes < len(empresas) {
		e := empresas[len(empresas)-1]
		cnpj := lote.FormatarCNPJ(cnpjDe(e))
		clientes = append(clientes, []string{cnpj, e.razao, e.regime, fmt.Sprint(e.municipio), e.uf})
		rs.Clientes++
		p := catalogo["alimento"][0]
		itens = append(itens, []string{cnpj, "NF-SN-0001", ref.Format("2006-01") + "-05", "1", p.ncm, "", p.desc, p.cst, p.cclass, "250,00", "50", p.un})
		rs.Itens++
		rs.Documentos++
	}

	if err := gravar(filepath.Join(dir, "clientes.csv"),
		[]string{"cnpj", "razao_social", "regime", "municipio_ibge", "uf"}, clientes); err != nil {
		return rs, err
	}
	// Alíquotas nominais de exemplo para testar competências de 2027 em diante.
	// Reproduzem o exemplo da documentação da Receita (CBS 8,8%; IBS 0,05% estadual
	// e 0,05% municipal) e NÃO são alíquotas oficiais de 2027.
	if err := gravar(filepath.Join(dir, "aliquotas-2027-exemplo.csv"),
		[]string{"ano", "cbs", "ibs_estadual", "ibs_municipal"}, [][]string{{"2027", "8,8", "0,05", "0,05"}}); err != nil {
		return rs, err
	}
	if err := gravar(filepath.Join(dir, "itens.csv"),
		[]string{"cnpj_cliente", "documento", "data_fato_gerador", "item", "ncm", "nbs", "descricao", "cst", "cclasstrib", "valor_base", "quantidade", "unidade"}, itens); err != nil {
		return rs, err
	}
	return rs, nil
}

func brl(centavos int64) string {
	return fmt.Sprintf("%d,%02d", centavos/100, centavos%100)
}

func gravar(caminho string, cab []string, linhas [][]string) error {
	f, err := os.Create(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Comma = ';'
	w.UseCRLF = true
	if err := w.Write(cab); err != nil {
		return err
	}
	if err := w.WriteAll(linhas); err != nil {
		return err
	}
	return w.Error()
}
