package lote

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Cliente é uma empresa atendida pelo escritório contábil.
type Cliente struct {
	CNPJ        string // normalizado, sem máscara
	RazaoSocial string
	Regime      string
	Municipio   int64 // código IBGE
	UF          string
}

// ForaDoEscopo indica clientes que esta calculadora (regime geral) não atende:
// o Simples Nacional tem calculadora própria.
func (c Cliente) ForaDoEscopo() bool {
	return strings.Contains(strings.ToLower(c.Regime), "simples")
}

// ItemEntrada é uma linha válida de itens.csv.
type ItemEntrada struct {
	Linha      int
	CNPJ       string
	Documento  string
	Data       time.Time
	Item       int
	NCM        string
	NBS        string
	Descricao  string
	CST        string
	CClassTrib string
	Base       string // decimal com 2 casas, ponto decimal
	Quantidade string // decimal sem zeros finais, ou vazio
	Unidade    string
	Bruto      string // linha original do CSV, para o relatório de rejeições
}

// Rejeicao descreve uma linha de entrada que não foi enviada à calculadora.
type Rejeicao struct {
	Arquivo  string
	Linha    int
	Motivo   string
	Conteudo string
}

// tabela é um CSV lido: cabeçalho normalizado e linhas.
type tabela struct {
	arquivo string
	col     map[string]int
	linhas  []linhaCSV
}

type linhaCSV struct {
	n      int // número da linha no arquivo
	campos []string
	bruta  string
	erro   string // preenchido quando a linha não pôde ser lida
}

func (l linhaCSV) get(t *tabela, nome string) string {
	i, ok := t.col[nome]
	if !ok || i >= len(l.campos) {
		return ""
	}
	return strings.TrimSpace(l.campos[i])
}

func normalizarCabecalho(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff")))
	s = strings.NewReplacer(" ", "_", "-", "_", "á", "a", "ã", "a", "â", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c").Replace(s)
	return s
}

// decodificar devolve UTF-8. Arquivos salvos pelo Excel como "CSV (separado por
// vírgulas)" vêm em Windows-1252; nesse caso convertemos (Latin-1 cobre os
// acentos do português).
func decodificar(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func detectarSeparador(texto string) rune {
	primeira := texto
	if i := strings.IndexAny(texto, "\r\n"); i >= 0 {
		primeira = texto[:i]
	}
	if strings.Count(primeira, ";") >= strings.Count(primeira, ",") && strings.Contains(primeira, ";") {
		return ';'
	}
	if strings.Contains(primeira, "\t") && !strings.Contains(primeira, ",") {
		return '\t'
	}
	return ','
}

func lerTabela(caminho string, obrigatorias ...string) (*tabela, error) {
	dados, err := os.ReadFile(caminho)
	if err != nil {
		return nil, err
	}
	texto := decodificar(dados)
	r := csv.NewReader(strings.NewReader(texto))
	r.Comma = detectarSeparador(texto)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true

	t := &tabela{arquivo: caminho, col: map[string]int{}}
	cab, err := r.Read()
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: arquivo vazio", caminho)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", caminho, err)
	}
	for i, c := range cab {
		t.col[normalizarCabecalho(c)] = i
	}
	var faltam []string
	for _, o := range obrigatorias {
		if _, ok := t.col[o]; !ok {
			faltam = append(faltam, o)
		}
	}
	if len(faltam) > 0 {
		return nil, fmt.Errorf("%s: faltam as colunas %s (cabeçalho encontrado: %s)", caminho, strings.Join(faltam, ", "), strings.Join(cab, ";"))
	}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Linha malformada (aspas, etc.): registra e segue para a próxima.
			n := 0
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				n = pe.StartLine
			}
			t.linhas = append(t.linhas, linhaCSV{n: n, bruta: "(linha ilegível)", erro: "linha ilegível: " + err.Error()})
			continue
		}
		linha, _ := r.FieldPos(0)
		vazia := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				vazia = false
			}
		}
		if vazia {
			continue
		}
		t.linhas = append(t.linhas, linhaCSV{n: linha, campos: rec, bruta: strings.Join(rec, ";")})
	}
	return t, nil
}

