package rtc

import (
	"fmt"
	"math/big"
	"strings"
)

// Centavos representa um valor monetário em centavos de real.
// Somar valores em inteiros evita os erros de arredondamento do float64.
type Centavos int64

// String formata em "1234.56" (ponto decimal, duas casas).
func (c Centavos) String() string {
	sinal := ""
	v := int64(c)
	if v < 0 {
		sinal = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sinal, v/100, v%100)
}

// Dec guarda um decimal vindo da API. A calculadora devolve a maioria dos
// valores como texto ("247.30"), mas aceitamos número JSON para ser tolerantes
// a mudanças de versão.
type Dec string

// UnmarshalJSON aceita string, número ou null.
func (d *Dec) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*d = ""
		return nil
	}
	*d = Dec(strings.Trim(s, `"`))
	return nil
}

// Centavos converte o decimal para centavos, arredondando metade para cima.
// Um Dec vazio vale zero.
func (d Dec) Centavos() (Centavos, error) {
	if d == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(string(d))
	if !ok {
		return 0, fmt.Errorf("decimal inválido: %q", string(d))
	}
	return Centavos(arredondar(r.Mul(r, big.NewRat(100, 1)))), nil
}

// MustCentavos é como Centavos, mas devolve zero em caso de erro.
func (d Dec) MustCentavos() Centavos {
	c, _ := d.Centavos()
	return c
}

// ArredondarCentavos arredonda (metade para cima, simétrico para negativos) um
// racional já expresso em centavos.
func ArredondarCentavos(r *big.Rat) Centavos { return Centavos(arredondar(r)) }

func arredondar(r *big.Rat) int64 {
	num := new(big.Int).Set(r.Num())
	den := new(big.Int).Set(r.Denom())
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	// floor((2n + d) / 2d) == arredondamento metade para cima
	num.Mul(num, big.NewInt(2))
	num.Add(num, den)
	den.Mul(den, big.NewInt(2))
	q := new(big.Int).Div(num, den)
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}
