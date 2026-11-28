package mock

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

func chamar(t *testing.T, op rtc.Operacao) *rtc.Resultado {
	t.Helper()
	srv := httptest.NewServer(Handler())
	defer srv.Close()
	res, err := rtc.NovoCliente(srv.URL+"/api").CalcularObservabilidade(context.Background(), op)
	if err != nil {
		t.Fatal(err)
	}
	if res.Motor != Motor {
		t.Errorf("cabeçalho X-Motor = %q", res.Motor)
	}
	return res
}

func op(ano string, itens ...rtc.ItemOperacao) rtc.Operacao {
	return rtc.Operacao{ID: "x", Versao: "1.0.0", DhFatoGerador: ano + "-03-10T10:00:00-03:00", Municipio: 4314902, UF: "RS", Itens: itens}
}

// 2026: CBS 0,9% e IBS 0,1% (alíquotas de referência), contas feitas à mão.
func TestCalculo2026(t *testing.T) {
	res := chamar(t, op("2026",
		rtc.ItemOperacao{Numero: 1, NCM: "84713012", CST: "000", CClassTrib: "000001", BaseCalculo: "1000.00"},
		rtc.ItemOperacao{Numero: 2, NCM: "10063021", CST: "200", CClassTrib: "200003", BaseCalculo: "100.00"},
		rtc.ItemOperacao{Numero: 3, NCM: "34011190", CST: "200", CClassTrib: "200035", BaseCalculo: "500.00"},
		rtc.ItemOperacao{Numero: 4, NCM: "09024000", CST: "410", CClassTrib: "410001", BaseCalculo: "50.00"},
	))
	o := res.Resposta.Objetos
	if len(o) != 4 {
		t.Fatalf("objetos = %d", len(o))
	}
	for _, x := range o {
		if x.EstadoItem != rtc.EstadoCalculado {
			t.Errorf("item %d estado %s (%v)", x.NObj, x.EstadoItem, x.Erros)
		}
	}
	// item 1: 1000 × 0,9% = 9,00 CBS; 1000 × 0,1% = 1,00 IBS-UF; município 0
	g := o[0].TribCalc.IBSCBS.GIBSCBS
	if g.GCBS.VCBS != "9.00" || g.GIBSUF.VIBSUF != "1.00" || g.GIBSMun.VIBSMun != "0.00" || g.VIBS != "1.00" || g.GCBS.GRed != nil {
		t.Errorf("item 1: %+v cbs=%+v uf=%+v", g, g.GCBS, g.GIBSUF)
	}
	// item 2: redução de 100% => tudo zero
	g = o[1].TribCalc.IBSCBS.GIBSCBS
	if g.GCBS.VCBS != "0.00" || g.VIBS != "0.00" || g.GCBS.GRed.PRedAliq != "100.00" {
		t.Errorf("item 2: %+v", g.GCBS)
	}
	// item 3: redução de 60% => CBS 500 × 0,36% = 1,80; IBS 500 × 0,04% = 0,20
	g = o[2].TribCalc.IBSCBS.GIBSCBS
	if g.GCBS.VCBS != "1.80" || g.VIBS != "0.20" || g.GCBS.GRed.PAliqEfet != "0.36" {
		t.Errorf("item 3: cbs=%+v ibs=%s", g.GCBS, g.VIBS)
	}
	// item 4: imunidade => sem gIBSCBS
	if o[3].TribCalc.IBSCBS.GIBSCBS != nil {
		t.Error("item 4 não deveria ter gIBSCBS")
	}
	tot := res.Resposta.Total.TribCalc.IBSCBSTot
	if tot.GCBS.VCBS != "10.80" || tot.GIBS.VIBS != "1.20" || tot.VBCIBSCBS != "1600.00" {
		t.Errorf("totais: cbs=%s ibs=%s bc=%s", tot.GCBS.VCBS, tot.GIBS.VIBS, tot.VBCIBSCBS)
	}
}

