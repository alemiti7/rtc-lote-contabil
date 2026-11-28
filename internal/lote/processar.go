package lote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// Config reúne as dependências e opções do processamento.
type Config struct {
	Calculadora *rtc.Cliente
	Paralelo    int                           // requisições simultâneas (padrão 4)
	Aliquotas   map[int]rtc.AliquotasNominais // alíquotas nominais por ano (2027+)
	// Progresso é chamado (de forma serializada) a cada operação concluída.
	Progresso func(feitas, total int)
}

// LinhaItem é um item calculado, pronto para virar linha de CSV.
type LinhaItem struct {
	CNPJ, RazaoSocial, Competencia, Documento string
	Item                                      int
	NCM, NBS, Descricao, CST, CClassTrib      string
	Estado                                    string
	ValorBase                                 rtc.Centavos // valor informado no CSV
	BaseCalculo                               rtc.Centavos // vBC devolvido pela calculadora
	PCBS, PIBSUF, PIBSMun, PRedAliq           string
	VCBS, VIBSUF, VIBSMun, VIBS, VIS          rtc.Centavos
	Memoria                                   string
}

// Carga é o total de tributos do item (CBS + IBS + IS).
func (l LinhaItem) Carga() rtc.Centavos { return l.VCBS + l.VIBS + l.VIS }

// Inconsistencia é um item que a calculadora não conseguiu calcular.
type Inconsistencia struct {
	CNPJ, RazaoSocial, Competencia, Documento string
	Item                                      int
	NCM, NBS, CST, CClassTrib                 string
	Codigo, Titulo, Detalhe, Sugestao         string
}

// Conferencia compara a soma dos itens com o total devolvido pela calculadora.
type Conferencia struct {
	Operacoes   int      `json:"operacoesConferidas"`
	Divergentes int      `json:"operacoesDivergentes"`
	Detalhes    []string `json:"detalhes,omitempty"`
}

// Execucao documenta a rodada para auditoria.
type Execucao struct {
	GeradoEm        time.Time   `json:"geradoEm"`
	Ferramenta      string      `json:"ferramenta"`
	URL             string      `json:"urlCalculadora"`
	Motor           string      `json:"motor"`
	Avisos          []string    `json:"avisos,omitempty"`
	Clientes        int         `json:"clientes"`
	ItensLidos      int         `json:"linhasDeItensLidas"`
	ItensRejeitados int         `json:"linhasRejeitadas"`
	Documentos      int         `json:"documentosEnviados"`
	ItensCalculados int         `json:"itensCalculados"`
	ItensComErro    int         `json:"itensComInconsistencia"`
	BaseCalculo     string      `json:"totalBaseCalculo"`
	CBS             string      `json:"totalCBS"`
	IBS             string      `json:"totalIBS"`
	IS              string      `json:"totalIS"`
	Conferencia     Conferencia `json:"conferenciaComTotaisDaCalculadora"`
	DuracaoSeg      float64     `json:"duracaoSegundos"`
}

// Resultado é o produto do processamento.
type Resultado struct {
	Itens           []LinhaItem
	Inconsistencias []Inconsistencia
	Execucao        Execucao
}

type operacao struct {
	cliente Cliente
	doc     string
	itens   []ItemEntrada
	req     rtc.Operacao
	pulada  string // motivo, quando não foi enviada
}

type retorno struct {
	res *rtc.Resultado
	err error
}

// IDOperacao gera um identificador estável de 32 caracteres hexadecimais para
// (CNPJ, documento): reprocessar o mesmo documento envia o mesmo id.
func IDOperacao(cnpj, documento string) string {
	h := sha256.Sum256([]byte(cnpj + "|" + documento))
	return hex.EncodeToString(h[:16])
}

func competencia(it ItemEntrada) string { return it.Data.Format("2006-01") }

func montarOperacoes(clientes []Cliente, itens []ItemEntrada, aliq map[int]rtc.AliquotasNominais) []*operacao {
	por := map[string]Cliente{}
	for _, c := range clientes {
		por[c.CNPJ] = c
	}
	var ops []*operacao
	idx := map[[2]string]*operacao{}
	for _, it := range itens { // já ordenados por Validar
		k := [2]string{it.CNPJ, it.Documento}
		o := idx[k]
		if o == nil {
			c := por[it.CNPJ]
			o = &operacao{cliente: c, doc: it.Documento}
			o.req = rtc.Operacao{
				ID:            IDOperacao(it.CNPJ, it.Documento),
				Versao:        "1.0.0",
				DhFatoGerador: it.Data.Format("2006-01-02") + "T12:00:00-03:00",
				Municipio:     c.Municipio,
				UF:            c.UF,
			}
			idx[k] = o
			ops = append(ops, o)
		}
		o.itens = append(o.itens, it)

		item := rtc.ItemOperacao{
			Numero:      it.Item,
			NCM:         it.NCM,
			NBS:         it.NBS,
			CST:         it.CST,
			CClassTrib:  it.CClassTrib,
			BaseCalculo: jsonNumber(it.Base),
			Unidade:     it.Unidade,
		}
		if it.Quantidade != "" {
			item.Quantidade = jsonNumber(it.Quantidade)
		}
		if ano := it.Data.Year(); ano >= 2027 {
			if a, ok := aliq[ano]; ok {
				aa := a
				item.AliquotasNominais = &aa
			} else if o.pulada == "" {
				o.pulada = fmt.Sprintf("alíquotas nominais de %d não informadas (use -aliquotas)", ano)
			}
		}
		o.req.Itens = append(o.req.Itens, item)
	}
	return ops
}

