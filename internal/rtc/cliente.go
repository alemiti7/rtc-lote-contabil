package rtc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// URLPadrao é a URL base da calculadora executada localmente (pacote offline
// oficial ou "mvnw spring-boot:run").
const URLPadrao = "http://localhost:8080/api"

// Cabeçalhos relevantes.
const (
	CabecalhoAvisoSimulado = "x-warning-dados-simulados" // enviado pela calculadora oficial
	CabecalhoMotor         = "X-Motor"                   // enviado apenas pelo simulador deste projeto
)

// Cliente fala com a API da calculadora.
type Cliente struct {
	BaseURL       string
	HTTP          *http.Client
	MaxTentativas int           // padrão 3
	Espera        time.Duration // espera inicial entre tentativas (dobra a cada uma); padrão 300ms
}

// NovoCliente cria um cliente com timeout de 60s por requisição.
func NovoCliente(baseURL string) *Cliente {
	return &Cliente{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		HTTP:          &http.Client{Timeout: 60 * time.Second},
		MaxTentativas: 3,
		Espera:        300 * time.Millisecond,
	}
}

// Resultado é a resposta já decodificada mais os cabeçalhos de interesse.
type Resultado struct {
	Resposta      RespostaObs
	AvisoSimulado string // valor de x-warning-dados-simulados, se houver
	Motor         string // "MOCK-DEMONSTRACAO" no simulador; vazio na calculadora oficial
}

// ErroAPI é um erro HTTP devolvido pela calculadora (corpo no formato RFC 7807).
type ErroAPI struct {
	Status int
	Title  string
	Detail string
	Corpo  string
}

func (e *ErroAPI) Error() string {
	msg := e.Title
	if e.Detail != "" {
		if msg != "" {
			msg += ": "
		}
		msg += e.Detail
	}
	if msg == "" {
		msg = strings.TrimSpace(e.Corpo)
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, msg)
}

// Transitorio indica se vale a pena tentar de novo.
func (e *ErroAPI) Transitorio() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// CalcularObservabilidade envia a operação para
// POST /calculadora/observabilidade/regime-geral. Erros por item vêm dentro da
// resposta; um *ErroAPI só ocorre quando a operação inteira é recusada.
func (c *Cliente) CalcularObservabilidade(ctx context.Context, op Operacao) (*Resultado, error) {
	corpo, err := json.Marshal(op)
	if err != nil {
		return nil, fmt.Errorf("serializar operação: %w", err)
	}
	url := c.BaseURL + "/calculadora/observabilidade/regime-geral"

	tentativas := c.MaxTentativas
	if tentativas < 1 {
		tentativas = 1
	}
	espera := c.Espera
	var ultimo error
	for i := 1; i <= tentativas; i++ {
		res, err := c.uma(ctx, url, corpo)
		if err == nil {
			return res, nil
		}
		ultimo = err
		var eapi *ErroAPI
		if errors.As(err, &eapi) && !eapi.Transitorio() {
			return nil, err // erro de negócio/validação: repetir não ajuda
		}
		if ctx.Err() != nil || i == tentativas {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(espera):
			espera *= 2
		}
	}
	return nil, ultimo
}

func (c *Cliente) uma(ctx context.Context, url string, corpo []byte) (*Resultado, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(corpo))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("chamar calculadora em %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	dados, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("ler resposta: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		e := &ErroAPI{Status: resp.StatusCode, Corpo: string(dados)}
		var p struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(dados, &p) == nil {
			e.Title, e.Detail = p.Title, p.Detail
		}
		return nil, e
	}

	var r RespostaObs
	if err := json.Unmarshal(dados, &r); err != nil {
		return nil, fmt.Errorf("resposta da calculadora não é JSON válido: %w", err)
	}
	return &Resultado{
		Resposta:      r,
		AvisoSimulado: resp.Header.Get(CabecalhoAvisoSimulado),
		Motor:         resp.Header.Get(CabecalhoMotor),
	}, nil
}

// Verificar faz um cálculo mínimo para confirmar que a calculadora responde.
func (c *Cliente) Verificar(ctx context.Context) (*Resultado, error) {
	return c.CalcularObservabilidade(ctx, Operacao{
		ID:            "00000000000000000000000000000000",
		Versao:        "1.0.0",
		DhFatoGerador: "2026-06-01T12:00:00-03:00",
		Municipio:     3550308,
		UF:            "SP",
		Itens: []ItemOperacao{{
			Numero: 1, NCM: "84713012", CST: "000", CClassTrib: "000001",
			BaseCalculo: "100.00", Quantidade: "1", Unidade: "UN",
		}},
	})
}
