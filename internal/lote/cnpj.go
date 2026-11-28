package lote

import (
	"fmt"
	"strings"
)

// NormalizarCNPJ remove pontuação e coloca em maiúsculas. Aceita o CNPJ
// alfanumérico, em vigor a partir de julho de 2026 (12 primeiras posições com
// letras e números e 2 dígitos verificadores numéricos).
func NormalizarCNPJ(s string) (string, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	t = strings.NewReplacer(".", "", "/", "", "-", "", " ", "").Replace(t)
	if len(t) != 14 {
		return "", fmt.Errorf("CNPJ deve ter 14 caracteres, tem %d", len(t))
	}
	for i, c := range t {
		alnum := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')
		if !alnum || (i >= 12 && (c < '0' || c > '9')) {
			return "", fmt.Errorf("CNPJ com caractere inválido na posição %d", i+1)
		}
	}
	if t[12:] != dvCNPJ(t[:12]) {
		return "", fmt.Errorf("dígitos verificadores do CNPJ não conferem")
	}
	return t, nil
}

// DVCNPJ calcula os dois dígitos verificadores de uma base de 12 caracteres.
// O valor de cada caractere é o seu código ASCII menos 48 (regra do CNPJ
// alfanumérico, idêntica à numérica para dígitos).
func DVCNPJ(base12 string) string { return dvCNPJ(base12) }

func dvCNPJ(base string) string {
	calc := func(s string, pesos []int) int {
		soma := 0
		for i := 0; i < len(s); i++ {
			soma += (int(s[i]) - 48) * pesos[i]
		}
		r := soma % 11
		if r < 2 {
			return 0
		}
		return 11 - r
	}
	d1 := calc(base, []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2})
	d2 := calc(base+fmt.Sprint(d1), []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2})
	return fmt.Sprintf("%d%d", d1, d2)
}

// FormatarCNPJ aplica a máscara 00.000.000/0000-00.
func FormatarCNPJ(c string) string {
	if len(c) != 14 {
		return c
	}
	return c[0:2] + "." + c[2:5] + "." + c[5:8] + "/" + c[8:12] + "-" + c[12:]
}
