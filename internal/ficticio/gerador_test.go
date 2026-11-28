package ficticio

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/alemiti7/rtc-lote-contabil/internal/lote"
	"github.com/alemiti7/rtc-lote-contabil/internal/mock"
	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

func TestDeterministico(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if _, err := Gerar(a, Opcoes{Semente: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := Gerar(b, Opcoes{Semente: 7}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"clientes.csv", "itens.csv"} {
		x, _ := os.ReadFile(filepath.Join(a, n))
		y, _ := os.ReadFile(filepath.Join(b, n))
		if string(x) != string(y) {
			t.Errorf("%s difere entre execuções com a mesma semente", n)
		}
	}
	c := t.TempDir()
	_, _ = Gerar(c, Opcoes{Semente: 8})
	x, _ := os.ReadFile(filepath.Join(a, "itens.csv"))
	y, _ := os.ReadFile(filepath.Join(c, "itens.csv"))
	if string(x) == string(y) {
		t.Error("sementes diferentes deveriam gerar dados diferentes")
	}
}

// Fecha o ciclo: os dados fictícios devem ser lidos sem surpresas, e a única fonte
// de inconsistência deve ser a que o gerador plantou de propósito.
func TestDadosGeradosFecham(t *testing.T) {
	dir := t.TempDir()
	rs, err := Gerar(dir, Opcoes{Semente: 42, TaxaErros: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	clientes, rejC, err := lote.LerClientes(filepath.Join(dir, "clientes.csv"))
	if err != nil || len(rejC) != 0 || len(clientes) != rs.Clientes {
		t.Fatalf("clientes: err=%v rej=%v n=%d", err, rejC, len(clientes))
	}
	lidos, rejL, err := lote.LerItens(filepath.Join(dir, "itens.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rejL) != rs.LinhasInvalidas {
		t.Errorf("rejeitadas na leitura = %d, gerador plantou %d", len(rejL), rs.LinhasInvalidas)
	}
	itens, rejV := lote.Validar(clientes, lidos)
	if len(rejV) != 1 { // o cliente do Simples Nacional
		t.Errorf("rejeições de validação = %d, quer 1 (Simples Nacional): %+v", len(rejV), rejV)
	}

	srv := httptest.NewServer(mock.Handler())
	defer srv.Close()
	r, err := lote.Processar(context.Background(), lote.Config{Calculadora: rtc.NovoCliente(srv.URL + "/api")}, clientes, itens)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Inconsistencias) != rs.ItensComErroFiscal {
		for _, i := range r.Inconsistencias {
			t.Logf("%s %s item %d: %s %s", i.CNPJ, i.Documento, i.Item, i.Codigo, i.Detalhe)
		}
		t.Fatalf("inconsistências = %d, o gerador plantou %d", len(r.Inconsistencias), rs.ItensComErroFiscal)
	}
	if len(r.Itens)+len(r.Inconsistencias) != len(itens) {
		t.Errorf("itens que entraram (%d) != calculados+inconsistentes (%d)", len(itens), len(r.Itens)+len(r.Inconsistencias))
	}
}

func TestCNPJsGeradosSaoValidos(t *testing.T) {
	for _, e := range empresas {
		if _, err := lote.NormalizarCNPJ(cnpjDe(e)); err != nil {
			t.Errorf("%s: %v", e.razao, err)
		}
	}
}

func TestCompetenciaInvalida(t *testing.T) {
	if _, err := Gerar(t.TempDir(), Opcoes{Competencia: "outubro"}); err == nil {
		t.Error("esperava erro")
	}
}
