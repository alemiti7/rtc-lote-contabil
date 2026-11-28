package rtc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestDecCentavos(t *testing.T) {
	casos := []struct {
		in   Dec
		want Centavos
	}{
		{"247.30", 24730},
		{"0.12", 12},
		{"0", 0},
		{"", 0},
		{"0.005", 1},   // metade para cima
		{"0.004", 0},   //
		{"-0.005", -1}, // simétrico
		{"1200", 120000},
		{"42.2400", 4224},
	}
	for _, c := range casos {
		got, err := c.in.Centavos()
		if err != nil || got != c.want {
			t.Errorf("Dec(%q).Centavos() = %d, %v; quer %d", c.in, got, err, c.want)
		}
	}
	if _, err := Dec("abc").Centavos(); err == nil {
		t.Error("esperava erro para decimal inválido")
	}
}

func TestCentavosString(t *testing.T) {
	if s := Centavos(123456).String(); s != "1234.56" {
		t.Errorf("got %s", s)
	}
	if s := Centavos(-5).String(); s != "-0.05" {
		t.Errorf("got %s", s)
	}
}

func TestDecAceitaNumeroEString(t *testing.T) {
	var v struct {
		A Dec `json:"a"`
		B Dec `json:"b"`
		C Dec `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":"1.50","b":2.25,"c":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != "1.50" || v.B != "2.25" || v.C != "" {
		t.Errorf("got %+v", v)
	}
}

// O fixture é um recorte da saída de teste do repositório oficial da Receita
// (src/test/resources/saidas/Teste_Varios_Itens.json, licença MIT). Garante que
// nossos tipos leem o formato real.
func TestParseRespostaOficial(t *testing.T) {
	dados, err := os.ReadFile("testdata/oficial_varios_itens.json")
	if err != nil {
		t.Fatal(err)
	}
	var r RespostaObs
	if err := json.Unmarshal(dados, &r); err != nil {
		t.Fatal(err)
	}
	por := map[int]Objeto{}
	for _, o := range r.Objetos {
		por[o.NObj] = o
	}

	// Item 1: tributação integral com Imposto Seletivo.
	o1 := por[1]
	if o1.TribCalc == nil || o1.TribCalc.IS == nil || o1.TribCalc.IBSCBS == nil {
		t.Fatalf("item 1 sem grupos: %+v", o1)
	}
	if got := o1.TribCalc.IS.VIS.MustCentavos(); got != 4730 {
		t.Errorf("vIS = %d", got)
	}
	g := o1.TribCalc.IBSCBS.GIBSCBS
	if g.VBC.MustCentavos() != 24730 || g.GCBS.VCBS.MustCentavos() != 2077 || g.VIBS.MustCentavos() != 24 {
		t.Errorf("item 1: vBC=%s vCBS=%s vIBS=%s", g.VBC, g.GCBS.VCBS, g.VIBS)
	}
	if g.GIBSUF.VIBSUF.MustCentavos() != 12 || g.GIBSMun.VIBSMun.MustCentavos() != 12 {
		t.Errorf("IBS UF/Mun: %s / %s", g.GIBSUF.VIBSUF, g.GIBSMun.VIBSMun)
	}

	// Item 27 (cClassTrib 200003): redução de 100%.
	g27 := por[27].TribCalc.IBSCBS.GIBSCBS
	if g27.GCBS.GRed == nil || g27.GCBS.GRed.PRedAliq != "100.00" || g27.GCBS.VCBS.MustCentavos() != 0 {
		t.Errorf("item 27: %+v", g27.GCBS)
	}

	// Item 147 (CST 410, imunidade): sem gIBSCBS.
	if por[147].TribCalc.IBSCBS == nil || por[147].TribCalc.IBSCBS.GIBSCBS != nil {
		t.Errorf("item 147 deveria ter IBSCBS sem gIBSCBS")
	}

	if r.Total == nil || r.Total.TribCalc == nil || r.Total.TribCalc.IBSCBSTot == nil {
		t.Fatal("total ausente")
	}
	tot := r.Total.TribCalc.IBSCBSTot
	if tot.GCBS == nil || tot.GCBS.VCBS.MustCentavos() != 77914 || tot.GIBS == nil || tot.GIBS.VIBS.MustCentavos() != 1029 {
		t.Errorf("totais: %+v", tot)
	}
}

func TestSerializacaoDaOperacao(t *testing.T) {
	op := Operacao{
		ID: "abc", Versao: "1.0.0", DhFatoGerador: "2027-03-10T10:00:00-03:00", Municipio: 4314902, UF: "RS",
		Itens: []ItemOperacao{{
			Numero: 1, NCM: "10063021", CST: "200", CClassTrib: "200003",
			BaseCalculo: "100.00", Quantidade: "20", Unidade: "KG",
			AliquotasNominais: &AliquotasNominais{CBS: "8.8", IBSEstadual: "0.05", IBSMunicipal: "0.05"},
		}},
	}
	b, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	item := m["itens"].([]any)[0].(map[string]any)
	// números JSON, não strings; NBS vazio é omitido
	if _, ok := item["baseCalculo"].(float64); !ok {
		t.Errorf("baseCalculo deveria ser número JSON: %T", item["baseCalculo"])
	}
	if _, existe := item["nbs"]; existe {
		t.Error("nbs vazio não deveria ser enviado")
	}
	an := item["aliquotasNominais"].(map[string]any)
	if an["cbs"].(float64) != 8.8 || an["ibsEstadual"].(float64) != 0.05 {
		t.Errorf("aliquotasNominais: %v", an)
	}
}

func clienteTeste(url string) *Cliente {
	c := NovoCliente(url)
	c.Espera = time.Millisecond
	return c
}

func TestClienteRepeteEmErro5xx(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/calculadora/observabilidade/regime-geral" || r.Method != http.MethodPost {
			t.Errorf("rota inesperada: %s %s", r.Method, r.URL.Path)
		}
		if atomic.AddInt32(&n, 1) < 3 {
			http.Error(w, "indisponível", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set(CabecalhoAvisoSimulado, "alíquotas informadas")
		_, _ = w.Write([]byte(`{"objetos":[{"nObj":1,"estadoItem":"CALCULO_SIMULADO"}]}`))
	}))
	defer srv.Close()

	res, err := clienteTeste(srv.URL+"/api/").CalcularObservabilidade(context.Background(), Operacao{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("tentativas = %d, quer 3", n)
	}
	if res.AvisoSimulado != "alíquotas informadas" || res.Resposta.Objetos[0].EstadoItem != EstadoCalculoSimulado {
		t.Errorf("resultado: %+v", res)
	}
}

func TestClienteNaoRepeteEm422(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"title":"NCM não vinculada","detail":"NCM 02013000 não vinculada","status":422}`))
	}))
	defer srv.Close()

	_, err := clienteTeste(srv.URL).CalcularObservabilidade(context.Background(), Operacao{})
	var e *ErroAPI
	if !errors.As(err, &e) || e.Status != 422 || e.Title != "NCM não vinculada" {
		t.Fatalf("erro = %v", err)
	}
	if n != 1 {
		t.Errorf("422 não deve ser repetido; chamadas = %d", n)
	}
}

func TestClienteRespeitaContexto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := clienteTeste(srv.URL).CalcularObservabilidade(ctx, Operacao{}); err == nil {
		t.Fatal("esperava erro por contexto expirado")
	}
}