// 2027 reproduz os números do exemplo da documentação oficial (item de educação:
// base 1200,00, redução 60% => IBS 0,24 + 0,24 e CBS 42,24).
func TestCalculo2027ReproduzExemploOficial(t *testing.T) {
	al := &rtc.AliquotasNominais{CBS: "8.8", IBSEstadual: "0.05", IBSMunicipal: "0.05"}
	res := chamar(t, op("2027",
		rtc.ItemOperacao{Numero: 3, NBS: "122011200", CST: "200", CClassTrib: "200028", BaseCalculo: "1200.00", AliquotasNominais: al},
		rtc.ItemOperacao{Numero: 4, NCM: "02013000", CST: "200", CClassTrib: "200035", BaseCalculo: "80.00", AliquotasNominais: al},
	))
	o := res.Resposta.Objetos
	if o[0].EstadoItem != rtc.EstadoCalculoSimulado {
		t.Fatalf("estado = %s", o[0].EstadoItem)
	}
	g := o[0].TribCalc.IBSCBS.GIBSCBS
	if g.VBC != "1200.00" || g.GIBSUF.VIBSUF != "0.24" || g.GIBSMun.VIBSMun != "0.24" || g.VIBS != "0.48" ||
		g.GCBS.VCBS != "42.24" || g.GCBS.PCBS != "8.80" || g.GCBS.GRed.PRedAliq != "60.00" ||
		g.GCBS.GRed.PAliqEfet != "3.52" || g.GIBSUF.GRed.PAliqEfet != "0.02" {
		t.Errorf("diverge do exemplo oficial: %+v / %+v", g, g.GCBS)
	}
	if res.AvisoSimulado == "" {
		t.Error("esperava aviso de dados simulados em 2027")
	}
	// item 4 do exemplo oficial: NCM 02013000 não vinculada à 200035 => REG-011
	if o[1].EstadoItem != rtc.EstadoInconsistencia || len(o[1].Erros) != 1 || o[1].Erros[0].Code != "REG-011" ||
		o[1].Erros[0].Detail != "NCM de código 02013000 não vinculada à Classificação Tributária de código 200035 (CBS e IBS)" {
		t.Errorf("item 4: %+v", o[1])
	}
	// o total soma apenas itens calculados
	if res.Resposta.Total.TribCalc.IBSCBSTot.GCBS.VCBS != "42.24" {
		t.Errorf("total cbs = %s", res.Resposta.Total.TribCalc.IBSCBSTot.GCBS.VCBS)
	}
}

func TestRegrasDeAliquotasNominais(t *testing.T) {
	al := &rtc.AliquotasNominais{CBS: "8.8", IBSEstadual: "0.05", IBSMunicipal: "0.05"}
	item := func(a *rtc.AliquotasNominais) rtc.ItemOperacao {
		return rtc.ItemOperacao{Numero: 1, NCM: "84713012", CST: "000", CClassTrib: "000001", BaseCalculo: "10.00", AliquotasNominais: a}
	}
	if o := chamar(t, op("2026", item(al))).Resposta.Objetos[0]; o.EstadoItem != rtc.EstadoInconsistencia {
		t.Errorf("2026 com aliquotasNominais deveria ser recusado: %s", o.EstadoItem)
	}
	if o := chamar(t, op("2027", item(nil))).Resposta.Objetos[0]; o.EstadoItem != rtc.EstadoInconsistencia {
		t.Errorf("2027 sem aliquotasNominais deveria ser recusado: %s", o.EstadoItem)
	}
}

func TestOperacaoInvalidaVira422(t *testing.T) {
	srv := httptest.NewServer(Handler())
	defer srv.Close()
	_, err := rtc.NovoCliente(srv.URL+"/api").CalcularObservabilidade(context.Background(), rtc.Operacao{ID: "x"})
	e, ok := err.(*rtc.ErroAPI)
	if !ok || e.Status != 422 {
		t.Fatalf("erro = %#v", err)
	}
}

func TestCSTIncompativelEClassificacaoDesconhecida(t *testing.T) {
	res := chamar(t, op("2026",
		rtc.ItemOperacao{Numero: 1, NCM: "84713012", CST: "200", CClassTrib: "000001", BaseCalculo: "10.00"},
		rtc.ItemOperacao{Numero: 2, NCM: "84713012", CST: "000", CClassTrib: "999999", BaseCalculo: "10.00"},
	))
	for _, o := range res.Resposta.Objetos {
		if o.EstadoItem != rtc.EstadoInconsistencia || len(o.Erros) == 0 {
			t.Errorf("item %d: %+v", o.NObj, o)
		}
	}
}
