package lote

import (
	"fmt"
	"sort"
	"strings"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// ResumoCliente consolida um cliente em uma competência (AAAA-MM).
type ResumoCliente struct {
	CNPJ, RazaoSocial, Competencia                           string
	Documentos, ItensEnviados, ItensCalculados, ItensComErro int
	ValorBase, BaseCalculo, CBS, IBSUF, IBSMun, IBS, IS      rtc.Centavos
}

// Carga é CBS + IBS + IS.
func (r ResumoCliente) Carga() rtc.Centavos { return r.CBS + r.IBS + r.IS }

// ResumoClassificacao consolida por tratamento tributário (CST x cClassTrib).
type ResumoClassificacao struct {
	Competencia, CST, CClassTrib string
	Itens                        int
	BaseCalculo, CBS, IBS, IS    rtc.Centavos
}

// Carga é CBS + IBS + IS.
func (r ResumoClassificacao) Carga() rtc.Centavos { return r.CBS + r.IBS + r.IS }

// AliquotaEfetiva devolve carga/base em percentual com 2 casas ("0.90"); vazio
// quando a base é zero.
func AliquotaEfetiva(carga, base rtc.Centavos) string {
	if base == 0 {
		return ""
	}
	// carga/base*100 com arredondamento por inteiros (centésimos de ponto percentual)
	num := int64(carga) * 10000
	den := int64(base)
	q := (num*2 + den) / (den * 2)
	return fmt.Sprintf("%d.%02d", q/100, q%100)
}

// ResumirPorCliente agrega por (cliente, competência).
func ResumirPorCliente(r *Resultado) []ResumoCliente {
	type chave struct{ cnpj, comp string }
	m := map[chave]*ResumoCliente{}
	docs := map[chave]map[string]bool{}
	obter := func(cnpj, razao, comp, doc string) *ResumoCliente {
		k := chave{cnpj, comp}
		x := m[k]
		if x == nil {
			x = &ResumoCliente{CNPJ: cnpj, RazaoSocial: razao, Competencia: comp}
			m[k] = x
			docs[k] = map[string]bool{}
		}
		docs[k][doc] = true
		return x
	}
	for _, l := range r.Itens {
		x := obter(l.CNPJ, l.RazaoSocial, l.Competencia, l.Documento)
		x.ItensEnviados++
		x.ItensCalculados++
		x.ValorBase += l.ValorBase
		x.BaseCalculo += l.BaseCalculo
		x.CBS += l.VCBS
		x.IBSUF += l.VIBSUF
		x.IBSMun += l.VIBSMun
		x.IBS += l.VIBS
		x.IS += l.VIS
	}
	for _, i := range r.Inconsistencias {
		x := obter(i.CNPJ, i.RazaoSocial, i.Competencia, i.Documento)
		x.ItensEnviados++
		x.ItensComErro++
	}
	out := make([]ResumoCliente, 0, len(m))
	for k, x := range m {
		x.Documentos = len(docs[k])
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Competencia != out[j].Competencia {
			return out[i].Competencia < out[j].Competencia
		}
		return out[i].CNPJ < out[j].CNPJ
	})
	return out
}

// ResumirPorClassificacao agrega por (competência, CST, cClassTrib).
func ResumirPorClassificacao(r *Resultado) []ResumoClassificacao {
	type chave struct{ comp, cst, cc string }
	m := map[chave]*ResumoClassificacao{}
	for _, l := range r.Itens {
		k := chave{l.Competencia, l.CST, l.CClassTrib}
		x := m[k]
		if x == nil {
			x = &ResumoClassificacao{Competencia: l.Competencia, CST: l.CST, CClassTrib: l.CClassTrib}
			m[k] = x
		}
		x.Itens++
		x.BaseCalculo += l.BaseCalculo
		x.CBS += l.VCBS
		x.IBS += l.VIBS
		x.IS += l.VIS
	}
	out := make([]ResumoClassificacao, 0, len(m))
	for _, x := range m {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Competencia != b.Competencia {
			return a.Competencia < b.Competencia
		}
		return strings.Compare(a.CClassTrib, b.CClassTrib) < 0
	})
	return out
}