// LerClientes lê clientes.csv (colunas: cnpj, razao_social, regime,
// municipio_ibge, uf).
func LerClientes(caminho string) ([]Cliente, []Rejeicao, error) {
	t, err := lerTabela(caminho, "cnpj", "razao_social", "regime", "municipio_ibge", "uf")
	if err != nil {
		return nil, nil, err
	}
	var out []Cliente
	var rej []Rejeicao
	vistos := map[string]bool{}
	for _, l := range t.linhas {
		rejeitar := func(m string) {
			rej = append(rej, Rejeicao{Arquivo: "clientes.csv", Linha: l.n, Motivo: m, Conteudo: l.bruta})
		}
		if l.erro != "" {
			rejeitar(l.erro)
			continue
		}
		cnpj, err := NormalizarCNPJ(l.get(t, "cnpj"))
		if err != nil {
			rejeitar(err.Error())
			continue
		}
		if vistos[cnpj] {
			rejeitar("CNPJ duplicado em clientes.csv")
			continue
		}
		mun, err := strconv.ParseInt(l.get(t, "municipio_ibge"), 10, 64)
		if err != nil || mun < 1000000 || mun > 9999999 {
			rejeitar("municipio_ibge deve ter 7 dígitos")
			continue
		}
		uf := strings.ToUpper(l.get(t, "uf"))
		if len(uf) != 2 {
			rejeitar("uf deve ter 2 letras")
			continue
		}
		if l.get(t, "razao_social") == "" {
			rejeitar("razao_social vazia")
			continue
		}
		vistos[cnpj] = true
		out = append(out, Cliente{CNPJ: cnpj, RazaoSocial: l.get(t, "razao_social"), Regime: l.get(t, "regime"), Municipio: mun, UF: uf})
	}
	return out, rej, nil
}

