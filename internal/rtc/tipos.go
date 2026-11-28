// Package rtc contém os tipos e o cliente HTTP da Calculadora de Tributos da
// Reforma Tributária do Consumo (regime geral) publicada pela Receita Federal.
//
// Repositório oficial: https://github.com/ReceitaFederal/calculadora-rtc-regime-regular
// Os formatos abaixo seguem docs/exemplos.md e os DTOs desse repositório.
package rtc

import "encoding/json"

// Operacao é a entrada de POST /calculadora/regime-geral e de
// POST /calculadora/observabilidade/regime-geral.
type Operacao struct {
	ID            string         `json:"id"`
	Versao        string         `json:"versao"`
	DhFatoGerador string         `json:"dhFatoGerador"` // RFC 3339, ex.: 2026-10-15T12:00:00-03:00
	Municipio     int64          `json:"municipio"`     // código IBGE
	UF            string         `json:"uf,omitempty"`
	Itens         []ItemOperacao `json:"itens"`
}

// ItemOperacao é um item da operação. Mercadorias usam NCM; serviços, NBS.
type ItemOperacao struct {
	Numero            int                `json:"numero"`
	NCM               string             `json:"ncm,omitempty"`
	NBS               string             `json:"nbs,omitempty"`
	CST               string             `json:"cst"`
	CClassTrib        string             `json:"cClassTrib"`
	BaseCalculo       json.Number        `json:"baseCalculo"`
	Quantidade        json.Number        `json:"quantidade,omitempty"`
	Unidade           string             `json:"unidade,omitempty"`
	AliquotasNominais *AliquotasNominais `json:"aliquotasNominais,omitempty"`
}

// AliquotasNominais é obrigatório a partir de 01/01/2027 e proibido antes.
// Os valores são percentuais (8.8 = 8,8%).
type AliquotasNominais struct {
	CBS          json.Number `json:"cbs"`
	IBSEstadual  json.Number `json:"ibsEstadual"`
	IBSMunicipal json.Number `json:"ibsMunicipal"`
}

// Estados possíveis de cada item na resposta com observabilidade.
const (
	EstadoCalculado       = "CALCULADO"
	EstadoCalculoSimulado = "CALCULO_SIMULADO"
	EstadoInconsistencia  = "INCONSISTENCIA_ENTRADA"
	EstadoNaoImplementado = "NAO_IMPLEMENTADO"
	EstadoFalhaTecnica    = "FALHA_TECNICA"
)

// RespostaObs é a resposta de POST /calculadora/observabilidade/regime-geral.
// A resposta é HTTP 200 mesmo quando há itens com erro: é preciso ler o
// estadoItem de cada objeto.
type RespostaObs struct {
	Objetos []Objeto `json:"objetos"`
	Total   *Total   `json:"total,omitempty"`
}

// Objeto é o resultado de um item.
type Objeto struct {
	NObj       int       `json:"nObj"`
	EstadoItem string    `json:"estadoItem,omitempty"`
	TribCalc   *TribCalc `json:"tribCalc,omitempty"`
	Erros      []Erro    `json:"erros,omitempty"`
}

// Erro é um erro de validação de um item.
type Erro struct {
	Code    string `json:"code"`
	Title   string `json:"title"`
	Pointer string `json:"pointer,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// TribCalc agrupa o cálculo do Imposto Seletivo e de IBS/CBS.
type TribCalc struct {
	IS     *GrupoIS     `json:"IS,omitempty"`
	IBSCBS *GrupoIBSCBS `json:"IBSCBS,omitempty"`
}

// GrupoIS é o cálculo do Imposto Seletivo (a partir de 2027).
type GrupoIS struct {
	CSTIS        string `json:"CSTIS,omitempty"`
	CClassTribIS string `json:"cClassTribIS,omitempty"`
	VBCIS        Dec    `json:"vBCIS,omitempty"`
	VIS          Dec    `json:"vIS,omitempty"`
}

// GrupoIBSCBS é o cálculo de IBS e CBS de um item.
type GrupoIBSCBS struct {
	CST        string   `json:"CST,omitempty"`
	CClassTrib string   `json:"cClassTrib,omitempty"`
	GIBSCBS    *GIBSCBS `json:"gIBSCBS,omitempty"`
}

// GIBSCBS traz base, alíquotas e valores. Ausente em situações sem tributação
// calculada (por exemplo, imunidade).
type GIBSCBS struct {
	VBC     Dec      `json:"vBC,omitempty"`
	GIBSUF  *GIBSUF  `json:"gIBSUF,omitempty"`
	GIBSMun *GIBSMun `json:"gIBSMun,omitempty"`
	VIBS    Dec      `json:"vIBS,omitempty"`
	GCBS    *GCBS    `json:"gCBS,omitempty"`
}

// GRed é o grupo de redução de alíquota.
type GRed struct {
	PRedAliq  Dec `json:"pRedAliq,omitempty"`
	PAliqEfet Dec `json:"pAliqEfet,omitempty"`
}

// GIBSUF é a parcela estadual do IBS.
type GIBSUF struct {
	PIBSUF  Dec    `json:"pIBSUF,omitempty"`
	GRed    *GRed  `json:"gRed,omitempty"`
	VIBSUF  Dec    `json:"vIBSUF,omitempty"`
	Memoria string `json:"memoriaCalculo,omitempty"`
}

// GIBSMun é a parcela municipal do IBS.
type GIBSMun struct {
	PIBSMun Dec    `json:"pIBSMun,omitempty"`
	GRed    *GRed  `json:"gRed,omitempty"`
	VIBSMun Dec    `json:"vIBSMun,omitempty"`
	Memoria string `json:"memoriaCalculo,omitempty"`
}

// GCBS é a CBS.
type GCBS struct {
	PCBS    Dec    `json:"pCBS,omitempty"`
	GRed    *GRed  `json:"gRed,omitempty"`
	VCBS    Dec    `json:"vCBS,omitempty"`
	Memoria string `json:"memoriaCalculo,omitempty"`
}

// Total é o somatório da operação (apenas itens calculados).
type Total struct {
	TribCalc *TotalTribCalc `json:"tribCalc,omitempty"`
}

// TotalTribCalc agrupa os totais.
type TotalTribCalc struct {
	ISTot     *ISTot     `json:"ISTot,omitempty"`
	IBSCBSTot *IBSCBSTot `json:"IBSCBSTot,omitempty"`
}

// ISTot é o total do Imposto Seletivo.
type ISTot struct {
	VIS Dec `json:"vIS,omitempty"`
}

// IBSCBSTot é o total de IBS e CBS.
type IBSCBSTot struct {
	VBCIBSCBS Dec       `json:"vBCIBSCBS,omitempty"`
	GIBS      *TotalIBS `json:"gIBS,omitempty"`
	GCBS      *TotalCBS `json:"gCBS,omitempty"`
}

// TotalIBS é o total de IBS da operação.
type TotalIBS struct {
	VIBS Dec `json:"vIBS,omitempty"`
}

// TotalCBS é o total de CBS da operação.
type TotalCBS struct {
	VCBS Dec `json:"vCBS,omitempty"`
}
