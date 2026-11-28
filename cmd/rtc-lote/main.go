// Comando rtc-lote: processamento em lote de notas fiscais (CSV) com a
// Calculadora de Tributos da Reforma Tributária do Consumo, da Receita Federal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/alemiti7/rtc-lote-contabil/internal/ficticio"
	"github.com/alemiti7/rtc-lote-contabil/internal/lote"
	"github.com/alemiti7/rtc-lote-contabil/internal/mock"
	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// versao é preenchida na compilação: go build -ldflags "-X main.versao=1.0.0".
var versao = "dev"

const uso = `rtc-lote — lote de notas fiscais (CSV) x Calculadora RTC da Receita Federal

Uso:
  rtc-lote gerar-dados  [-saida dados] [-clientes 6] [-documentos 12] [-semente 42] [-competencia 2026-10]
  rtc-lote processar    -clientes clientes.csv -itens itens.csv [-saida saida] [-url http://localhost:8080/api]
  rtc-lote verificar    [-url http://localhost:8080/api]
  rtc-lote mock         [-porta 8080]      (simulador local, só para demonstração)
  rtc-lote versao

Use "rtc-lote <comando> -h" para ver todas as opções do comando.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, uso)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var err error
	switch os.Args[1] {
	case "gerar-dados":
		err = cmdGerar(os.Args[2:])
	case "processar":
		err = cmdProcessar(ctx, os.Args[2:])
	case "verificar":
		err = cmdVerificar(ctx, os.Args[2:])
	case "mock":
		err = cmdMock(ctx, os.Args[2:])
	case "versao", "-v", "--version":
		fmt.Println("rtc-lote", versao)
	case "-h", "-help", "--help", "help":
		fmt.Print(uso)
	default:
		fmt.Fprintf(os.Stderr, "comando desconhecido: %q\n\n%s", os.Args[1], uso)
		os.Exit(2)
	}
	if err != nil {
		var ue usoErro
		if errors.As(err, &ue) {
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "erro:", err)
		var ee estritoErro
		if errors.As(err, &ee) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

type usoErro struct{}

func (usoErro) Error() string { return "uso incorreto" }

type estritoErro struct{ n int }

func (e estritoErro) Error() string {
	return fmt.Sprintf("%d item(ns) com inconsistência (modo -estrito)", e.n)
}

func novoFlagSet(nome string) *flag.FlagSet {
	fs := flag.NewFlagSet(nome, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usoErro{}
		}
		return usoErro{}
	}
	return nil
}

func cmdGerar(args []string) error {
	fs := novoFlagSet("gerar-dados")
	saida := fs.String("saida", "dados", "pasta onde gravar clientes.csv e itens.csv")
	clientes := fs.Int("clientes", 6, "empresas de regime regular (1 a 7); o cliente do Simples Nacional é sempre incluído")
	docs := fs.Int("documentos", 12, "notas por cliente")
	semente := fs.Int64("semente", 42, "semente: a mesma semente gera os mesmos dados")
	comp := fs.String("competencia", "2026-10", "mês das notas (AAAA-MM)")
	erros := fs.Float64("erros", 0.04, "fração de itens com classificação fiscal incorreta")
	sujas := fs.Int("linhas-invalidas", 4, "linhas com problema de cadastro (0 a 4) para testar rejeitados.csv")
	if err := parse(fs, args); err != nil {
		return err
	}
	rs, err := ficticio.Gerar(*saida, ficticio.Opcoes{
		Clientes: *clientes, DocsPorCliente: *docs, Semente: *semente, Competencia: *comp,
		TaxaErros: *erros, LinhasInvalidas: *sujas,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Dados fictícios gerados em %s\n", *saida)
	fmt.Printf("  %d clientes, %d documentos, %d itens (%d com erro fiscal proposital, %d linhas de cadastro inválidas)\n",
		rs.Clientes, rs.Documentos, rs.Itens, rs.ItensComErroFiscal, rs.LinhasInvalidas)
	return nil
}

func cmdVerificar(ctx context.Context, args []string) error {
	fs := novoFlagSet("verificar")
	url := fs.String("url", rtc.URLPadrao, "URL base da calculadora")
	if err := parse(fs, args); err != nil {
		return err
	}
	res, err := verificar(ctx, *url)
	if err != nil {
		return err
	}
	if res.Motor != "" {
		fmt.Printf("Calculadora respondeu em %s — ATENÇÃO: é o SIMULADOR (%s), sem validade fiscal.\n", *url, res.Motor)
	} else {
		fmt.Printf("Calculadora respondeu em %s.\n", *url)
	}
	return nil
}

func verificar(ctx context.Context, url string) (*rtc.Resultado, error) {
	c := rtc.NovoCliente(url)
	c.HTTP.Timeout = 10 * time.Second
	c.MaxTentativas = 1
	res, err := c.Verificar(ctx)
	if err != nil {
		return nil, fmt.Errorf("a calculadora não respondeu em %s: %w\n"+
			"  • suba a calculadora oficial (veja docs/calculadora-oficial.md) ou\n"+
			"  • rode o simulador de demonstração: rtc-lote mock", url, err)
	}
	return res, nil
}

func cmdMock(ctx context.Context, args []string) error {
	fs := novoFlagSet("mock")
	porta := fs.Int("porta", 8080, "porta TCP (escuta apenas em 127.0.0.1)")
	if err := parse(fs, args); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *porta))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: mock.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	fmt.Printf("SIMULADOR de demonstração em http://127.0.0.1:%d/api  (NÃO é a calculadora oficial; Ctrl+C para parar)\n", *porta)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func cmdProcessar(ctx context.Context, args []string) error {
	fs := novoFlagSet("processar")
	fCli := fs.String("clientes", "", "clientes.csv (cnpj;razao_social;regime;municipio_ibge;uf)")
	fIt := fs.String("itens", "", "itens.csv (um item de nota por linha)")
	saida := fs.String("saida", "saida", "pasta de saída dos CSVs")
	url := fs.String("url", rtc.URLPadrao, "URL base da calculadora")
	fAliq := fs.String("aliquotas", "", "aliquotas.csv com as alíquotas nominais (obrigatório para notas de 2027 em diante)")
	paralelo := fs.Int("paralelo", 4, "requisições simultâneas")
	numero := fs.String("numero", "virgula", "separador decimal dos CSVs de saída: virgula (Excel pt-BR) ou ponto")
	memoria := fs.Bool("memoria", false, "incluir a memória de cálculo em itens_calculados.csv")
	estrito := fs.Bool("estrito", false, "terminar com código 3 se houver itens com inconsistência")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *fCli == "" || *fIt == "" {
		fs.Usage()
		return usoErro{}
	}
	fmtSaida := lote.Formato{Memoria: *memoria}
	switch strings.ToLower(*numero) {
	case "virgula", "vírgula":
		fmtSaida.Decimal = ','
	case "ponto":
		fmtSaida.Decimal = '.'
	default:
		return fmt.Errorf("-numero deve ser virgula ou ponto")
	}

	clientes, rejCli, err := lote.LerClientes(*fCli)
	if err != nil {
		return err
	}
	lidos, rejLeitura, err := lote.LerItens(*fIt)
	if err != nil {
		return err
	}
	itens, rejValidacao := lote.Validar(clientes, lidos)
	rejeitados := append(append(append([]lote.Rejeicao{}, rejCli...), rejLeitura...), rejValidacao...)

	var aliq map[int]rtc.AliquotasNominais
	if *fAliq != "" {
		if aliq, err = lote.LerAliquotas(*fAliq); err != nil {
			return err
		}
	}

	chk, err := verificar(ctx, *url)
	if err != nil {
		return err
	}
	if chk.Motor != "" {
		fmt.Printf("*** ATENÇÃO: %s é o SIMULADOR de demonstração. Os valores NÃO têm validade fiscal. ***\n", *url)
	}

	cli := rtc.NovoCliente(*url)
	fmt.Printf("Lendo %d linhas de itens de %d clientes; enviando à calculadora (%d em paralelo)...\n",
		len(lidos)+len(rejLeitura), len(clientes), *paralelo)
	res, err := lote.Processar(ctx, lote.Config{Calculadora: cli, Paralelo: *paralelo, Aliquotas: aliq}, clientes, itens)
	if err != nil {
		return err
	}
	res.Execucao.ItensLidos = len(lidos) + len(rejLeitura)

	if err := lote.EscreverSaidas(*saida, res, rejeitados, fmtSaida); err != nil {
		return err
	}
	// EscreverSaidas atualiza ItensRejeitados antes de gravar execucao.json.

	ex := res.Execucao
	fmt.Println()
	fmt.Printf("Documentos enviados : %d\n", ex.Documentos)
	fmt.Printf("Itens calculados    : %d\n", ex.ItensCalculados)
	fmt.Printf("Itens inconsistentes: %d  (veja inconsistencias.csv)\n", ex.ItensComErro)
	fmt.Printf("Linhas rejeitadas   : %d  (veja rejeitados.csv)\n", len(rejeitados))
	fmt.Printf("Base de cálculo     : R$ %s\n", brl(ex.BaseCalculo))
	fmt.Printf("CBS                 : R$ %s\n", brl(ex.CBS))
	fmt.Printf("IBS                 : R$ %s\n", brl(ex.IBS))
	if ex.IS != "0.00" {
		fmt.Printf("Imposto Seletivo    : R$ %s\n", brl(ex.IS))
	}
	if ex.Conferencia.Divergentes > 0 {
		fmt.Printf("ATENÇÃO: %d operação(ões) com soma dos itens diferente do total da calculadora (veja execucao.json)\n", ex.Conferencia.Divergentes)
	}
	for _, a := range ex.Avisos {
		fmt.Println("Aviso:", a)
	}
	fmt.Printf("\nArquivos gravados em %s\n", abs(*saida))

	if *estrito && ex.ItensComErro > 0 {
		return estritoErro{n: ex.ItensComErro}
	}
	return nil
}

func abs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// brl formata "1234567.89" como "1.234.567,89".
func brl(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	inteiro, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range inteiro {
		if i > 0 && (len(inteiro)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String() + "," + frac
	if neg {
		out = "-" + out
	}
	return out
}
