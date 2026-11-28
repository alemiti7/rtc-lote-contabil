package lote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alemiti7/rtc-lote-contabil/internal/mock"
	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

func TestParseDecimal(t *testing.T) {
	ok := map[string]string{
		"1234,56":    "1234.56",
		"1.234,56":   "1234.56",
		"1,234.56":   "1234.56",
		"1234.56":    "1234.56",
		"R$ 1.234,5": "1234.50",
		"0":          "0.00",
	}
	for in, want := range ok {
		r, err := ParseDecimal(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got, _ := FormatarCasas(r, 2); got != want {
			t.Errorf("%q => %s, quer %s", in, got, want)
		}
	}
	for _, in := range []string{"", "abc", "1,2,3", "12x"} {
		if _, err := ParseDecimal(in); err == nil {
			t.Errorf("%q deveria falhar", in)
		}
	}
	r, _ := ParseDecimal("10,005")
	if _, err := FormatarCasas(r, 2); err == nil {
		t.Error("não pode arredondar em silêncio valor com 3 casas")
	}
}

func TestCNPJ(t *testing.T) {
	validos := []string{"11.222.333/0001-81", "11222333000181", "12.ABC.345/01DE-35", "12abc34501de35"}
	for _, c := range validos {
		if _, err := NormalizarCNPJ(c); err != nil {
			t.Errorf("%s deveria ser válido: %v", c, err)
		}
	}
	for _, c := range []string{"11.222.333/0001-82", "123", "12.ABC.345/01DE-3A", "12.ABC.345/01DE-36"} {
		if _, err := NormalizarCNPJ(c); err == nil {
			t.Errorf("%s deveria ser inválido", c)
		}
	}
	if got := FormatarCNPJ("12ABC34501DE35"); got != "12.ABC.345/01DE-35" {
		t.Errorf("máscara: %s", got)
	}
}

func escrever(t *testing.T, nome, conteudo string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), nome)
	if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const cnpjA = "11.222.333/0001-81"

