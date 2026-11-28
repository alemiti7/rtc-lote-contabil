package lote

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// Formato controla a apresentação numérica dos CSVs de saída.
type Formato struct {
	// Decimal é o separador decimal: ',' (padrão, Excel em português) ou '.'.
	Decimal rune
	// Memoria inclui a coluna memoria_calculo em itens_calculados.csv.
	Memoria bool
}

func (f Formato) dec() rune {
	if f.Decimal == '.' {
		return '.'
	}
	return ','
}

// num converte "1234.56" para o separador escolhido.
func (f Formato) num(s string) string {
	if f.dec() == ',' {
		return strings.Replace(s, ".", ",", 1)
	}
	return s
}

func (f Formato) cent(c rtc.Centavos) string { return f.num(c.String()) }

// seguro neutraliza texto que o Excel interpretaria como fórmula
// (CSV injection): dados de clientes não são confiáveis.
func seguro(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '@', '\t', '\r':
		return "'" + s
	case '-':
		if len(s) > 1 && (s[1] < '0' || s[1] > '9') {
			return "'" + s
		}
	}
	return s
}

// escreverCSV grava com BOM UTF-8 (Excel e Windows PowerShell 5.1 reconhecem
// os acentos), separador ';' e quebras de linha CRLF.
func escreverCSV(caminho string, cabecalho []string, linhas [][]string) error {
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
	if err := w.Write(cabecalho); err != nil {
		return err
	}
	if err := w.WriteAll(linhas); err != nil { // WriteAll faz Flush
		return err
	}
	return w.Error()
}

// EscreverSaidas grava todos os arquivos de saída em dir.
func EscreverSaidas(dir string, r *Resultado, rejeitados []Rejeicao, f Formato) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r.Execucao.ItensRejeitados = len(rejeitados)

	// itens_calculados.csv
	cab := []string{"cnpj", "razao_social", "competencia", "documento", "item", "ncm", "nbs", "descricao", "cst", "cclasstrib",
		"estado", "valor_base", "base_calculo", "p_cbs", "p_ibs_uf", "p_ibs_mun", "p_red_aliq",
		"v_cbs", "v_ibs_uf", "v_ibs_mun", "v_ibs", "v_is", "carga_total", "aliquota_efetiva_pct"}
	if f.Memoria {
		cab = append(cab, "memoria_calculo")
	}
	var linhas [][]string
	for _, l := range r.Itens {
		linha := []string{FormatarCNPJ(l.CNPJ), seguro(l.RazaoSocial), l.Competencia, seguro(l.Documento), strconv.Itoa(l.Item),
			l.NCM, l.NBS, seguro(l.Descricao), l.CST, l.CClassTrib, l.Estado,
			f.cent(l.ValorBase), f.cent(l.BaseCalculo), f.num(l.PCBS), f.num(l.PIBSUF), f.num(l.PIBSMun), f.num(l.PRedAliq),
			f.cent(l.VCBS), f.cent(l.VIBSUF), f.cent(l.VIBSMun), f.cent(l.VIBS), f.cent(l.VIS), f.cent(l.Carga()),
			f.num(AliquotaEfetiva(l.Carga(), l.BaseCalculo))}
		if f.Memoria {
			linha = append(linha, seguro(l.Memoria))
		}
		linhas = append(linhas, linha)
	}
	if err := escreverCSV(filepath.Join(dir, "itens_calculados.csv"), cab, linhas); err != nil {
		return err
	}

	// inconsistencias.csv
	linhas = nil
	for _, i := range r.Inconsistencias {
		linhas = append(linhas, []string{FormatarCNPJ(i.CNPJ), seguro(i.RazaoSocial), i.Competencia, seguro(i.Documento), strconv.Itoa(i.Item),
			i.NCM, i.NBS, i.CST, i.CClassTrib, i.Codigo, seguro(i.Titulo), seguro(i.Detalhe), i.Sugestao})
	}
	if err := escreverCSV(filepath.Join(dir, "inconsistencias.csv"),
		[]string{"cnpj", "razao_social", "competencia", "documento", "item", "ncm", "nbs", "cst", "cclasstrib", "codigo", "titulo", "detalhe", "sugestao"},
		linhas); err != nil {
		return err
	}

	// resumo_por_cliente.csv
	linhas = nil
	for _, x := range ResumirPorCliente(r) {
		linhas = append(linhas, []string{FormatarCNPJ(x.CNPJ), seguro(x.RazaoSocial), x.Competencia,
			strconv.Itoa(x.Documentos), strconv.Itoa(x.ItensEnviados), strconv.Itoa(x.ItensCalculados), strconv.Itoa(x.ItensComErro),
			f.cent(x.ValorBase), f.cent(x.BaseCalculo), f.cent(x.CBS), f.cent(x.IBSUF), f.cent(x.IBSMun), f.cent(x.IBS), f.cent(x.IS),
			f.cent(x.Carga()), f.num(AliquotaEfetiva(x.Carga(), x.BaseCalculo))})
	}
	if err := escreverCSV(filepath.Join(dir, "resumo_por_cliente.csv"),
		[]string{"cnpj", "razao_social", "competencia", "documentos", "itens_enviados", "itens_calculados", "itens_com_inconsistencia",
			"valor_total_itens", "base_calculo", "v_cbs", "v_ibs_uf", "v_ibs_mun", "v_ibs", "v_is", "carga_total", "aliquota_efetiva_pct"},
		linhas); err != nil {
		return err
	}

	// resumo_por_classificacao.csv
	linhas = nil
	for _, x := range ResumirPorClassificacao(r) {
		linhas = append(linhas, []string{x.Competencia, x.CST, x.CClassTrib, strconv.Itoa(x.Itens),
			f.cent(x.BaseCalculo), f.cent(x.CBS), f.cent(x.IBS), f.cent(x.IS), f.cent(x.Carga()), f.num(AliquotaEfetiva(x.Carga(), x.BaseCalculo))})
	}
	if err := escreverCSV(filepath.Join(dir, "resumo_por_classificacao.csv"),
		[]string{"competencia", "cst", "cclasstrib", "itens", "base_calculo", "v_cbs", "v_ibs", "v_is", "carga_total", "aliquota_efetiva_pct"},
		linhas); err != nil {
		return err
	}

	// rejeitados.csv
	linhas = nil
	for _, x := range rejeitados {
		linhas = append(linhas, []string{x.Arquivo, strconv.Itoa(x.Linha), seguro(x.Motivo), seguro(x.Conteudo)})
	}
	if err := escreverCSV(filepath.Join(dir, "rejeitados.csv"), []string{"arquivo", "linha", "motivo", "conteudo"}, linhas); err != nil {
		return err
	}

	// execucao.json
	b, err := json.MarshalIndent(r.Execucao, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "execucao.json"), append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("gravar execucao.json: %w", err)
	}
	return nil
}
