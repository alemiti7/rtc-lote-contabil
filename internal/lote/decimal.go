package lote

import (
	"fmt"
	"math/big"
	"strings"
)

// ParseDecimal lê números no formato brasileiro ("1.234,56", "1234,56") ou
// internacional ("1234.56"). Aceita prefixo "R$" e espaços.
func ParseDecimal(s string) (*big.Rat, error) {
	t := strings.TrimSpace(s)
	t = strings.TrimPrefix(t, "R$")
	t = strings.ReplaceAll(t, " ", "")
	if t == "" {
		return nil, fmt.Errorf("valor vazio")
	}
	temVirgula := strings.Contains(t, ",")
	temPonto := strings.Contains(t, ".")
	switch {
	case temVirgula && temPonto:
		if strings.LastIndex(t, ",") > strings.LastIndex(t, ".") {
			t = strings.ReplaceAll(t, ".", "")
			t = strings.Replace(t, ",", ".", 1)
		} else {
			t = strings.ReplaceAll(t, ",", "")
		}
	case temVirgula:
		if strings.Count(t, ",") > 1 {
			return nil, fmt.Errorf("número inválido: %q", s)
		}
		t = strings.Replace(t, ",", ".", 1)
	}
	r, ok := new(big.Rat).SetString(t)
	if !ok {
		return nil, fmt.Errorf("número inválido: %q", s)
	}
	return r, nil
}

// FormatarCasas formata r com exatamente `casas` decimais (ponto decimal).
// Falha se r tiver mais casas do que o permitido, para nunca arredondar em
// silêncio um valor fiscal.
func FormatarCasas(r *big.Rat, casas int) (string, error) {
	escala := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(casas)), nil))
	x := new(big.Rat).Mul(r, escala)
	if !x.IsInt() {
		return "", fmt.Errorf("mais de %d casas decimais", casas)
	}
	return r.FloatString(casas), nil
}

// SemZerosFinais remove zeros à direita de um decimal ("20.0000" -> "20").
func SemZerosFinais(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}