func TestLerItensRejeicoes(t *testing.T) {
	csv := "\ufeffCNPJ_Cliente;Documento;Data_Fato_Gerador;Item;NCM;NBS;CST;cClassTrib;Valor_Base;Quantidade;Unidade;Descrição\r\n" +
		cnpjA + ";NF1;2026-10-05;1;1006.30.21;;200;200003;1.234,50;20;kg;Arroz\r\n" + // ok: NCM com pontos, unidade em minúsculas
		cnpjA + ";NF1;05/10/2026;2;;113022100;000;000001;900;;;Contabilidade\r\n" + // ok: data dd/mm/aaaa, serviço
		cnpjA + ";NF2;2026-10-05;1;10063021;;20;200003;10;;;\r\n" + // CST curto
		cnpjA + ";NF2;2026-10-05;2;10063021;113022100;000;000001;10;;;\r\n" + // NCM e NBS
		cnpjA + ";NF2;2026-10-05;3;10063021;;000;000001;10,123;;;\r\n" + // 3 casas
		cnpjA + ";NF2;2026-10-05;4;10063021;;000;000001;10;5;;\r\n" + // quantidade sem unidade
		"\r\n" // linha em branco é ignorada
	itens, rej, err := LerItens(escrever(t, "itens.csv", csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(itens) != 2 || len(rej) != 4 {
		t.Fatalf("itens=%d rejeitadas=%d (%+v)", len(itens), len(rej), rej)
	}
	a := itens[0]
	if a.NCM != "10063021" || a.Base != "1234.50" || a.Quantidade != "20" || a.Unidade != "KG" || a.CNPJ != "11222333000181" {
		t.Errorf("item 1: %+v", a)
	}
	if b := itens[1]; b.NBS != "113022100" || b.Data.Format("2006-01-02") != "2026-10-05" || b.Base != "900.00" {
		t.Errorf("item 2: %+v", b)
	}
	quer := []string{"CST deve ter 3 dígitos", "NCM (mercadoria) ou NBS", "casas decimais", "unidade"}
	for i, q := range quer {
		if !strings.Contains(rej[i].Motivo, q) {
			t.Errorf("rejeição %d = %q, esperava conter %q", i, rej[i].Motivo, q)
		}
	}
	if rej[0].Linha != 4 {
		t.Errorf("número da linha = %d, quer 4", rej[0].Linha)
	}
}

func TestLerItensWindows1252EVirgula(t *testing.T) {
	// "Descrição" em Latin-1 (Excel "CSV separado por vírgulas") e separador vírgula.
	csv := "cnpj_cliente,documento,data_fato_gerador,item,ncm,cst,cclasstrib,valor_base,descricao\r\n" +
		cnpjA + ",NF1,2026-10-05,1,10063021,200,200003,\"1234,50\",A\xe7\xfacar\r\n"
	itens, rej, err := LerItens(escrever(t, "itens.csv", csv))
	if err != nil || len(rej) != 0 || len(itens) != 1 {
		t.Fatalf("err=%v rej=%v itens=%d", err, rej, len(itens))
	}
	if itens[0].Descricao != "Açúcar" || itens[0].Base != "1234.50" {
		t.Errorf("%+v", itens[0])
	}
}

func TestColunasObrigatorias(t *testing.T) {
	_, _, err := LerItens(escrever(t, "itens.csv", "cnpj_cliente;documento\r\n"))
	if err == nil || !strings.Contains(err.Error(), "faltam as colunas") {
		t.Errorf("erro = %v", err)
	}
}

func TestLerClientes(t *testing.T) {
	csv := "cnpj;razao_social;regime;municipio_ibge;uf\r\n" +
		cnpjA + ";Empresa A;Lucro Real;3550308;sp\r\n" +
		cnpjA + ";Empresa A de novo;Lucro Real;3550308;SP\r\n" +
		"11.444.777/0001-61;Empresa B;Simples Nacional;355;SP\r\n"
	cs, rej, err := LerClientes(escrever(t, "clientes.csv", csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].UF != "SP" || len(rej) != 2 {
		t.Errorf("clientes=%+v rej=%+v", cs, rej)
	}
}

func TestValidar(t *testing.T) {
	clientes := []Cliente{
		{CNPJ: "11222333000181", RazaoSocial: "A", Regime: "Lucro Real", Municipio: 3550308, UF: "SP"},
		{CNPJ: "11444777000161", RazaoSocial: "B", Regime: "Simples Nacional", Municipio: 3550308, UF: "SP"},
	}
	d1, _ := parseData("2026-10-05")
	d2, _ := parseData("2026-10-06")
	it := func(cnpj, doc string, item int, d interface{}) ItemEntrada {
		x := ItemEntrada{CNPJ: cnpj, Documento: doc, Item: item, Data: d1, Linha: item}
		if d == "outra" {
			x.Data = d2
		}
		return x
	}
	itens := []ItemEntrada{
		it("11222333000181", "NF1", 2, nil),
		it("11222333000181", "NF1", 1, nil),
		it("11222333000181", "NF1", 1, nil),     // duplicado
		it("11222333000181", "NF1", 3, "outra"), // data diferente no mesmo documento
		it("11444777000161", "NF9", 1, nil),     // Simples
		it("99999999000191", "NF8", 1, nil),     // cliente inexistente
	}
	ok, rej := Validar(clientes, itens)
	if len(ok) != 2 || ok[0].Item != 1 || ok[1].Item != 2 {
		t.Errorf("aptos (devem vir ordenados): %+v", ok)
	}
	if len(rej) != 4 {
		t.Fatalf("rejeições = %d: %+v", len(rej), rej)
	}
}

func TestIDOperacaoEstavel(t *testing.T) {
	a, b := IDOperacao("11222333000181", "NF1"), IDOperacao("11222333000181", "NF1")
	if a != b || len(a) != 32 || a == IDOperacao("11222333000181", "NF2") {
		t.Errorf("ids: %s %s", a, b)
	}
}

// ---------- processamento contra o simulador, com contas feitas à mão ----------

func servidorMock(t *testing.T) *rtc.Cliente {
	t.Helper()
	srv := httptest.NewServer(mock.Handler())
	t.Cleanup(srv.Close)
	return rtc.NovoCliente(srv.URL + "/api")
}

func itemCSV(cnpj, doc, data string, n int, ncm, nbs, cst, cc, valor string) ItemEntrada {
	d, _ := parseData(data)
	return ItemEntrada{CNPJ: cnpj, Documento: doc, Data: d, Item: n, NCM: ncm, NBS: nbs, CST: cst, CClassTrib: cc, Base: valor, Linha: n, Bruto: doc}
}

var clienteA = Cliente{CNPJ: "11222333000181", RazaoSocial: "Empresa A", Regime: "Lucro Real", Municipio: 4314902, UF: "RS"}

func TestProcessar2026(t *testing.T) {
	itens := []ItemEntrada{
		itemCSV(clienteA.CNPJ, "NF1", "2026-10-05", 1, "84713012", "", "000", "000001", "1000.00"),
		itemCSV(clienteA.CNPJ, "NF1", "2026-10-05", 2, "10063021", "", "200", "200003", "100.00"),
		itemCSV(clienteA.CNPJ, "NF1", "2026-10-05", 3, "02013000", "", "200", "200035", "80.00"), // REG-011
		itemCSV(clienteA.CNPJ, "NF2", "2026-11-02", 1, "", "113022100", "000", "000001", "2000.00"),
		itemCSV(clienteA.CNPJ, "NF2", "2026-11-02", 2, "09024000", "", "410", "410001", "50.00"),
	}
	r, err := Processar(context.Background(), Config{Calculadora: servidorMock(t), Paralelo: 2}, []Cliente{clienteA}, itens)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Itens) != 4 || len(r.Inconsistencias) != 1 {
		t.Fatalf("itens=%d inconsistências=%d", len(r.Itens), len(r.Inconsistencias))
	}
	inc := r.Inconsistencias[0]
	if inc.Codigo != "REG-011" || inc.Documento != "NF1" || inc.Item != 3 || inc.Sugestao == "" {
		t.Errorf("inconsistência: %+v", inc)
	}
	// NF1 item 1: 1000 × 0,9% = 9,00 CBS e 1000 × 0,1% = 1,00 IBS
	l := r.Itens[0]
	if l.VCBS != 900 || l.VIBS != 100 || l.Carga() != 1000 || l.Competencia != "2026-10" || l.Estado != rtc.EstadoCalculado {
		t.Errorf("item 1: %+v", l)
	}
	// NF1 item 2: redução de 100%
	if l := r.Itens[1]; l.Carga() != 0 || l.PRedAliq != "100.00" {
		t.Errorf("item 2: %+v", l)
	}
	// NF2 item 1: serviço 2000 × 1% = 20,00
	if l := r.Itens[2]; l.Carga() != 2000 || l.NBS != "113022100" || l.Competencia != "2026-11" {
		t.Errorf("item 3: %+v", l)
	}
	// NF2 item 2: imunidade => sem base de cálculo
	if l := r.Itens[3]; l.BaseCalculo != 0 || l.ValorBase != 5000 || l.Carga() != 0 {
		t.Errorf("item imune: %+v", l)
	}
	ex := r.Execucao
	if ex.BaseCalculo != "3100.00" || ex.CBS != "27.00" || ex.IBS != "3.00" || ex.Documentos != 2 {
		t.Errorf("execução: %+v", ex)
	}
	if !strings.Contains(ex.Motor, "SIMULADOR") {
		t.Errorf("deveria marcar o simulador: %q", ex.Motor)
	}
	if ex.Conferencia.Operacoes != 2 || ex.Conferencia.Divergentes != 0 {
		t.Errorf("conferência: %+v", ex.Conferencia)
	}

	// resumos
	rc := ResumirPorCliente(r)
	if len(rc) != 2 || rc[0].Competencia != "2026-10" || rc[0].ItensEnviados != 3 || rc[0].ItensComErro != 1 || rc[0].CBS != 900 {
		t.Errorf("resumo por cliente: %+v", rc)
	}
	if AliquotaEfetiva(1000, 100000) != "1.00" || AliquotaEfetiva(1, 0) != "" || AliquotaEfetiva(18, 3100) != "0.58" {
		t.Error("aliquota efetiva")
	}
}

func TestProcessar2027ExigeAliquotas(t *testing.T) {
	itens := []ItemEntrada{
		itemCSV(clienteA.CNPJ, "NF1", "2027-03-10", 1, "", "122011200", "200", "200028", "1200.00"),
	}
	cfg := Config{Calculadora: servidorMock(t)}

	r, err := Processar(context.Background(), cfg, []Cliente{clienteA}, itens)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Itens) != 0 || len(r.Inconsistencias) != 1 || r.Inconsistencias[0].Codigo != "CONFIG" {
		t.Fatalf("sem alíquotas: %+v", r.Inconsistencias)
	}

	cfg.Aliquotas = map[int]rtc.AliquotasNominais{2027: {CBS: "8.8", IBSEstadual: "0.05", IBSMunicipal: "0.05"}}
	r, err = Processar(context.Background(), cfg, []Cliente{clienteA}, itens)
	if err != nil || len(r.Itens) != 1 {
		t.Fatalf("err=%v itens=%d inc=%+v", err, len(r.Itens), r.Inconsistencias)
	}
	// exemplo da documentação oficial: educação, base 1200,00, redução de 60%
	l := r.Itens[0]
	if l.VCBS != 4224 || l.VIBSUF != 24 || l.VIBSMun != 24 || l.VIBS != 48 || l.Estado != rtc.EstadoCalculoSimulado {
		t.Errorf("item: %+v", l)
	}
	if len(r.Execucao.Avisos) == 0 {
		t.Error("esperava o aviso de dados simulados da calculadora")
	}
}

func TestProcessarOperacaoRecusadaEIndisponivel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"title":"Município inválido","detail":"município não encontrado"}`))
	}))
	defer srv.Close()
	itens := []ItemEntrada{
		itemCSV(clienteA.CNPJ, "NF1", "2026-10-05", 1, "84713012", "", "000", "000001", "10.00"),
		itemCSV(clienteA.CNPJ, "NF1", "2026-10-05", 2, "84713012", "", "000", "000001", "10.00"),
	}
	r, err := Processar(context.Background(), Config{Calculadora: rtc.NovoCliente(srv.URL)}, []Cliente{clienteA}, itens)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Itens) != 0 || len(r.Inconsistencias) != 2 || r.Inconsistencias[0].Codigo != "HTTP-422" ||
		!strings.Contains(r.Inconsistencias[0].Detalhe, "município não encontrado") {
		t.Errorf("%+v", r.Inconsistencias)
	}

	// calculadora fora do ar => REDE
	cli := rtc.NovoCliente("http://127.0.0.1:1")
	cli.MaxTentativas = 1
	r, err = Processar(context.Background(), Config{Calculadora: cli}, []Cliente{clienteA}, itens)
	if err != nil || len(r.Inconsistencias) != 2 || r.Inconsistencias[0].Codigo != "REDE" {
		t.Errorf("err=%v %+v", err, r.Inconsistencias)
	}
}

func TestEscreverSaidas(t *testing.T) {
	cli := Cliente{CNPJ: "11222333000181", RazaoSocial: "=HYPERLINK(\"http://x\")", Regime: "Lucro Real", Municipio: 4314902, UF: "RS"}
	itens := []ItemEntrada{
		itemCSV(cli.CNPJ, "NF1", "2026-10-05", 1, "84713012", "", "000", "000001", "1234.56"),
	}
	r, err := Processar(context.Background(), Config{Calculadora: servidorMock(t)}, []Cliente{cli}, itens)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rej := []Rejeicao{{Arquivo: "itens.csv", Linha: 9, Motivo: "teste", Conteudo: "a;b"}}
	if err := EscreverSaidas(dir, r, rej, Formato{}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"itens_calculados.csv", "inconsistencias.csv", "resumo_por_cliente.csv", "resumo_por_classificacao.csv", "rejeitados.csv", "execucao.json"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("faltou %s", n)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "itens_calculados.csv"))
	s := string(b)
	if !strings.HasPrefix(s, "\ufeffcnpj;razao_social;") {
		t.Errorf("deveria começar com BOM e cabeçalho: %q", s[:30])
	}
	if !strings.Contains(s, ";11.222.333/0001-81;") && !strings.HasPrefix(strings.SplitN(s, "\r\n", 2)[1], "11.222.333/0001-81;") {
		t.Errorf("CNPJ sem máscara: %q", s)
	}
	// 1234,56 × 0,9% = 11,11 (CBS) e × 0,1% = 1,23 (IBS); vírgula decimal
	if !strings.Contains(s, ";1234,56;1234,56;0,90;0,10;0,00;;11,11;1,23;0,00;1,23;0,00;12,34;1,00\r\n") {
		t.Errorf("linha de dados inesperada:\n%s", s)
	}
	if !strings.Contains(s, "'=HYPERLINK") {
		t.Error("texto iniciado por '=' deve ser neutralizado contra injeção de fórmula")
	}
	// separador ponto
	if err := EscreverSaidas(dir, r, nil, Formato{Decimal: '.', Memoria: true}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "itens_calculados.csv"))
	if !strings.Contains(string(b), ";1234.56;1234.56;0.90;") || !strings.Contains(string(b), ";memoria_calculo\r\n") {
		t.Errorf("formato ponto/memória: %q", string(b)[:200])
	}
}

func TestAliquotas(t *testing.T) {
	m, err := LerAliquotas(escrever(t, "a.csv", "ano;cbs;ibs_estadual;ibs_municipal\r\n2027;8,8;0,05;0,05\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	a := m[2027]
	if a.CBS != "8.8" || a.IBSEstadual != "0.05" || a.IBSMunicipal != "0.05" {
		t.Errorf("%+v", a)
	}
	if _, err := LerAliquotas(escrever(t, "b.csv", "ano;cbs;ibs_estadual;ibs_municipal\r\n2026;0,9;0,1;0\r\n")); err == nil {
		t.Error("alíquotas nominais de 2026 devem ser recusadas")
	}
}

func TestArquivosMalformadosNaoQuebram(t *testing.T) {
	cab := "cnpj_cliente;documento;data_fato_gerador;item;ncm;cst;cclasstrib;valor_base\r\n"
	casos := []string{
		cab + cnpjA + ";NF1;2026-10-05;1;10063021;200;200003;\"10,00\r\n", // aspas sem fechar
		cab + "\x00\x01;;;;;;;\r\n",
		cab + "\"\"\"\"\";\"\r\n;;;\r\n",
		cab,
		cab + cnpjA + ";NF1;2026-10-05;1;10063021;200;200003;10,00;coluna;a;mais\r\n",
	}
	for i, c := range casos {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("caso %d: pânico: %v", i, r)
				}
			}()
			if _, _, err := LerItens(escrever(t, "itens.csv", c)); err != nil {
				t.Logf("caso %d: erro de arquivo (ok): %v", i, err)
			}
		}()
	}
}
