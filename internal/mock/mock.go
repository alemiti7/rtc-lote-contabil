// Package mock implementa um SIMULADOR parcial da calculadora oficial da Receita
// Federal, apenas para demonstrações e testes sem precisar de Java ou Docker.
//
// ATENÇÃO: ele NÃO é a calculadora oficial. Cobre poucos cClassTrib, usa as
// alíquotas de referência de 2026 (CBS 0,9% e IBS 0,1%) e não substitui o motor
// oficial para nenhum fim fiscal. Toda resposta leva o cabeçalho
// "X-Motor: MOCK-DEMONSTRACAO" para que o processador avise o usuário.
package mock

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// Motor é o valor do cabeçalho X-Motor enviado pelo simulador.
const Motor = "MOCK-DEMONSTRACAO"

const rota = "/api/calculadora/observabilidade/regime-geral"

// regra descreve o tratamento de um cClassTrib suportado pelo simulador.
type regra struct {
	reducao  string // percentual de redução de alíquota ("100", "60", "0")
	imune    bool   // sem cálculo de IBS/CBS (CST 410)
	exigeNCM bool   // NCM precisa estar vinculada (vinculosNCM)
	exigeNBS bool   // NBS precisa estar vinculada (vinculosNBS)
}

// Percentuais de redução conferidos com a tabela PERCENTUAL_REDUCAO do repositório oficial.
var regras = map[string]regra{
	"000001": {reducao: "0"},                   // tributação integral
	"200003": {reducao: "100", exigeNCM: true}, // alimentos (Anexo I)
	"200005": {reducao: "100", exigeNCM: true}, // dispositivos médicos p/ administração pública
	"200028": {reducao: "60", exigeNBS: true},  // serviços de educação
	"200030": {reducao: "60", exigeNCM: true},  // dispositivos médicos (Anexo IV)
	"200035": {reducao: "60", exigeNCM: true},  // higiene pessoal e limpeza (Anexo VIII)
	"410001": {imune: true},                    // bonificações
}

// Handler devolve o http.Handler do simulador.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(rota, calcular)
	mux.HandleFunc("/api/diagnostico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(rtc.CabecalhoMotor, Motor)
		_, _ = w.Write([]byte(`{"status":"UP","motor":"` + Motor + `"}`))
	})
	return mux
}

func problema(w http.ResponseWriter, status int, titulo, detalhe string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set(rtc.CabecalhoMotor, Motor)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"title": titulo, "detail": detalhe, "status": status})
}