// Processar envia cada documento à calculadora e consolida o resultado.
func Processar(ctx context.Context, cfg Config, clientes []Cliente, itens []ItemEntrada) (*Resultado, error) {
	if cfg.Calculadora == nil {
		return nil, errors.New("calculadora não configurada")
	}
	paralelo := cfg.Paralelo
	if paralelo < 1 {
		paralelo = 4
	}
	inicio := time.Now()
	ops := montarOperacoes(clientes, itens, cfg.Aliquotas)
	rets := make([]retorno, len(ops))

	var feitas int32
	var mu sync.Mutex
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < paralelo; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ops[i].pulada == "" {
					if ctx.Err() != nil {
						rets[i] = retorno{err: ctx.Err()}
					} else {
						res, err := cfg.Calculadora.CalcularObservabilidade(ctx, ops[i].req)
						rets[i] = retorno{res: res, err: err}
					}
				}
				n := int(atomic.AddInt32(&feitas, 1))
				if cfg.Progresso != nil {
					mu.Lock()
					cfg.Progresso(n, len(ops))
					mu.Unlock()
				}
			}
		}()
	}
	for i := range ops {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r := &Resultado{}
	avisos := map[string]bool{}
	simulador := false
	for i, o := range ops {
		consolidar(r, o, rets[i], avisos, &simulador)
	}

	ex := &r.Execucao
	ex.GeradoEm = time.Now()
	ex.Ferramenta = "rtc-lote"
	ex.URL = cfg.Calculadora.BaseURL
	ex.Motor = "calculadora sem marca de simulador (confirme que é o motor oficial)"
	if simulador {
		ex.Motor = "SIMULADOR DE DEMONSTRAÇÃO — valores sem validade fiscal"
	}
	for a := range avisos {
		ex.Avisos = append(ex.Avisos, a)
	}
	sort.Strings(ex.Avisos)
	ex.Clientes = len(clientes)
	ex.ItensLidos = len(itens)
	ex.Documentos = len(ops)
	ex.ItensCalculados = len(r.Itens)
	ex.ItensComErro = len(r.Inconsistencias)
	var base, cbs, ibs, is rtc.Centavos
	for _, l := range r.Itens {
		base += l.BaseCalculo
		cbs += l.VCBS
		ibs += l.VIBS
		is += l.VIS
	}
	ex.BaseCalculo, ex.CBS, ex.IBS, ex.IS = base.String(), cbs.String(), ibs.String(), is.String()
	ex.DuracaoSeg = time.Since(inicio).Seconds()
	return r, nil
}

func jsonNumber(s string) json.Number { return json.Number(s) }