func soDigitos(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func parseData(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", "02/01/2006"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("data inválida %q (use AAAA-MM-DD ou DD/MM/AAAA)", s)
}

// LerItens lê itens.csv. Colunas obrigatórias: cnpj_cliente, documento,
// data_fato_gerador, item, cst, cclasstrib, valor_base. Para a classificação do
// produto é preciso ao menos uma das colunas ncm ou nbs. Opcionais: descricao,
// quantidade, unidade. Linhas inválidas vão para a lista de rejeições.
func LerItens(caminho string) ([]ItemEntrada, []Rejeicao, error) {
	t, err := lerTabela(caminho, "cnpj_cliente", "documento", "data_fato_gerador", "item", "cst", "cclasstrib", "valor_base")
	if err != nil {
		return nil, nil, err
	}
	_, temNCM := t.col["ncm"]
	_, temNBS := t.col["nbs"]
	if !temNCM && !temNBS {
		return nil, nil, fmt.Errorf("%s: informe ao menos uma das colunas ncm ou nbs", caminho)
	}

	var out []ItemEntrada
	var rej []Rejeicao
	for _, l := range t.linhas {
		it, motivo := converterItem(t, l)
		if motivo != "" {
			rej = append(rej, Rejeicao{Arquivo: "itens.csv", Linha: l.n, Motivo: motivo, Conteudo: l.bruta})
			continue
		}
		out = append(out, it)
	}
	return out, rej, nil
}

func converterItem(t *tabela, l linhaCSV) (ItemEntrada, string) {
	var it ItemEntrada
	it.Linha = l.n
	it.Bruto = l.bruta
	if l.erro != "" {
		return it, l.erro
	}

	cnpj, err := NormalizarCNPJ(l.get(t, "cnpj_cliente"))
	if err != nil {
		return it, "cnpj_cliente: " + err.Error()
	}
	it.CNPJ = cnpj

	it.Documento = l.get(t, "documento")
	if it.Documento == "" {
		return it, "documento vazio"
	}
	if it.Data, err = parseData(l.get(t, "data_fato_gerador")); err != nil {
		return it, err.Error()
	}
	if it.Item, err = strconv.Atoi(l.get(t, "item")); err != nil || it.Item < 1 || it.Item > 9999999 {
		return it, "item deve ser um inteiro entre 1 e 9999999"
	}

	ncm := soDigitos(l.get(t, "ncm"))
	nbs := soDigitos(l.get(t, "nbs"))
	switch {
	case ncm != "" && nbs != "":
		return it, "informe NCM (mercadoria) ou NBS (serviço), não os dois"
	case ncm == "" && nbs == "":
		return it, "informe NCM (mercadoria) ou NBS (serviço)"
	case ncm != "" && len(ncm) != 8:
		return it, fmt.Sprintf("NCM deve ter 8 dígitos (tem %d)", len(ncm))
	case nbs != "" && len(nbs) != 9:
		return it, fmt.Sprintf("NBS deve ter 9 dígitos (tem %d)", len(nbs))
	}
	it.NCM, it.NBS = ncm, nbs

	it.CST = l.get(t, "cst")
	if len(it.CST) != 3 || soDigitos(it.CST) != it.CST {
		return it, "CST deve ter 3 dígitos"
	}
	it.CClassTrib = l.get(t, "cclasstrib")
	if len(it.CClassTrib) != 6 || soDigitos(it.CClassTrib) != it.CClassTrib {
		return it, "cClassTrib deve ter 6 dígitos"
	}

	base, err := ParseDecimal(l.get(t, "valor_base"))
	if err != nil {
		return it, "valor_base: " + err.Error()
	}
	if base.Sign() < 0 {
		return it, "valor_base não pode ser negativo"
	}
	if it.Base, err = FormatarCasas(base, 2); err != nil {
		return it, "valor_base: " + err.Error()
	}

	if q := l.get(t, "quantidade"); q != "" {
		qr, err := ParseDecimal(q)
		if err != nil || qr.Sign() < 0 {
			return it, "quantidade inválida"
		}
		s, err := FormatarCasas(qr, 4)
		if err != nil {
			return it, "quantidade: " + err.Error()
		}
		it.Quantidade = SemZerosFinais(s)
	}
	it.Unidade = strings.ToUpper(l.get(t, "unidade"))
	if it.Quantidade != "" && it.Unidade == "" {
		return it, "informe a unidade quando houver quantidade"
	}
	it.Descricao = l.get(t, "descricao")
	return it, ""
}

// Validar cruza os itens com os clientes: cliente cadastrado e dentro do
// escopo, item duplicado e documento com datas divergentes. Devolve os itens
// aptos, ordenados por CNPJ, documento e item, e as rejeições.
func Validar(clientes []Cliente, itens []ItemEntrada) ([]ItemEntrada, []Rejeicao) {
	por := map[string]Cliente{}
	for _, c := range clientes {
		por[c.CNPJ] = c
	}
	var aptos []ItemEntrada
	var rej []Rejeicao
	rejeitar := func(it ItemEntrada, m string) {
		rej = append(rej, Rejeicao{Arquivo: "itens.csv", Linha: it.Linha, Motivo: m,
			Conteudo: it.Bruto})
	}

	sorted := append([]ItemEntrada(nil), itens...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.CNPJ != b.CNPJ {
			return a.CNPJ < b.CNPJ
		}
		if a.Documento != b.Documento {
			return a.Documento < b.Documento
		}
		return a.Item < b.Item
	})

	type chave struct {
		cnpj, doc string
		item      int
	}
	vistos := map[chave]bool{}
	dataDoc := map[[2]string]time.Time{}
	for _, it := range sorted {
		c, existe := por[it.CNPJ]
		switch {
		case !existe:
			rejeitar(it, "cliente "+FormatarCNPJ(it.CNPJ)+" não está em clientes.csv")
			continue
		case c.ForaDoEscopo():
			rejeitar(it, "cliente do "+c.Regime+": fora do escopo do regime geral (use a calculadora do Simples Nacional)")
			continue
		}
		k := chave{it.CNPJ, it.Documento, it.Item}
		if vistos[k] {
			rejeitar(it, "item duplicado no mesmo documento")
			continue
		}
		dk := [2]string{it.CNPJ, it.Documento}
		if d, visto := dataDoc[dk]; visto && !d.Equal(it.Data) {
			rejeitar(it, "data do fato gerador diferente da dos demais itens do documento")
			continue
		}
		dataDoc[dk] = it.Data
		vistos[k] = true
		aptos = append(aptos, it)
	}
	// Rejeições em ordem de linha do arquivo, para leitura natural.
	sort.SliceStable(rej, func(i, j int) bool { return rej[i].Linha < rej[j].Linha })
	return aptos, rej
}