func calcular(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		problema(w, http.StatusMethodNotAllowed, "Método não permitido", "use POST")
		return
	}
	var op rtc.Operacao
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&op); err != nil {
		problema(w, http.StatusBadRequest, "JSON inválido", err.Error())
		return
	}
	if op.ID == "" || op.Versao == "" || op.Municipio <= 0 || len(op.Itens) == 0 {
		problema(w, http.StatusUnprocessableEntity, "Operação inválida", "id, versao, municipio e itens são obrigatórios")
		return
	}
	data, err := time.Parse(time.RFC3339, op.DhFatoGerador)
	if err != nil {
		problema(w, http.StatusUnprocessableEntity, "Operação inválida", "dhFatoGerador deve estar em RFC 3339")
		return
	}
	ano := data.Year()

	resp := rtc.RespostaObs{}
	var totBC, totCBS, totIBS int64
	algumCalculo := false
	for i, it := range op.Itens {
		obj := calcularItem(i, it, ano)
		if obj.EstadoItem == rtc.EstadoCalculado || obj.EstadoItem == rtc.EstadoCalculoSimulado {
			algumCalculo = true
			if g := obj.TribCalc.IBSCBS.GIBSCBS; g != nil {
				totBC += int64(g.VBC.MustCentavos())
				totCBS += int64(g.GCBS.VCBS.MustCentavos())
				totIBS += int64(g.VIBS.MustCentavos())
			}
		}
		resp.Objetos = append(resp.Objetos, obj)
	}
	if algumCalculo {
		resp.Total = &rtc.Total{TribCalc: &rtc.TotalTribCalc{IBSCBSTot: &rtc.IBSCBSTot{
			VBCIBSCBS: rtc.Dec(rtc.Centavos(totBC).String()),
			GIBS:      &rtc.TotalIBS{VIBS: rtc.Dec(rtc.Centavos(totIBS).String())},
			GCBS:      &rtc.TotalCBS{VCBS: rtc.Dec(rtc.Centavos(totCBS).String())},
		}}}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set(rtc.CabecalhoMotor, Motor)
	if ano >= 2027 {
		w.Header().Set(rtc.CabecalhoAvisoSimulado, "cálculo com alíquotas nominais informadas pelo chamador")
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func erroItem(i int, it rtc.ItemOperacao, code, titulo, campo, detalhe string) rtc.Objeto {
	return rtc.Objeto{
		NObj:       it.Numero,
		EstadoItem: rtc.EstadoInconsistencia,
		Erros: []rtc.Erro{{
			Code: code, Title: titulo, Detail: detalhe,
			Pointer: fmt.Sprintf("#/itens/%d/%s", i, campo),
		}},
	}
}

func temPrefixo(codigo string, prefixos []string) bool {
	for _, p := range prefixos {
		if strings.HasPrefix(codigo, p) {
			return true
		}
	}
	return false
}

func calcularItem(i int, it rtc.ItemOperacao, ano int) rtc.Objeto {
	// Os códigos REG-xxx são os da calculadora oficial; MOCK-xxx são só deste simulador.
	if len(it.CST) != 3 || len(it.CClassTrib) != 6 || it.CClassTrib[:3] != it.CST {
		return erroItem(i, it, "MOCK-001", "CST incompatível com a cClassTrib", "cst",
			fmt.Sprintf("CST %s não corresponde à classificação tributária %s", it.CST, it.CClassTrib))
	}
	rg, ok := regras[it.CClassTrib]
	if !ok {
		return erroItem(i, it, "MOCK-002", "cClassTrib não suportada pelo simulador", "cClassTrib",
			fmt.Sprintf("o simulador cobre apenas %s; use a calculadora oficial para os demais", listaRegras()))
	}
	if it.NCM == "" && it.NBS == "" {
		return erroItem(i, it, "MOCK-003", "NCM ou NBS obrigatória", "ncm", "informe NCM (mercadoria) ou NBS (serviço)")
	}
	if rg.exigeNCM && !temPrefixo(it.NCM, vinculosNCM[it.CClassTrib]) {
		return erroItem(i, it, "REG-011", "NCM não vinculada", "ncm",
			fmt.Sprintf("NCM de código %s não vinculada à Classificação Tributária de código %s (CBS e IBS)", it.NCM, it.CClassTrib))
	}
	if rg.exigeNBS && !temPrefixo(it.NBS, vinculosNBS[it.CClassTrib]) {
		return erroItem(i, it, "MOCK-004", "NBS não vinculada", "nbs",
			fmt.Sprintf("NBS de código %s não vinculada à Classificação Tributária de código %s (CBS e IBS)", it.NBS, it.CClassTrib))
	}
	base, ok := new(big.Rat).SetString(it.BaseCalculo.String())
	if !ok || base.Sign() < 0 {
		return erroItem(i, it, "MOCK-007", "Base de cálculo inválida", "baseCalculo", "informe um valor maior ou igual a zero")
	}

	// Alíquotas: 2026 usa as de referência já cadastradas; 2027+ exige as nominais.
	var pCBS, pUF, pMun string
	if ano < 2027 {
		if it.AliquotasNominais != nil {
			return erroItem(i, it, "MOCK-006", "aliquotasNominais proibido antes de 2027", "aliquotasNominais",
				"em 2026 a calculadora usa as alíquotas de referência cadastradas")
		}
		pCBS, pUF, pMun = "0.9", "0.1", "0"
	} else {
		if it.AliquotasNominais == nil {
			return erroItem(i, it, "MOCK-005", "aliquotasNominais obrigatório a partir de 2027", "aliquotasNominais",
				"informe cbs, ibsEstadual e ibsMunicipal")
		}
		pCBS, pUF, pMun = it.AliquotasNominais.CBS.String(), it.AliquotasNominais.IBSEstadual.String(), it.AliquotasNominais.IBSMunicipal.String()
	}

	estado := rtc.EstadoCalculado
	if ano >= 2027 {
		estado = rtc.EstadoCalculoSimulado
	}
	trib := &rtc.GrupoIBSCBS{CST: it.CST, CClassTrib: it.CClassTrib}
	if rg.imune {
		return rtc.Objeto{NObj: it.Numero, EstadoItem: estado, TribCalc: &rtc.TribCalc{IBSCBS: trib}}
	}

	baseCent := new(big.Rat).Mul(base, big.NewRat(100, 1))
	baseDec := rtc.Dec(rtc.ArredondarCentavos(baseCent).String())
	red, _ := new(big.Rat).SetString(rg.reducao)
	fator := new(big.Rat).Sub(big.NewRat(100, 1), red) // (100 - redução)

	calc := func(pStr string) (pEfet *big.Rat, valor rtc.Centavos, p *big.Rat) {
		p, okp := new(big.Rat).SetString(pStr)
		if !okp {
			p = new(big.Rat)
		}
		pEfet = new(big.Rat).Mul(p, fator)
		pEfet.Quo(pEfet, big.NewRat(100, 1))
		v := new(big.Rat).Mul(baseCent, pEfet)
		v.Quo(v, big.NewRat(100, 1))
		return pEfet, rtc.ArredondarCentavos(v), p
	}
	gred := func(pEfet *big.Rat) *rtc.GRed {
		if rg.reducao == "0" {
			return nil
		}
		return &rtc.GRed{PRedAliq: rtc.Dec(red.FloatString(2)), PAliqEfet: rtc.Dec(fmtPct(pEfet))}
	}

	eCBS, vCBS, p1 := calc(pCBS)
	eUF, vUF, p2 := calc(pUF)
	eMun, vMun, p3 := calc(pMun)
	memoria := "Simulação didática (MOCK) — não é a memória de cálculo oficial."

	trib.GIBSCBS = &rtc.GIBSCBS{
		VBC:     baseDec,
		GIBSUF:  &rtc.GIBSUF{PIBSUF: rtc.Dec(fmtPct(p2)), GRed: gred(eUF), VIBSUF: rtc.Dec(vUF.String()), Memoria: memoria},
		GIBSMun: &rtc.GIBSMun{PIBSMun: rtc.Dec(fmtPct(p3)), GRed: gred(eMun), VIBSMun: rtc.Dec(vMun.String()), Memoria: memoria},
		VIBS:    rtc.Dec((vUF + vMun).String()),
		GCBS:    &rtc.GCBS{PCBS: rtc.Dec(fmtPct(p1)), GRed: gred(eCBS), VCBS: rtc.Dec(vCBS.String()), Memoria: memoria},
	}
	return rtc.Objeto{NObj: it.Numero, EstadoItem: estado, TribCalc: &rtc.TribCalc{IBSCBS: trib}}
}

// fmtPct formata um percentual com no mínimo 2 e no máximo 4 casas.
func fmtPct(r *big.Rat) string {
	s := r.FloatString(4)
	for strings.HasSuffix(s, "0") && len(s)-strings.Index(s, ".") > 3 {
		s = s[:len(s)-1]
	}
	return s
}

func listaRegras() string {
	var cs []string
	for k := range regras {
		cs = append(cs, k)
	}
	// ordenação simples e estável
	for i := range cs {
		for j := i + 1; j < len(cs); j++ {
			if cs[j] < cs[i] {
				cs[i], cs[j] = cs[j], cs[i]
			}
		}
	}
	return strings.Join(cs, ", ")
}