func consolidar(r *Resultado, o *operacao, ret retorno, avisos map[string]bool, simulador *bool) {
	comp := competencia(o.itens[0])
	novaInc := func(it ItemEntrada, codigo, titulo, detalhe string) {
		r.Inconsistencias = append(r.Inconsistencias, Inconsistencia{
			CNPJ: it.CNPJ, RazaoSocial: o.cliente.RazaoSocial, Competencia: comp, Documento: o.doc, Item: it.Item,
			NCM: it.NCM, NBS: it.NBS, CST: it.CST, CClassTrib: it.CClassTrib,
			Codigo: codigo, Titulo: titulo, Detalhe: detalhe, Sugestao: sugestao(codigo),
		})
	}

	// Operação não enviada ou recusada por inteiro.
	if o.pulada != "" {
		for _, it := range o.itens {
			novaInc(it, "CONFIG", "Alíquotas nominais ausentes", o.pulada)
		}
		return
	}
	if ret.err != nil {
		codigo, titulo := "REDE", "Falha ao chamar a calculadora"
		var e *rtc.ErroAPI
		if errors.As(ret.err, &e) {
			codigo, titulo = fmt.Sprintf("HTTP-%d", e.Status), "Operação recusada pela calculadora"
		}
		for _, it := range o.itens {
			novaInc(it, codigo, titulo, ret.err.Error())
		}
		return
	}

	res := ret.res
	if res.Motor == "MOCK-DEMONSTRACAO" {
		*simulador = true
	}
	if res.AvisoSimulado != "" {
		avisos["calculadora: "+res.AvisoSimulado] = true
	}
	objs := map[int]rtc.Objeto{}
	for _, ob := range res.Resposta.Objetos {
		objs[ob.NObj] = ob
	}

	var somaCBS, somaIBS rtc.Centavos
	calculados := 0
	for _, it := range o.itens {
		ob, achou := objs[it.Item]
		if !achou {
			novaInc(it, "SEM-RETORNO", "A calculadora não devolveu o item", "item ausente na resposta")
			continue
		}
		estado := ob.EstadoItem
		if estado == "" && ob.TribCalc != nil {
			estado = rtc.EstadoCalculado // endpoint sem observabilidade não traz estadoItem
		}
		if estado != rtc.EstadoCalculado && estado != rtc.EstadoCalculoSimulado {
			if len(ob.Erros) == 0 {
				novaInc(it, estado, "Item não calculado", "estado "+estado)
			}
			for _, e := range ob.Erros {
				novaInc(it, e.Code, e.Title, e.Detail)
			}
			continue
		}

		l := LinhaItem{
			CNPJ: it.CNPJ, RazaoSocial: o.cliente.RazaoSocial, Competencia: comp, Documento: o.doc, Item: it.Item,
			NCM: it.NCM, NBS: it.NBS, Descricao: it.Descricao, CST: it.CST, CClassTrib: it.CClassTrib, Estado: estado,
		}
		l.ValorBase = rtc.Dec(it.Base).MustCentavos()
		// BaseCalculo só existe quando a calculadora devolve gIBSCBS; itens com
		// imunidade/não incidência (ex.: CST 410) ficam com base zero.
		if ob.TribCalc != nil {
			if is := ob.TribCalc.IS; is != nil {
				l.VIS = is.VIS.MustCentavos()
			}
			if ib := ob.TribCalc.IBSCBS; ib != nil && ib.GIBSCBS != nil {
				g := ib.GIBSCBS
				l.BaseCalculo = l.ValorBase
				if g.VBC != "" {
					l.BaseCalculo = g.VBC.MustCentavos()
				}
				l.VIBS = g.VIBS.MustCentavos()
				if g.GCBS != nil {
					l.PCBS, l.VCBS = string(g.GCBS.PCBS), g.GCBS.VCBS.MustCentavos()
					if g.GCBS.GRed != nil {
						l.PRedAliq = string(g.GCBS.GRed.PRedAliq)
					}
					l.Memoria = g.GCBS.Memoria
				}
				if g.GIBSUF != nil {
					l.PIBSUF, l.VIBSUF = string(g.GIBSUF.PIBSUF), g.GIBSUF.VIBSUF.MustCentavos()
				}
				if g.GIBSMun != nil {
					l.PIBSMun, l.VIBSMun = string(g.GIBSMun.PIBSMun), g.GIBSMun.VIBSMun.MustCentavos()
				}
			}
		}
		r.Itens = append(r.Itens, l)
		somaCBS += l.VCBS
		somaIBS += l.VIBS
		calculados++
	}

	// Conferência informativa com o total da operação.
	if t := res.Resposta.Total; t != nil && t.TribCalc != nil && t.TribCalc.IBSCBSTot != nil && calculados > 0 {
		tot := t.TribCalc.IBSCBSTot
		var tCBS, tIBS rtc.Centavos
		if tot.GCBS != nil {
			tCBS = tot.GCBS.VCBS.MustCentavos()
		}
		if tot.GIBS != nil {
			tIBS = tot.GIBS.VIBS.MustCentavos()
		}
		tol := rtc.Centavos(calculados) // tolerância de 1 centavo por item (arredondamento)
		r.Execucao.Conferencia.Operacoes++
		if abs(tCBS-somaCBS) > tol || abs(tIBS-somaIBS) > tol {
			r.Execucao.Conferencia.Divergentes++
			if len(r.Execucao.Conferencia.Detalhes) < 20 {
				r.Execucao.Conferencia.Detalhes = append(r.Execucao.Conferencia.Detalhes,
					fmt.Sprintf("%s doc %s: itens CBS=%s IBS=%s; total da calculadora CBS=%s IBS=%s",
						FormatarCNPJ(o.cliente.CNPJ), o.doc, somaCBS, somaIBS, tCBS, tIBS))
			}
		}
	}
}

func abs(c rtc.Centavos) rtc.Centavos {
	if c < 0 {
		return -c
	}
	return c
}

// sugestao devolve a orientação ao analista para cada código de erro.
func sugestao(codigo string) string {
	switch codigo {
	case "REG-011":
		return "Conferir o NCM/NBS do produto e o cClassTrib cadastrados: a classificação precisa ter vínculo com o NCM (tabela cClassTrib x NCM da Receita)."
	case "CONFIG":
		return "Informar o arquivo de alíquotas nominais do ano com -aliquotas."
	case "REDE":
		return "Calculadora indisponível: confirme que está em execução, confira -url e reprocese."
	case "SEM-RETORNO":
		return "Reprocessar o documento; se persistir, abrir chamado com o ID da operação."
	}
	if len(codigo) > 5 && codigo[:5] == "HTTP-" {
		return "Operação inteira recusada: revisar data do fato gerador, município e demais dados do documento."
	}
	return "Consultar a descrição oficial na calculadora: GET /api/calculadora/observabilidade/erros?codigo=" + codigo
}
