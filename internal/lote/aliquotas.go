package lote

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/alemiti7/rtc-lote-contabil/internal/rtc"
)

// LerAliquotas lê aliquotas.csv (colunas: ano, cbs, ibs_estadual,
// ibs_municipal; valores em percentual). A calculadora exige as alíquotas
// nominais a partir de 2027 e as proíbe antes disso.
func LerAliquotas(caminho string) (map[int]rtc.AliquotasNominais, error) {
	t, err := lerTabela(caminho, "ano", "cbs", "ibs_estadual", "ibs_municipal")
	if err != nil {
		return nil, err
	}
	out := map[int]rtc.AliquotasNominais{}
	for _, l := range t.linhas {
		ano, err := strconv.Atoi(l.get(t, "ano"))
		if err != nil {
			return nil, fmt.Errorf("%s linha %d: ano inválido", caminho, l.n)
		}
		if ano < 2027 {
			return nil, fmt.Errorf("%s linha %d: a calculadora só aceita alíquotas nominais a partir de 2027", caminho, l.n)
		}
		var v [3]json.Number
		for i, nome := range []string{"cbs", "ibs_estadual", "ibs_municipal"} {
			r, err := ParseDecimal(l.get(t, nome))
			if err != nil || r.Sign() < 0 {
				return nil, fmt.Errorf("%s linha %d: %s inválido", caminho, l.n, nome)
			}
			v[i] = json.Number(SemZerosFinais(r.FloatString(6)))
		}
		out[ano] = rtc.AliquotasNominais{CBS: v[0], IBSEstadual: v[1], IBSMunicipal: v[2]}
	}
	return out, nil
}
